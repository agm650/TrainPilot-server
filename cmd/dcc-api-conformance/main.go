package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

const (
	defaultSessionExpirationMaxWait = 15 * time.Second
	sessionExpirationMargin         = 150 * time.Millisecond
)

type result struct {
	name string
	err  error
}

type configuration struct {
	server                   string
	user1                    string
	pass1                    string
	user2                    string
	pass2                    string
	admin                    string
	adminPass                string
	allowActiveCommands      bool
	allowConfigChanges       bool
	checkTurnouts            bool
	checkSessionExpiration   bool
	sessionExpirationMaxWait time.Duration
}

func main() {
	if buildinfo.IsVersionRequest(os.Args[1:]) {
		fmt.Print(buildinfo.Format("dcc-api-conformance"))
		return
	}
	server := flag.String("server", "http://127.0.0.1:8080", "server URL")
	user1 := flag.String("user1", "alice", "first driver")
	pass1 := flag.String("pass1", "correct-horse-1", "first password")
	user2 := flag.String("user2", "bob", "second driver")
	pass2 := flag.String("pass2", "correct-horse-2", "second password")
	admin := flag.String("admin", "", "administrator used for optional configuration checks")
	adminPass := flag.String("admin-pass", "", "administrator password")
	allowActive := flag.Bool("allow-active-commands", false, "explicitly allow power, lease, throttle and function commands")
	allowConfig := flag.Bool("allow-configuration-mutations", false, "explicitly allow temporary CRUD and archive import checks")
	checkTurnouts := flag.Bool("check-turnouts", false, "explicitly command configured turnouts and validate logical confirmations")
	checkSessionExpiration := flag.Bool("check-session-expiration", false, "check natural access-token and refresh-token expiration using dedicated sessions")
	sessionExpirationMaxWait := flag.Duration("session-expiration-max-wait", defaultSessionExpirationMaxWait, "maximum wait for each session-expiration boundary")
	listEndpoints := flag.Bool("list-endpoints", false, "list the public endpoint inventory and its conformance class")
	flag.Parse()
	if *listEndpoints {
		writeEndpointInventory(os.Stdout)
		return
	}

	failed := run(context.Background(), configuration{
		server:                   *server,
		user1:                    *user1,
		pass1:                    *pass1,
		user2:                    *user2,
		pass2:                    *pass2,
		admin:                    *admin,
		adminPass:                *adminPass,
		allowActiveCommands:      *allowActive,
		allowConfigChanges:       *allowConfig,
		checkTurnouts:            *checkTurnouts,
		checkSessionExpiration:   *checkSessionExpiration,
		sessionExpirationMaxWait: *sessionExpirationMaxWait,
	}, os.Stdout)
	if failed > 0 {
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg configuration, output io.Writer) int {
	c1 := client.New(cfg.server)
	c2 := client.New(cfg.server)
	results := make([]result, 0)
	add := func(name string, err error) { results = append(results, result{name: name, err: err}) }

	info, err := c1.SystemInfo(ctx)
	add("system information exposes compatible API versions", requireVersions(info, err))
	status, err := c1.Do(ctx, http.MethodGet, "/healthz", nil, nil)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("expected HTTP 200, got %d", status)
	}
	add("health endpoint is reachable", err)
	status, err = c1.Do(ctx, http.MethodGet, "/readyz", nil, nil)
	if status == http.StatusServiceUnavailable {
		err = nil
	} else if status != http.StatusOK && err == nil {
		err = fmt.Errorf("expected readiness HTTP 200 or 503, got %d", status)
	}
	add("readiness endpoint reports management availability", err)
	_, err = c1.Me(ctx)
	add("protected endpoint rejects missing token", expectHTTPError(err, http.StatusUnauthorized, "authentication"))

	pair1, login1Err := c1.Login(ctx, cfg.user1, cfg.pass1, "conformance-1")
	add("valid user can authenticate", login1Err)
	_, login2Err := c2.Login(ctx, cfg.user2, cfg.pass2, "conformance-2")
	add("second user can authenticate", login2Err)
	if login1Err == nil {
		oldAccess := c1.AccessToken
		_, refreshErr := c1.Refresh(ctx, pair1.RefreshToken)
		add("refresh rotates the token pair", refreshErr)
		if refreshErr == nil {
			oldClient := client.New(cfg.server)
			oldClient.AccessToken = oldAccess
			_, oldTokenErr := oldClient.Me(ctx)
			add("rotated access token is immediately rejected", expectHTTPError(oldTokenErr, http.StatusUnauthorized, "authentication", "invalid_token"))
		}
	}
	_, err = c1.Me(ctx)
	add("authenticated client reads its identity", err)

	locomotives, err := c1.Locomotives(ctx)
	add("authenticated client lists locomotives", err)
	blocks, err := c1.Blocks(ctx)
	add("authenticated client lists blocks with explicit occupancy", validateBlockOccupancyResponse(blocks, err))
	topologyDefinition, topologyErr := c1.Topology(ctx)
	add("authenticated client reads physical topology", topologyErr)
	turnouts, turnoutsErr := c1.Turnouts(ctx)
	add("authenticated client lists turnouts", turnoutsErr)
	topologyValidationErr := topologyErr
	if topologyValidationErr == nil {
		topologyValidationErr = turnoutsErr
	}
	if topologyValidationErr == nil {
		topologyValidationErr = validateTopologyResponse(topologyDefinition, turnouts)
	}
	add("physical topology and revision are valid", topologyValidationErr)
	presentationDefinition, presentationErr := c1.LayoutPresentation(ctx)
	if presentationErr == nil {
		canonical, err := presentation.Definition(presentationDefinition.LayoutPresentation)
		if err != nil {
			presentationErr = err
		} else if canonical.Revision != presentationDefinition.Revision {
			presentationErr = errors.New("layout presentation revision does not match its content")
		}
	}
	add("authenticated client reads graphical layout presentation", presentationErr)
	_, err = c1.Routes(ctx)
	add("authenticated client lists routes", err)
	signals, signalErr := c1.Signals(ctx)
	add("authenticated client lists signals", signalErr)
	_, err = c1.SignalProfiles(ctx)
	add("authenticated client lists signal profiles", err)
	decoderProfiles, decoderErr := c1.SignalDecoderProfiles(ctx)
	add("authenticated client lists decoder profiles", decoderErr)
	if decoderErr == nil && len(decoderProfiles) > 0 {
		_, err = c1.SignalDecoderProfile(ctx, decoderProfiles[0].ID)
		add("authenticated client reads decoder profile", err)
	}
	_, err = c1.SignalProfilePresets(ctx)
	add("authenticated client reads signalling presets", err)
	_, err = c1.SignalDecoderProfilePresets(ctx)
	add("authenticated client reads decoder presets", err)
	if signalErr == nil && len(signals) > 0 {
		_, err = c1.Signal(ctx, signals[0].Definition.ID)
		add("authenticated client reads signal state", err)
		_, err = c1.SignalJournal(ctx, signals[0].Definition.ID)
		add("authenticated client reads signal journal", err)
	}
	_, journalErr := c1.SignalJournal(ctx, "conformance-unknown-signal")
	add("unknown signal journal returns not found", expectHTTPError(journalErr, http.StatusNotFound, "not_found", "signal_not_found"))
	_, err = c1.Signal(ctx, "conformance-unknown-signal")
	add("unknown signal returns not found", expectHTTPError(err, http.StatusNotFound, "not_found", "signal_not_found"))
	// Only unauthorized roles are exercised without the active-command opt-in.
	me, meErr := c1.Me(ctx)
	if meErr == nil && (me.Role == model.RoleDriver || me.Role == model.RoleViewer) {
		add("signal aspect commands require dispatch permission", expectHTTPError(c1.SetSignalAspect(ctx, "conformance-unknown-signal", "S"), http.StatusForbidden, "authorization", "permission_denied"))
		add("signal mode commands require dispatch permission", expectHTTPError(c1.SetSignalMode(ctx, "conformance-unknown-signal", model.SignalModeManual), http.StatusForbidden, "authorization", "permission_denied"))
		for _, path := range []string{"signals", "signal-profiles", "signal-decoder-profiles"} {
			for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
				endpoint := "/api/v1/" + path
				if method != http.MethodPost {
					endpoint += "/conformance-unknown"
				}
				_, deniedErr := c1.Do(ctx, method, endpoint, map[string]any{}, nil)
				add(method+" "+path+" requires configure permission", expectHTTPError(deniedErr, http.StatusForbidden, "authorization", "permission_denied"))
			}
		}
	}
	_, err = c1.StationStatus(ctx)
	add("authenticated client reads station status", err)
	_, err = c1.TrackPowerStatus(ctx)
	add("authenticated client reads track-power status", err)
	_, err = c1.Locomotive(ctx, "conformance-unknown-locomotive")
	add("unknown locomotive returns a structured not-found error", expectHTTPError(err, http.StatusNotFound, "not_found", "locomotive_lookup_failed"))

	var adminClient *client.Client
	if cfg.admin != "" && cfg.adminPass != "" {
		adminClient = client.New(cfg.server)
		_, err = adminClient.Login(ctx, cfg.admin, cfg.adminPass, "conformance-admin")
		add("administrator can authenticate", err)
		if err == nil && len(blocks) > 0 {
			_, err = adminClient.BlockOccupancySources(ctx, blocks[0].ID)
			add("administrator reads block occupancy source diagnostics", err)
		}
	} else {
		fmt.Fprintln(output, "SKIP  administrator checks (provide --admin and --admin-pass)")
	}

	if cfg.allowActiveCommands {
		if len(locomotives) == 0 {
			add("active driving scenario has a locomotive", errors.New("no locomotive available"))
		} else {
			runActiveDrivingChecks(ctx, c1, c2, info, locomotives[0].ID, add)
		}
		if adminClient != nil {
			runDispatchChecks(ctx, adminClient, add)
		}
	} else {
		fmt.Fprintln(output, "SKIP  active driving checks (use --allow-active-commands only with an explicitly selected test station)")
	}
	if cfg.checkTurnouts {
		if adminClient == nil {
			add("turnout checks have an administrator", errors.New("--admin and --admin-pass are required with --check-turnouts"))
		} else {
			runTurnoutChecks(ctx, adminClient, add)
		}
	} else {
		fmt.Fprintln(output, "SKIP  turnout checks (use --check-turnouts only with an explicitly selected test station)")
	}

	status, remoteUserErr := c1.Do(ctx, http.MethodPost, "/api/v1/users", map[string]string{"username": "forbidden"}, nil)
	if remoteUserErr == nil || status != http.StatusNotFound {
		remoteUserErr = fmt.Errorf("expected HTTP 404, got status %d err %v", status, remoteUserErr)
	} else {
		remoteUserErr = nil
	}
	add("public API does not expose user creation", remoteUserErr)

	archive, exportErr := c1.ExportRollingStock(ctx)
	if exportErr == nil && len(archive) == 0 {
		exportErr = errors.New("empty archive")
	}
	add("authenticated client exports rolling stock", exportErr)
	if exportErr == nil {
		add("non-administrator cannot import rolling stock", expectHTTPError(c1.ImportRollingStock(ctx, archive, false), http.StatusForbidden, "authorization", "permission_denied"))
	}
	layoutArchive, layoutExportErr := c1.ExportLayout(ctx)
	if layoutExportErr == nil && len(layoutArchive) == 0 {
		layoutExportErr = errors.New("empty layout archive")
	}
	add("authenticated client exports layout", layoutExportErr)

	if cfg.allowConfigChanges {
		if adminClient == nil {
			add("configuration mutation checks have an administrator", errors.New("--admin and --admin-pass are required"))
		} else {
			runConfigurationChecks(ctx, adminClient, archive, layoutArchive, add)
		}
	} else {
		fmt.Fprintln(output, "SKIP  configuration mutation checks (use --allow-configuration-mutations with a disposable server)")
	}

	oldSecondAccess := c2.AccessToken
	add("logout revokes the current session", c2.Logout(ctx))
	revokedClient := client.New(cfg.server)
	revokedClient.AccessToken = oldSecondAccess
	_, revokedErr := revokedClient.Me(ctx)
	add("logged-out access token is rejected", expectHTTPError(revokedErr, http.StatusUnauthorized, "authentication", "invalid_token"))

	if cfg.checkSessionExpiration {
		runSessionExpirationChecks(ctx, cfg, add)
	} else {
		fmt.Fprintln(output, "SKIP session expiration checks")
		fmt.Fprintln(output, "(use --check-session-expiration with a server configured with short token TTLs)")
	}

	failed := 0
	for _, result := range results {
		if result.err != nil {
			failed++
			fmt.Fprintf(output, "FAIL  %s: %v\n", result.name, result.err)
		} else {
			fmt.Fprintf(output, "PASS  %s\n", result.name)
		}
	}
	fmt.Fprintf(output, "\nResult: %d passed, %d failed\n", len(results)-failed, failed)
	return failed
}

