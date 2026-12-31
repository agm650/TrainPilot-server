package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

type contextKey string

const (
	userKey    contextKey = "user"
	sessionKey contextKey = "session"
)

type problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Code     string `json:"code"`
	Category string `json:"category"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeProblem(w http.ResponseWriter, status int, code, detail string) {
	category := categoryForStatus(status)
	if status >= 500 {
		code = "internal_error"
		detail = "internal server error"
		category = "internal"
	}
	writeProblemJSON(w, status, problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail, Code: code, Category: category})
}
func writeOperationProblem(w http.ResponseWriter, err error, code string) {
	value := classifiedProblem(err, code, false)
	writeProblemJSON(w, value.Status, value)
}

func writeTurnoutProblem(w http.ResponseWriter, err error) {
	value := classifiedProblem(err, "turnout_transition_failed", true)
	writeProblemJSON(w, value.Status, value)
}

func writeProblemJSON(w http.ResponseWriter, status int, value problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func categoryForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "validation"
	case http.StatusUnauthorized, http.StatusTooManyRequests:
		return "authentication"
	case http.StatusForbidden:
		return "authorization"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired:
		return "conflict"
	case http.StatusServiceUnavailable:
		return "station_unavailable"
	default:
		return "internal"
	}
}
func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			err = errors.New("request body must contain exactly one JSON value")
		}
		writeProblem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	return true
}
func userFrom(r *http.Request) model.User       { return r.Context().Value(userKey).(model.User) }
func sessionFrom(r *http.Request) model.Session { return r.Context().Value(sessionKey).(model.Session) }
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			s.store.QueueAudit(r.Context(), persistence.AuditEvent{ActorType: "unknown", Action: "auth.authenticate", TargetType: "account", Details: map[string]any{"result": "missing_token"}})
			writeProblem(w, http.StatusUnauthorized, "missing_token", "Bearer token required")
			return
		}
		user, sess, release, err := s.auth.AuthenticatePinned(r.Context(), parts[1])
		if err != nil {
			writeAuthenticationProblem(w, err, authenticationBearer)
			return
		}
		defer release()
		ctx := context.WithValue(r.Context(), userKey, user)
		ctx = context.WithValue(ctx, sessionKey, sess)
		s.auditConfiguration(next, w, r.WithContext(ctx), user)
	})
}
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
