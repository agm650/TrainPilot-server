package model

import (
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

// SignalJournalEntry records causal context. EventSequence links public events;
// context-only entries have no associated public event.
// This bounded operational journal is runtime data, never layout configuration.
type SignalJournalEntry struct {
	Sequence                 uint64               `json:"sequence"`
	EventSequence            uint64               `json:"eventSequence,omitempty"`
	Timestamp                time.Time            `json:"timestamp"`
	Kind                     string               `json:"kind"`
	SignalID                 string               `json:"signalId"`
	RouteID                  string               `json:"routeId,omitempty"`
	ProtectedBlockID         string               `json:"protectedBlockId"`
	ProtectedOccupancy       OccupancyState       `json:"protectedOccupancy"`
	DownstreamBlockID        string               `json:"downstreamBlockId,omitempty"`
	DownstreamOccupancy      OccupancyState       `json:"downstreamOccupancy,omitempty"`
	ContextOccupancyRevision uint64               `json:"contextOccupancyRevision"`
	RuntimeGeneration        uint64               `json:"runtimeGeneration"`
	CommandGeneration        uint64               `json:"commandGeneration,omitempty"`
	LinearAddress            int                  `json:"linearAddress"`
	AspectCode               *int                 `json:"aspectCode,omitempty"`
	NetworkGeneration        uint64               `json:"networkGeneration"`
	PowerGeneration          uint64               `json:"powerGeneration"`
	Connectivity             station.Connectivity `json:"connectivity"`
	TrackPower               string               `json:"trackPower"`
	Aspect                   SignalAspectID       `json:"aspect,omitempty"`
	Reason                   string               `json:"reason"`
	State                    SignalState          `json:"state"`
}
