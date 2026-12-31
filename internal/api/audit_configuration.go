package api

import (
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

// Configuration handlers that do not already audit their result in a service.
// These endpoints do not stream or upgrade their responses.
var auditedConfiguration = map[string]string{
	"POST /api/v1/locomotives":                    "locomotive.create",
	"PUT /api/v1/locomotives/{id}":                "locomotive.update",
	"DELETE /api/v1/locomotives/{id}":             "locomotive.delete",
	"PUT /api/v1/layout/presentation":             "layout.presentation",
	"POST /api/v1/signals":                        "signal.create",
	"PUT /api/v1/signals/{id}":                    "signal.update",
	"DELETE /api/v1/signals/{id}":                 "signal.delete",
	"POST /api/v1/signal-profiles":                "signal_profile.create",
	"PUT /api/v1/signal-profiles/{id}":            "signal_profile.update",
	"DELETE /api/v1/signal-profiles/{id}":         "signal_profile.delete",
	"POST /api/v1/signal-decoder-profiles":        "signal_decoder_profile.create",
	"PUT /api/v1/signal-decoder-profiles/{id}":    "signal_decoder_profile.update",
	"DELETE /api/v1/signal-decoder-profiles/{id}": "signal_decoder_profile.delete",
}

type auditResponse struct {
	http.ResponseWriter
	status int
}

func (w *auditResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *auditResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func (s *Server) auditConfiguration(next http.Handler, w http.ResponseWriter, r *http.Request, user model.User) {
	action, ok := auditedConfiguration[r.Pattern]
	if !ok {
		next.ServeHTTP(w, r)
		return
	}
	response := &auditResponse{ResponseWriter: w}
	next.ServeHTTP(response, r)
	status := response.status
	if status == 0 {
		status = http.StatusOK
	}
	result := "success"
	switch {
	case status >= 500:
		result = "error"
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		result = "denied"
	case status >= 400:
		result = "rejected"
	}
	s.store.QueueAudit(r.Context(), persistence.AuditEvent{ActorType: "user", ActorID: user.ID, Action: action,
		TargetType: "configuration", TargetID: r.PathValue("id"), Details: map[string]any{"result": result, "status": status}})
}
