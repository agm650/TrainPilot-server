package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/transfer"
	ws "github.com/agm650/TrainPilot-server/internal/websocket"
)

const (
	defaultEventBufferSize   = 64
	defaultEventWriteTimeout = 5 * time.Second
)

type Server struct {
	maintenance       atomic.Pointer[maintenance.Service]
	requestMu         sync.Mutex
	requestCancels    map[uint64]context.CancelFunc
	nextRequest       uint64
	requests          sync.WaitGroup
	requestsClosing   bool
	requestsDone      chan struct{}
	requestStopOnce   sync.Once
	webSockets        map[*ws.Conn]context.CancelFunc
	shuttingDown      atomic.Bool
	logger            *slog.Logger
	configurationMu   sync.Mutex
	mux               *http.ServeMux
	auth              *service.AuthService
	control           *service.ControlService
	railway           *service.RailwayService
	routes            *service.RouteService
	transfer          *transfer.Service
	store             Repository
	events            *events.Bus
	station           station.CommandStation
	simulator         *simulator.Simulator
	simulatorTest     *simulatorTestController
	eventBuffer       int
	eventWriteTimeout time.Duration
	metrics           *observability.Metrics
	signals           atomic.Pointer[service.SignalService]
}

func (s *Server) SetLogger(logger *slog.Logger) { s.logger = logger }

func (s *Server) SetSignalService(signals *service.SignalService) {
	s.signals.Store(signals)
	s.railway.SetSignalService(signals)
}

