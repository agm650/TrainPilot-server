package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type Client struct {
	BaseURL      string
	HTTP         *http.Client
	AccessToken  string
	RefreshToken string
}

type HTTPError struct {
	StatusCode int
	Status     string
	Body       string
	Problem    *Problem
}

type Problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail"`
	Code     string `json:"code"`
	Category string `json:"category"`
}

type SystemInfo struct {
	Build                        buildinfo.Info       `json:"build"`
	ServerVersion                string               `json:"serverVersion"`
	APIVersion                   string               `json:"apiVersion"`
	MinimumClientAPIVersion      string               `json:"minimumClientApiVersion"`
	EventAPIVersion              string               `json:"eventApiVersion"`
	MinimumClientEventAPIVersion string               `json:"minimumClientEventApiVersion"`
	Station                      station.Capabilities `json:"station"`
	Signalling                   struct {
		ManualControl    bool `json:"manualControl"`
		AutomaticControl bool `json:"automaticControl"`
	} `json:"signalling"`
}

func (c *Client) Signals(ctx context.Context) ([]model.Signal, error) {
	var out struct {
		Items []model.Signal `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/signals", nil, &out)
	return out.Items, err
}
func (c *Client) Signal(ctx context.Context, id string) (model.Signal, error) {
	var out model.Signal
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/signals/"+url.PathEscape(id), nil, &out)
	return out, err
}
func (c *Client) SignalProfiles(ctx context.Context) ([]model.SignalProfile, error) {
	var out struct {
		Items []model.SignalProfile `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/signal-profiles", nil, &out)
	return out.Items, err
}
func (c *Client) SetSignalAspect(ctx context.Context, id string, aspect model.SignalAspectID) error {
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/signals/"+url.PathEscape(id)+"/aspect", map[string]any{"aspect": aspect}, nil)
	return err
}
func (c *Client) SetSignalMode(ctx context.Context, id string, mode model.SignalMode) error {
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/signals/"+url.PathEscape(id)+"/mode", map[string]any{"mode": mode}, nil)
	return err
}

func (e *HTTPError) Error() string {
	if e.Problem != nil && e.Problem.Code != "" {
		return fmt.Sprintf("%s [%s]: %s", e.Status, e.Problem.Code, e.Problem.Detail)
	}
	return fmt.Sprintf("%s: %s", e.Status, e.Body)
}

func New(base string) *Client {
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 10 * time.Second}}
}
func (c *Client) Do(ctx context.Context, method, path string, body, out any) (int, error) {
	status, _, err := c.doWithHeaders(ctx, method, path, body, out, nil)
	return status, err
}

func (c *Client) doWithHeaders(ctx context.Context, method, path string, body, out any, headers http.Header) (int, http.Header, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	for key, values := range headers {
		req.Header[key] = append([]string(nil), values...)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Clone(), newHTTPError(resp.StatusCode, resp.Status, b)
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, resp.Header.Clone(), err
		}
	}
	return resp.StatusCode, resp.Header.Clone(), nil
}

func newHTTPError(statusCode int, status string, body []byte) *HTTPError {
	httpErr := &HTTPError{StatusCode: statusCode, Status: status, Body: string(body)}
	var problem Problem
	if json.Unmarshal(body, &problem) == nil && problem.Status != 0 {
		httpErr.Problem = &problem
	}
	return httpErr
}
func (c *Client) SystemInfo(ctx context.Context) (SystemInfo, error) {
	var out SystemInfo
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/system/info", nil, &out)
	return out, err
}
func (c *Client) Me(ctx context.Context) (model.User, error) {
	var out model.User
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/me", nil, &out)
	return out, err
}
func (c *Client) Refresh(ctx context.Context, refreshToken string) (service.TokenPair, error) {
	var pair service.TokenPair
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/auth/refresh", map[string]any{"refreshToken": refreshToken}, &pair)
	if err == nil {
		c.AccessToken = pair.AccessToken
		c.RefreshToken = pair.RefreshToken
	}
	return pair, err
}
func (c *Client) Login(ctx context.Context, username, password, clientID string) (service.TokenPair, error) {
	var pair service.TokenPair
	_, err := c.Do(ctx, "POST", "/api/v1/auth/login", map[string]any{"username": username, "password": password, "clientId": clientID, "clientName": "dccctl", "platform": "cli"}, &pair)
	if err == nil {
		c.AccessToken = pair.AccessToken
		c.RefreshToken = pair.RefreshToken
	}
	return pair, err
}
func (c *Client) Locomotives(ctx context.Context) ([]model.Locomotive, error) {
	var out struct {
		Items []model.Locomotive `json:"items"`
	}
	_, err := c.Do(ctx, "GET", "/api/v1/locomotives", nil, &out)

	if out.Items == nil {
		return []model.Locomotive{}, nil
	}

	return out.Items, err
}
func (c *Client) Locomotive(ctx context.Context, id string) (model.Locomotive, error) {
	var out model.Locomotive
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/locomotives/"+url.PathEscape(id), nil, &out)
	return out, err
}
func (c *Client) CreateLocomotive(ctx context.Context, input model.LocomotiveInput) (model.Locomotive, error) {
	var out model.Locomotive
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/locomotives", input, &out)
	return out, err
}
func (c *Client) UpdateLocomotive(ctx context.Context, id string, input model.LocomotiveInput) (model.Locomotive, error) {
	var out model.Locomotive
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/locomotives/"+url.PathEscape(id), input, &out)
	return out, err
}
func (c *Client) DeleteLocomotive(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/locomotives/"+url.PathEscape(id), nil, nil)
	return err
}
func (c *Client) Acquire(ctx context.Context, loco string) (model.ControlLease, error) {
	var out model.ControlLease
	_, err := c.Do(ctx, "POST", "/api/v1/locomotives/"+url.PathEscape(loco)+"/control-lease", nil, &out)
	return out, err
}
func (c *Client) Throttle(ctx context.Context, loco, lease string, speed int, direction station.Direction) error {
	_, err := c.Do(ctx, "PUT", "/api/v1/locomotives/"+url.PathEscape(loco)+"/throttle", map[string]any{"leaseId": lease, "speed": speed, "direction": direction}, nil)
	return err
}
func (c *Client) Function(ctx context.Context, loco, lease string, function int, enabled bool) error {
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/locomotives/"+url.PathEscape(loco)+"/functions/"+strconv.Itoa(function), map[string]any{"leaseId": lease, "enabled": enabled}, nil)
	return err
}
func (c *Client) Release(ctx context.Context, lease string) error {
	_, err := c.Do(ctx, "DELETE", "/api/v1/control-leases/"+url.PathEscape(lease), nil, nil)
	return err
}
func (c *Client) Heartbeat(ctx context.Context, lease string) (model.ControlLease, error) {
	var out model.ControlLease
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/control-leases/"+url.PathEscape(lease)+"/heartbeat", nil, &out)
	return out, err
}
func (c *Client) TakeoverLease(ctx context.Context, lease string) (model.ControlLease, error) {
	var out model.ControlLease
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/control-leases/"+url.PathEscape(lease)+"/takeover", nil, &out)
	return out, err
}
func (c *Client) Logout(ctx context.Context) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/auth/logout", nil, nil)
	if err == nil {
		c.AccessToken = ""
		c.RefreshToken = ""
	}
	return err
}
func (c *Client) SetTrackPower(ctx context.Context, enabled bool) error {
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/track-power", map[string]any{"enabled": enabled}, nil)
	return err
}
func (c *Client) StationStatus(ctx context.Context) (station.Status, error) {
	var out station.Status
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/station/status", nil, &out)
	return out, err
}
func (c *Client) TrackPowerStatus(ctx context.Context) (station.Status, error) {
	var out station.Status
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/track-power", nil, &out)
	return out, err
}
func (c *Client) EmergencyStop(ctx context.Context) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/emergency-stop", nil, nil)
	return err
}

