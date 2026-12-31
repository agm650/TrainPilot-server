package maintenance

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

type fakeRetentionRepository struct {
	batch     func(context.Context, BatchRequest) (BatchResult, error)
	inventory func(context.Context) (Inventory, error)
	audits    chan persistence.AuditEvent
}

func (f *fakeRetentionRepository) PurgeSessionBatch(ctx context.Context, r BatchRequest) (BatchResult, error) {
	return f.do(ctx, r)
}
func (f *fakeRetentionRepository) PurgeAuditBatch(ctx context.Context, r BatchRequest) (BatchResult, error) {
	return f.do(ctx, r)
}
func (f *fakeRetentionRepository) PurgeLeaseBatch(ctx context.Context, r BatchRequest) (BatchResult, error) {
	return f.do(ctx, r)
}
func (f *fakeRetentionRepository) do(ctx context.Context, r BatchRequest) (BatchResult, error) {
	if f.batch != nil {
		return f.batch(ctx, r)
	}
	return BatchResult{Done: true}, nil
}
func (f *fakeRetentionRepository) RetentionInventory(ctx context.Context) (Inventory, error) {
	if f.inventory != nil {
		return f.inventory(ctx)
	}
	return Inventory{}, nil
}
func (f *fakeRetentionRepository) QueueAudit(ctx context.Context, e persistence.AuditEvent) {
	if f.audits != nil {
		f.audits <- e
	}
}

type backupFunc func(context.Context, time.Time) (string, error)

func (f backupFunc) BeforePurge(ctx context.Context, at time.Time) (string, error) { return f(ctx, at) }
func testRetentionService(t *testing.T, repository *fakeRetentionRepository, backup Backupper, c clock.Clock) *Service {
	t.Helper()
	s, err := New(DefaultConfig(), repository, coordination.NewSessionReferences(), backup, c, time.UTC, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRetentionBackupFailurePreventsAllDeletes(t *testing.T) {
	injected := errors.New("backup failure")
	repo := &fakeRetentionRepository{batch: func(ctx context.Context, r BatchRequest) (BatchResult, error) {
		if !r.DryRun {
			t.Fatal("deleting without verified backup")
		}
		return BatchResult{Candidates: 2, Scanned: 2, Done: true}, nil
	}}
	s := testRetentionService(t, repo, backupFunc(func(context.Context, time.Time) (string, error) { return "", injected }), clock.NewFake(time.Now()))
	report, err := s.Run(context.Background(), Request{Types: []string{"all"}, Apply: true})
	if !errors.Is(err, injected) || report.Complete || report.Backup != "" {
		t.Fatal(report, err)
	}
	for _, r := range report.Results {
		if r.Deleted != 0 {
			t.Fatal(r)
		}
	}
}
func TestRetentionDryRunDoesNotCreateBackupAndProjectsReferences(t *testing.T) {
	repo := &fakeRetentionRepository{batch: func(ctx context.Context, r BatchRequest) (BatchResult, error) {
		if !r.DryRun || r.ProjectAuditBefore == nil || r.ProjectLeaseBefore == nil {
			t.Fatal(r)
		}
		return BatchResult{Candidates: 2, Done: true}, nil
	}}
	s := testRetentionService(t, repo, backupFunc(func(context.Context, time.Time) (string, error) { t.Fatal("dry run created a backup"); return "", nil }), clock.NewFake(time.Now()))
	report, err := s.Run(context.Background(), Request{Types: []string{"all"}})
	if err != nil || !report.Complete || !report.DryRun {
		t.Fatal(report, err)
	}
}
func TestRetentionSerializesManualAndAutomaticRequests(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	repo := &fakeRetentionRepository{inventory: func(ctx context.Context) (Inventory, error) {
		close(entered)
		select {
		case <-release:
			return Inventory{}, nil
		case <-ctx.Done():
			return Inventory{}, ctx.Err()
		}
	}}
	s := testRetentionService(t, repo, nil, clock.NewFake(time.Now()))
	done := make(chan error, 1)
	go func() { _, err := s.Run(context.Background(), Request{Types: []string{"all"}}); done <- err }()
	<-entered
	if _, err := s.Run(context.Background(), Request{Types: []string{"audit"}, Apply: true}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestRetentionReportsCommittedPartialAndUncertainBatch(t *testing.T) {
	calls := 0
	repo := &fakeRetentionRepository{batch: func(ctx context.Context, r BatchRequest) (BatchResult, error) {
		if r.DryRun {
			return BatchResult{Scanned: 2, Candidates: 2, Done: true}, nil
		}
		calls++
		if calls == 1 {
			return BatchResult{Scanned: 1, Candidates: 1, Deleted: 1, AfterID: "first"}, nil
		}
		return BatchResult{Uncertain: true}, faults.ErrTransactionUncertain
	}}
	s := testRetentionService(t, repo, backupFunc(func(context.Context, time.Time) (string, error) { return "/private/verified.tar.gz", nil }), clock.NewFake(time.Now()))
	report, err := s.Run(context.Background(), Request{Types: []string{"audit"}, Apply: true})
	if !errors.Is(err, faults.ErrTransactionUncertain) || report.Complete || report.Results["audit"].Deleted != 1 || !report.Results["audit"].Uncertain || report.Backup != "verified.tar.gz" {
		t.Fatal(report, err)
	}
}
func TestRetentionSchedulerRunsAtOneLocalAndJoinsOnClose(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 59, 0, 0, time.UTC)
	c := clock.NewFake(now)
	repo := &fakeRetentionRepository{audits: make(chan persistence.AuditEvent, 8)}
	var backups atomic.Int64
	s := testRetentionService(t, repo, backupFunc(func(context.Context, time.Time) (string, error) { backups.Add(1); return "", nil }), c)
	s.Start(context.Background())
	c.Advance(time.Minute)
	select {
	case e := <-repo.audits:
		if e.Details.(map[string]any)["trigger"] != "scheduled" {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nightly job missed")
	}
	c.Advance(24 * time.Hour)
	select {
	case <-repo.audits:
	case <-time.After(5 * time.Second):
		t.Fatal("next local date missed")
	}
	if backups.Load() != 0 {
		t.Fatal("empty retention created backups")
	}
	if err := s.Close(context.Background()); err != nil || s.workers.Count() != 0 {
		t.Fatal(err)
	}
}
func TestRetentionRequestValidationAndOverrideIsolation(t *testing.T) {
	for _, r := range []Request{{}, {Types: []string{"all", "audit"}}, {Types: []string{"audit", "audit"}}, {Types: []string{"unknown"}}, {Types: []string{"all"}, OlderThan: "0d"}, {Types: []string{"all"}, OlderThan: "-1h"}} {
		if _, err := r.Categories(); err == nil {
			t.Fatal(r)
		}
	}
	c := clock.NewFake(time.Now())
	s := testRetentionService(t, &fakeRetentionRepository{}, nil, c)
	report, err := s.Run(context.Background(), Request{Types: []string{"audit"}, OlderThan: "2d"})
	if err != nil || !report.Cutoffs["audit"].Equal(c.Now().Add(-48*time.Hour)) {
		t.Fatal(report, err)
	}
	report, err = s.Run(context.Background(), Request{Types: []string{"audit"}})
	if err != nil || !report.Cutoffs["audit"].Equal(c.Now().Add(-14*24*time.Hour)) {
		t.Fatal("override persisted", report, err)
	}
}
