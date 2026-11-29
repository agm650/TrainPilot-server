package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRotationPreservesConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dccd.log")
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var wg sync.WaitGroup
	for worker := range 4 {
		wg.Go(func() {
			for i := range 100 {
				if _, err := fmt.Fprintf(w, "%d:%d\n", worker, i); err != nil {
					t.Error(err)
				}
			}
		})
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	if err := w.Reopen(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	old, _ := os.ReadFile(path + ".1")
	current, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(old)+string(current)), "\n")
	seen := map[string]bool{}
	for _, line := range lines {
		if seen[line] {
			t.Fatal("duplicate log line", line)
		}
		seen[line] = true
	}
	if len(seen) != 400 {
		t.Fatal("lost log lines", len(seen))
	}
}

func TestFailedReopenKeepsPreviousOutput(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "logs")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "dccd.log")
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := os.Rename(parent, parent+".old"); err != nil {
		t.Fatal(err)
	}
	if err := w.Reopen(); err == nil {
		t.Fatal("reopen unexpectedly created a missing directory")
	}
	if _, err := w.Write([]byte("still available\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(parent+".old", "dccd.log"))
	if err != nil || string(got) != "still available\n" {
		t.Fatal(string(got), err)
	}
}