func (c *Client) Blocks(ctx context.Context) ([]model.Block, error) {
	var out struct {
		Items []model.Block `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/blocks", nil, &out)
	return out.Items, err
}

func (c *Client) BlockOccupancySources(ctx context.Context, blockID string) ([]model.SensorOccupancyState, error) {
	var out struct {
		Items []model.SensorOccupancyState `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/blocks/"+url.PathEscape(blockID)+"/occupancy-sources", nil, &out)
	return out.Items, err
}

func (c *Client) Topology(ctx context.Context) (model.TopologyDefinition, error) {
	var out model.TopologyDefinition
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/topology", nil, &out)
	return out, err
}

func (c *Client) LayoutPresentation(ctx context.Context) (model.LayoutPresentationDefinition, error) {
	var out model.LayoutPresentationDefinition
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/layout/presentation", nil, &out)
	return out, err
}

func (c *Client) Turnouts(ctx context.Context) ([]model.Turnout, error) {
	var out struct {
		Items []model.Turnout `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/turnouts", nil, &out)
	return out.Items, err
}

func (c *Client) SetTurnout(ctx context.Context, id, position string) error {
	_, err := c.Do(ctx, http.MethodPut, "/api/v1/turnouts/"+url.PathEscape(id), map[string]any{"position": position}, nil)
	return err
}

func (c *Client) Routes(ctx context.Context) ([]model.Route, error) {
	var out struct {
		Items []model.Route `json:"items"`
	}
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/routes", nil, &out)
	return out.Items, err
}

func (c *Client) ReserveRoute(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/routes/"+url.PathEscape(id)+"/reserve", nil, nil)
	return err
}

func (c *Client) ActivateRoute(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/routes/"+url.PathEscape(id)+"/activate", nil, nil)
	return err
}

func (c *Client) ReleaseRoute(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/routes/"+url.PathEscape(id)+"/release", nil, nil)
	return err
}

func (c *Client) ExportRollingStock(ctx context.Context) ([]byte, error) {
	return c.download(ctx, "/api/v1/exports/rolling-stock")
}

func (c *Client) ImportRollingStock(ctx context.Context, archive []byte, replace bool) error {
	return c.upload(ctx, "/api/v1/imports/rolling-stock?mode="+importMode(replace), archive)
}

func (c *Client) ExportLayout(ctx context.Context) ([]byte, error) {
	return c.download(ctx, "/api/v1/layout/export")
}

func (c *Client) ImportLayout(ctx context.Context, archive []byte, replace bool) error {
	return c.upload(ctx, "/api/v1/layout/import?mode="+importMode(replace), archive)
}

func (c *Client) download(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, newHTTPError(resp.StatusCode, resp.Status, data)
	}
	return data, nil
}

func (c *Client) upload(ctx context.Context, path string, archive []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(archive))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	req.Header.Set("Content-Type", "application/vnd.dcc-control.package+zip")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return newHTTPError(resp.StatusCode, resp.Status, data)
	}
	return nil
}

func importMode(replace bool) string {
	if replace {
		return "replace"
	}
	return "merge"
}

func (c *Client) InitializeTurnout(ctx context.Context, id, position string) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/turnouts/"+url.PathEscape(id)+"/initialize", map[string]any{"position": position}, nil)
	return err
}

func (c *Client) TurnoutDiagnostics(ctx context.Context) (model.DCCEXTurnoutDiagnostics, error) {
	var out model.DCCEXTurnoutDiagnostics
	_, err := c.Do(ctx, http.MethodGet, "/api/v1/turnouts/diagnostics", nil, &out)
	return out, err
}
