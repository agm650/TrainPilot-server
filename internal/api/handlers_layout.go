package api

import (
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func (s *Server) listBlocks(w http.ResponseWriter, r *http.Request) {
	items, err := s.railway.Blocks(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "block_list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (s *Server) listTurnouts(w http.ResponseWriter, r *http.Request) {
	items, err := s.railway.Turnouts(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "turnout_list_failed")
		return
	}
	if items == nil {
		items = []model.Turnout{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (s *Server) setTurnout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Position string `json:"position"`
		State    string `json:"state"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Position != "" && req.State != "" {
		writeProblem(w, http.StatusBadRequest, "invalid_turnout_position", "position and deprecated state cannot be used together")
		return
	}
	position := req.Position
	if position == "" && req.State != "" {
		turnout, err := s.store.GetTurnout(r.Context(), r.PathValue("id"))
		if err != nil {
			writeTurnoutProblem(w, err)
			return
		}
		if turnout.Kind != model.TurnoutKindSimple {
			writeProblem(w, http.StatusBadRequest, "invalid_turnout_position", "deprecated state is accepted only for simple turnouts; use position")
			return
		}
		position = req.State
	}
	if position == "" {
		writeProblem(w, http.StatusBadRequest, "invalid_turnout_position", "position is required")
		return
	}
	if err := s.railway.SetTurnout(r.Context(), userFrom(r), r.PathValue("id"), position); err != nil {
		writeTurnoutProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	items, err := s.routes.List(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "route_list_failed")
		return
	}
	if items == nil {
		items = []model.Route{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (s *Server) reserveRoute(w http.ResponseWriter, r *http.Request) {
	if err := s.routes.Reserve(r.Context(), userFrom(r), sessionFrom(r), r.PathValue("id")); err != nil {
		writeOperationProblem(w, err, "route_reservation_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) activateRoute(w http.ResponseWriter, r *http.Request) {
	if err := s.routes.Activate(r.Context(), userFrom(r), sessionFrom(r), r.PathValue("id")); err != nil {
		writeOperationProblem(w, err, "route_activation_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) releaseRoute(w http.ResponseWriter, r *http.Request) {
	if err := s.routes.Release(r.Context(), sessionFrom(r), r.PathValue("id")); err != nil {
		writeOperationProblem(w, err, "route_release_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) testBlockOccupancy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Occupied bool `json:"occupied"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.railway.SetBlockFeedback(r.Context(), r.PathValue("id"), req.Occupied); err != nil {
		writeOperationProblem(w, err, "feedback_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) initializeTurnout(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Position string `json:"position"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Position == "" {
		writeProblem(w, http.StatusBadRequest, "invalid_turnout_position", "position is required")
		return
	}
	if err := s.railway.InitializeTurnout(r.Context(), userFrom(r), r.PathValue("id"), input.Position); err != nil {
		writeTurnoutProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) turnoutDiagnostics(w http.ResponseWriter, r *http.Request) {
	out, err := s.railway.DCCEXTurnoutDiagnostics(r.Context(), userFrom(r))
	if err != nil {
		writeOperationProblem(w, err, "turnout_diagnostics_failed")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
