package api

import (
	"encoding/json"
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func (s *Server) SetMaintenance(runtime *maintenance.Service) { s.maintenance.Store(runtime) }
func (s *Server) purgeRetention(w http.ResponseWriter, r *http.Request) {
	if userFrom(r).Role != model.RoleAdministrator {
		writeProblem(w, http.StatusForbidden, "permission_denied", "administrator required")
		return
	}
	var request maintenance.Request
	if !decodeJSON(w, r, &request) {
		return
	}
	if _, err := request.Categories(); err != nil {
		writeProblem(w, http.StatusBadRequest, "maintenance_invalid_request", "invalid categories or retention duration")
		return
	}
	runtime := s.maintenance.Load()
	if runtime == nil {
		writeProblem(w, http.StatusServiceUnavailable, "maintenance_unavailable", "maintenance unavailable")
		return
	}
	report, err := runtime.Run(maintenance.WithActor(r.Context(), userFrom(r).ID), request)
	if err != nil {
		value := maintenanceProblem(err)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(value.Status)
		_ = json.NewEncoder(w).Encode(struct {
			problem
			Report maintenance.Report `json:"report"`
		}{value, report})
		return
	}
	writeJSON(w, http.StatusOK, report)
}
