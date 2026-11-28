package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTurnoutInitializeCommandUsesExplicitAction(t *testing.T) {
	posted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []model.Turnout{model.NewSimpleTurnout("T1", "Simple", 1, "straight", "")}})
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/turnouts/T1/initialize" {
			t.Errorf("unexpected command %s %s", r.Method, r.URL.Path)
		}
		posted = true
		w.WriteHeader(204)
	}))
	defer server.Close()
	cmd := newTurnoutCommand(&commandContext{client: client.New(server.URL)})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"T1", "straight", "--initialize"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !posted {
		t.Fatal("initialization was not dispatched")
	}
}
