package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/application"
	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

// This fixture intentionally starts the entire production graph. The existing
// HTTP/WS fixtures remain partial, with their own clocks and worker selection.
func fullApplicationFixture(t *testing.T) (*application.Application, *Server, *httptest.Server, *store.Store, *simulator.Simulator) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "application.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SeedDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	users := service.NewUserServiceWithPasswordParams(db, clock.Real{}, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	app, err := application.New(config.Default(), application.Dependencies{Store: db, Station: sim, Users: users})
	if err != nil {
		t.Fatal(err)
	}
	api := New(app.Auth, app.Control, app.Railway, app.Routes, app.Transfer, db, app.Bus, sim, sim, false)
	api.SetSignalService(app.Signals)
	app.SetDrainer(api.Shutdown)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := app.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	return app, api, server, db, sim
}

func TestApplicationShutdownWaitsForWebSocketReadersAndMomentaryOff(t *testing.T) {
	for i := 0; i < 3; i++ {
		app, api, server, db, sim := fullApplicationFixture(t)
		ctx := context.Background()
		user, err := app.Users.Create(ctx, "alice", "Alice", "correct-horse-1", model.RoleDriver, false, false)
		if err != nil {
			t.Fatal(err)
		}
		pair, err := app.Auth.Login(ctx, "alice", "correct-horse-1", "lifecycle", "Lifecycle", "test")
		if err != nil {
			t.Fatal(err)
		}
		_, session, err := app.Auth.Authenticate(ctx, pair.AccessToken)
		if err != nil {
			t.Fatal(err)
		}
		loco, err := db.GetLocomotive(ctx, "loco-bb26001")
		if err != nil {
			t.Fatal(err)
		}
		loco.Functions = []model.LocomotiveFunction{{Number: 2, Momentary: true}}
		if err := db.UpdateLocomotive(ctx, loco); err != nil {
			t.Fatal(err)
		}
		client := dialTestWebSocket(t, server.URL, pair.AccessToken)
		defer client.close()
		readTestSnapshot(t, client)
		if err := app.Control.SetTrackPower(ctx, user, true); err != nil {
			t.Fatal(err)
		}
		lease, err := app.Control.Acquire(ctx, user, session, loco.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, fn := range []int{2, 3} {
			if err := app.Control.Function(ctx, session, loco.ID, lease.ID, fn, true); err != nil {
				t.Fatal(err)
			}
		}
		shutdown, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := api.Shutdown(shutdown); err != nil {
			t.Fatal(err)
		}
		cancel()
		if state := sim.Loco(loco.DCCAddress); state.Functions[2] || !state.Functions[3] {
			t.Fatal("disconnect OFF not completed", state)
		}
		pending, err := db.PendingFunctionOffs(ctx)
		if err != nil || len(pending) != 0 {
			t.Fatal(pending, err)
		}
		api.requestMu.Lock()
		remaining := len(api.webSockets) + len(api.requestCancels)
		api.requestMu.Unlock()
		if remaining != 0 {
			t.Fatal("handlers/readers remain", remaining)
		}
		if err := app.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if app.Control.WorkerReady() || app.Signals.WorkerReady() {
			t.Fatal("workers remain ready")
		}
	}
}

func TestShutdownDeadlineCancelsRequestButWaitsForActualCompletion(t *testing.T) {
	_, api, _, db, _ := fullApplicationFixture(t)
	entered, cancelled, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	api.mux.HandleFunc("GET /blocked", func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(cancelled)
		<-release
		if _, err := db.UserCount(context.Background()); err != nil {
			t.Error("database closed before handler", err)
		}
	})
	go func() {
		defer close(finished)
		api.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/blocked", nil))
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := api.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	<-cancelled
	select {
	case <-api.requestsDone:
		t.Fatal("shutdown completed before handler")
	default:
	}
	close(release)
	if err := api.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-finished
	for path, status := range map[string]int{"/healthz": 200, "/readyz": 503, "/api/v1/system/info": 503} {
		recorder := httptest.NewRecorder()
		api.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != status {
			t.Fatal(path, recorder.Code)
		}
	}
}
