// Package application composes the services and owns their resource lifetime.
// HTTP listeners, operating-system signals and logging sinks stay in cmd/dccd.
package application

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

type Dependencies struct {
	Coordinator            *coordination.Coordinator
	Store                  *store.Store
	Station                station.CommandStation
	Bus                    *events.Bus
	Clock                  clock.Clock
	Logger, FeedbackLogger *slog.Logger
	Metrics                *observability.Metrics
	Users                  *service.UserService
	Auth                   *service.AuthService
	StationConnected       bool
}

type Application struct {
	Maintenance      *maintenance.Service
	Users            *service.UserService
	Auth             *service.AuthService
	Railway          *service.RailwayService
	Control          *service.ControlService
	Signals          *service.SignalService
	Routes           *service.RouteService
	Transfer         *transfer.Service
	Bus              *events.Bus
	cfg              config.Config
	deps             Dependencies
	mu               sync.Mutex
	started, closing bool
	cancel           context.CancelFunc
	startDone        chan struct{}
	drain            func(context.Context) error
	closeOnce        sync.Once
	done             chan struct{}
	closeErr         error
}

// New takes ownership on success. Explicit injected services allow deliberately
// partial fixtures to retain their authentication setup without duplicating
// the production service wiring.
func New(cfg config.Config, deps Dependencies) (*Application, error) {
	if deps.Store == nil || deps.Station == nil {
		return nil, errors.New("application requires store and station")
	}
	if cfg.Shutdown.Timeout <= 0 {
		return nil, errors.New("shutdown.timeout must be greater than zero")
	}
	clk := deps.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	bus := deps.Bus
	if bus == nil {
		bus = events.New()
	}
	bus.SetMetrics(deps.Metrics)
	users := deps.Users
	if users == nil {
		users = service.NewUserService(deps.Store, clk)
	}
	auth := deps.Auth
	if auth == nil {
		auth = service.NewAuthService(deps.Store, users, clk, cfg.Security.AccessTokenTTL, cfg.Security.RefreshTokenTTL)
	}
	auth.SetLogger(deps.Logger)
	if err := auth.ConfigureLoginPolicy(cfg.Security.LoginLimits); err != nil {
		return nil, err
	}
	auth.SetMetrics(deps.Metrics)
	railway := service.NewRailwayService(deps.Store, deps.Station, bus, cfg.Turnout.ConfirmationTimeout)
	c := deps.Coordinator
	if c == nil {
		c = coordination.New()
	}
	railway.SetCoordinator(c)
	railway.SetLogger(deps.Logger)
	railway.SetMetrics(deps.Metrics)
	if deps.FeedbackLogger != nil {
		railway.SetFeedbackLogger(deps.FeedbackLogger)
	}
	control := service.NewControlService(deps.Store, deps.Station, bus, clk, cfg.Control.LeaseTTL, cfg.Control.StopGrace, cfg.Control.MonitorPeriod)
	control.SetLogger(deps.Logger)
	control.SetMetrics(deps.Metrics)
	control.SetSafetyDispatchBudget(cfg.Signalling.SafetyDispatchBudget)
	control.SetOccupancyProvider(railway.OccupancyService(), feedbackProviderID(deps.Station.Capabilities().Driver))
	signals := service.NewSignalService(deps.Store, deps.Station, bus, railway.OccupancyService())
	signals.SetLogger(deps.Logger)
	signals.SetMetrics(deps.Metrics)
	if deps.Clock != nil {
		if err := signals.SetClock(deps.Clock); err != nil {
			return nil, err
		}
	}
	if err := signals.SetRefreshInterval(cfg.Signalling.RefreshInterval); err != nil {
		return nil, err
	}
	if err := signals.SetOpeningDelay(cfg.Signalling.OpeningDelay); err != nil {
		return nil, err
	}
	if err := signals.SetResyncInterval(cfg.Signalling.ResyncInterval); err != nil {
		return nil, err
	}
	control.SetSignalService(signals)
	railway.SetSignalService(signals)
	routes := service.NewRouteService(deps.Store, railway, bus)
	routes.SetLogger(deps.Logger)
	routes.SetMetrics(deps.Metrics)
	transfers := transfer.New(deps.Store, bus, clk)
	transfers.SetSignalService(signals)
	backupConfig := cfg
	backupConfig.Database.Path = deps.Store.DB.FilePath()
	deps.Metrics.RegisterMaintenanceStorageProbe(func() *uint64 {
		if backupConfig.Database.Path == "" || backupConfig.Database.Path == ":memory:" {
			return nil
		}
		return maintenance.FreeSpace(filepath.Dir(backupConfig.Database.Path))
	})
	retention, err := maintenance.New(cfg.Maintenance, deps.Store, auth.SessionReferences(), backup.NewManaged(backupConfig, ""), clk, nil, deps.Logger, deps.Metrics)
	if err != nil {
		return nil, err
	}
	return &Application{Maintenance: retention, Users: users, Auth: auth, Railway: railway, Control: control, Signals: signals, Routes: routes, Transfer: transfers, Bus: bus, cfg: cfg, deps: deps, done: make(chan struct{})}, nil
}

