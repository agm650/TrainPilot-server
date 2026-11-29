package presentation

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestSignalAnchorSharedGeometryFixtures(t *testing.T) {
	data, err := os.ReadFile("../../docs/fixtures/signal-anchor-geometry.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		PositionTolerance float64 `json:"positionTolerance"`
		AngleTolerance    float64 `json:"angleToleranceDegrees"`
		Cases             []struct {
			Name          string                     `json:"name"`
			Start         model.LayoutPoint          `json:"start"`
			Segments      []model.LayoutTrackSegment `json:"segments"`
			PositionRatio float64                    `json:"positionRatio"`
			LateralOffset float64                    `json:"lateralOffset"`
			Rotation      float64                    `json:"rotationOffsetDegrees"`
			Reverse       bool                       `json:"reverse"`
			Expected      struct {
				X, Y     float64
				Rotation float64 `json:"rotationDegrees"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			entry := "a"
			if tc.Reverse {
				entry = "b"
			}
			end := *tc.Segments[len(tc.Segments)-1].To
			l := model.LayoutDefinition{TopologyNodes: []model.TopologyNode{{ID: "a"}, {ID: "b"}}, TrackSections: []model.TrackSection{{ID: "track", NodeAID: "a", NodeBID: "b"}}, Signals: []model.SignalDefinition{{ID: "signal", Placement: model.SignalPlacement{TrackSectionID: "track", EntryNodeID: entry}}}}
			p := model.LayoutPresentation{Nodes: []model.LayoutNodePosition{{NodeID: "a", X: tc.Start.X, Y: tc.Start.Y}, {NodeID: "b", X: end.X, Y: end.Y}}, TrackSections: []model.LayoutTrackPath{{TrackSectionID: "track", Segments: tc.Segments}}, Signals: []model.LayoutSignalPosition{{SignalID: "signal", X: 999, Y: 999, Anchor: &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "track", PositionRatio: tc.PositionRatio, LateralOffset: tc.LateralOffset, RotationOffsetDegrees: tc.Rotation}}}}
			out, err := Resolve(p, l)
			if err != nil {
				t.Fatal(err)
			}
			v := out.Signals[0]
			angle := math.Abs(v.RotationDegrees - tc.Expected.Rotation)
			angle = math.Min(angle, 360-angle)
			if math.Hypot(v.X-tc.Expected.X, v.Y-tc.Expected.Y) > fixture.PositionTolerance || angle > fixture.AngleTolerance {
				t.Fatalf("got %+v, expected %+v", v, tc.Expected)
			}
			if p.Signals[0].X != 999 || out.Signals[0].Anchor == p.Signals[0].Anchor {
				t.Fatal("resolution aliases or mutates input")
			}
		})
	}
}

func TestSignalAnchorRejectsDegenerateTrack(t *testing.T) {
	l := model.LayoutDefinition{TopologyNodes: []model.TopologyNode{{ID: "a"}, {ID: "b"}}, TrackSections: []model.TrackSection{{ID: "track", NodeAID: "a", NodeBID: "b"}}, Signals: []model.SignalDefinition{{ID: "s", Placement: model.SignalPlacement{TrackSectionID: "track", EntryNodeID: "a"}}}}
	p := model.LayoutPresentation{Nodes: []model.LayoutNodePosition{{NodeID: "a"}, {NodeID: "b"}}, TrackSections: []model.LayoutTrackPath{{TrackSectionID: "track", Segments: []model.LayoutTrackSegment{{Type: "line", To: &model.LayoutPoint{}}}}}, Signals: []model.LayoutSignalPosition{{SignalID: "s", Anchor: &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "track", PositionRatio: .5}}}}
	if _, err := Resolve(p, l); err == nil {
		t.Fatal("fully degenerate anchor accepted")
	}
}
