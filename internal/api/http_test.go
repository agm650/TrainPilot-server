package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

func TestDecodeJSONAndStatusMapping(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"value"}`))
		var target struct {
			Name string `json:"name"`
		}
		if !decodeJSON(recorder, req, &target) || target.Name != "value" {
			t.Fatalf("target=%+v response=%s", target, recorder.Body.String())
		}
	})
	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid", `{`},
		{"unknown field", `{"unknown":true}`},
		{"trailing value", `{"name":"value"}{"name":"other"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			var target struct {
				Name string `json:"name"`
			}
			if decodeJSON(recorder, req, &target) {
				t.Fatal("invalid JSON accepted")
			}
			if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), `"code":"invalid_json"`) {
				t.Fatalf("response=%d %s", recorder.Code, recorder.Body.String())
			}
		})
	}

	cases := []struct {
		err  error
		want int
	}{
		{store.ErrNotFound, http.StatusNotFound},
		{store.ErrConflict, http.StatusConflict},
		{store.ErrTurnoutConfigurationPending, http.StatusConflict},
		{store.ErrAccessoryAddressConflict, http.StatusConflict},
		{service.ErrPermissionDenied, http.StatusForbidden},
		{fmt.Errorf("%w: value is required", service.ErrValidation), http.StatusBadRequest},
		{station.ErrUnsupported, http.StatusConflict},
		{errors.New("unexpected database failure"), http.StatusInternalServerError},
		{station.ErrOffline, http.StatusServiceUnavailable},
		{service.ErrEmergencyStopActive, http.StatusConflict},
		{service.ErrTrackPowerOff, http.StatusConflict},
		{service.ErrTrackPowerUnknown, http.StatusConflict},
		{service.ErrSafetyPreempted, http.StatusConflict},
		{service.ErrLeaseNotActive, http.StatusConflict},
		{service.ErrLeaseOwnedByOtherUser, http.StatusConflict},
		{service.ErrLeaseTakeoverConflict, http.StatusConflict},
		{service.ErrInvalidTurnoutPosition, http.StatusBadRequest},
		{service.ErrTurnoutBusy, http.StatusConflict},
		{service.ErrTurnoutTransitionFailed, http.StatusConflict},
	}
	for _, tc := range cases {
		if got := statusFor(tc.err); got != tc.want {
			t.Errorf("statusFor(%q)=%d want %d", tc.err, got, tc.want)
		}
	}
}

func TestTurnoutProblemsUseStableCodes(t *testing.T) {
	for _, tc := range []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{store.ErrNotFound, http.StatusNotFound, "turnout_not_found"},
		{service.ErrInvalidTurnoutPosition, http.StatusBadRequest, "invalid_turnout_position"},
		{service.ErrTurnoutBusy, http.StatusConflict, "turnout_busy"},
		{service.ErrTurnoutTransitionFailed, http.StatusConflict, "turnout_transition_failed"},
		{service.ErrTurnoutConfirmationTimeout, http.StatusConflict, "turnout_confirmation_timeout"},
		{station.ErrOffline, http.StatusServiceUnavailable, "station_offline"},
		{station.ErrUnsupported, http.StatusConflict, "station_unsupported"},
		{station.ErrAccessoryInitializationRequired, http.StatusConflict, "turnout_initialization_required"},
	} {
		recorder := httptest.NewRecorder()
		writeTurnoutProblem(recorder, tc.err)
		var got problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != tc.wantStatus || got.Code != tc.wantCode {
			t.Errorf("error=%v response=%d %+v", tc.err, recorder.Code, got)
		}
	}
}

