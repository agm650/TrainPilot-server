package client

import (
	"context"
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func (c *Client) LayoutPresentationWithETag(ctx context.Context) (out model.LayoutPresentationDefinition, etag string, err error) {
	_, headers, err := c.doWithHeaders(ctx, http.MethodGet, "/api/v1/layout/presentation", nil, &out, nil)
	return out, headers.Get("ETag"), err
}

func (c *Client) UpdateLayoutPresentation(ctx context.Context, p model.LayoutPresentation, etag string) (out model.LayoutPresentationDefinition, nextETag string, err error) {
	p = model.NormalizeLayoutPresentation(p)
	if p.Signals == nil {
		p.Signals = []model.LayoutSignalPosition{}
	}
	// The PUT requires every collection, even though legacy layout archives
	// and reads may omit an empty signals array.
	body := map[string]any{"coordinateSystem": p.CoordinateSystem, "gridSpacing": p.GridSpacing, "nodes": p.Nodes, "trackSections": p.TrackSections, "turnouts": p.Turnouts, "blocks": p.Blocks, "signals": p.Signals}
	_, headers, err := c.doWithHeaders(ctx, http.MethodPut, "/api/v1/layout/presentation", body, &out, http.Header{"If-Match": []string{etag}})
	return out, headers.Get("ETag"), err
}
