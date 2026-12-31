package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
	"github.com/agm650/TrainPilot-server/internal/transfer"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Captured before REF-009. This freezes distinct resolution priorities as well
// as detail redaction, including joins whose status and code use different rules.
func TestErrorMappingHistoricalContract(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"station.ErrOffline", station.ErrOffline},
		{"station.ErrUnsupported", station.ErrUnsupported},
		{"service.ErrEmergencyStopActive", service.ErrEmergencyStopActive},
		{"service.ErrTrackPowerOff", service.ErrTrackPowerOff},
		{"service.ErrTrackPowerUnknown", service.ErrTrackPowerUnknown},
		{"service.ErrSafetyPreempted", service.ErrSafetyPreempted},
		{"service.ErrLeaseNotOwned", service.ErrLeaseNotOwned},
		{"service.ErrLeaseNotActive", service.ErrLeaseNotActive},
		{"service.ErrLeaseOwnedByOtherUser", service.ErrLeaseOwnedByOtherUser},
		{"service.ErrLeaseTakeoverConflict", service.ErrLeaseTakeoverConflict},
		{"service.ErrPermissionDenied", service.ErrPermissionDenied},
		{"service.ErrRouteOccupied", service.ErrRouteOccupied},
		{"service.ErrRouteOccupancyUnknown", service.ErrRouteOccupancyUnknown},
		{"service.ErrRouteConflict", service.ErrRouteConflict},
		{"service.ErrValidation", service.ErrValidation},
		{"service.ErrTurnoutConfirmationTimeout", service.ErrTurnoutConfirmationTimeout},
		{"service.ErrInvalidTurnoutPosition", service.ErrInvalidTurnoutPosition},
		{"service.ErrTurnoutBusy", service.ErrTurnoutBusy},
		{"store.ErrTurnoutConfigurationPending", store.ErrTurnoutConfigurationPending},
		{"store.ErrAccessoryAddressConflict", store.ErrAccessoryAddressConflict},
		{"service.ErrTurnoutTransitionFailed", service.ErrTurnoutTransitionFailed},
		{"service.ErrUnsafeTurnoutTransition", service.ErrUnsafeTurnoutTransition},
		{"service.ErrSignalUnavailable", service.ErrSignalUnavailable},
		{"service.ErrSignalUnsafe", service.ErrSignalUnsafe},
		{"service.ErrSignalBusy", service.ErrSignalBusy},
		{"service.ErrSignalMode", service.ErrSignalMode},
		{"service.ErrSignalAutomaticUnavailable", service.ErrSignalAutomaticUnavailable},
		{"model.ErrInvalidSignalLayout", model.ErrInvalidSignalLayout},
		{"store.ErrSignalAnchorUpgradeRequired", store.ErrSignalAnchorUpgradeRequired},
		{"transfer.ErrInvalidArchive", transfer.ErrInvalidArchive},
		{"station.ErrAccessoryInitializationRequired", station.ErrAccessoryInitializationRequired},
		{"store.ErrNotFound", store.ErrNotFound},
		{"service.ErrStorageUnavailable", service.ErrStorageUnavailable},
		{"service.ErrAccessTokenExpired", service.ErrAccessTokenExpired},
		{"station.ErrInvalidExtendedAccessoryAddress", station.ErrInvalidExtendedAccessoryAddress},
		{"station.ErrInvalidExtendedAccessoryAspect", station.ErrInvalidExtendedAccessoryAspect},
		{"store.ErrConflict", store.ErrConflict},
		{"model.ErrInvalidSignal", model.ErrInvalidSignal},
		{"model.ErrInvalidSignalProfile", model.ErrInvalidSignalProfile},
		{"model.ErrInvalidLayoutPresentation", model.ErrInvalidLayoutPresentation},
		{"service.ErrOccupancySequenceStale", service.ErrOccupancySequenceStale},
		{"service.ErrOccupancySequenceConflict", service.ErrOccupancySequenceConflict},
		{"model.ErrInvalidOccupancy", model.ErrInvalidOccupancy},
		{"context.Canceled", context.Canceled},
		{"context.DeadlineExceeded", context.DeadlineExceeded},
		{"service.ErrRefreshTokenExpired", service.ErrRefreshTokenExpired},
		{"unknown", errors.New("SQL private diagnostic")},
		{"user_disabled", errors.New("user disabled")},
		{"invalid_credentials", errors.New("invalid credentials")},
	}
	base := append([]struct {
		name string
		err  error
	}{}, cases...)
	for _, c := range base {
		cases = append(cases, struct {
			name string
			err  error
		}{"wrapped/" + c.name, fmt.Errorf("command: %w", c.err)})
	}
	for _, pair := range [][2]error{
		{store.ErrNotFound, station.ErrOffline}, {service.ErrValidation, station.ErrOffline},
		{service.ErrTurnoutBusy, service.ErrTurnoutConfirmationTimeout}, {service.ErrPermissionDenied, service.ErrRouteOccupied},
		{station.ErrAccessoryInitializationRequired, store.ErrNotFound}, {service.ErrStorageUnavailable, service.ErrValidation},
		{service.ErrSignalUnsafe, station.ErrOffline}, {service.ErrSignalUnavailable, service.ErrPermissionDenied},
		{service.ErrOccupancySequenceStale, service.ErrOccupancySequenceConflict}, {model.ErrInvalidOccupancy, store.ErrNotFound},
		{service.ErrRefreshTokenExpired, service.ErrStorageUnavailable}, {service.ErrAccessTokenExpired, service.ErrStorageUnavailable},
	} {
		for _, p := range [][2]error{pair, {pair[1], pair[0]}} {
			cases = append(cases, struct {
				name string
				err  error
			}{"joined/" + p[0].Error() + "/" + p[1].Error(), errors.Join(p[0], p[1])})
		}
	}
	writers := []struct {
		name  string
		write func(http.ResponseWriter, error)
	}{
		{"operation", func(w http.ResponseWriter, e error) { writeOperationProblem(w, e, "operation_failed") }},
		{"turnout", writeTurnoutProblem}, {"occupancy", writeOccupancyProblem}, {"simulator", writeSimulatorScenarioProblem},
	}
	type response struct {
		Status      int
		ContentType string
		Problem     problem
	}
	type row struct {
		Case      string
		Responses map[string]response
	}
	var got []row
	for _, c := range cases {
		entry := row{Case: c.name, Responses: map[string]response{}}
		for _, writer := range writers {
			recorder := httptest.NewRecorder()
			writer.write(recorder, c.err)
			var p problem
			if err := json.Unmarshal(recorder.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			entry.Responses[writer.name] = response{recorder.Code, recorder.Header().Get("Content-Type"), p}
		}
		got = append(got, entry)
	}
	path := "testdata/error-mapping-ref009.jsonl"
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var want []row
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var entry row
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		want = append(want, entry)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("cases %d != %d", len(got), len(want))
	}
	for i := range got {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("%s\ngot: %+v\nwant: %+v", got[i].Case, got[i].Responses, want[i].Responses)
		}
	}
}

