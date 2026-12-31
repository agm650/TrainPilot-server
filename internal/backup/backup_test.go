package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/instance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestUnknownBackendIsRejectedBeforeBackupOrRestoreOpensDatabase(t *testing.T) {
	root := t.TempDir()
	configBytes := []byte(`{"database":{"backend":"postgresql","path":"` + filepath.Join(root, "must-not-exist.db") + `"}}`)
	cfg := filepath.Join(root, "config.json")
	if err := os.WriteFile(cfg, configBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Create(cfg, filepath.Join(root, "backup.tar.gz")); err == nil || !strings.Contains(err.Error(), "database.backend") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "must-not-exist.db.lock")); !os.IsNotExist(err) {
		t.Fatal("unknown backend acquired a SQLite lock", err)
	}
	files := map[string][]byte{"config.json": configBytes, "database.db": []byte("not a SQLite database")}
	manifest := Manifest{Format: 1, Files: map[string]File{}}
	for name, data := range files {
		sum := sha256.Sum256(data)
		manifest.Files[name] = File{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files["manifest.json"] = data
	path := filepath.Join(root, "unsupported.tar.gz")
	output, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(output)
	writer := tar.NewWriter(z)
	for name, data := range files {
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(writer.Close(), z.Close(), output.Close()); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "restore")
	if err := Restore(path, destination); err == nil || !strings.Contains(err.Error(), "database.backend") {
		t.Fatal("restore inspected SQLite before selecting backend", err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("partial restore retained", err)
	}
}

func fixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "source.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SeedDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	layout, err := db.ExportLayout(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	layout.Turnouts[0].InitializationSequence = []model.TurnoutInitializationStep{{EndpointID: layout.Turnouts[0].Endpoints[0].ID, Position: station.AccessoryPosition1}}
	layout.SignalProfiles = []model.SignalProfile{model.SNCFBAL3Profile()}
	layout.SignalDecoderProfiles = []model.SignalDecoderProfile{model.ATtiny85TargetAProfile()}
	if err := db.ImportLayout(context.Background(), layout, true); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateUser(context.Background(), model.User{ID: "backup-user", Username: "operator", Role: model.RoleAdministrator, Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}, "test-hash"); err != nil {
		t.Fatal(err)
	}
	bindings, err := db.SyncDCCEXTurnoutBindings(context.Background(), "bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if err := db.ConfirmDCCEXTurnoutDeclaration(context.Background(), b); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "config.json")
	data, _ := json.Marshal(map[string]any{"database": map[string]string{"path": path}, "station": map[string]string{"driver": "dccex", "address": "127.0.0.1", "dccexTurnoutMode": "declared", "dccexTurnoutIdentity": "bench"}})
	if err := os.WriteFile(cfg, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func TestOfflineBackupRestoresLocalBindingsWithoutOverwriting(t *testing.T) {
	cfg, source := fixture(t)
	output := filepath.Join(t.TempDir(), "backup.tar.gz")
	unlock, err := instance.Lock(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := Create(cfg, output); err == nil {
		t.Fatal("running instance was backed up")
	}
	unlock()
	if err := Create(cfg, output); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := Create(cfg, output); err == nil {
		t.Fatal("backup overwritten")
	}
	unchanged, _ := os.ReadFile(output)
	if !bytes.Equal(unchanged, original) {
		t.Fatal("backup changed after refused overwrite")
	}
	destination := filepath.Join(t.TempDir(), "restored")
	if err := Restore(output, destination); err != nil {
		t.Fatal(err)
	}
	restored, err := config.Load(filepath.Join(destination, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if restored.Database.Path != filepath.Join(destination, "database.db") || restored.Station.DCCEXTurnoutIdentity != "bench" {
		t.Fatal(restored)
	}
	db, err := store.Open(restored.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bindings, err := db.ListDCCEXTurnoutBindings(context.Background(), "bench")
	if err != nil || len(bindings) == 0 || bindings[0].CreatedAddress == 0 {
		t.Fatal(bindings, err)
	}
	user, err := db.GetUserByUsername(context.Background(), "operator")
	if err != nil || user.PasswordHash != "test-hash" {
		t.Fatal(user, err)
	}
	layout, err := db.ExportLayout(context.Background())
	if err != nil || len(layout.SignalProfiles) != 1 || len(layout.SignalDecoderProfiles) != 1 || len(layout.Turnouts[0].InitializationSequence) != 1 {
		t.Fatal(layout, err)
	}
	if err := Restore(output, destination); err == nil {
		t.Fatal("existing restored data overwritten")
	}
	mode, err := os.Stat(output)
	if err != nil || mode.Mode().Perm() != 0o600 {
		t.Fatal(mode, err)
	}
}

func TestRestoredExperimentalSchemaIsRejectedWithoutDataLoss(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "legacy.db")
	db, err := sqlite.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(context.Background(), `CREATE TABLE locomotives (id TEXT PRIMARY KEY,name TEXT NOT NULL,dcc_address INTEGER NOT NULL UNIQUE,address_kind TEXT NOT NULL DEFAULT 'short',speed_steps INTEGER NOT NULL DEFAULT 128,manufacturer TEXT NOT NULL DEFAULT '',model TEXT NOT NULL DEFAULT '')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `INSERT INTO locomotives(id,name,dcc_address) VALUES('old','Legacy',3)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	cfg := filepath.Join(root, "config.json")
	data, _ := json.Marshal(map[string]any{"database": map[string]string{"path": source}})
	os.WriteFile(cfg, data, 0o600)
	archive := filepath.Join(root, "legacy.tar.gz")
	if err := Create(cfg, archive); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "restored")
	if err := Restore(archive, destination); err != nil {
		t.Fatal(err)
	}
	_, err = store.Open(filepath.Join(destination, "database.db"))
	if !errors.Is(err, store.ErrUnsupportedSchema) {
		t.Fatalf("experimental schema accepted: %v", err)
	}
	raw, err := sqlite.Open(filepath.Join(destination, "database.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := raw.QueryRowContext(context.Background(), "SELECT name FROM locomotives WHERE id='old'").Scan(&name); err != nil || name != "Legacy" {
		t.Fatalf("restored data changed: name=%s err=%v", name, err)
	}
}

func TestOfflineBackupRestoresAndAdoptsUnversionedApplication120(t *testing.T) {
	cfg, source := fixture(t)
	ctx := context.Background()
	raw, err := sqlite.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	// fixture creates the current schema. Rebuild the actual historical v1
	// shape before removing its version marker; a v2 schema with user_version=0
	// must remain rejected as an unrecognized baseline.
	for _, name := range []string{"idx_leases_session", "idx_routes_session", "idx_audit_actor", "idx_audit_target", "idx_audit_retention", "idx_lease_retention", "idx_session_revoked_retention", "idx_session_expiry_retention"} {
		if _, err := raw.ExecContext(ctx, "DROP INDEX "+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.ExecContext(ctx, "ALTER TABLE control_leases DROP COLUMN released_at"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "baseline.tar.gz")
	if err := Create(cfg, archive); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "restored")
	if err := Restore(archive, destination); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Open(filepath.Join(destination, "database.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var version int
	if err := restored.DB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != store.SQLiteSchemaVersion {
		t.Fatalf("version=%d err=%v", version, err)
	}
	bindings, err := restored.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil || len(bindings) == 0 || bindings[0].CreatedAddress == 0 {
		t.Fatalf("bindings=%+v err=%v", bindings, err)
	}
	user, err := restored.GetUserByUsername(ctx, "operator")
	if err != nil || user.PasswordHash != "test-hash" {
		t.Fatal("user was not preserved", err)
	}
	// Adoption changes only the restored copy. The offline source stays at zero.
	raw, err = sqlite.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if err := raw.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("source version=%d err=%v", version, err)
	}
}

func TestRestoreRejectsUnsafeMembersAndCleansDestination(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "unsafe.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	tarball := tar.NewWriter(z)
	payload := []byte("bad")
	if err := tarball.WriteHeader(&tar.Header{Name: "../escaped", Size: int64(len(payload)), Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	tarball.Write(payload)
	tarball.Close()
	z.Close()
	f.Close()
	destination := filepath.Join(root, "restored")
	if err := Restore(archive, destination); err == nil {
		t.Fatal("path traversal accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "escaped")); !os.IsNotExist(err) {
		t.Fatal("unsafe output created")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("failed restore left a partial directory")
	}
}

func TestRestoreRejectsModifiedDatabaseChecksum(t *testing.T) {
	cfg, _ := fixture(t)
	root := t.TempDir()
	original := filepath.Join(root, "good.tar.gz")
	if err := Create(cfg, original); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(original)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	z, err := gzip.NewReader(input)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	reader := tar.NewReader(z)
	corrupt := filepath.Join(root, "corrupt.tar.gz")
	output, err := os.Create(corrupt)
	if err != nil {
		t.Fatal(err)
	}
	compressed := gzip.NewWriter(output)
	writer := tar.NewWriter(compressed)
	for {
		h, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "database.db" {
			data[0] ^= 1
		}
		if err := writer.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writer.Close()
	compressed.Close()
	output.Close()
	destination := filepath.Join(root, "restore")
	if err := Restore(corrupt, destination); err == nil {
		t.Fatal("modified database accepted")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("partial restore retained", err)
	}
}