func New(auth *service.AuthService, control *service.ControlService, railway *service.RailwayService, routes *service.RouteService, transferSvc *transfer.Service, s Repository, b *events.Bus, st station.CommandStation, sim *simulator.Simulator, testAPI bool, metrics ...*observability.Metrics) *Server {
	if transferSvc != nil {
		transferSvc.SetCoordinator(railway.Coordinator())
	}
	x := &Server{
		mux:               http.NewServeMux(),
		auth:              auth,
		control:           control,
		railway:           railway,
		routes:            routes,
		transfer:          transferSvc,
		store:             s,
		events:            b,
		station:           st,
		simulator:         sim,
		eventBuffer:       defaultEventBufferSize,
		eventWriteTimeout: defaultEventWriteTimeout,
	}
	if len(metrics) > 0 {
		x.metrics = metrics[0]
		b.SetMetrics(x.metrics)
	}
	x.register(testAPI)
	return x
}
func (s *Server) Handler() http.Handler {
	var handler http.Handler = s.mux
	if s.metrics != nil {
		handler = s.metrics.HTTPMiddleware(handler)
	}
	handler = observability.LogHTTP(s.logger, handler)
	// Clone the request context before instrumentation. ServeMux writes Pattern
	// on that same request, including before the WebSocket Hijack callbacks.
	return securityHeaders(s.trackRequests(handler))
}
func (s *Server) register(testAPI bool) {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /readyz", s.ready)
	s.mux.HandleFunc("GET /api/v1/system/info", s.systemInfo)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.login)
	s.mux.HandleFunc("POST /api/v1/auth/refresh", s.refresh)
	s.mux.Handle("POST /api/v1/auth/logout", s.requireAuth(http.HandlerFunc(s.logout)))
	s.mux.Handle("GET /api/v1/me", s.requireAuth(http.HandlerFunc(s.me)))
	s.mux.Handle("GET /api/v1/track-power", s.requireAuth(http.HandlerFunc(s.trackPowerStatus)))
	s.mux.Handle("GET /api/v1/station/status", s.requireAuth(http.HandlerFunc(s.trackPowerStatus)))
	s.mux.Handle("PUT /api/v1/track-power", s.requireAuth(http.HandlerFunc(s.setTrackPower)))
	s.mux.Handle("POST /api/v1/emergency-stop", s.requireAuth(http.HandlerFunc(s.emergencyStop)))
	s.mux.Handle("POST /api/v1/maintenance/purge", s.requireAuth(http.HandlerFunc(s.purgeRetention)))
	s.mux.Handle("GET /api/v1/locomotives", s.requireAuth(http.HandlerFunc(s.listLocomotives)))
	s.mux.Handle("POST /api/v1/locomotives", s.requireAuth(http.HandlerFunc(s.createLocomotive)))
	s.mux.Handle("GET /api/v1/locomotives/{id}", s.requireAuth(http.HandlerFunc(s.getLocomotive)))
	s.mux.Handle("PUT /api/v1/locomotives/{id}", s.requireAuth(http.HandlerFunc(s.updateLocomotive)))
	s.mux.Handle("DELETE /api/v1/locomotives/{id}", s.requireAuth(http.HandlerFunc(s.deleteLocomotive)))
	s.mux.Handle("POST /api/v1/locomotives/{id}/control-lease", s.requireAuth(http.HandlerFunc(s.acquireLease)))
	s.mux.Handle("PUT /api/v1/control-leases/{id}/heartbeat", s.requireAuth(http.HandlerFunc(s.heartbeatLease)))
	s.mux.Handle("POST /api/v1/control-leases/{id}/takeover", s.requireAuth(http.HandlerFunc(s.takeoverLease)))
	s.mux.Handle("DELETE /api/v1/control-leases/{id}", s.requireAuth(http.HandlerFunc(s.releaseLease)))
	s.mux.Handle("PUT /api/v1/locomotives/{id}/throttle", s.requireAuth(http.HandlerFunc(s.throttle)))
	s.mux.Handle("PUT /api/v1/locomotives/{id}/functions/{function}", s.requireAuth(http.HandlerFunc(s.setFunction)))
	s.mux.Handle("GET /api/v1/blocks", s.requireAuth(http.HandlerFunc(s.listBlocks)))
	s.mux.Handle("GET /api/v1/blocks/{id}/occupancy-sources", s.requireAuth(http.HandlerFunc(s.getBlockOccupancySources)))
	s.mux.Handle("POST /api/v1/occupancy/observations", s.requireAuth(http.HandlerFunc(s.postOccupancyObservation)))
	s.mux.Handle("POST /api/v1/occupancy/snapshot", s.requireAuth(http.HandlerFunc(s.postOccupancySnapshot)))
	s.mux.Handle("GET /api/v1/topology", s.requireAuth(http.HandlerFunc(s.getTopology)))
	s.mux.Handle("GET /api/v1/layout/presentation", s.requireAuth(http.HandlerFunc(s.getLayoutPresentation)))
	s.mux.Handle("PUT /api/v1/layout/presentation", s.requireAuth(http.HandlerFunc(s.putLayoutPresentation)))
	s.mux.Handle("GET /api/v1/turnouts/diagnostics", s.requireAuth(http.HandlerFunc(s.turnoutDiagnostics)))
	s.mux.Handle("GET /api/v1/turnouts", s.requireAuth(http.HandlerFunc(s.listTurnouts)))
	s.mux.Handle("GET /api/v1/signals", s.requireAuth(http.HandlerFunc(s.listSignals)))
	s.mux.Handle("GET /api/v1/signals/{id}", s.requireAuth(http.HandlerFunc(s.getSignal)))
	s.mux.Handle("GET /api/v1/signals/{id}/journal", s.requireAuth(http.HandlerFunc(s.getSignalJournal)))
	s.mux.Handle("GET /api/v1/signal-profiles", s.requireAuth(http.HandlerFunc(s.listSignalProfiles)))
	s.mux.Handle("PUT /api/v1/signals/{id}/aspect", s.requireAuth(http.HandlerFunc(s.setSignalAspect)))
	s.mux.Handle("PUT /api/v1/signals/{id}/mode", s.requireAuth(http.HandlerFunc(s.setSignalMode)))
	s.registerSignalConfigurationRoutes()
	s.mux.Handle("POST /api/v1/turnouts/{id}/initialize", s.requireAuth(http.HandlerFunc(s.initializeTurnout)))
	s.mux.Handle("PUT /api/v1/turnouts/{id}", s.requireAuth(http.HandlerFunc(s.setTurnout)))
	s.mux.Handle("GET /api/v1/exports/rolling-stock", s.requireAuth(http.HandlerFunc(s.exportRollingStock)))
	s.mux.Handle("POST /api/v1/imports/rolling-stock", s.requireAuth(http.HandlerFunc(s.importRollingStock)))
	s.mux.Handle("GET /api/v1/layout/export", s.requireAuth(http.HandlerFunc(s.exportLayout)))
	s.mux.Handle("POST /api/v1/layout/validate", s.requireAuth(http.HandlerFunc(s.validateLayout)))
	s.mux.Handle("POST /api/v1/layout/import", s.requireAuth(http.HandlerFunc(s.importLayout)))
	s.mux.Handle("GET /api/v1/routes", s.requireAuth(http.HandlerFunc(s.listRoutes)))
	s.mux.Handle("POST /api/v1/routes/{id}/reserve", s.requireAuth(http.HandlerFunc(s.reserveRoute)))
	s.mux.Handle("POST /api/v1/routes/{id}/activate", s.requireAuth(http.HandlerFunc(s.activateRoute)))
	s.mux.Handle("POST /api/v1/routes/{id}/release", s.requireAuth(http.HandlerFunc(s.releaseRoute)))
	s.mux.Handle("GET /api/v1/events", s.requireAuth(http.HandlerFunc(s.eventsWebSocket)))
	if testAPI && s.simulator != nil && s.station != nil && s.station.Capabilities().Driver == "simulator" {
		s.simulatorTest = newSimulatorTestController(s.simulator)
		s.mux.Handle("GET /test/v1/simulator/state", s.requireAuth(http.HandlerFunc(s.testSimulatorState)))
		s.mux.Handle("POST /test/v1/simulator/reset", s.requireAuth(http.HandlerFunc(s.testSimulatorReset)))
		s.mux.Handle("PUT /test/v1/simulator/connectivity", s.requireAuth(http.HandlerFunc(s.testSimulatorConnectivity)))
		s.mux.Handle("PUT /test/v1/simulator/electrical", s.requireAuth(http.HandlerFunc(s.testSimulatorElectrical)))
		s.mux.Handle("PUT /test/v1/simulator/feedback", s.requireAuth(http.HandlerFunc(s.testSimulatorFeedback)))
		s.mux.Handle("PUT /test/v1/simulator/accessories/{address}/reported-position", s.requireAuth(http.HandlerFunc(s.testSimulatorAccessoryReportedPosition)))
		s.mux.Handle("PUT /test/v1/simulator/accessories/{address}/behavior", s.requireAuth(http.HandlerFunc(s.testSimulatorAccessoryBehavior)))
		s.mux.Handle("PUT /test/v1/simulator/faults/{operation}", s.requireAuth(http.HandlerFunc(s.testSimulatorFault)))
		s.mux.Handle("DELETE /test/v1/simulator/faults", s.requireAuth(http.HandlerFunc(s.testSimulatorClearFaults)))
		s.mux.Handle("POST /test/v1/simulator/scenarios", s.requireAuth(http.HandlerFunc(s.testSimulatorLoadScenario)))
		s.mux.Handle("POST /test/v1/simulator/scenarios/start", s.requireAuth(http.HandlerFunc(s.testSimulatorStartScenario)))
		s.mux.Handle("POST /test/v1/simulator/scenarios/advance", s.requireAuth(http.HandlerFunc(s.testSimulatorAdvanceScenario)))
		s.mux.Handle("POST /test/v1/simulator/scenarios/stop", s.requireAuth(http.HandlerFunc(s.testSimulatorStopScenario)))
		s.mux.Handle("POST /test/v1/simulator/blocks/{id}/occupancy", s.requireAuth(http.HandlerFunc(s.testBlockOccupancy)))
	}
}