func TestAuthenticationMappingPreservesRedactionAndPriorities(t *testing.T) {
	for _, tc := range []struct {
		operation    authenticationOperation
		err          error
		status       int
		code, detail string
	}{
		{authenticationLogin, errors.New("user disabled"), 401, "invalid_credentials", "authentication failed"},
		{authenticationLogin, errors.New("invalid credentials"), 401, "invalid_credentials", "authentication failed"},
		{authenticationLogin, errors.New("SQL private diagnostic"), 401, "invalid_credentials", "authentication failed"},
		{authenticationRefresh, service.ErrInvalidRefreshToken, 401, "invalid_refresh_token", "refresh token is invalid"},
		{authenticationRefresh, fmt.Errorf("rotation: %w", service.ErrRefreshTokenExpired), 401, "expired_refresh_token", "refresh token expired"},
		{authenticationRefresh, errors.Join(service.ErrStorageUnavailable, service.ErrRefreshTokenExpired), 401, "expired_refresh_token", "refresh token expired"},
		{authenticationRefresh, errors.New("SQL private diagnostic"), 401, "invalid_refresh_token", "refresh token is invalid"},
		{authenticationBearer, service.ErrInvalidAccessToken, 401, "invalid_token", "authentication failed"},
		{authenticationBearer, fmt.Errorf("lookup: %w", service.ErrAccessTokenExpired), 401, "expired_token", "access token expired"},
		{authenticationBearer, errors.Join(service.ErrAccessTokenExpired, service.ErrStorageUnavailable), 503, "internal_error", "internal server error"},
		{authenticationBearer, errors.Join(service.ErrStorageUnavailable, service.ErrAccessTokenExpired), 503, "internal_error", "internal server error"},
	} {
		recorder := httptest.NewRecorder()
		writeAuthenticationProblem(recorder, tc.err, tc.operation)
		var got problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != tc.status || got.Status != tc.status || got.Code != tc.code || got.Detail != tc.detail {
			t.Errorf("operation=%d error=%v: %+v", tc.operation, tc.err, got)
		}
	}
}

func TestLoginPlainVerificationErrorsHaveSamePublicResponse(t *testing.T) {
	fixture := newDetailedHTTPFixture(t)
	for _, disabled := range []bool{false, true} {
		password := "incorrect-password"
		if disabled {
			if err := fixture.db.SetUserEnabled(context.Background(), "driver", false, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			password = "correct-horse-1"
		}
		recorder := httptest.NewRecorder()
		body := `{"username":"driver","password":"` + password + `","clientId":"verification-test"}`
		fixture.api.Handler().ServeHTTP(recorder, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(body)))
		var got problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != 401 || got.Code != "invalid_credentials" || got.Detail != "authentication failed" {
			t.Fatal(got)
		}
	}
}
