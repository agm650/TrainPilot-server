package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/contracttest"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
)

func TestPublicPayloadsMatchOpenAPIAndAsyncAPI(t *testing.T) {
	c, err := contracttest.Load("../../api")
	if err != nil {
		t.Fatal(err)
	}
	f, runtime := newSignalHTTPFixture(t)
	client := &http.Client{Timeout: 5 * time.Second}
	request := func(method, path, template, token string, body []byte, want int) any {
		t.Helper()
		req, err := http.NewRequest(method, f.server.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s status=%d want=%d", method, path, resp.StatusCode, want)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		var value any
		if len(data) > 0 {
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
		}
		mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err := c.ValidateResponse(method, template, resp.StatusCode, mediaType, value); err != nil {
			t.Fatalf("schema %s %s %d: %v", method, path, want, err)
		}
		t.Logf("OpenAPI %s %s %d", method, template, want)
		return value
	}
	token := f.dispatcher.AccessToken
	request("GET", "/healthz", "/healthz", "", nil, 200)
	request("GET", "/readyz", "/readyz", "", nil, 503)
	f.control.Start()
	defer f.control.Close()
	request("GET", "/readyz", "/readyz", "", nil, 200)
	request("GET", "/api/v1/signals", "/api/v1/signals", "invalid", nil, 401)
	for _, path := range []string{"/api/v1/system/info", "/api/v1/locomotives", "/api/v1/blocks", "/api/v1/routes", "/api/v1/turnouts", "/api/v1/signals", "/api/v1/station/status"} {
		request("GET", path, path, token, nil, 200)
	}
	signal := request("GET", "/api/v1/signals/s1", "/api/v1/signals/{signalId}", token, nil, 200).(map[string]any)
	state := signal["state"].(map[string]any)
	// Nullable is explicit while the absent optional inhibition reason is valid.
	for _, field := range []string{"commandedAspect", "reportedAspect", "reportQuality", "error"} {
		state[field] = nil
	}
	delete(state, "inhibitedReason")
	if err := c.Validate("openapi.yaml", "/components/schemas/SignalState", state); err != nil {
		t.Fatal(err)
	}
	state["pending"] = "false"
	if c.Validate("openapi.yaml", "/components/schemas/SignalState", state) == nil {
		t.Fatal("wrong payload type accepted")
	}
	state["pending"] = false
	delete(state, "reportedAspect")
	if c.Validate("openapi.yaml", "/components/schemas/SignalState", state) == nil {
		t.Fatal("missing required nullable field accepted")
	}

	login := []byte(`{"username":"viewer","password":"correct-horse-1","clientId":"schema-test"}`)
	pair := request("POST", "/api/v1/auth/login", "/api/v1/auth/login", "", login, 200).(map[string]any)
	refresh, _ := json.Marshal(map[string]any{"refreshToken": pair["refreshToken"]})
	request("POST", "/api/v1/auth/refresh", "/api/v1/auth/refresh", "", refresh, 200)
	problem := request("POST", "/api/v1/auth/refresh", "/api/v1/auth/refresh", "", refresh, 401).(map[string]any)
	if problem["code"] != "invalid_refresh_token" {
		t.Fatalf("refresh replay code=%v", problem["code"])
	}
	request("POST", "/api/v1/layout/validate", "/api/v1/layout/validate", f.administrator.AccessToken, []byte("invalid zip"), 200)
	request("POST", "/api/v1/layout/import", "/api/v1/layout/import", f.administrator.AccessToken, []byte("invalid zip"), 400)

	ws := dialTestWebSocket(t, f.server.URL, f.viewer.AccessToken)
	defer ws.close()
	var snapshot map[string]any
	ws.readJSON(t, &snapshot)
	if err := c.ValidateEvent(snapshot); err != nil {
		t.Fatal("AsyncAPI snapshot", err)
	}
	awaitEvent := func(want string) {
		t.Helper()
		for range 64 {
			var event map[string]any
			ws.readJSON(t, &event)
			if err := c.ValidateEvent(event); err != nil {
				t.Fatalf("AsyncAPI %v: %v", event["type"], err)
			}
			if event["type"] == want {
				t.Logf("AsyncAPI %s", want)
				return
			}
		}
		t.Fatalf("event %s not reached", want)
	}
	lease := request("POST", "/api/v1/locomotives/loco-bb26001/control-lease", "/api/v1/locomotives/{locomotiveId}/control-lease", token, nil, 201).(map[string]any)
	awaitEvent("locomotive.control.acquired")
	throttle, _ := json.Marshal(map[string]any{"leaseId": lease["id"], "speed": 40, "direction": "forward"})
	request("PUT", "/api/v1/locomotives/loco-bb26001/throttle", "/api/v1/locomotives/{locomotiveId}/throttle", token, throttle, 204)
	awaitEvent("locomotive.speed.changed")
	if err := f.occupancy.Observe(context.Background(), model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	awaitEvent("block.occupancy.changed")
	if err := f.dispatcher.SetSignalAspect(context.Background(), "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	awaitEvent("signal.commanded")
	if _, err := f.db.DB.ExecContext(context.Background(), "INSERT INTO routes(id,name,state,reserved_by_session) VALUES('schema-route','Schema','reserved',?)", lease["sessionId"]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.ExecContext(context.Background(), "INSERT INTO route_blocks(route_id,block_id) VALUES('schema-route','block-a')"); err != nil {
		t.Fatal(err)
	}
	if err := f.occupancy.Observe(context.Background(), model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyOccupied, Sequence: 2, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	routeProblem := request("POST", "/api/v1/routes/schema-route/activate", "/api/v1/routes/{routeId}/activate", token, nil, 409).(map[string]any)
	if routeProblem["code"] != "route_occupied" {
		t.Fatal(routeProblem["code"])
	}
	routeProblem["code"] = "renamed_code"
	if c.ValidateResponse("POST", "/api/v1/routes/{routeId}/activate", 409, "application/problem+json", routeProblem) == nil {
		t.Fatal("changed stable route error accepted")
	}
	if err := f.occupancy.Observe(context.Background(), model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 3, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	request("POST", "/api/v1/routes/schema-route/activate", "/api/v1/routes/{routeId}/activate", token, nil, 204)
	awaitEvent("route.activated")
	request("POST", "/api/v1/routes/schema-route/release", "/api/v1/routes/{routeId}/release", token, nil, 204)
	awaitEvent("route.released")
	request("POST", "/api/v1/routes/schema-route/reserve", "/api/v1/routes/{routeId}/reserve", token, nil, 204)
	awaitEvent("route.reserved")
	waitForAPISignal(t, runtime, func(v model.SignalState) bool { return v.CommandedAspect != nil && !v.Pending })
	if err := f.simulator.SetOperationFault(simulator.OpExtendedAccessory, simulator.OperationFault{Error: errors.New("schema fixture failure")}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(context.Background(), "s1", "S"); err == nil {
		t.Fatal("fault was not injected")
	}
	awaitEvent("signal.command.failed")
}
