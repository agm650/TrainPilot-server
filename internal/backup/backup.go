// Package backup creates checksummed snapshots without starting hardware.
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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/database"
	"github.com/agm650/TrainPilot-server/internal/instance"
)

type File struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Format    int             `json:"format"`
	CreatedAt time.Time       `json:"createdAt"`
	Build     buildinfo.Info  `json:"build"`
	Files     map[string]File `json:"files"`
}

const MaxRestoreBytes int64 = 8 << 30

var allowed = map[string]bool{"database.db": true, "database.db-wal": true, "database.db-shm": true, "config.json": true, "tls.crt": true, "tls.key": true, "manifest.json": true}

func Create(configPath, output string) (err error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if cfg.Database.Path == ":memory:" {
		return errors.New("a backup requires a disk database")
	}
	if err := database.Validate(cfg.Database); err != nil {
		return err
	}
	release, err := instance.Lock(cfg.Database.Path)
	if err != nil {
		return err
	}
	defer release()
	return createLocked(context.Background(), cfg, configPath, output)
}

func createLocked(ctx context.Context, cfg config.Config, configPath, output string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	files := map[string]string{"database.db": cfg.Database.Path}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, e := os.Stat(cfg.Database.Path + suffix); e == nil {
			files["database.db"+suffix] = cfg.Database.Path + suffix
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	if cfg.HTTP.TLSCert != "" {
		files["tls.crt"] = cfg.HTTP.TLSCert
	}
	if cfg.HTTP.TLSKey != "" {
		files["tls.key"] = cfg.HTTP.TLSKey
	}
	return writeSnapshotArchive(ctx, cfg, configBytes, files, output)
}

func writeSnapshotArchive(ctx context.Context, cfg config.Config, configBytes []byte, files map[string]string, output string) (err error) {
	temp, err := os.CreateTemp(filepath.Dir(output), ".dccd-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	zipped := gzip.NewWriter(temp)
	archive := tar.NewWriter(zipped)
	manifest := Manifest{Format: 1, CreatedAt: time.Now().UTC(), Build: buildinfo.Current(), Files: map[string]File{}}
	add := func(name string, reader io.Reader, size int64) error {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.CopyN(io.MultiWriter(archive, hash), contextReader{ctx: ctx, reader: reader}, size)
		if err != nil {
			return err
		}
		manifest.Files[name] = File{Size: n, SHA256: hex.EncodeToString(hash.Sum(nil))}
		return nil
	}
	for name, path := range files {
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		info, e := f.Stat()
		if e != nil {
			f.Close()
			return e
		}
		if !info.Mode().IsRegular() {
			f.Close()
			return fmt.Errorf("not a regular source file: %s", path)
		}
		e = add(name, f, info.Size())
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if err := add("config.json", bytes.NewReader(configBytes), int64(len(configBytes))); err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := archive.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := archive.Write(data); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := zipped.Close(); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	// A hard link in the output directory publishes atomically without overwriting.
	if err := os.Link(temp.Name(), output); err != nil {
		return err
	}
	return nil
}

// WithOfflineSnapshot retains the source maintenance lock for the entire use
// of the existing backup artifact. It never opens or changes source SQLite.
func WithOfflineSnapshot(ctx context.Context, configPath string, use func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if cfg.Database.Path == ":memory:" {
		return errors.New("an offline snapshot requires a disk database")
	}
	if err := database.Validate(cfg.Database); err != nil {
		return err
	}
	release, err := instance.Lock(cfg.Database.Path)
	if err != nil {
		return err
	}
	defer release()
	dir, err := os.MkdirTemp("", "trainpilot-offline-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "source.tar.gz")
	if err := createLocked(ctx, cfg, configPath, path); err != nil {
		return err
	}
	return use(path)
}

// Restore refuses any existing destination. Its configuration uses isolated
// local paths; the operator must explicitly apply it to the original installation.
func Restore(input, destination string) error {
	return RestoreContext(context.Background(), input, destination)
}

func RestoreContext(ctx context.Context, input, destination string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	if err := os.Mkdir(destination, 0o700); err != nil {
		return fmt.Errorf("destination must not exist: %w", err)
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(destination)
		}
	}()
	source, err := os.Open(input)
	if err != nil {
		return err
	}
	defer source.Close()
	zipped, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	defer zipped.Close()
	archive := tar.NewReader(zipped)
	actual := map[string]File{}
	var manifest Manifest
	var configBytes []byte
	var total int64
	for {
		header, e := archive.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if !allowed[header.Name] || header.Typeflag != tar.TypeReg || header.Size < 0 || header.Size > MaxRestoreBytes-total {
			return errors.New("invalid or oversized backup member")
		}
		if _, seen := actual[header.Name]; seen {
			return errors.New("duplicate backup member")
		}
		total += header.Size
		if (header.Name == "manifest.json" || header.Name == "config.json") && header.Size > 4<<20 {
			return errors.New("oversized backup metadata")
		}
		hash := sha256.New()
		f, e := os.OpenFile(filepath.Join(destination, header.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if e != nil {
			return e
		}
		n, e := io.Copy(io.MultiWriter(f, hash), contextReader{ctx: ctx, reader: archive})
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		actual[header.Name] = File{Size: n, SHA256: hex.EncodeToString(hash.Sum(nil))}
	}
	// Reading through gzip EOF verifies its CRC, including the trailer.
	trailing, err := io.ReadAll(io.LimitReader(contextReader{ctx: ctx, reader: zipped}, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(trailing) > 1<<20 || len(bytes.Trim(trailing, "\x00")) != 0 {
		return errors.New("unexpected data after backup archive")
	}
	data, err := os.ReadFile(filepath.Join(destination, "manifest.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	delete(actual, "manifest.json")
	if manifest.Format != 1 || len(actual) != len(manifest.Files) {
		return errors.New("invalid backup manifest")
	}
	for name, file := range actual {
		if expected, ok := manifest.Files[name]; !ok || file != expected {
			return fmt.Errorf("checksum mismatch: %s", name)
		}
	}
	if _, ok := actual["database.db"]; !ok {
		return errors.New("backup has no database")
	}
	configBytes, err = os.ReadFile(filepath.Join(destination, "config.json"))
	if err != nil {
		return err
	}
	if _, err := config.Load(filepath.Join(destination, "config.json")); err != nil {
		return err
	}
	if err := checkSQLiteSnapshot(ctx, filepath.Join(destination, "database.db")); err != nil {
		return err
	}
	var values map[string]any
	if err := json.Unmarshal(configBytes, &values); err != nil {
		return err
	}
	section := func(name string) map[string]any {
		v, ok := values[name].(map[string]any)
		if !ok {
			v = map[string]any{}
			values[name] = v
		}
		return v
	}
	section("database")["path"] = filepath.Join(destination, "database.db")
	section("admin")["socket"] = filepath.Join(destination, "admin.sock")
	section("logging")["file"] = filepath.Join(destination, "dccd.log")
	section("maintenance")["backupDirectory"] = filepath.Join(destination, "maintenance-backups")
	for key, name := range map[string]string{"tlsCert": "tls.crt", "tlsKey": "tls.key"} {
		if _, ok := actual[name]; ok {
			section("http")[key] = filepath.Join(destination, name)
		}
	}
	if err := os.WriteFile(filepath.Join(destination, "config.original.json"), configBytes, 0o600); err != nil {
		return err
	}
	data, err = json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(destination, "config.json"), append(data, '\n'), 0o600); err != nil {
		return err
	}
	success = true
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
