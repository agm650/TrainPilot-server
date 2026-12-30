package api

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/dccex"
	"github.com/agm650/TrainPilot-server/internal/store"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

// This bank is reachable only on loopback. Its object memory deliberately
// survives TCP clients and can be cleared independently of the server database.
type lifecycleTurnoutObject struct{ address, state int }
type declaredLifecycleBank struct {
	mu          sync.Mutex
	listener    net.Listener
	connections map[net.Conn]bool
	objects     map[int]lifecycleTurnoutObject
	commands    []string
	online      bool
	wg          sync.WaitGroup
}

func newDeclaredLifecycleBank(t *testing.T) *declaredLifecycleBank {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &declaredLifecycleBank{listener: listener, online: true, connections: map[net.Conn]bool{}, objects: map[int]lifecycleTurnoutObject{99: {77, 1}}}
	b.acceptConnections(listener)
	t.Cleanup(func() { _ = b.setOnline(false); b.wg.Wait() })
	return b
}

func (b *declaredLifecycleBank) acceptConnections(listener net.Listener) {
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			b.mu.Lock()
			if !b.online {
				b.mu.Unlock()
				_ = c.Close()
				continue
			}
			b.connections[c] = true
			b.wg.Add(1)
			b.mu.Unlock()
			go func() {
				defer b.wg.Done()
				defer func() { b.mu.Lock(); delete(b.connections, c); b.mu.Unlock(); _ = c.Close() }()
				scanner := bufio.NewScanner(c)
				for scanner.Scan() {
					response := b.respond(scanner.Text())
					if response != "" {
						if _, err := c.Write([]byte(response)); err != nil {
							return
						}
					}
				}
			}()
		}
	}()
}

func (b *declaredLifecycleBank) respond(command string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commands = append(b.commands, command)
	f := strings.Fields(strings.Trim(command, "<>"))
	if len(f) == 0 {
		return ""
	}
	if f[0] == "s" {
		return "<iDCC-EX V-5.6.6 / MEGA><p1 MAIN>"
	}
	if f[0] == "JT" && len(f) == 1 {
		ids := []int{}
		for id := range b.objects {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		reply := "<jT"
		for _, id := range ids {
			reply += fmt.Sprintf(" %d", id)
		}
		return reply + ">"
	}
	if len(f) < 2 {
		return ""
	}
	id, _ := strconv.Atoi(f[1])
	object, exists := b.objects[id]
	if f[0] == "JT" {
		if !exists {
			return fmt.Sprintf("<jT %d X>", id)
		}
		state := "C"
		if object.state == 1 {
			state = "T"
		}
		return fmt.Sprintf("<jT %d %s \"lifecycle\">", id, state)
	}
	if f[0] != "T" {
		return ""
	}
	if len(f) == 4 && f[2] == "DCC" {
		address, _ := strconv.Atoi(f[3])
		// Native construction supplies a logical default, without a position packet.
		b.objects[id] = lifecycleTurnoutObject{address, 1}
		return "<O>"
	}
	if !exists {
		return "<X>"
	}
	if len(f) == 3 && f[2] == "X" {
		return fmt.Sprintf("<H %d DCC %d %d %d>", id, (object.address-1)/4+1, (object.address-1)%4, object.state)
	}
	if len(f) == 3 && (f[2] == "0" || f[2] == "1") {
		target, _ := strconv.Atoi(f[2])
		b.objects[id] = lifecycleTurnoutObject{object.address, target}
		if target != object.state {
			return fmt.Sprintf("<H %d %d>", id, target)
		}
		return ""
	}
	return "<X>"
}

func (b *declaredLifecycleBank) setOnline(online bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.online == online {
		return nil
	}
	if online {
		listener, err := net.Listen("tcp", b.listener.Addr().String())
		if err != nil {
			return err
		}
		b.listener = listener
		b.acceptConnections(listener)
	}
	b.online = online
	if !online {
		// A disconnected station refuses new TCP connections. Accepting and
		// immediately closing them creates successful reconnects in a tight loop.
		_ = b.listener.Close()
		for c := range b.connections {
			_ = c.Close()
		}
	}
	return nil
}
func (b *declaredLifecycleBank) resetCommands() { b.mu.Lock(); b.commands = nil; b.mu.Unlock() }
func (b *declaredLifecycleBank) assertMetadataOnly(t *testing.T, allowCreate bool) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, command := range b.commands {
		f := strings.Fields(strings.Trim(command, "<>"))
		safe := command == "<s>" || command == "<Q>" || command == "<A 1 0>" || (len(f) > 0 && f[0] == "JT") || (len(f) == 3 && f[0] == "T" && f[2] == "X") || (allowCreate && len(f) == 4 && f[0] == "T" && f[2] == "DCC")
		if !safe {
			t.Fatalf("unexpected action during metadata-only recovery: %s", command)
		}
	}
	if b.objects[99] != (lifecycleTurnoutObject{77, 1}) {
		t.Fatal("foreign object modified", b.objects[99])
	}
}