func validateTopologyResponse(definition model.TopologyDefinition, turnouts []model.Turnout) error {
	if definition.Revision == "" {
		return errors.New("topology revision is empty")
	}
	if definition.Nodes == nil || definition.TrackSections == nil || definition.TurnoutTopologies == nil || definition.Blocks == nil {
		return errors.New("topology response must contain nodes, trackSections, turnoutTopologies and blocks arrays")
	}
	if _, err := topology.BuildDefinition(definition, turnouts); err != nil {
		return fmt.Errorf("invalid topology response: %w", err)
	}
	return nil
}

func validateBlockOccupancyResponse(blocks []model.Block, err error) error {
	if err != nil {
		return err
	}
	for _, block := range blocks {
		if !block.Occupancy.State.Valid() {
			return fmt.Errorf("block %q has invalid occupancy state %q", block.ID, block.Occupancy.State)
		}
		if block.Occupied != (block.Occupancy.State == model.OccupancyOccupied) {
			return fmt.Errorf("block %q legacy occupied field disagrees with occupancy state", block.ID)
		}
	}
	return nil
}

type expirationWaitTooLongError struct {
	untilExpiry time.Duration
	maxWait     time.Duration
}

func (e *expirationWaitTooLongError) Error() string {
	return fmt.Sprintf("expiry in %s exceeds maximum wait %s", e.untilExpiry.Round(time.Millisecond), e.maxWait)
}

