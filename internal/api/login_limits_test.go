package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginHTTPRateLimitsAndExistingSessionStop(t *testing.T) {
	f := newWebsocketFixture(t)
	for i := 0; i < 4; i++ {
		body, _ := json.Marshal(map[string]string{"username": "ALICE", "password": "wrong", "clientId": "limited"})
		r := httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body))
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", i+1)
		w := httptest.NewRecorder()
		f.api.Handler().ServeHTTP(w, r)
		want := 401
		if i == 3 {
			want = 429
		}
		if w.Code != want {
			t.Fatal(i, w.Code, w.Body.String())
		}
		if i == 3 && (w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "login_rate_limited")) {
			t.Fatal(w.Header(), w.Body.String())
		}
	}
	// Authentication and safety commands of an open session bypass login limits.
	r := httptest.NewRequest("POST", "/api/v1/emergency-stop", nil)
	r.Header.Set("Authorization", "Bearer "+f.accessToken)
	w := httptest.NewRecorder()
	f.api.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusNoContent && w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestLoginIPLimitIgnoresUntrustedForwardedHeaders(t *testing.T) {
	f := newWebsocketFixture(t)
	for i := 0; i < 21; i++ {
		body, _ := json.Marshal(map[string]string{"username": fmt.Sprintf("unknown%d", i), "password": "wrong", "clientId": "test"})
		r := httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body))
		r.RemoteAddr = "192.0.2.50:1234"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i+1))
		w := httptest.NewRecorder()
		f.api.Handler().ServeHTTP(w, r)
		want := 401
		if i == 20 {
			want = 429
		}
		if w.Code != want {
			t.Fatal(i, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "unknown") || strings.Contains(w.Body.String(), "192.0.2.") {
			t.Fatal("public response exposed identity", w.Body.String())
		}
	}
}