func awaitDeclaredLifecycle(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timeout: " + description)
}

func declaredLifecycleLayout() model.LayoutDefinition {
	l := topologyfixture.Simple()
	l.TopologyNodes = append(l.TopologyNodes, model.TopologyNode{ID: "entry", Kind: model.TopologyNodeBoundary}, model.TopologyNode{ID: "exit", Kind: model.TopologyNodeBoundary})
	l.TrackSections = []model.TrackSection{{ID: "approach", Name: "Approach", NodeAID: "entry", NodeBID: "simple-stem"}, {ID: "exit", Name: "Exit", NodeAID: "simple-straight", NodeBID: "exit"}}
	l.Blocks = []model.BlockDefinition{{ID: "block", Name: "Block", TrackSectionIDs: []string{"approach"}, TurnoutIDs: []string{"simple"}}, {ID: "next", Name: "Next", TrackSectionIDs: []string{"exit"}}}
	profile := model.SNCFBAL3Profile()
	l.SignalProfiles = []model.SignalProfile{profile}
	l.Routes = []model.RouteDefinition{{ID: "main", Name: "Main", EntryNodeID: "entry", ExitNodeID: "exit", BlockIDs: []string{"block", "next"}, TurnoutStates: map[string]string{"simple": "straight"}}}
	l.Signals = []model.SignalDefinition{{ID: "s1", Name: "Signal", ProfileID: profile.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "approach", EntryNodeID: "entry"}, Routes: []model.SignalRouteBinding{{RouteID: "main", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"S": 0, "A": 7, "VL": 16}}}}
	return l
}

type declaredLifecycleServer struct {
	occupancySequence uint64
	db                *store.Store
	driver            *dccex.Driver
	railway           *service.RailwayService
	client            *client.Client
	server            *httptest.Server
	token             string
	close             func()
}

type lifecycleDiagnosticDriver struct {
	*dccex.Driver
	t *testing.T
}

func (d lifecycleDiagnosticDriver) InitializeBasicAccessory(ctx context.Context, command station.AccessoryCommand) error {
	err := d.Driver.InitializeBasicAccessory(ctx, command)
	if err != nil {
		d.t.Logf("lifecycle initialization driver error: %v; synchronization=%+v", err, d.BasicAccessorySynchronization(command.Address))
	}
	return err
}

