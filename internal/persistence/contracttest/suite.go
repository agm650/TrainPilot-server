// Package contracttest qualifies a backend through persistence intentions.
// It contains no SQL, driver handles, network setup or backend-specific skips.
package contracttest

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

type Repository interface {
	CreateUser(context.Context, model.User, string) error
	GetUserByUsername(context.Context, string) (persistence.UserAuth, error)
	CreateVerifiedSession(context.Context, model.Session, string) error
	SessionByID(context.Context, string) (model.Session, error)
	RotateSessionTokens(context.Context, model.Session, string, string, time.Time, time.Time, func() time.Time) error
	CreateLocomotive(context.Context, model.Locomotive) error
	GetLocomotive(context.Context, string) (model.Locomotive, error)
	CreateLease(context.Context, model.ControlLease) error
	GetLease(context.Context, string) (model.ControlLease, error)
	HeartbeatLease(context.Context, string, string, time.Time, time.Time) error
	BeginLeaseStop(context.Context, model.ControlLease, string) error
	RecordLeaseStop(context.Context, string, time.Time) error
	ReleaseLease(context.Context, string, string, string) error
	StoppingLeasesReady(context.Context, time.Time) ([]model.ControlLease, error)
	ImportLayoutVersion(context.Context, model.LayoutDefinition, bool, int) error
	ExportLayout(context.Context) (model.LayoutDefinition, error)
	SyncDCCEXTurnoutBindings(context.Context, string, []int) ([]model.DCCEXTurnoutBinding, error)
	ConfirmDCCEXTurnoutDeclaration(context.Context, model.DCCEXTurnoutBinding) error
	CheckReady(context.Context) error
}

type Fixture struct {
	Primary         Repository
	Independent     func(*testing.T) Repository
	ClosePrimary    func() error
	UncertainCommit func(context.Context) error
	CommittedEffect func(context.Context) (bool, error)
}
type Factory func(*testing.T) Fixture

func seed(t *testing.T, db Repository) (model.User, model.Session, model.ControlLease) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 100, time.FixedZone("offset", 3600))
	user := model.User{ID: "u", Username: " Alice ", DisplayName: "Alice", Role: model.RoleDriver, Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := db.CreateUser(ctx, user, "test-hash"); err != nil {
		t.Fatal(err)
	}
	session := model.Session{ID: "session", UserID: user.ID, ClientID: "client", AccessHash: "access", RefreshHash: "refresh", AccessExpiry: now.Add(time.Hour), RefreshExpiry: now.Add(24 * time.Hour), CreatedAt: now, LastSeenAt: now}
	if err := db.CreateVerifiedSession(ctx, session, "test-hash"); err != nil {
		t.Fatal(err)
	}
	loco := model.Locomotive{ID: "loco", Name: "Locomotive", DCCAddress: 3, AddressKind: "short", SpeedSteps: 128}
	if err := db.CreateLocomotive(ctx, loco); err != nil {
		t.Fatal(err)
	}
	lease := model.ControlLease{ID: "lease", LocomotiveID: loco.ID, UserID: user.ID, SessionID: session.ID, State: model.LeaseActive, AcquiredAt: now, RenewedAt: now, ExpiresAt: now.Add(time.Minute)}
	return user, session, lease
}

