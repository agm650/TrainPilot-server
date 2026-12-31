package api

import (
	"context"
	"net/http"

	ws "github.com/agm650/TrainPilot-server/internal/websocket"
)

func (s *Server) trackRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requestMu.Lock()
		if s.requestsClosing {
			s.requestMu.Unlock()
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				next.ServeHTTP(w, r)
				return
			}
			writeProblem(w, http.StatusServiceUnavailable, "internal_error", "server is shutting down")
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		if s.requestCancels == nil {
			s.requestCancels = map[uint64]context.CancelFunc{}
		}
		s.nextRequest++
		id := s.nextRequest
		s.requestCancels[id] = cancel
		s.requests.Add(1)
		s.requestMu.Unlock()
		defer func() {
			cancel()
			s.requestMu.Lock()
			delete(s.requestCancels, id)
			s.requestMu.Unlock()
			s.requests.Done()
		}()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) trackWebSocket(conn *ws.Conn, cancel context.CancelFunc) bool {
	s.requestMu.Lock()
	defer s.requestMu.Unlock()
	if s.shuttingDown.Load() {
		return false
	}
	if s.webSockets == nil {
		s.webSockets = map[*ws.Conn]context.CancelFunc{}
	}
	s.webSockets[conn] = cancel
	return true
}

func (s *Server) untrackWebSocket(conn *ws.Conn) {
	s.requestMu.Lock()
	delete(s.webSockets, conn)
	s.requestMu.Unlock()
}

// Hijacked connections are not closed by http.Server.Shutdown. Closing them
// first lets their readers finish and their existing disconnect OFF hooks run.
func (s *Server) CloseWebSockets() {
	s.SetShuttingDown()
	s.requestMu.Lock()
	connections := make(map[*ws.Conn]context.CancelFunc, len(s.webSockets))
	for conn, cancel := range s.webSockets {
		connections[conn] = cancel
	}
	s.requestMu.Unlock()
	for conn, cancel := range connections {
		cancel()
		_ = conn.Close()
	}
}

// Shutdown waits for handlers, WS readers and disconnect hooks. If the caller
// runs out of budget, active request contexts are cancelled; a subsequent call
// can still wait for their actual completion before closing store or station.
func (s *Server) Shutdown(ctx context.Context) error {
	s.CloseWebSockets()
	s.requestStopOnce.Do(func() {
		s.requestMu.Lock()
		s.requestsClosing = true
		s.requestsDone = make(chan struct{})
		s.requestMu.Unlock()
		go func() { s.requests.Wait(); close(s.requestsDone) }()
	})
	select {
	case <-s.requestsDone:
		return nil
	default:
	}
	select {
	case <-s.requestsDone:
		return nil
	case <-ctx.Done():
		s.requestMu.Lock()
		for _, cancel := range s.requestCancels {
			cancel()
		}
		s.requestMu.Unlock()
		return ctx.Err()
	}
}