func startDeclaredLifecycleServer(t *testing.T, path string, bank *declaredLifecycleBank) *declaredLifecycleServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	driver, err := dccex.NewTCPWithTurnoutMode(bank.listener.Addr().String(), 5*time.Second, station.AccessoryControlDeclared)
	if err != nil {
		t.Fatal(err)
	}
	if err := driver.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	railway := service.NewRailwayService(db, lifecycleDiagnosticDriver{Driver: driver, t: t}, bus, 2*time.Second)
	if err := railway.ConfigureDCCEXTurnouts("lifecycle"); err != nil {
		t.Fatal(err)
	}
	signals := service.NewSignalService(db, driver, bus, railway.OccupancyService())
	if err := signals.SetOpeningDelay(0); err != nil {
		t.Fatal(err)
	}
	railway.SetSignalService(signals)
	clk := clock.Real{}
	users := service.NewUserServiceWithPasswordParams(db, clk, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	authService := service.NewAuthService(db, users, clk, 15*time.Minute, time.Hour)
	control := service.NewControlService(db, driver, bus, clk, 15*time.Second, time.Second, time.Hour)
	// Match dccd's lifecycle: status frames may arrive after the initial
	// SignalService probe, so ControlService must forward later transitions.
	control.SetSignalService(signals)
	railway.StartFeedback(ctx)
	control.Start()
	if err := signals.Start(ctx); err != nil {
		control.Close()
		cancel()
		t.Fatal(err)
	}

	routes := service.NewRouteService(db, railway, bus)
	api := New(authService, control, railway, routes, transfer.New(db, bus, clk), db, bus, driver, nil, false)
	api.SetSignalService(signals)
	server := httptest.NewServer(api.Handler())
	apiClient := client.New(server.URL)
	pair, err := apiClient.Login(ctx, "dispatcher", "correct-horse-1", "declared-lifecycle")
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	close := func() {
		once.Do(func() {
			cancel()
			server.Close()
			control.Close()
			signals.Close()
			_ = driver.Close()
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(close)
	return &declaredLifecycleServer{db: db, driver: driver, railway: railway, client: apiClient, server: server, token: pair.AccessToken, close: close}
}

func (s *declaredLifecycleServer) assertUnknown(t *testing.T) {
	t.Helper()
	items, err := s.client.Turnouts(context.Background())
	if err != nil || len(items) != 1 || items[0].ReportedPosition != "" || items[0].ReportedStatus != station.AccessoryReportUnknown {
		t.Fatal(items, err)
	}
	ws := dialTestWebSocket(t, s.server.URL, s.token)
	defer ws.close()
	snapshot := readTestSnapshot(t, ws)
	if len(snapshot.Payload.Turnouts) != 1 || snapshot.Payload.Turnouts[0].ReportedStatus != station.AccessoryReportUnknown || snapshot.Payload.Turnouts[0].ReportedPosition != "" {
		t.Fatal(snapshot.Payload.Turnouts)
	}
}
func (s *declaredLifecycleServer) awaitPrepared(t *testing.T) model.DCCEXTurnoutDiagnostic {
	t.Helper()
	var binding model.DCCEXTurnoutDiagnostic
	awaitDeclaredLifecycle(t, "metadata prepared, explicit initialization still required", func() bool {
		out, err := s.client.TurnoutDiagnostics(context.Background())
		if err == nil && len(out.Bindings) == 1 {
			binding = out.Bindings[0]
			return binding.State == "initialization_required"
		}
		return false
	})
	return binding
}
func (s *declaredLifecycleServer) observeFree(t *testing.T) {
	s.observeOccupancy(t, model.OccupancyFree)
}

func (s *declaredLifecycleServer) observeOccupancy(t *testing.T, state model.OccupancyState) {
	t.Helper()
	s.occupancySequence++
	for _, id := range []string{"block", "next"} {
		if err := s.railway.OccupancyService().Observe(context.Background(), model.OccupancyObservation{ProviderID: "test-vision", SensorID: id, State: state, Sequence: s.occupancySequence, ObservedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
}
func (s *declaredLifecycleServer) awaitAspect(t *testing.T, aspect model.SignalAspectID) {
	t.Helper()
	awaitDeclaredLifecycle(t, "signal aspect "+string(aspect), func() bool {
		signal, err := s.client.Signal(context.Background(), "s1")
		return err == nil && !signal.State.Pending && signal.State.CommandedAspect != nil && *signal.State.CommandedAspect == aspect
	})
}

func TestDeclaredTurnoutServerLifecycleRequiresExplicitInitialization(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lifecycle.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ImportLayout(ctx, declaredLifecycleLayout(), true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetOccupancyProvider(ctx, model.OccupancyProvider{ID: "test-vision", Type: "vision", Required: true, StaleAfter: time.Minute}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"block", "next"} {
		if err := db.SetOccupancySensorMapping(ctx, model.OccupancySensorMapping{ProviderID: "test-vision", SensorID: id, BlockID: id}); err != nil {
			t.Fatal(err)
		}
	}
	users := service.NewUserServiceWithPasswordParams(db, clock.Real{}, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	if _, err := users.Create(ctx, "dispatcher", "Dispatcher", "correct-horse-1", model.RoleDispatcher, false, false); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	bank := newDeclaredLifecycleBank(t)
	first := startDeclaredLifecycleServer(t, path, bank)
	initial := first.awaitPrepared(t)
	first.assertUnknown(t)
	first.awaitAspect(t, "S")
	bank.assertMetadataOnly(t, true)
	requireClientProblem(t, first.client.InitializeTurnout(ctx, "simple", "straight"), 409, "turnout_transition_failed")
	first.observeOccupancy(t, model.OccupancyOccupied)
	requireClientProblem(t, first.client.InitializeTurnout(ctx, "simple", "straight"), 409, "turnout_transition_failed")
	bank.assertMetadataOnly(t, true)
	first.observeFree(t)
	if err := first.client.InitializeTurnout(ctx, "simple", "straight"); err != nil {
		t.Fatal(err)
	}
	if err := first.client.ReserveRoute(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := first.client.ActivateRoute(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	first.awaitAspect(t, "A")
	requireClientProblem(t, first.client.InitializeTurnout(ctx, "simple", "straight"), 409, "turnout_transition_failed")

	// Real TCP loss, surviving objects, and a client that reconnects afterwards.
	connected := dialTestWebSocket(t, first.server.URL, first.token)
	defer connected.close()
	readTestSnapshot(t, connected)
	bank.resetCommands()
	if err := bank.setOnline(false); err != nil {
		t.Fatal(err)
	}
	awaitDeclaredLifecycle(t, "TCP loss invalidates readiness", func() bool { return !first.driver.BasicAccessorySynchronization(10).Ready })
	// Drain the connected client before making the additional REST/WS
	// assertions. Status and signal notifications can precede the turnout
	// invalidation; use the lifecycle deadline instead of a frame count.
	announced := false
	deadline := time.Now().Add(8 * time.Second)
	eventCounts := map[string]int{}
	for time.Now().Before(deadline) && !announced {
		var event struct {
			Type    string `json:"type"`
			Payload struct {
				TurnoutID      string                       `json:"turnoutId"`
				ReportedStatus station.AccessoryReportState `json:"reportedStatus"`
			} `json:"payload"`
		}
		connected.readJSON(t, &event)
		eventCounts[event.Type]++
		announced = event.Type == "turnout.state.changed" && event.Payload.TurnoutID == "simple" && event.Payload.ReportedStatus == station.AccessoryReportUnknown
	}
	if !announced {
		t.Fatalf("connected client did not receive network-loss invalidation; events=%v", eventCounts)
	}
	first.assertUnknown(t)
	connected.close()
	if err := bank.setOnline(true); err != nil {
		t.Fatal(err)
	}
	recovered := first.awaitPrepared(t)
	if recovered.ObjectID != initial.ObjectID || recovered.Revision != initial.Revision {
		t.Fatal(initial, recovered)
	}
	first.awaitAspect(t, "S")
	first.assertUnknown(t)
	observation, err := first.driver.QueryBasicAccessory(ctx, 10)
	if err != nil || observation.HasKnownPosition() {
		t.Fatal(observation, err)
	}
	bank.assertMetadataOnly(t, false)
	if err := first.client.ReleaseRoute(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := first.client.InitializeTurnout(ctx, "simple", "straight"); err != nil {
		t.Fatal(err)
	}
	first.close()

	// A new driver/service and a reopened on-disk store must not revive the old
	// reported position, adopt inventory again or move the preserved object.
	bank.resetCommands()
	second := startDeclaredLifecycleServer(t, path, bank)
	restarted := second.awaitPrepared(t)
	if restarted.ObjectID != initial.ObjectID || restarted.Revision != initial.Revision {
		t.Fatal(initial, restarted)
	}
	second.assertUnknown(t)
	second.awaitAspect(t, "S")
	bank.assertMetadataOnly(t, false)
	second.observeFree(t)
	if err := second.client.InitializeTurnout(ctx, "simple", "straight"); err != nil {
		t.Fatal(err)
	}

	// Model central reboot with missing owned objects but intact foreign data.
	bank.resetCommands()
	if err := bank.setOnline(false); err != nil {
		t.Fatal(err)
	}
	awaitDeclaredLifecycle(t, "loss before central reboot", func() bool { return !second.driver.BasicAccessorySynchronization(10).Ready })
	bank.mu.Lock()
	delete(bank.objects, initial.ObjectID)
	bank.mu.Unlock()
	if err := bank.setOnline(true); err != nil {
		t.Fatal(err)
	}
	recreated := second.awaitPrepared(t)
	if recreated.ObjectID != initial.ObjectID {
		t.Fatal(initial, recreated)
	}
	second.assertUnknown(t)
	second.awaitAspect(t, "S")
	observation, err = second.driver.QueryBasicAccessory(ctx, 10)
	if err != nil || observation.HasKnownPosition() {
		t.Fatal(observation, err)
	}
	bank.assertMetadataOnly(t, true)
	bank.mu.Lock()
	defaultState := bank.objects[initial.ObjectID].state
	bank.mu.Unlock()
	if defaultState != 1 {
		t.Fatal("recreation moved the output", defaultState)
	}
	if err := second.client.InitializeTurnout(ctx, "simple", "straight"); err != nil {
		t.Fatal(err)
	}
	items, err := second.client.Turnouts(ctx)
	if err != nil || len(items) != 1 || items[0].ReportedPosition != "straight" || items[0].Quality != station.AccessoryReportStation {
		t.Fatal(items, err)
	}
}
