package api

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

func validSnapshotBoundary(snapshot, previous uint64, complete bool) bool {
	return complete && snapshot >= previous
}

func TestGeneratedWebSocketResynchronizationInvariants(t *testing.T) {
	f := newWebsocketFixture(t)
	for _, seed := range []uint64{14, 16, 37} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			t.Logf("websocket seed=%d", seed)
			rng := rand.New(rand.NewPCG(seed, 19))
			var previous uint64
			for step := range 12 {
				client := dialTestWebSocket(t, f.server.URL, f.accessToken)
				snapshot := readTestSnapshot(t, client)
				if !validSnapshotBoundary(snapshot.Sequence, previous, len(snapshot.Payload.Locomotives) > 0 && len(snapshot.Payload.Routes) > 0) {
					client.close()
					t.Fatalf("seed=%d step=%d incomplete/stale reconnect snapshot", seed, step)
				}
				previous = snapshot.Sequence
				for range 1 + rng.IntN(4) {
					sent := f.bus.Publish("invariant.sequence", map[string]any{"seed": seed, "step": step})
					var event struct {
						Type     string `json:"type"`
						Sequence uint64 `json:"sequence"`
					}
					client.readJSON(t, &event)
					if event.Sequence != sent.Sequence || event.Sequence <= previous {
						client.close()
						t.Fatalf("seed=%d step=%d sequence=%d previous=%d sent=%d", seed, step, event.Sequence, previous, sent.Sequence)
					}
					previous = event.Sequence
				}
				client.writeJSON(t, map[string]any{"type": "client.snapshot_request", "lastSequence": previous - 1})
				snapshot = readTestSnapshot(t, client)
				client.close()
				if !validSnapshotBoundary(snapshot.Sequence, previous, len(snapshot.Payload.Blocks) > 0) {
					t.Fatalf("seed=%d step=%d incomplete/stale resync", seed, step)
				}
				previous = snapshot.Sequence
			}
		})
	}
}

func TestSnapshotInvariantRejectsInjectedStaleOrIncompleteState(t *testing.T) {
	if validSnapshotBoundary(9, 10, true) || validSnapshotBoundary(10, 10, false) || !validSnapshotBoundary(10, 10, true) {
		t.Fatal("snapshot invariant did not distinguish injected failures")
	}
}
