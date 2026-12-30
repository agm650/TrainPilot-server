package api

import (
	"context"
	"net/http"
	"time"
)

func (s *Server) SetShuttingDown() { s.shuttingDown.Store(true) }

func (s *Server) workersReady() bool {
	ready := !s.shuttingDown.Load() && s.control.WorkerReady() && s.railway.OccupancyService().WorkerReady()
	if signals := s.signals.Load(); signals != nil && !signals.WorkerReady() {
		ready = false
	}
	return ready
}
func (s *Server) ManagementReadySnapshot() bool {
	return s.workersReady() && s.control.InventoryAvailable() && !s.store.ReadinessProbeFailed()
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ready := s.workersReady()
	if ready {
		ctx, cancel := context.WithTimeout(r.Context(), 200*time.Millisecond)
		ready = s.store.CheckReady(ctx) == nil
		cancel()
	}
	if ready {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
}
