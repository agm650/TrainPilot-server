package api

import (
	"context"
	"net/http"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	ws "github.com/agm650/TrainPilot-server/internal/websocket"
)

type systemSnapshotPayload struct {
	SignalDecoderProfiles      []model.SignalDecoderProfile   `json:"signalDecoderProfiles"`
	Signals                    []model.Signal                 `json:"signals"`
	SignalProfiles             []model.SignalProfile          `json:"signalProfiles"`
	SignallingRevision         string                         `json:"signallingRevision,omitempty"`
	Station                    station.Capabilities           `json:"station"`
	StationStatus              station.Status                 `json:"stationStatus"`
	Locomotives                []model.Locomotive             `json:"locomotives"`
	ControlLeases              []model.ControlLease           `json:"controlLeases"`
	LocomotiveControlStates    []model.LocomotiveControlState `json:"locomotiveControlStates"`
	Blocks                     []model.Block                  `json:"blocks"`
	Turnouts                   []model.Turnout                `json:"turnouts"`
	Routes                     []model.Route                  `json:"routes"`
	TopologyRevision           string                         `json:"topologyRevision"`
	LayoutPresentationRevision string                         `json:"layoutPresentationRevision"`
}

type systemSnapshot struct {
	Type       string                `json:"type"`
	Sequence   uint64                `json:"sequence"`
	CapturedAt time.Time             `json:"capturedAt"`
	Payload    systemSnapshotPayload `json:"payload"`
}

func snapshotItems[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func (s *Server) buildSystemSnapshot(ctx context.Context, session model.Session) (systemSnapshot, error) {
	// Capture the sequence before reading the current state. Events produced
	// while the snapshot is being built will therefore have a greater sequence.
	// Clients must ignore queued events whose sequence is not greater than the
	// snapshot sequence, because the snapshot already supersedes them.
	sequence := s.events.CurrentSequence()

	status, err := s.control.StationStatus(ctx)
	if err != nil {
		return systemSnapshot{}, err
	}
	locomotives, err := s.railway.Locomotives(ctx)
	if err != nil {
		return systemSnapshot{}, err
	}
	leases, err := s.control.LeasesForSession(ctx, session)
	if err != nil {
		return systemSnapshot{}, err
	}
	controlStates, err := s.control.LocomotiveControlStates(ctx, session)
	if err != nil {
		return systemSnapshot{}, err
	}
	payload, err := s.snapshotConfiguration(ctx)
	if err != nil {
		return systemSnapshot{}, err
	}
	payload.Station = s.station.Capabilities()
	payload.StationStatus = status
	payload.Locomotives = snapshotItems(locomotives)
	payload.ControlLeases = snapshotItems(leases)
	payload.LocomotiveControlStates = snapshotItems(controlStates)
	return systemSnapshot{
		Type:       "system.snapshot",
		Sequence:   sequence,
		CapturedAt: time.Now().UTC(),
		Payload:    payload,
	}, nil
}

func (s *Server) snapshotConfiguration(ctx context.Context) (systemSnapshotPayload, error) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	var payload systemSnapshotPayload
	runtime := s.signals.Load()
	read := func(signals []model.Signal) error {
		blocks, err := s.railway.Blocks(ctx)
		if err != nil {
			return err
		}
		turnouts, err := s.railway.Turnouts(ctx)
		if err != nil {
			return err
		}
		routes, err := s.routes.List(ctx)
		if err != nil {
			return err
		}
		topology, err := s.topologyDefinition(ctx, turnouts)
		if err != nil {
			return err
		}
		presentation, err := s.layoutPresentationDefinition(ctx)
		if err != nil {
			return err
		}
		if runtime == nil {
			signals, err = s.readSignals(ctx)
			if err != nil {
				return err
			}
		}
		payload = systemSnapshotPayload{
			Signals:                    snapshotItems(signals),
			SignalProfiles:             snapshotItems(topology.SignalProfiles),
			SignalDecoderProfiles:      snapshotItems(topology.SignalDecoderProfiles),
			SignallingRevision:         topology.SignallingRevision,
			Blocks:                     snapshotItems(blocks),
			Turnouts:                   snapshotItems(turnouts),
			Routes:                     snapshotItems(routes),
			TopologyRevision:           topology.Revision,
			LayoutPresentationRevision: presentation.Revision,
		}
		return nil
	}
	var err error
	if runtime != nil {
		err = runtime.WithConfigurationSnapshot(read)
	} else {
		err = read(nil)
	}
	return payload, err
}

