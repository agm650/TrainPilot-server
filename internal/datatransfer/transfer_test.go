package datatransfer_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/application"
	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/database"
	"github.com/agm650/TrainPilot-server/internal/datatransfer"
	transfersqlite "github.com/agm650/TrainPilot-server/internal/datatransfer/sqlite"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/instance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type fixture struct {
	config, path, hash string
	lease              model.ControlLease
	binding            model.DCCEXTurnoutBinding
}

func sourceFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "source.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	layout, err := db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	layout.TopologyNodes = []model.TopologyNode{{ID: "a", Kind: model.TopologyNodeBoundary}, {ID: "b", Kind: model.TopologyNodeBoundary}}
	layout.TrackSections = []model.TrackSection{{ID: "ab", Name: "AB", NodeAID: "a", NodeBID: "b"}}
	for i := range layout.Blocks {
		if layout.Blocks[i].ID == "block-a" {
			layout.Blocks[i].TrackSectionIDs = []string{"ab"}
		}
	}
	layout.SignalProfiles = []model.SignalProfile{model.SNCFBAL3Profile()}
	layout.SignalDecoderProfiles = []model.SignalDecoderProfile{model.ATtiny85TargetAProfile()}
	layout.Signals = []model.SignalDefinition{{ID: "s1", Name: "Signal", ProfileID: model.SignalProfileSNCFBAL3, Placement: model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"}, ProtectedBlockID: "block-a", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 100, AspectCodes: map[model.SignalAspectID]int{"S": 0, "A": 7, "VL": 16}}}}
	if err := db.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC()
	hash, err := auth.HashPassword("correct-horse-1", auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "operator", Username: "operator", Role: model.RoleAdministrator, Enabled: true, CreatedAt: stamp, UpdatedAt: stamp}
	if err := db.CreateUser(ctx, user, hash); err != nil {
		t.Fatal(err)
	}
	session := model.Session{ID: "session-history", UserID: user.ID, ClientID: "client", AccessHash: auth.HashToken("old-access"), RefreshHash: auth.HashToken("old-refresh"), AccessExpiry: stamp.Add(time.Hour), RefreshExpiry: stamp.Add(24 * time.Hour), CreatedAt: stamp, LastSeenAt: stamp}
	if err := db.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	lease := model.ControlLease{ID: "lease-history", LocomotiveID: "loco-bb26001", UserID: user.ID, SessionID: session.ID, State: model.LeaseActive, AcquiredAt: stamp, RenewedAt: stamp, ExpiresAt: stamp.Add(time.Minute)}
	if err := db.CreateLease(ctx, lease); err != nil {
		t.Fatal(err)
	}
	if err := db.BeginLeaseStop(ctx, lease, "released-before-transfer"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordLeaseStop(ctx, lease.ID, stamp); err != nil {
		t.Fatal(err)
	}
	if err := db.ReleaseLease(ctx, lease.ID, session.ID, "released-before-transfer"); err != nil {
		t.Fatal(err)
	}
	lease, err = db.GetLease(ctx, lease.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetTurnoutState(ctx, "turnout-1", "diverging"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE blocks SET occupied=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE routes SET state='active',reserved_by_session=?`, session.ID); err != nil {
		t.Fatal(err)
	}
	bindings, err := db.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(bindings) != 1 {
		t.Fatal(bindings, err)
	}
	if err := db.ConfirmDCCEXTurnoutDeclaration(ctx, bindings[0]); err != nil {
		t.Fatal(err)
	}
	bindings, err = db.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"audit-one", "audit-two"} {
		if err := db.AddAudit(ctx, store.AuditEvent{ID: id, OccurredAt: stamp, ActorType: "user", ActorID: user.ID, Action: "test", Details: map[string]any{"retained": true}}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Default()
	cfg.Database.Path = path
	cfg.SeedDemo = true
	cfg.Station.DCCEXTurnoutIdentity = "bench"
	cfgPath := filepath.Join(root, "config.json")
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return fixture{config: cfgPath, path: path, hash: hash, lease: lease, binding: bindings[0]}
}

func sourceHashes(t *testing.T, f fixture) map[string][32]byte {
	t.Helper()
	result := map[string][32]byte{}
	for _, path := range []string{f.config, f.path, f.path + "-wal", f.path + "-shm"} {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		result[path] = sha256.Sum256(data)
	}
	return result
}

func TestOfflineTransferPreservesHistoryRevokesAuthorityAndLeavesSourceUnchanged(t *testing.T) {
	f := sourceFixture(t)
	before := sourceHashes(t, f)
	root := t.TempDir()
	target := filepath.Join(root, "replacement")
	report, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, transfersqlite.Open)
	if err != nil || !report.SessionsRevoked || !report.RuntimeInvalidated || report.Tables["audit_events"] != 2 {
		t.Fatal(report, err)
	}
	for _, table := range []string{"signal_profiles", "signal_decoder_profiles", "signals", "topology_nodes", "track_sections", "occupancy_sensor_mappings"} {
		if report.Tables[table] == 0 {
			t.Fatal("configuration table not exercised", table)
		}
	}
	if !reflect.DeepEqual(before, sourceHashes(t, f)) {
		t.Fatal("source database/configuration was changed")
	}
	cfg, err := config.Load(filepath.Join(target, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SeedDemo || cfg.Station.DCCEXTurnoutIdentity != "bench" {
		t.Fatal("replacement configuration lost safety/identity", cfg.SeedDemo)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	user, err := db.GetUserByUsername(ctx, "operator")
	if err != nil || user.PasswordHash != f.hash || user.User.ID != "operator" {
		t.Fatal("account identity or hash changed", err)
	}
	lease, err := db.GetLease(ctx, f.lease.ID)
	if err != nil || !reflect.DeepEqual(lease, f.lease) {
		t.Fatal("released history changed", lease, err)
	}
	session, err := db.SessionByID(ctx, f.lease.SessionID)
	if err != nil || session.RevokedAt == nil {
		t.Fatal(session, err)
	}
	users := service.NewUserService(db, clock.Real{})
	authentication := service.NewAuthService(db, users, clock.Real{}, time.Minute, time.Hour)
	if _, _, err := authentication.Authenticate(ctx, "old-access"); err == nil {
		t.Fatal("copied session remained usable")
	}
	if _, err := users.Verify(ctx, "operator", "correct-horse-1"); err != nil {
		t.Fatal("password no longer verifies", err)
	}
	bindings, err := db.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil || !reflect.DeepEqual(bindings, []model.DCCEXTurnoutBinding{f.binding}) {
		t.Fatal("native provenance changed", bindings, err)
	}
	turnout, err := db.GetTurnout(ctx, "turnout-1")
	if err != nil || turnout.Pending || turnout.ReportedPosition != "" || turnout.DesiredPosition != "" || turnout.ReportedStatus != station.AccessoryReportUnknown || turnout.Quality != "" {
		t.Fatal("old turnout authority restored", turnout, err)
	}
	routes, err := db.ListRoutes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		if route.State != "idle" || route.ReservedBySession != "" {
			t.Fatal(route)
		}
	}
	if info, err := os.Stat(cfg.Database.Path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("sensitive destination permissions", info, err)
	}
	// Start the copied installation with a fresh simulator only, never hardware.
	sim := simulator.New()
	app, err := application.New(cfg, application.Dependencies{Store: db, Station: sim, Bus: events.New()})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, sourceHashes(t, f)) {
		t.Fatal("target restart touched source")
	}
}

func TestOfflineTransferDryRunAndExistingDestination(t *testing.T) {
	f := sourceFixture(t)
	before := sourceHashes(t, f)
	target := filepath.Join(t.TempDir(), "target")
	if report, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target, DryRun: true}, transfersqlite.Open); err != nil || !report.DryRun {
		t.Fatal(report, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("dry run published a target", err)
	}
	if !reflect.DeepEqual(before, sourceHashes(t, f)) {
		t.Fatal("dry run changed source")
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(target, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, transfersqlite.Open); err == nil {
		t.Fatal("nonempty destination overwritten")
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep" {
		t.Fatal(err)
	}
}

func TestOfflineTransferRefusesUnreleasedObligations(t *testing.T) {
	for _, state := range []string{"active", "stopping", "pending_off"} {
		t.Run(state, func(t *testing.T) {
			f := sourceFixture(t)
			db, err := store.Open(f.path)
			if err != nil {
				t.Fatal(err)
			}
			if state == "pending_off" {
				_, err = db.DB.ExecContext(context.Background(), `INSERT INTO lease_function_offs(lease_id,address,number) VALUES(?,2601,2)`, f.lease.ID)
			} else {
				lease := f.lease
				lease.ID = "unsafe"
				lease.State = model.LeaseState(state)
				err = db.CreateLease(context.Background(), lease)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			before := sourceHashes(t, f)
			target := filepath.Join(t.TempDir(), "target")
			if _, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, transfersqlite.Open); err == nil {
				t.Fatal("STOP/OFF obligation discarded")
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("unsafe target published", err)
			}
			if !reflect.DeepEqual(before, sourceHashes(t, f)) {
				t.Fatal("refusal changed source")
			}
		})
	}
}

type failingSource struct {
	datatransfer.Source
	cancel context.CancelFunc
	rows   int
}

func (s *failingSource) ReadTable(ctx context.Context, table datatransfer.Table, consume func([]any) error) error {
	return s.Source.ReadTable(ctx, table, func(row []any) error {
		s.rows++
		if s.rows == 3 {
			if s.cancel != nil {
				s.cancel()
				return ctx.Err()
			}
			return errors.New("injected interrupted copy")
		}
		return consume(row)
	})
}

type failingTarget struct {
	datatransfer.Repository
	cancel context.CancelFunc
}

func (r failingTarget) ApplySnapshot(ctx context.Context, source datatransfer.Source, m datatransfer.Manifest, now time.Time) error {
	return r.Repository.ApplySnapshot(ctx, &failingSource{Source: source, cancel: r.cancel}, m, now)
}

func TestOfflineTransferInterruptionCannotPublishPartialDestination(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "error", true: "cancel"}[cancelled], func(t *testing.T) {
			f := sourceFixture(t)
			before := sourceHashes(t, f)
			root := t.TempDir()
			target := filepath.Join(root, "target")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opens := 0
			open := func(cfg config.DatabaseConfig) (datatransfer.Repository, error) {
				r, err := transfersqlite.Open(cfg)
				if err != nil {
					return nil, err
				}
				opens++
				if opens == 2 {
					var stop context.CancelFunc
					if cancelled {
						stop = cancel
					}
					return failingTarget{Repository: r, cancel: stop}, nil
				}
				return r, nil
			}
			if _, err := datatransfer.Run(ctx, datatransfer.Options{ConfigPath: f.config, Destination: target}, open); err == nil {
				t.Fatal("interrupted copy accepted")
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("partial target published", err)
			}
			if stages, _ := filepath.Glob(filepath.Join(root, ".trainpilot-transfer-*")); len(stages) != 0 {
				t.Fatal("staging files leaked", stages)
			}
			if !reflect.DeepEqual(before, sourceHashes(t, f)) {
				t.Fatal("interruption changed source")
			}
		})
	}
}

func TestOfflineTransferMaintenanceLockAndBackupRollback(t *testing.T) {
	f := sourceFixture(t)
	target := filepath.Join(t.TempDir(), "target")
	release, err := instance.Lock(f.path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, transfersqlite.Open)
	release()
	if err == nil {
		t.Fatal("running source was accepted")
	}
	archive := filepath.Join(t.TempDir(), "before-transfer.tar.gz")
	if err := backup.Create(f.config, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, transfersqlite.Open); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "rollback")
	if err := backup.Restore(archive, restored); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(restored, "database.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	lease, err := db.GetLease(context.Background(), f.lease.ID)
	if err != nil || !reflect.DeepEqual(lease, f.lease) {
		t.Fatal("backup rollback lost history", err)
	}
	user, err := db.GetUserByUsername(context.Background(), "operator")
	if err != nil || user.PasswordHash != f.hash {
		t.Fatal("backup rollback lost credentials", err)
	}
}

type corruptingTarget struct {
	datatransfer.Repository
	path string
}

func (r corruptingTarget) ApplySnapshot(ctx context.Context, source datatransfer.Source, m datatransfer.Manifest, now time.Time) error {
	if err := r.Repository.ApplySnapshot(ctx, source, m, now); err != nil {
		return err
	}
	db, err := store.Open(r.path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.DB.ExecContext(ctx, `UPDATE audit_events SET details_json='{}' WHERE id='audit-one'`)
	return err
}

func TestOfflineTransferChecksContentsBeyondCountsAndKeys(t *testing.T) {
	f := sourceFixture(t)
	before := sourceHashes(t, f)
	target := filepath.Join(t.TempDir(), "target")
	opens := 0
	open := func(cfg config.DatabaseConfig) (datatransfer.Repository, error) {
		r, err := transfersqlite.Open(cfg)
		if err != nil {
			return nil, err
		}
		opens++
		if opens == 2 {
			return corruptingTarget{Repository: r, path: cfg.Path}, nil
		}
		return r, nil
	}
	if _, err := datatransfer.Run(context.Background(), datatransfer.Options{ConfigPath: f.config, Destination: target}, open); err == nil {
		t.Fatal("changed audit contents passed verification")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("unverified target published", err)
	}
	if !reflect.DeepEqual(before, sourceHashes(t, f)) {
		t.Fatal("verification failure changed source")
	}
}

func TestOfflineSnapshotKeepsSourceLockUntilConsumerFinishes(t *testing.T) {
	f := sourceFixture(t)
	before := sourceHashes(t, f)
	var snapshot string
	if err := backup.WithOfflineSnapshot(context.Background(), f.config, func(path string) error {
		snapshot = path
		if release, err := instance.Lock(f.path); err == nil {
			release()
			t.Fatal("snapshot callback lost source maintenance lock")
		}
		_, err := os.Stat(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(snapshot); !os.IsNotExist(err) {
		t.Fatal("sensitive temporary backup retained", err)
	}
	if !reflect.DeepEqual(before, sourceHashes(t, f)) {
		t.Fatal("snapshot changed source")
	}
}