func sessionExpirationWait(now, expiry time.Time, margin, maxWait time.Duration) (time.Duration, error) {
	if maxWait <= 0 {
		return 0, errors.New("session expiration maximum wait must be greater than zero")
	}
	untilExpiry := expiry.Sub(now)
	if untilExpiry <= 0 {
		return 0, nil
	}
	wait := untilExpiry + margin
	if wait > maxWait {
		return 0, &expirationWaitTooLongError{untilExpiry: untilExpiry, maxWait: maxWait}
	}
	return wait, nil
}

func waitUntil(ctx context.Context, expiry time.Time, margin, maxWait time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	wait, err := sessionExpirationWait(time.Now(), expiry, margin, maxWait)
	if err != nil || wait == 0 {
		return err
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func waitForSessionExpiration(ctx context.Context, tokenName, configParameter string, expiry time.Time, maxWait time.Duration) error {
	err := waitUntil(ctx, expiry, sessionExpirationMargin, maxWait)
	var tooLong *expirationWaitTooLongError
	if errors.As(err, &tooLong) {
		return fmt.Errorf("session expiration test requires %s expiry in %s; configure shorter %s or increase --session-expiration-max-wait", tokenName, tooLong.untilExpiry.Round(time.Millisecond), configParameter)
	}
	if err != nil {
		return fmt.Errorf("wait for %s expiry: %w", tokenName, err)
	}
	return nil
}

func runSessionExpirationChecks(ctx context.Context, cfg configuration, add func(string, error)) {
	accessClient := client.New(cfg.server)
	accessPair, err := accessClient.Login(ctx, cfg.user1, cfg.pass1, "conformance-expiration-access")
	if err != nil {
		add("access token is accepted before expiration", fmt.Errorf("dedicated access-expiration session login: %w", err))
		return
	}
	_, err = accessClient.Me(ctx)
	add("access token is accepted before expiration", err)
	if err != nil {
		return
	}
	if !accessPair.RefreshExpiresAt.After(accessPair.AccessExpiresAt.Add(sessionExpirationMargin)) {
		add("refresh token remains valid after access-token expiration", fmt.Errorf("refresh token expires too soon to test the access/refresh distinction; configure security.refreshTokenTTL greater than security.accessTokenTTL"))
		return
	}
	if err := waitForSessionExpiration(ctx, "access token", "security.accessTokenTTL", accessPair.AccessExpiresAt, cfg.sessionExpirationMaxWait); err != nil {
		add("expired access token is rejected", err)
		return
	}
	expiredAccessClient := client.New(cfg.server)
	expiredAccessClient.AccessToken = accessPair.AccessToken
	_, expiredAccessErr := expiredAccessClient.Me(ctx)
	add("expired access token is rejected", expectHTTPError(expiredAccessErr, http.StatusUnauthorized, "authentication", "expired_token"))

	_, refreshErr := accessClient.Refresh(ctx, accessPair.RefreshToken)
	add("refresh token remains valid after access-token expiration", refreshErr)
	if refreshErr == nil {
		_, refreshedAccessErr := accessClient.Me(ctx)
		add("refreshed access token is accepted", refreshedAccessErr)
	} else {
		add("refreshed access token is accepted", fmt.Errorf("refresh failed: %w", refreshErr))
	}

	refreshClient := client.New(cfg.server)
	refreshPair, err := refreshClient.Login(ctx, cfg.user1, cfg.pass1, "conformance-expiration-refresh")
	if err != nil {
		add("expired refresh token is rejected", fmt.Errorf("dedicated refresh-expiration session login: %w", err))
		return
	}
	originalRefreshToken := refreshPair.RefreshToken
	if err := waitForSessionExpiration(ctx, "refresh token", "security.refreshTokenTTL", refreshPair.RefreshExpiresAt, cfg.sessionExpirationMaxWait); err != nil {
		add("expired refresh token is rejected", err)
		return
	}
	unexpectedPair, expiredRefreshErr := refreshClient.Refresh(ctx, originalRefreshToken)
	expiredRefreshResult := expectHTTPError(expiredRefreshErr, http.StatusUnauthorized, "authentication", "expired_refresh_token")
	if expiredRefreshResult == nil && (unexpectedPair.AccessToken != "" || unexpectedPair.RefreshToken != "" || unexpectedPair.SessionID != "") {
		expiredRefreshResult = errors.New("server returned a token pair for an expired refresh token")
	}
	add("expired refresh token is rejected", expiredRefreshResult)
}

func runActiveDrivingChecks(ctx context.Context, c1, c2 *client.Client, info client.SystemInfo, locomotiveID string, add func(string, error)) {
	lease, err := c1.Acquire(ctx, locomotiveID)
	add("free locomotive can be reserved", err)
	if err != nil {
		return
	}
	_, conflictErr := c2.Acquire(ctx, locomotiveID)
	add("second session cannot reserve the same locomotive", expectHTTPError(conflictErr, http.StatusConflict, "conflict"))
	_, heartbeatErr := c1.Heartbeat(ctx, lease.ID)
	add("lease owner can renew the lease", heartbeatErr)
	if err := c1.SetTrackPower(ctx, true); err != nil {
		add("test station enables track power", err)
		return
	}
	defer func() { _ = c1.SetTrackPower(context.Background(), false) }()
	add("lease owner can change speed", c1.Throttle(ctx, locomotiveID, lease.ID, 20, station.Forward))
	add("invalid direction is rejected", expectHTTPError(c1.Throttle(ctx, locomotiveID, lease.ID, 20, station.Direction("sideways")), http.StatusBadRequest, "validation", "invalid_direction"))
	if info.Station.Functions > 0 {
		add("lease owner can change function zero", c1.Function(ctx, locomotiveID, lease.ID, 0, true))
		add("function above station capability is rejected", expectHTTPError(c1.Function(ctx, locomotiveID, lease.ID, info.Station.MaxFunctionNumber+1, true), http.StatusBadRequest, "validation", "validation_failed"))
	}
	add("emergency stop preempts ordinary driving", c1.EmergencyStop(ctx))
	add("throttle is blocked while emergency stop is active", expectHTTPError(c1.Throttle(ctx, locomotiveID, lease.ID, 20, station.Forward), http.StatusConflict, "safety", "emergency_stop_active"))
	add("track power command clears the emergency stop latch", c1.SetTrackPower(ctx, true))
	add("lease owner can command speed zero", c1.Throttle(ctx, locomotiveID, lease.ID, 0, station.Forward))
	add("lease owner can release control", c1.Release(ctx, lease.ID))
}

func runDispatchChecks(ctx context.Context, admin *client.Client, add func(string, error)) {
	turnouts, err := admin.Turnouts(ctx)
	if err != nil || len(turnouts) == 0 {
		if err == nil {
			err = errors.New("no turnout available")
		}
		add("dispatch scenario has a turnout", err)
	} else {
		add("dispatcher can command a turnout", admin.SetTurnout(ctx, turnouts[0].ID, "straight"))
	}
	routes, err := admin.Routes(ctx)
	if err != nil || len(routes) == 0 {
		if err == nil {
			err = errors.New("no route available")
		}
		add("dispatch scenario has a route", err)
		return
	}
	reserveErr := admin.ReserveRoute(ctx, routes[0].ID)
	var httpErr *client.HTTPError
	if errors.As(reserveErr, &httpErr) && httpErr.Problem != nil && httpErr.Problem.Code == "route_occupancy_unknown" {
		add("unknown occupancy safely blocks route reservation", expectHTTPError(reserveErr, http.StatusConflict, "conflict", "route_occupancy_unknown"))
		return
	}
	add("dispatcher can reserve a route", reserveErr)
	if reserveErr != nil {
		return
	}
	add("dispatcher can activate a reserved route", admin.ActivateRoute(ctx, routes[0].ID))
	add("dispatcher can release a route", admin.ReleaseRoute(ctx, routes[0].ID))
}

func runTurnoutChecks(ctx context.Context, dispatcher *client.Client, add func(string, error)) {
	turnouts, err := dispatcher.Turnouts(ctx)
	if err != nil {
		add("turnout fixtures can be listed", err)
		return
	}
	if len(turnouts) == 0 {
		add("turnout fixtures can be listed", errors.New("no turnout available"))
		return
	}
	add("turnout fixtures expose logical positions", validateTurnoutFixtures(turnouts))

	selected := turnouts[0]
	target := selected.Positions[0].ID
	for _, position := range selected.Positions {
		if position.ID != selected.ReportedPosition {
			target = position.ID
			break
		}
	}
	commandErr := dispatcher.SetTurnout(ctx, selected.ID, target)
	add("declared turnout position can be commanded", commandErr)
	if commandErr == nil {
		updated, listErr := dispatcher.Turnouts(ctx)
		if listErr == nil {
			listErr = requireTurnoutState(updated, selected.ID, target)
		}
		add("turnout state confirms the commanded position", listErr)
	}
	add("undeclared turnout position is rejected", expectHTTPError(
		dispatcher.SetTurnout(ctx, selected.ID, "__conformance_invalid_position__"),
		http.StatusBadRequest,
		"validation",
		"invalid_turnout_position",
	))

	for _, turnout := range turnouts {
		if turnout.Kind != model.TurnoutKindThreeWay {
			continue
		}
		var tripleErr error
		for _, position := range turnout.Positions {
			if err := dispatcher.SetTurnout(ctx, turnout.ID, position.ID); err != nil {
				tripleErr = fmt.Errorf("position %s: %w", position.ID, err)
				break
			}
		}
		add("three-way turnout accepts every declared position", tripleErr)
		break
	}
}

func validateTurnoutFixtures(turnouts []model.Turnout) error {
	for _, turnout := range turnouts {
		if len(turnout.Positions) == 0 {
			return fmt.Errorf("turnout %s has no declared logical position", turnout.ID)
		}
		if err := model.ValidateTurnout(turnout); err != nil {
			return fmt.Errorf("turnout %s: %w", turnout.ID, err)
		}
	}
	return nil
}

func requireTurnoutState(turnouts []model.Turnout, turnoutID, position string) error {
	for _, turnout := range turnouts {
		if turnout.ID != turnoutID {
			continue
		}
		if turnout.ReportedPosition != position || turnout.Pending || turnout.CommandStatus != model.TurnoutCommandSucceeded {
			return fmt.Errorf("turnout %s state is reported=%q pending=%v commandStatus=%q", turnoutID, turnout.ReportedPosition, turnout.Pending, turnout.CommandStatus)
		}
		return nil
	}
	return fmt.Errorf("turnout %s disappeared after command", turnoutID)
}

func runConfigurationChecks(ctx context.Context, admin *client.Client, rollingStockArchive, layoutArchive []byte, add func(string, error)) {
	runSignalProfileConfigurationChecks(ctx, admin, add)
	input := model.LocomotiveInput{Name: "Conformance temporary", DCCAddress: 9999, AddressKind: "long", SpeedSteps: 128}
	created, err := admin.CreateLocomotive(ctx, input)
	add("administrator can create a locomotive", err)
	if err == nil {
		_, getErr := admin.Locomotive(ctx, created.ID)
		add("administrator can read the created locomotive", getErr)
		input.Name = "Conformance temporary updated"
		_, updateErr := admin.UpdateLocomotive(ctx, created.ID, input)
		add("administrator can update a locomotive", updateErr)
		add("administrator can delete a locomotive", admin.DeleteLocomotive(ctx, created.ID))
	}
	if len(rollingStockArchive) > 0 {
		add("administrator can import rolling stock in merge mode", admin.ImportRollingStock(ctx, rollingStockArchive, false))
	}
	if len(layoutArchive) > 0 {
		add("administrator can import layout in merge mode", admin.ImportLayout(ctx, layoutArchive, false))
	}
}

func requireVersions(info client.SystemInfo, err error) error {
	if err != nil {
		return err
	}
	if info.APIVersion == "" || info.MinimumClientAPIVersion == "" || info.EventAPIVersion == "" || info.MinimumClientEventAPIVersion == "" {
		return fmt.Errorf("incomplete version information: %+v", info)
	}
	return nil
}

func expectHTTPError(err error, status int, category string, codes ...string) error {
	var httpErr *client.HTTPError
	if !errors.As(err, &httpErr) {
		return fmt.Errorf("expected HTTP %d error, got %v", status, err)
	}
	if httpErr.StatusCode != status {
		return fmt.Errorf("expected HTTP %d, got %d", status, httpErr.StatusCode)
	}
	if httpErr.Problem == nil || httpErr.Problem.Category != category || httpErr.Problem.Code == "" {
		return fmt.Errorf("expected category %q and stable code, got %+v", category, httpErr.Problem)
	}
	if len(codes) > 0 {
		matched := false
		for _, code := range codes {
			matched = matched || httpErr.Problem.Code == code
		}
		if !matched {
			return fmt.Errorf("expected one of codes %v, got %q", codes, httpErr.Problem.Code)
		}
	}
	return nil
}