func Run(t *testing.T, newFixture Factory) {
	t.Run("session_rotation_has_one_winner_across_connections", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		_, session, _ := seed(t, f.Primary)
		second := f.Independent(t)
		start := make(chan struct{})
		results := make(chan error, 2)
		for i, db := range []Repository{f.Primary, second} {
			go func() {
				<-start
				suffix := strconv.Itoa(i)
				results <- db.RotateSessionTokens(ctx, session, "access-"+suffix, "refresh-"+suffix, session.AccessExpiry, session.RefreshExpiry, func() time.Time { return session.CreatedAt })
			}()
		}
		close(start)
		success := 0
		for range 2 {
			err := <-results
			if err == nil {
				success++
			} else if !errors.Is(err, faults.ErrNotFound) {
				t.Fatal(err)
			}
		}
		if success != 1 {
			t.Fatal("refresh consumed more than once", success)
		}
		stored, err := second.SessionByID(ctx, session.ID)
		if err != nil || stored.AccessHash == session.AccessHash || stored.RefreshHash == session.RefreshHash {
			t.Fatal(stored, err)
		}
	})
	t.Run("names_dates_nullables_and_missing", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		user, session, lease := seed(t, f.Primary)
		found, err := f.Primary.GetUserByUsername(ctx, "aLiCe")
		if err != nil || found.User.ID != user.ID || found.User.Username != "Alice" || found.User.LastLoginAt != nil {
			t.Fatal(found, err)
		}
		user.ID = "duplicate"
		user.Username = "alice"
		if err := f.Primary.CreateUser(ctx, user, "other-hash"); !errors.Is(err, faults.ErrConflict) {
			t.Fatal(err)
		}
		stored, err := f.Primary.SessionByID(ctx, session.ID)
		if err != nil || !stored.AccessExpiry.Equal(session.AccessExpiry) || stored.RevokedAt != nil {
			t.Fatal(stored, err)
		}
		if err := f.Primary.CreateLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
		got, err := f.Primary.GetLease(ctx, lease.ID)
		if err != nil || !got.ExpiresAt.Equal(lease.ExpiresAt) || got.ReleaseAfter != nil {
			t.Fatal(got, err)
		}
		if _, err := f.Primary.GetLocomotive(ctx, "missing"); !errors.Is(err, faults.ErrNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("independent_connections_exclusive_leases_and_grace", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		_, _, lease := seed(t, f.Primary)
		second := f.Independent(t)
		start := make(chan struct{})
		results := make(chan error, 2)
		for i, db := range []Repository{f.Primary, second} {
			candidate := lease
			if i == 1 {
				candidate.ID = "contender"
			}
			go func() { <-start; results <- db.CreateLease(ctx, candidate) }()
		}
		close(start)
		var winner string
		success := 0
		for range 2 {
			err := <-results
			if err == nil {
				success++
			} else if !errors.Is(err, faults.ErrConflict) {
				t.Fatal(err)
			}
		}
		if success != 1 {
			t.Fatal("exclusive lease admitted twice", success)
		}
		for _, id := range []string{"lease", "contender"} {
			if _, err := f.Primary.GetLease(ctx, id); err == nil {
				winner = id
			}
		}
		lease.ID = winner
		if err := f.Primary.BeginLeaseStop(ctx, lease, "test"); err != nil {
			t.Fatal(err)
		}
		competitor := lease
		competitor.ID = "third"
		competitor.State = model.LeaseActive
		if err := second.CreateLease(ctx, competitor); !errors.Is(err, faults.ErrConflict) {
			t.Fatal("stopping lease lost exclusion", err)
		}
		if err := second.HeartbeatLease(ctx, winner, lease.SessionID, lease.ExpiresAt, lease.ExpiresAt.Add(time.Hour)); !errors.Is(err, faults.ErrNotFound) {
			t.Fatal("stopping lease revived", err)
		}
		deadline := lease.ExpiresAt.Add(time.Nanosecond)
		if err := f.Primary.RecordLeaseStop(ctx, winner, deadline); err != nil {
			t.Fatal(err)
		}
		for _, offset := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
			ready, err := second.StoppingLeasesReady(ctx, deadline.Add(offset))
			if err != nil || (len(ready) == 1) != (offset >= 0) {
				t.Fatal("grace boundary", ready, err)
			}
		}
		if err := f.Primary.ReleaseLease(ctx, winner, lease.SessionID, "test"); err != nil {
			t.Fatal(err)
		}
		if err := second.CreateLease(ctx, competitor); err != nil {
			t.Fatal("released history still excludes new lease", err)
		}
	})
	t.Run("foreign_keys_and_cancelled_import_are_atomic", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		before, err := f.Primary.ExportLayout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		invalid := model.LayoutDefinition{FeedbackMappings: []model.FeedbackMapping{{Provider: "external", Address: 1, BlockID: "missing"}}}
		if err := f.Primary.ImportLayoutVersion(ctx, invalid, false, 16); !errors.Is(err, faults.ErrConstraint) {
			t.Fatal(err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := f.Primary.ImportLayoutVersion(cancelled, topologyfixture.Simple(), true, 16); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		after, err := f.Primary.ExportLayout(ctx)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatal("failed unit changed persistent state", err)
		}
	})
	t.Run("bindings_are_stable_across_independent_transactions", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		if err := f.Primary.ImportLayoutVersion(ctx, topologyfixture.Simple(), true, 16); err != nil {
			t.Fatal(err)
		}
		second := f.Independent(t)
		start := make(chan struct{})
		results := make(chan []model.DCCEXTurnoutBinding, 2)
		errs := make(chan error, 2)
		for _, db := range []Repository{f.Primary, second} {
			go func() {
				<-start
				bindings, err := db.SyncDCCEXTurnoutBindings(ctx, "station", []int{1, 2})
				results <- bindings
				errs <- err
			}()
		}
		close(start)
		first, next := <-results, <-results
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if len(first) != 1 || !reflect.DeepEqual(first, next) || first[0].ObjectID != 3 {
			t.Fatal(first, next)
		}
	})
	t.Run("uncertain_commit_is_not_reported_as_rollback", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		if f.UncertainCommit == nil || f.CommittedEffect == nil {
			t.Fatal("backend requires a real uncertain-outcome fault fixture")
		}
		if err := f.UncertainCommit(ctx); !errors.Is(err, faults.ErrTransactionUncertain) {
			t.Fatal("outcome incorrectly treated as certain", err)
		}
		committed, err := f.CommittedEffect(ctx)
		if err != nil || !committed {
			t.Fatal("fault did not exercise committed-but-uncertain outcome", err)
		}
		if err := f.Primary.CheckReady(ctx); err != nil {
			t.Fatal("discard/replacement did not recover", err)
		}
	})
	t.Run("retired_binding_does_not_exclude_a_new_active_owner", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("old", "Old", 10, "straight", "")}}
		if err := f.Primary.ImportLayoutVersion(ctx, layout, true, 16); err != nil {
			t.Fatal(err)
		}
		old, err := f.Primary.SyncDCCEXTurnoutBindings(ctx, "station", nil)
		if err != nil || len(old) != 1 {
			t.Fatal(old, err)
		}
		layout.Turnouts[0].ID = "new"
		if err := f.Primary.ImportLayoutVersion(ctx, layout, true, 16); err != nil {
			t.Fatal(err)
		}
		current, err := f.Independent(t).SyncDCCEXTurnoutBindings(ctx, "station", nil)
		if err != nil || len(current) != 1 || current[0].TurnoutID != "new" || current[0].ObjectID == old[0].ObjectID {
			t.Fatal("retired provenance reused or active ownership duplicated", current, err)
		}
		if err := f.Primary.ConfirmDCCEXTurnoutDeclaration(ctx, old[0]); !errors.Is(err, faults.ErrConflict) {
			t.Fatal("retired binding confirmed", err)
		}
	})
	t.Run("closed_backend_is_unavailable", func(t *testing.T) {
		f := newFixture(t)
		if err := f.ClosePrimary(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Primary.GetLocomotive(context.Background(), "missing"); !errors.Is(err, faults.ErrUnavailable) {
			t.Fatal(err)
		}
	})
}
