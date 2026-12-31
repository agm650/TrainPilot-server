package coordination

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSessionReferencesAdmissionSnapshotAndCancellation(t *testing.T) {
	s := NewSessionReferences()
	end, err := s.BeginAuthentication(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := s.WithSnapshot(ctx, func([]string) error { t.Fatal("raced authentication"); return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	// A waiting/cancelled purge must not hold up admission of another request.
	other, err := s.BeginAuthentication(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other()
	release := s.Pin("session")
	end()
	end()
	if err := s.WithSnapshot(context.Background(), func(ids []string) error {
		if len(ids) != 1 || ids[0] != "session" {
			t.Fatal(ids)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := s.BeginAuthentication(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	release()
	release()
	if err := s.WithSnapshot(context.Background(), func(ids []string) error {
		if len(ids) != 0 {
			t.Fatal(ids)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