func TestOperationProblemsUseStableCodes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantCat    string
	}{
		{"station offline", station.ErrOffline, http.StatusServiceUnavailable, "station_offline", "station_unavailable"},
		{"emergency stop", service.ErrEmergencyStopActive, http.StatusConflict, "emergency_stop_active", "safety"},
		{"track power off", service.ErrTrackPowerOff, http.StatusConflict, "track_power_off", "safety"},
		{"track power unknown", service.ErrTrackPowerUnknown, http.StatusConflict, "track_power_unknown", "safety"},
		{"safety preemption", service.ErrSafetyPreempted, http.StatusConflict, "safety_command_preempted", "safety"},
		{"lease not active", service.ErrLeaseNotActive, http.StatusConflict, "lease_not_active", "conflict"},
		{"lease other user", service.ErrLeaseOwnedByOtherUser, http.StatusConflict, "lease_owned_by_other_user", "conflict"},
		{"takeover conflict", service.ErrLeaseTakeoverConflict, http.StatusConflict, "lease_takeover_conflict", "conflict"},
		{"permission", service.ErrPermissionDenied, http.StatusForbidden, "permission_denied", "authorization"},
		{"route occupied", service.ErrRouteOccupied, http.StatusConflict, "route_occupied", "conflict"},
		{"route occupancy unknown", service.ErrRouteOccupancyUnknown, http.StatusConflict, "route_occupancy_unknown", "conflict"},
		{"route conflict", service.ErrRouteConflict, http.StatusConflict, "route_conflict", "conflict"},
		{"validation", service.ErrValidation, http.StatusBadRequest, "validation_failed", "validation"},
		{"pending turnout configuration", store.ErrTurnoutConfigurationPending, http.StatusConflict, "turnout_configuration_pending", "conflict"},
		{"accessory address conflict", store.ErrAccessoryAddressConflict, http.StatusConflict, "accessory_address_conflict", "conflict"},
		{"internal", errors.New("database password secret"), http.StatusInternalServerError, "internal_error", "internal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeOperationProblem(recorder, tc.err, "operation_failed")
			if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
				t.Fatalf("content type=%q", got)
			}
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status=%d want=%d", recorder.Code, tc.wantStatus)
			}
			var got problem
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Code != tc.wantCode || got.Category != tc.wantCat {
				t.Fatalf("problem=%+v", got)
			}
			if tc.wantStatus >= 500 && tc.wantStatus != http.StatusServiceUnavailable {
				if got.Detail != "internal server error" || strings.Contains(got.Detail, "secret") {
					t.Fatalf("internal detail leaked: %+v", got)
				}
			} else if got.Detail != tc.err.Error() {
				t.Fatalf("problem detail=%q want=%q", got.Detail, tc.err.Error())
			}
		})
	}
}

