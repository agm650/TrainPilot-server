package store

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestSignalResourceCreateDoesNotOverwriteConcurrentCreation(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	const n = 8
	errorsCh := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errorsCh <- db.CreateSignalDecoderProfile(ctx, model.ATtiny85TargetAProfile())
		}()
	}
	wg.Wait()
	close(errorsCh)
	success := 0
	for err := range errorsCh {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("creation overwrote an existing ID", success)
	}
	p := model.ATtiny85TargetAProfile()
	p.ID = "missing"
	if err := db.UpdateSignalDecoderProfile(ctx, p); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
