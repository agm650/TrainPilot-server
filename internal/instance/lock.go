// Package instance serializes a server and maintenance of the same local database.
package instance

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func Lock(database string) (func(), error) {
	if database == ":memory:" {
		return func() {}, nil
	}
	path, err := filepath.Abs(database)
	if err != nil {
		return nil, err
	}
	if resolved, e := filepath.EvalSymlinks(path); e == nil {
		path = resolved
	} else if parent, e := filepath.EvalSymlinks(filepath.Dir(path)); e == nil {
		path = filepath.Join(parent, filepath.Base(path))
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("database is in use; stop its server before maintenance: %w", err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