func (s *Server) writeSystemSnapshot(conn *ws.Conn, r *http.Request) (uint64, error) {
	started := time.Now()
	snapshot, err := s.buildSystemSnapshot(r.Context(), sessionFrom(r))
	if err != nil {
		return 0, err
	}
	size, err := s.writeWebSocketJSONWithSize(conn, snapshot)
	if err != nil {
		return 0, err
	}
	s.metrics.ObserveWebSocketSnapshot(time.Since(started), size)
	return snapshot.Sequence, nil
}

func (s *Server) writeWebSocketJSON(conn *ws.Conn, value any) error {
	timeout := s.eventWriteTimeout
	if timeout <= 0 {
		timeout = defaultEventWriteTimeout
	}
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	err := conn.WriteJSON(value)
	if err == nil {
		_ = conn.SetWriteDeadline(time.Time{})
	}
	return err
}

func (s *Server) writeWebSocketJSONWithSize(conn *ws.Conn, value any) (int, error) {
	timeout := s.eventWriteTimeout
	if timeout <= 0 {
		timeout = defaultEventWriteTimeout
	}
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return 0, err
	}
	size, err := conn.WriteJSONWithSize(value)
	if err == nil {
		_ = conn.SetWriteDeadline(time.Time{})
	}
	return size, err
}

func eventFollowsSequence(event events.Event, sequence uint64) bool {
	return event.Sequence > sequence
}

func (s *Server) eventsWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.Accept(w, r)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	r = r.WithContext(ctx)
	if !s.trackWebSocket(conn, cancel) {
		return
	}
	defer s.untrackWebSocket(conn)
	disconnectClient := s.control.ConnectClient(sessionFrom(r).ID)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = disconnectClient(ctx)
	}()
	disconnected := s.metrics.WebSocketConnected()
	defer disconnected()

	bufferSize := s.eventBuffer
	if bufferSize <= 0 {
		bufferSize = defaultEventBufferSize
	}
	ch, overflow, unsubscribe := s.events.SubscribeWithOverflow(bufferSize)
	defer unsubscribe()

	done := make(chan struct{})
	snapshotRequests := make(chan struct{}, 1)
	sessionExpiry := time.NewTimer(time.Until(sessionFrom(r).AccessExpiry))
	defer sessionExpiry.Stop()
	sessionCheck := time.NewTicker(time.Second)
	defer sessionCheck.Stop()

	go func() {
		defer close(done)
		for {
			var incoming struct {
				Type         string `json:"type"`
				LastSequence uint64 `json:"lastSequence,omitempty"`
			}
			if err := conn.ReadJSON(&incoming); err != nil {
				return
			}

			switch incoming.Type {
			case "client.heartbeat":
				// Heartbeats update session observability but extend neither the
				// access token nor a lease. They consume no event sequence.
				_ = s.store.TouchSession(r.Context(), sessionFrom(r).ID, time.Now().UTC())

			case "client.snapshot_request":
				s.metrics.WebSocketSnapshotRequest()
				// Coalesce repeated requests. The writer loop is the only code
				// writing to the WebSocket connection.
				select {
				case snapshotRequests <- struct{}{}:
				default:
				}
			}
		}
	}()

	// This defer runs before disconnect hooks and handler deregistration.
	// Both halves of a hijacked connection must finish before store shutdown.
	defer func() { _ = conn.Close(); <-done }()
	lastSequence, err := s.writeSystemSnapshot(conn, r)
	if err != nil {
		return
	}

	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case <-sessionExpiry.C:
			return
		case <-sessionCheck.C:
			session, err := s.store.SessionByID(r.Context(), sessionFrom(r).ID)
			if err != nil || session.RevokedAt != nil {
				return
			}
		case <-overflow:
			// The bus keeps the newest queued event. Its sequence exposes the
			// gap so the client can request a snapshot on this connection.
			continue
		case <-snapshotRequests:
			sequence, err := s.writeSystemSnapshot(conn, r)
			if err != nil {
				return
			}
			lastSequence = sequence
		case e, ok := <-ch:
			if !ok {
				return
			}
			if !eventFollowsSequence(e, lastSequence) {
				continue
			}
			if err := s.writeWebSocketJSON(conn, e); err != nil {
				s.metrics.WebSocketEvent(e.Type, false)
				return
			}
			s.metrics.WebSocketEvent(e.Type, true)
			lastSequence = e.Sequence
		}
	}
}
