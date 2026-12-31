package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

func (s *Server) getTopology(w http.ResponseWriter, r *http.Request) {
	turnouts, err := s.railway.Turnouts(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "topology_read_failed")
		return
	}
	definition, err := s.topologyDefinition(r.Context(), turnouts)
	if err != nil {
		writeOperationProblem(w, err, "topology_read_failed")
		return
	}
	writeJSON(w, http.StatusOK, definition)
}

func (s *Server) topologyDefinition(ctx context.Context, turnouts []model.Turnout) (model.TopologyDefinition, error) {
	layout, err := s.store.GetTopologyDefinition(ctx)
	if err != nil {
		return model.TopologyDefinition{}, err
	}
	blocks, err := s.store.ListBlockDefinitions(ctx)
	if err != nil {
		return model.TopologyDefinition{}, err
	}
	layout.Turnouts = turnouts
	layout.Blocks = blocks
	return topology.DefinitionFromLayout(layout)
}

func (s *Server) getLayoutPresentation(w http.ResponseWriter, r *http.Request) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	definition, err := s.layoutPresentationDefinition(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "layout_presentation_read_failed")
		return
	}
	w.Header().Set("ETag", presentation.ETag(definition))
	writeJSON(w, http.StatusOK, definition)
}

func (s *Server) layoutPresentationDefinition(ctx context.Context) (model.LayoutPresentationDefinition, error) {
	return s.store.LayoutPresentationDefinition(ctx)
}

func (s *Server) putLayoutPresentation(w http.ResponseWriter, r *http.Request) {
	if !s.signalConfigureAllowed(w, r) {
		return
	}
	values := r.Header.Values("If-Match")
	if len(values) == 0 {
		writeProblem(w, 428, "layout_presentation_precondition_required", "If-Match is required")
		return
	}
	etag := strings.TrimSpace(values[0])
	valid := len(values) == 1 && len(etag) >= 2 && etag[0] == '"' && etag[len(etag)-1] == '"'
	if valid {
		for _, b := range []byte(etag[1 : len(etag)-1]) {
			valid = valid && b >= 0x21 && b != '"' && b != 0x7f
		}
	}
	if !valid {
		writeProblem(w, 400, "layout_presentation_precondition_invalid", "a single strong ETag is required")
		return
	}
	var input struct {
		CoordinateSystem *string                        `json:"coordinateSystem"`
		GridSpacing      *float64                       `json:"gridSpacing"`
		Nodes            *[]model.LayoutNodePosition    `json:"nodes"`
		TrackSections    *[]model.LayoutTrackPath       `json:"trackSections"`
		Turnouts         *[]model.LayoutTurnoutPosition `json:"turnouts"`
		Blocks           *[]model.LayoutBlockStyle      `json:"blocks"`
		Signals          *[]model.LayoutSignalPosition  `json:"signals"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.CoordinateSystem == nil || input.GridSpacing == nil || input.Nodes == nil || input.TrackSections == nil || input.Turnouts == nil || input.Blocks == nil || input.Signals == nil || *input.CoordinateSystem != model.LayoutCoordinateSystem || *input.GridSpacing <= 0 {
		writeProblem(w, 400, "layout_presentation_invalid", "canvas metadata and all drawing arrays are required")
		return
	}
	for _, v := range *input.Signals {
		if !v.HasAnchorField() {
			writeProblem(w, 400, "layout_signal_anchor_invalid", "every signal symbol must declare anchor, including null")
			return
		}
	}
	p := model.LayoutPresentation{CoordinateSystem: *input.CoordinateSystem, GridSpacing: *input.GridSpacing, Nodes: *input.Nodes, TrackSections: *input.TrackSections, Turnouts: *input.Turnouts, Blocks: *input.Blocks, Signals: *input.Signals}
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	definition, changed, err := s.store.UpdateLayoutPresentation(r.Context(), p, etag)
	if errors.Is(err, faults.ErrPresentationRevisionConflict) {
		writeProblem(w, 412, "layout_presentation_revision_conflict", err.Error())
		return
	}
	if err != nil {
		writeOperationProblem(w, err, "layout_presentation_invalid")
		return
	}
	if changed {
		s.events.Publish(events.LayoutPresentationChanged, model.LayoutPresentationChanged{Revision: definition.Revision})
	}
	w.Header().Set("ETag", presentation.ETag(definition))
	writeJSON(w, 200, definition)
}

func (s *Server) presentationRevision(ctx context.Context) (string, error) {
	p, err := s.store.GetLayoutPresentation(ctx)
	if err != nil {
		return "", err
	}
	d, err := presentation.Definition(p)
	return d.Revision, err
}