func TestTakeoverLeaseHTTPContract(t *testing.T) {
	server, session1, viewer := newHTTPFixture(t)
	ctx := context.Background()
	session2 := client.New(server.URL)
	pair2, err := session2.Login(ctx, "dispatcher", "correct-horse-1", "dispatcher-second-session")
	if err != nil {
		t.Fatal(err)
	}
	otherUser := client.New(server.URL)
	if _, err := otherUser.Login(ctx, "driver", "correct-horse-1", "driver-session"); err != nil {
		t.Fatal(err)
	}
	locomotives, err := session1.Locomotives(ctx)
	if err != nil || len(locomotives) < 2 {
		t.Fatalf("locomotives=%+v err=%v", locomotives, err)
	}
	lease, err := session1.Acquire(ctx, locomotives[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session2.Acquire(ctx, locomotives[0].ID); err == nil {
		t.Fatal("standard acquisition implicitly performed a takeover")
	} else if httpErr := new(client.HTTPError); !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusConflict {
		t.Fatalf("standard acquisition error=%v", err)
	}

	assertStatus(t, server.URL, http.MethodPost, "/api/v1/control-leases/"+lease.ID+"/takeover", "", nil, http.StatusUnauthorized)
	if _, err := viewer.TakeoverLease(ctx, lease.ID); err == nil {
		t.Fatal("viewer performed takeover")
	} else if httpErr := new(client.HTTPError); !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusForbidden || httpErr.Problem == nil || httpErr.Problem.Code != "permission_denied" {
		t.Fatalf("viewer takeover error=%v", err)
	}
	if _, err := otherUser.TakeoverLease(ctx, lease.ID); err == nil {
		t.Fatal("another user performed takeover")
	} else if httpErr := new(client.HTTPError); !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusConflict || httpErr.Problem == nil || httpErr.Problem.Code != "lease_owned_by_other_user" {
		t.Fatalf("other-user takeover error=%v", err)
	}

	transferred, err := session2.TakeoverLease(ctx, lease.ID)
	if err != nil {
		t.Fatal(err)
	}
	if transferred.ID != lease.ID || transferred.SessionID != pair2.SessionID || transferred.State != model.LeaseActive {
		t.Fatalf("transferred lease=%+v", transferred)
	}
	if _, err := session1.Heartbeat(ctx, lease.ID); err == nil {
		t.Fatal("old session heartbeat succeeded")
	}
	if _, err := session2.Heartbeat(ctx, lease.ID); err != nil {
		t.Fatalf("new session heartbeat: %v", err)
	}
	idempotent, err := session2.TakeoverLease(ctx, lease.ID)
	if err != nil || idempotent.SessionID != pair2.SessionID {
		t.Fatalf("idempotent takeover=%+v err=%v", idempotent, err)
	}
	if _, err := session2.TakeoverLease(ctx, "missing"); err == nil {
		t.Fatal("missing lease takeover succeeded")
	} else if httpErr := new(client.HTTPError); !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound || httpErr.Problem == nil || httpErr.Problem.Code != "lease_not_found" {
		t.Fatalf("missing takeover error=%v", err)
	}

	stoppingLease, err := session1.Acquire(ctx, locomotives[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := session1.Release(ctx, stoppingLease.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := session2.TakeoverLease(ctx, stoppingLease.ID); err == nil {
		t.Fatal("stopping lease takeover succeeded")
	} else if httpErr := new(client.HTTPError); !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusConflict || httpErr.Problem == nil || httpErr.Problem.Code != "lease_not_active" {
		t.Fatalf("stopping takeover error=%v", err)
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Header().Get("X-Content-Type-Options") != "nosniff" || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers=%v", recorder.Header())
	}
}

func TestHTTPHandlersCoverSuccessAndErrorPaths(t *testing.T) {
	server, dispatcher, viewer := newHTTPFixture(t)
	ctx := context.Background()

	assertStatus(t, server.URL, http.MethodGet, "/healthz", "", nil, http.StatusOK)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/system/info", "", nil, http.StatusOK)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/blocks", "", nil, http.StatusUnauthorized)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/topology", "", nil, http.StatusUnauthorized)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/blocks", "NotBearer token", nil, http.StatusUnauthorized)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/auth/login", "", []byte(`{`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/auth/login", "", []byte(`{"username":"dispatcher","password":"correct-horse-1"}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/auth/login", "", []byte(`{"username":"dispatcher","password":"wrong-password","clientId":"bad"}`), http.StatusUnauthorized)

	for _, path := range []string{"/api/v1/me", "/api/v1/locomotives", "/api/v1/blocks", "/api/v1/topology", "/api/v1/turnouts", "/api/v1/routes"} {
		assertStatus(t, server.URL, http.MethodGet, path, "Bearer "+dispatcher.AccessToken, nil, http.StatusOK)
	}
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/topology", "Bearer "+viewer.AccessToken, nil, http.StatusOK)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/turnouts/turnout-1", "Bearer "+viewer.AccessToken, []byte(`{"state":"straight"}`), http.StatusForbidden)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/turnouts/turnout-1", "Bearer "+dispatcher.AccessToken, []byte(`{"state":"invalid"}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/turnouts/missing", "Bearer "+dispatcher.AccessToken, []byte(`{"state":"straight"}`), http.StatusNotFound)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/turnouts/turnout-1", "Bearer "+dispatcher.AccessToken, []byte(`{"state":"straight"}`), http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/turnouts/turnout-1", "Bearer "+dispatcher.AccessToken, []byte(`{"position":"diverging"}`), http.StatusNoContent)

	for _, blockID := range []string{"block-a", "block-b"} {
		assertStatus(t, server.URL, http.MethodPost, "/test/v1/simulator/blocks/"+blockID+"/occupancy", "Bearer "+dispatcher.AccessToken, []byte(`{"occupied":false}`), http.StatusNoContent)
	}
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/routes/route-a-b/reserve", "Bearer "+dispatcher.AccessToken, nil, http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/routes/route-a-b/activate", "Bearer "+dispatcher.AccessToken, nil, http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/routes/route-a-b/release", "Bearer "+viewer.AccessToken, nil, http.StatusNotFound)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/routes/route-a-b/release", "Bearer "+dispatcher.AccessToken, nil, http.StatusNoContent)

	assertStatus(t, server.URL, http.MethodPost, "/test/v1/simulator/blocks/missing/occupancy", "Bearer "+dispatcher.AccessToken, []byte(`{"occupied":true}`), http.StatusNotFound)
	assertStatus(t, server.URL, http.MethodPost, "/test/v1/simulator/blocks/block-a/occupancy", "Bearer "+dispatcher.AccessToken, []byte(`{"occupied":true}`), http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/routes/route-a-b/reserve", "Bearer "+dispatcher.AccessToken, nil, http.StatusConflict)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/track-power", "Bearer "+dispatcher.AccessToken, []byte(`{}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/track-power", "Bearer "+viewer.AccessToken, []byte(`{"enabled":true}`), http.StatusForbidden)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/track-power", "Bearer "+dispatcher.AccessToken, []byte(`{"enabled":true}`), http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/track-power", "Bearer "+viewer.AccessToken, nil, http.StatusOK)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/station/status", "Bearer "+viewer.AccessToken, nil, http.StatusOK)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/emergency-stop", "Bearer "+viewer.AccessToken, nil, http.StatusForbidden)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/emergency-stop", "Bearer "+dispatcher.AccessToken, nil, http.StatusNoContent)

	locos, err := dispatcher.Locomotives(ctx)
	if err != nil || len(locos) == 0 {
		t.Fatalf("locomotives len=%d err=%v", len(locos), err)
	}
	lease, err := dispatcher.Acquire(ctx, locos[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	assertProblemCode(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/throttle", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","speed":30,"direction":"forward"}`), http.StatusConflict, "emergency_stop_active")
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/track-power", "Bearer "+dispatcher.AccessToken, []byte(`{"enabled":true}`), http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/throttle", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","speed":30,"direction":"forward"}`), http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/track-power", "Bearer "+dispatcher.AccessToken, []byte(`{"enabled":false}`), http.StatusNoContent)
	assertProblemCode(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/functions/1", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","enabled":true}`), http.StatusConflict, "track_power_off")
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/throttle", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","speed":0.5,"direction":"forward"}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/throttle", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","speed":101,"direction":"forward"}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/throttle", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","speed":30,"direction":"sideways"}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/locomotives/"+locos[0].ID+"/functions/not-a-number", "Bearer "+dispatcher.AccessToken, []byte(`{"leaseId":"`+lease.ID+`","enabled":true}`), http.StatusBadRequest)
	assertStatus(t, server.URL, http.MethodPut, "/api/v1/control-leases/missing/heartbeat", "Bearer "+dispatcher.AccessToken, nil, http.StatusNotFound)
	assertStatus(t, server.URL, http.MethodDelete, "/api/v1/control-leases/"+lease.ID, "Bearer "+viewer.AccessToken, nil, http.StatusConflict)

	assertStatus(t, server.URL, http.MethodPost, "/api/v1/auth/refresh", "", []byte(`{"refreshToken":"invalid"}`), http.StatusUnauthorized)
	assertStatus(t, server.URL, http.MethodPost, "/api/v1/auth/logout", "Bearer "+dispatcher.AccessToken, nil, http.StatusNoContent)
	assertStatus(t, server.URL, http.MethodGet, "/api/v1/me", "Bearer "+dispatcher.AccessToken, nil, http.StatusUnauthorized)
}

func TestTopologyHTTPReturnsCanonicalEmptyAndCompleteDefinitions(t *testing.T) {
	ctx := context.Background()
	fixture := newDetailedHTTPFixture(t)

	emptyArchive, err := transfer.BuildLayoutArchive(time.Now(), model.LayoutDefinition{})
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.administrator.ImportLayout(ctx, emptyArchive, true); err != nil {
		t.Fatal(err)
	}
	empty, err := fixture.viewer.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Revision == "" || empty.Nodes == nil || empty.TrackSections == nil || empty.TurnoutTopologies == nil || empty.Blocks == nil {
		t.Fatalf("empty topology=%+v", empty)
	}
	if len(empty.Nodes) != 0 || len(empty.TrackSections) != 0 || len(empty.TurnoutTopologies) != 0 || len(empty.Blocks) != 0 {
		t.Fatalf("unexpected seeded physical topology=%+v", empty)
	}

	layout := topologyfixture.PassingStation()
	archive, err := transfer.BuildLayoutArchive(time.Now(), layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.administrator.ImportLayout(ctx, archive, true); err != nil {
		t.Fatal(err)
	}
	complete, err := fixture.viewer.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if complete.Revision == empty.Revision || len(complete.Nodes) != len(layout.TopologyNodes) || len(complete.TrackSections) != len(layout.TrackSections) || len(complete.TurnoutTopologies) != len(layout.TurnoutTopologies) || len(complete.Blocks) != len(layout.Blocks) {
		t.Fatalf("complete topology=%+v", complete)
	}
	if complete.TurnoutTopologies[0].TurnoutID == "" || len(complete.TurnoutTopologies[0].Ports) != 3 {
		t.Fatalf("turnout topology=%+v", complete.TurnoutTopologies[0])
	}
}

func TestLayoutPresentationHTTPIsAvailableToAuthenticatedRoles(t *testing.T) {
	ctx := context.Background()
	fixture := newDetailedHTTPFixture(t)
	assertStatus(t, fixture.server.URL, http.MethodGet, "/api/v1/layout/presentation", "", nil, http.StatusUnauthorized)
	empty, err := fixture.viewer.LayoutPresentation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Revision != "66d1f79391497b6a68e617899f73e89ea16d900720a765039a2a15203677ad97" || empty.CoordinateSystem != model.LayoutCoordinateSystem || empty.GridSpacing != 20 || empty.Nodes == nil || empty.TrackSections == nil || empty.Turnouts == nil || empty.Blocks == nil {
		t.Fatalf("empty presentation response = %#v", empty)
	}

	layout := topologyfixture.PassingStation()
	p := model.LayoutPresentation{
		Nodes:    []model.LayoutNodePosition{{NodeID: "west-boundary", X: 120, Y: 80}},
		Turnouts: []model.LayoutTurnoutPosition{{TurnoutID: "station-west", X: 160, Y: 80, RotationDegrees: 90, Mirrored: true}},
		Blocks:   []model.LayoutBlockStyle{{BlockID: "block-west", Color: "#33AADD", Opacity: 0.3}},
	}
	layout.Presentation = &p
	if err := fixture.db.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	viewer, err := fixture.viewer.LayoutPresentation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := presentation.Definition(p)
	if err != nil {
		t.Fatal(err)
	}
	if viewer.Revision != canonical.Revision || len(viewer.Nodes) != 1 || len(viewer.Turnouts) != 1 || !viewer.Turnouts[0].Mirrored || len(viewer.Blocks) != 1 {
		t.Fatalf("populated presentation response = %#v", viewer)
	}
	driver := client.New(fixture.server.URL)
	if _, err := driver.Login(ctx, "driver", "correct-horse-1", "presentation-driver"); err != nil {
		t.Fatal(err)
	}
	for role, reader := range map[string]*client.Client{"driver": driver, "administrator": fixture.administrator, "sensor": fixture.sensor} {
		got, err := reader.LayoutPresentation(ctx)
		if err != nil || got.Revision != viewer.Revision {
			t.Fatalf("%s presentation revision = %q, error = %v", role, got.Revision, err)
		}
	}
}

func TestTopologyHTTPSupportsCompoundTurnoutGeometry(t *testing.T) {
	for _, test := range []struct {
		name      string
		layout    model.LayoutDefinition
		wantPorts int
	}{
		{"three way", topologyfixture.ThreeWay(), 4},
		{"double slip", topologyfixture.DoubleSlip(), 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDetailedHTTPFixture(t)
			if err := fixture.db.ImportLayout(context.Background(), test.layout, true); err != nil {
				t.Fatal(err)
			}
			definition, err := fixture.viewer.Topology(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(definition.TurnoutTopologies) != 1 || len(definition.TurnoutTopologies[0].Ports) != test.wantPorts || len(definition.TurnoutTopologies[0].Positions) != len(test.layout.Turnouts[0].Positions) {
				t.Fatalf("definition=%+v", definition)
			}
		})
	}
}

func assertProblemCode(t *testing.T, baseURL, method, path, authorization string, body []byte, wantStatus int, wantCode string) {
	t.Helper()
	req, err := http.NewRequest(method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got problem
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != wantStatus || got.Code != wantCode {
		t.Fatalf("%s %s status=%d code=%q want status=%d code=%q", method, path, resp.StatusCode, got.Code, wantStatus, wantCode)
	}
}

func newHTTPFixture(t *testing.T) (*httptest.Server, *client.Client, *client.Client) {
	fixture := newDetailedHTTPFixture(t)
	return fixture.server, fixture.dispatcher, fixture.viewer
}

type detailedHTTPFixture struct {
	api           *Server
	control       *service.ControlService
	server        *httptest.Server
	dispatcher    *client.Client
	viewer        *client.Client
	administrator *client.Client
	sensor        *client.Client
	db            *store.Store
	simulator     *simulator.Simulator
	bus           *events.Bus
	occupancy     *service.OccupancyService
}

func newDetailedHTTPFixture(t *testing.T) detailedHTTPFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	db, err := store.Open(filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	clk := clock.Real{}
	users := service.NewUserServiceWithPasswordParams(db, clk, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	for _, item := range []struct {
		name string
		role model.Role
	}{{"dispatcher", model.RoleDispatcher}, {"viewer", model.RoleViewer}, {"driver", model.RoleDriver}, {"administrator", model.RoleAdministrator}, {"sensor", model.RoleSensor}} {
		if _, err := users.Create(ctx, item.name, item.name, "correct-horse-1", item.role, false, false); err != nil {
			t.Fatal(err)
		}
	}
	authSvc := service.NewAuthService(db, users, clk, 15*time.Minute, time.Hour)
	sim := simulator.New()
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	railway := service.NewRailwayService(db, sim, bus, time.Second)
	railway.StartFeedback(ctx)
	control := service.NewControlService(db, sim, bus, clk, 15*time.Second, time.Second, time.Hour)
	routes := service.NewRouteService(db, railway, bus)
	transferSvc := transfer.New(db, bus, clk)
	apiServer := New(authSvc, control, railway, routes, transferSvc, db, bus, sim, sim, true)
	server := httptest.NewServer(apiServer.Handler())
	t.Cleanup(server.Close)

	dispatcher := client.New(server.URL)
	viewer := client.New(server.URL)
	administrator := client.New(server.URL)
	sensor := client.New(server.URL)
	if _, err := dispatcher.Login(ctx, "dispatcher", "correct-horse-1", "dispatcher-client"); err != nil {
		t.Fatal(err)
	}
	if _, err := viewer.Login(ctx, "viewer", "correct-horse-1", "viewer-client"); err != nil {
		t.Fatal(err)
	}
	if _, err := administrator.Login(ctx, "administrator", "correct-horse-1", "administrator-client"); err != nil {
		t.Fatal(err)
	}
	if _, err := sensor.Login(ctx, "sensor", "correct-horse-1", "sensor-client"); err != nil {
		t.Fatal(err)
	}
	return detailedHTTPFixture{api: apiServer, control: control, server: server, dispatcher: dispatcher, viewer: viewer, administrator: administrator, sensor: sensor, db: db, simulator: sim, bus: bus, occupancy: railway.OccupancyService()}
}

func TestRouteActivationHTTPRejectsLateInvalidation(t *testing.T) {
	for _, test := range []struct {
		name     string
		mutate   func(context.Context, detailedHTTPFixture) error
		wantCode string
	}{
		{
			name: "occupied",
			mutate: func(ctx context.Context, fixture detailedHTTPFixture) error {
				return fixture.occupancy.Observe(ctx, model.OccupancyObservation{
					ProviderID: "simulator", SensorID: "1", State: model.OccupancyOccupied,
					Sequence: 2, ObservedAt: time.Now().UTC(),
				})
			},
			wantCode: "route_occupied",
		},
		{
			name: "unknown",
			mutate: func(ctx context.Context, fixture detailedHTTPFixture) error {
				return fixture.occupancy.SetProviderAvailable(ctx, "simulator", false)
			},
			wantCode: "route_occupancy_unknown",
		},
		{
			name: "conflict",
			mutate: func(ctx context.Context, fixture detailedHTTPFixture) error {
				if _, err := fixture.db.DB.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session) VALUES('route-conflict','Conflict','active','other')`); err != nil {
					return err
				}
				_, err := fixture.db.DB.ExecContext(ctx, `INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES('route-a-b','route-conflict')`)
				return err
			},
			wantCode: "route_conflict",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDetailedHTTPFixture(t)
			ctx := context.Background()
			for _, sensorID := range []string{"1", "2"} {
				if err := fixture.occupancy.Observe(ctx, model.OccupancyObservation{
					ProviderID: "simulator", SensorID: sensorID, State: model.OccupancyFree,
					Sequence: 1, ObservedAt: time.Now().UTC(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := fixture.db.DB.ExecContext(ctx, `UPDATE route_turnouts SET required_state='diverging' WHERE route_id='route-a-b'`); err != nil {
				t.Fatal(err)
			}
			if err := fixture.dispatcher.ReserveRoute(ctx, "route-a-b"); err != nil {
				t.Fatal(err)
			}
			reservedRoute, err := fixture.db.GetRoute(ctx, "route-a-b")
			if err != nil {
				t.Fatal(err)
			}
			if err := test.mutate(ctx, fixture); err != nil {
				t.Fatal(err)
			}
			ch, unsubscribe := fixture.bus.Subscribe(8)
			defer unsubscribe()
			beforeAccessories := fixture.simulator.Snapshot().Accessories

			req, err := http.NewRequest(http.MethodPost, fixture.server.URL+"/api/v1/routes/route-a-b/activate", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+fixture.dispatcher.AccessToken)
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			var got problem
			if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusConflict || response.Header.Get("Content-Type") != "application/problem+json" || got.Category != "conflict" || got.Code != test.wantCode {
				t.Fatalf("response status=%d content-type=%q problem=%+v", response.StatusCode, response.Header.Get("Content-Type"), got)
			}

			afterRoute, err := fixture.db.GetRoute(ctx, "route-a-b")
			if err != nil || afterRoute != reservedRoute {
				t.Fatalf("route changed: before=%+v after=%+v err=%v", reservedRoute, afterRoute, err)
			}
			afterAccessories := fixture.simulator.Snapshot().Accessories
			if !reflect.DeepEqual(beforeAccessories, afterAccessories) {
				t.Fatalf("accessories changed: before=%+v after=%+v", beforeAccessories, afterAccessories)
			}
			for {
				select {
				case event := <-ch:
					if event.Type == "route.activated" {
						t.Fatalf("unexpected route.activated event: %+v", event)
					}
				default:
					return
				}
			}
		})
	}
}

func TestTurnoutHTTPContractSupportsCompoundPositionsAndStableErrors(t *testing.T) {
	fixture := newDetailedHTTPFixture(t)
	ctx := context.Background()
	triple := model.Turnout{
		ID: "T3", Name: "Entrée gare", Kind: model.TurnoutKindThreeWay,
		Endpoints: []model.AccessoryEndpoint{{ID: "A", LinearAddress: 20}, {ID: "B", LinearAddress: 21}},
		Positions: []model.TurnoutPositionDefinition{
			{ID: "left", Label: "Gauche", Endpoints: map[string]model.AccessoryPosition{"A": model.AccessoryPosition2, "B": model.AccessoryPosition1}},
			{ID: "straight", Label: "Direct", Endpoints: map[string]model.AccessoryPosition{"A": model.AccessoryPosition1, "B": model.AccessoryPosition1}},
			{ID: "right", Label: "Droite", Endpoints: map[string]model.AccessoryPosition{"A": model.AccessoryPosition1, "B": model.AccessoryPosition2}},
		},
		DesiredPosition: "straight", ReportedPosition: "straight", ReportedStatus: station.AccessoryReportKnown,
		Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded,
	}
	if err := fixture.db.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{triple}}, false); err != nil {
		t.Fatal(err)
	}

	items, err := fixture.dispatcher.Turnouts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got model.Turnout
	for _, turnout := range items {
		if turnout.ID == triple.ID {
			got = turnout
		}
	}
	if got.ID == "" || len(got.Positions) != 3 || got.Quality != station.AccessoryReportStation || got.ReportedPosition != "straight" {
		t.Fatalf("compound turnout response=%+v", got)
	}

	if err := fixture.dispatcher.SetTurnout(ctx, triple.ID, "right"); err != nil {
		t.Fatal(err)
	}
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"invalid"}`), http.StatusBadRequest, "invalid_turnout_position")
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/missing", "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"straight"}`), http.StatusNotFound, "turnout_not_found")
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"left","state":"straight"}`), http.StatusBadRequest, "invalid_turnout_position")
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"state":"left"}`), http.StatusBadRequest, "invalid_turnout_position")

	if err := fixture.simulator.SetAccessoryBehavior(21, simulator.AccessoryBehavior{Mode: simulator.AccessoryBehaviorNoConfirmation}); err != nil {
		t.Fatal(err)
	}
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"straight"}`), http.StatusConflict, "turnout_confirmation_timeout")
	if err := fixture.simulator.SetAccessoryBehavior(21, simulator.AccessoryBehavior{Mode: simulator.AccessoryBehaviorImmediate}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.simulator.SetOperationFault(simulator.OpAccessory, simulator.OperationFault{Address: 20, Remaining: 1, Error: errors.New("partial endpoint failure")}); err != nil {
		t.Fatal(err)
	}
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"left"}`), http.StatusConflict, "turnout_transition_failed")
	fixture.simulator.ClearFaults()
	if err := fixture.simulator.SetConnectivity(station.Offline); err != nil {
		t.Fatal(err)
	}
	assertProblemCode(t, fixture.server.URL, http.MethodPut, "/api/v1/turnouts/"+triple.ID, "Bearer "+fixture.dispatcher.AccessToken, []byte(`{"position":"straight"}`), http.StatusServiceUnavailable, "station_offline")
}