func (a *Application) SetDrainer(drain func(context.Context) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closing {
		a.drain = drain
	}
}

func (a *Application) Start(parent context.Context) (err error) {
	a.mu.Lock()
	if a.started || a.closing {
		a.mu.Unlock()
		return errors.New("application already started or closing")
	}
	a.started = true
	ctx, cancel := context.WithCancel(parent)
	a.cancel = cancel
	a.startDone = make(chan struct{})
	startDone := a.startDone
	a.mu.Unlock()
	defer func() {
		close(startDone)
		if err != nil {
			cancel()
			cleanup, end := context.WithCancel(context.Background())
			end()
			// Start cleanup without extending the caller's shutdown budget.
			// Close waits for its completion and reports cleanup errors.
			_ = a.Close(cleanup)
		}
	}()
	if !a.deps.StationConnected {
		if err := a.deps.Station.Connect(ctx); err != nil {
			return err
		}
	}
	if a.cfg.Station.DCCEXTurnoutMode == station.AccessoryControlDeclared {
		if err := a.Railway.ConfigureDCCEXTurnoutsContext(ctx, a.cfg.Station.DCCEXTurnoutIdentity); err != nil {
			return err
		}
	}
	a.Railway.StartFeedback(ctx)
	a.Control.StartContext(ctx)
	if err := a.Signals.Start(ctx); err != nil {
		return err
	}
	// Safety workers run before any potentially long pre-purge backup.
	if _, maintenanceErr := a.Maintenance.Startup(ctx); maintenanceErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A failed backup/inventory/purge preserves data and is observable, but
		// does not take management and safety controls away from the operator.
		if a.deps.Logger != nil {
			a.deps.Logger.Warn("startup retention incomplete", "component", "maintenance", "reason", "maintenance_failed")
		}
	}
	a.Maintenance.Start(ctx)
	return nil
}

// Close bounds the caller's wait. One cleanup continues to own the resources
// until all consumers really finish, including when a caller's deadline expires.
// A later Close can await that same cleanup; resources are never closed twice.
func (a *Application) Close(ctx context.Context) error {
	a.closeOnce.Do(func() {
		a.mu.Lock()
		a.closing = true
		drain := a.drain
		cancel := a.cancel
		startDone := a.startDone
		a.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		go func() {
			if startDone != nil {
				<-startDone
			}
			var err error
			if drain != nil {
				err = drain(context.Background())
			}
			if cancel != nil {
				cancel()
			}
			a.Control.Close()
			a.Railway.CancelFeedback()
			a.Signals.Close()
			err = errors.Join(err, a.Maintenance.Close(context.Background()))
			err = errors.Join(err, a.Railway.WaitFeedback(context.Background()), a.Control.Wait(context.Background()))
			err = errors.Join(err, a.deps.Station.Close(), a.deps.Store.Close())
			a.closeErr = err
			close(a.done)
		}()
	})
	select {
	case <-a.done:
		return a.closeErr
	default:
	}
	select {
	case <-a.done:
		return a.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func feedbackProviderID(driver string) string {
	switch driver {
	case "z21":
		return "z21-rbus"
	case "dccex":
		return "dccex"
	case "simulator":
		return "simulator"
	}
	return ""
}
