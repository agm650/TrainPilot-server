package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/client"
)

func TestDeclaredTurnoutDiagnosticsHTTPIsAuthenticatedAndReadOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	driver, _ := newAPIDeclaredDCCEXPeer(t)
	server, authenticated, _ := newTurnoutDriverHTTPFixture(t, ctx, driver)
	out, err := authenticated.TurnoutDiagnostics(ctx)
	if err != nil || out.Mode != "declared" || out.Firmware != "5.6.6" || out.LastError == "" || out.Bindings == nil {
		t.Fatal(out, err)
	}
	// No installation identity is configured in this readback fixture. Reading
	// diagnostics must leave the manually initialized native outputs intact.
	items, err := authenticated.Turnouts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == "triple" && item.ReportedPosition != "straight" {
			t.Fatal(item)
		}
	}
	anonymous := client.New(server.URL)
	status, err := anonymous.Do(ctx, http.MethodGet, "/api/v1/turnouts/diagnostics", nil, nil)
	if status != http.StatusUnauthorized || err == nil {
		t.Fatal(status, err)
	}
}