func assertStatus(t *testing.T, baseURL, method, path, authorization string, body []byte, want int) {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		var problemBody any
		_ = json.NewDecoder(resp.Body).Decode(&problemBody)
		t.Fatalf("%s %s status=%d want=%d body=%v", method, path, resp.StatusCode, want, problemBody)
	}
}

func TestStorageLossDeniesHTTPAndStopsSimulator(t *testing.T) {
	ctx := context.Background()
	f := newDetailedHTTPFixture(t)
	if err := f.dispatcher.SetTrackPower(ctx, true); err != nil {
		t.Fatal(err)
	}
	l, err := f.dispatcher.Acquire(ctx, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.Throttle(ctx, l.LocomotiveID, l.ID, 40, station.Forward); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{f.dispatcher.EmergencyStop(ctx), f.dispatcher.SetTrackPower(ctx, false)} {
		var problem *client.HTTPError
		if !errors.As(err, &problem) || problem.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("HTTP error = %v", err)
		}
	}
	if f.simulator.Loco(2601).Speed != 0.4 {
		t.Fatal("unverified HTTP command reached simulator")
	}
	started := time.Now()
	if err := f.control.Sweep(ctx); !errors.Is(err, service.ErrStorageUnavailable) {
		t.Fatalf("sweep result = %v", err)
	}
	t.Logf("lease inventory failure to simulator STOP: %s", time.Since(started))
	if !f.simulator.Snapshot().EmergencyStop || f.simulator.Loco(2601).Speed != 0 {
		t.Fatal("automatic STOP missing")
	}
}
