package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func signalItem[T any](ctx context.Context, c *Client, path string) (T, error) {
	var out T
	_, err := c.Do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
func signalItems[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var out struct {
		Items []T `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, path, nil, &out)
	return out.Items, err
}
func writeSignalItem[T any](ctx context.Context, c *Client, method, path string, in T) (T, error) {
	var out T
	_, err := c.Do(ctx, method, path, in, &out)
	return out, err
}

func (c *Client) CreateSignal(ctx context.Context, v model.SignalDefinition) (model.SignalDefinition, error) {
	return writeSignalItem(ctx, c, http.MethodPost, "/api/v1/signals", v)
}
func (c *Client) UpdateSignal(ctx context.Context, v model.SignalDefinition) (model.SignalDefinition, error) {
	return writeSignalItem(ctx, c, http.MethodPut, "/api/v1/signals/"+url.PathEscape(v.ID), v)
}
func (c *Client) DeleteSignal(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/signals/"+url.PathEscape(id), nil, nil)
	return err
}

func (c *Client) SignalJournal(ctx context.Context, id string) ([]model.SignalJournalEntry, error) {
	return signalItems[model.SignalJournalEntry](ctx, c, "/api/v1/signals/"+url.PathEscape(id)+"/journal")
}

func (c *Client) SignalProfile(ctx context.Context, id string) (model.SignalProfile, error) {
	return signalItem[model.SignalProfile](ctx, c, "/api/v1/signal-profiles/"+url.PathEscape(id))
}
func (c *Client) CreateSignalProfile(ctx context.Context, v model.SignalProfile) (model.SignalProfile, error) {
	return writeSignalItem(ctx, c, http.MethodPost, "/api/v1/signal-profiles", v)
}
func (c *Client) UpdateSignalProfile(ctx context.Context, v model.SignalProfile) (model.SignalProfile, error) {
	return writeSignalItem(ctx, c, http.MethodPut, "/api/v1/signal-profiles/"+url.PathEscape(v.ID), v)
}
func (c *Client) DeleteSignalProfile(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/signal-profiles/"+url.PathEscape(id), nil, nil)
	return err
}
func (c *Client) SignalProfilePresets(ctx context.Context) ([]model.SignalProfile, error) {
	return signalItems[model.SignalProfile](ctx, c, "/api/v1/signal-profile-presets")
}

func (c *Client) SignalDecoderProfiles(ctx context.Context) ([]model.SignalDecoderProfile, error) {
	return signalItems[model.SignalDecoderProfile](ctx, c, "/api/v1/signal-decoder-profiles")
}
func (c *Client) SignalDecoderProfile(ctx context.Context, id string) (model.SignalDecoderProfile, error) {
	return signalItem[model.SignalDecoderProfile](ctx, c, "/api/v1/signal-decoder-profiles/"+url.PathEscape(id))
}
func (c *Client) CreateSignalDecoderProfile(ctx context.Context, v model.SignalDecoderProfile) (model.SignalDecoderProfile, error) {
	return writeSignalItem(ctx, c, http.MethodPost, "/api/v1/signal-decoder-profiles", v)
}
func (c *Client) UpdateSignalDecoderProfile(ctx context.Context, v model.SignalDecoderProfile) (model.SignalDecoderProfile, error) {
	return writeSignalItem(ctx, c, http.MethodPut, "/api/v1/signal-decoder-profiles/"+url.PathEscape(v.ID), v)
}
func (c *Client) DeleteSignalDecoderProfile(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/signal-decoder-profiles/"+url.PathEscape(id), nil, nil)
	return err
}
func (c *Client) SignalDecoderProfilePresets(ctx context.Context) ([]model.SignalDecoderProfile, error) {
	return signalItems[model.SignalDecoderProfile](ctx, c, "/api/v1/signal-decoder-profile-presets")
}
