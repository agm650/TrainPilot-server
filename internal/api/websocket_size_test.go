package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/benchmark"
	"github.com/agm650/TrainPilot-server/internal/store"
	ws "github.com/agm650/TrainPilot-server/internal/websocket"
)

func TestWebSocketReferenceSnapshotSizes(t *testing.T) {
	for _, name := range []string{"small", "medium", "large", "xlarge"} {
		t.Run(name, func(t *testing.T) {
			data, err := benchmark.GenerateDataset(name)
			if err != nil {
				t.Fatal(err)
			}
			f := newWebsocketFixtureWithStationAndMetrics(t, 15*time.Minute, nil, nil, func(db *store.Store) {
				if err := db.ImportLayout(context.Background(), data.Layout, true); err != nil {
					t.Fatal(err)
				}
				if err := db.ReplaceLocomotives(context.Background(), data.Locomotives, true); err != nil {
					t.Fatal(err)
				}
			})
			snapshot, err := f.api.buildSystemSnapshot(context.Background(), f.session)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d bytes, limit=%d", name, len(encoded), ws.MaxMessageSize)
			if len(snapshot.Payload.Locomotives) != data.Preset.Locomotives || len(snapshot.Payload.Blocks) != data.Preset.Blocks || len(snapshot.Payload.Routes) != data.Preset.Routes {
				t.Fatal("snapshot silently truncated")
			}
			if name != "xlarge" && len(encoded) > ws.MaxMessageSize {
				t.Fatal("reference layout exceeds message limit")
			}
			// Keep the full payload even if it exceeds the transport limit. The
			// adapter must reject it explicitly, never truncate or split the schema.
			var decoded systemSnapshot
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if len(decoded.Payload.Locomotives) != len(snapshot.Payload.Locomotives) {
				t.Fatal("invalid snapshot JSON")
			}
		})
	}
}
