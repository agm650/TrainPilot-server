package maintenance

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/lifecycle"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

var ErrBusy = errors.New("maintenance already running")

type Repository interface {
	QueueAudit(context.Context, persistence.AuditEvent)
	SessionRepository
	PurgeAuditBatch(context.Context, BatchRequest) (BatchResult, error)
	PurgeLeaseBatch(context.Context, BatchRequest) (BatchResult, error)
	RetentionInventory(context.Context) (Inventory, error)
}
type Backupper interface {
	BeforePurge(context.Context, time.Time) (string, error)
}
type TableVolume struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
}
type Inventory struct {
	DatabaseBytes       int64            `json:"databaseBytes"`
	WALBytes            int64            `json:"walBytes"`
	FreeBytes           *uint64          `json:"freeBytes,omitempty"`
	Rows                map[string]int64 `json:"rows"`
	Volumes             []TableVolume    `json:"volumes"`
	AuditBytes          int64            `json:"auditBytes"`
	AuditReviewRequired bool             `json:"auditReviewRequired"`
}
type Report struct {
	StartedAt      time.Time              `json:"startedAt"`
	FinishedAt     time.Time              `json:"finishedAt"`
	DryRun         bool                   `json:"dryRun"`
	Complete       bool                   `json:"complete"`
	Backup         string                 `json:"backup,omitempty"`
	Cutoffs        map[string]time.Time   `json:"cutoffs"`
	Results        map[string]BatchResult `json:"results"`
	Inventory      *Inventory             `json:"inventory,omitempty"`
	InventoryAfter *Inventory             `json:"inventoryAfter,omitempty"`
}
type Service struct {
	config     Config
	repository Repository
	sessions   *SessionPurger
	backup     Backupper
	clock      clock.Clock
	location   *time.Location
	logger     *slog.Logger
	metrics    *observability.Metrics
	gate       chan struct{}
	workers    lifecycle.Workers
}

func New(cfg Config, repository Repository, refs *coordination.SessionReferences, backup Backupper, c clock.Clock, location *time.Location, logger *slog.Logger, metrics *observability.Metrics) (*Service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if location == nil {
		location = time.Local
	}
	return &Service{config: cfg, repository: repository, sessions: NewSessionPurger(repository, refs), backup: backup, clock: c, location: location, logger: logger, metrics: metrics, gate: make(chan struct{}, 1)}, nil
}
func (s *Service) Run(ctx context.Context, request Request) (Report, error) {
	return s.run(ctx, request, "manual")
}
func (s *Service) run(ctx context.Context, request Request, trigger string) (report Report, err error) {
	report = Report{StartedAt: s.clock.Now(), DryRun: !request.Apply, Cutoffs: map[string]time.Time{}, Results: map[string]BatchResult{}}
	started := time.Now()
	defer func() {
		report.FinishedAt = s.clock.Now()
		outcome := "success"
		if err != nil {
			outcome = "error"
		}
		if errors.Is(err, ErrBusy) {
			outcome = "busy"
		}
		if errors.Is(err, context.Canceled) {
			outcome = "canceled"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			outcome = "timeout"
		}
		if errors.Is(err, faults.ErrTransactionUncertain) {
			outcome = "uncertain"
		}
		observability.LogOperation(ctx, s.logger, "maintenance", "purge", "result", outcome, time.Since(started))
		s.metrics.ObserveMaintenance(trigger, outcome)
		deleted := 0
		uncertain := false
		for _, r := range report.Results {
			deleted += r.Deleted
			uncertain = uncertain || r.Uncertain
		}
		actor, _ := ctx.Value(actorKey{}).(string)
		actorType := "system"
		if actor != "" {
			actorType = "user"
		}
		s.repository.QueueAudit(ctx, persistence.AuditEvent{OccurredAt: report.FinishedAt, ActorType: actorType, ActorID: actor, Action: "maintenance.purge", TargetType: "database", Details: map[string]any{"result": outcome, "trigger": trigger, "dry_run": report.DryRun, "complete": report.Complete, "deleted": deleted, "uncertain": uncertain}})
	}()
	kinds, err := request.Categories()
	if err != nil {
		return report, err
	}
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	default:
		return report, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, kind := range kinds {
		age, e := s.config.Duration(kind)
		if request.OlderThan != "" {
			age, e = ParseDuration(request.OlderThan)
		}
		if e != nil {
			return report, e
		}
		report.Cutoffs[kind] = report.StartedAt.Add(-age)
	}
	inventoryCtx, end := context.WithTimeout(ctx, 5*time.Second)
	inventory, err := s.repository.RetentionInventory(inventoryCtx)
	end()
	if err != nil {
		s.metrics.MarkMaintenanceInventoryUnknown()
		return report, err
	}
	report.Inventory = &inventory
	s.metrics.SetMaintenanceInventory(inventory.AuditBytes, inventory.FreeBytes)
	if inventory.AuditReviewRequired && s.logger != nil {
		s.logger.Warn("audit volume requires review", "component", "maintenance", "reason", "audit_over_100_mib")
	}
	if inventory.FreeBytes != nil && *inventory.FreeBytes < 100<<20 && s.logger != nil {
		s.logger.Warn("database filesystem space is low", "component", "maintenance", "reason", "disk_space_low")
	}
	preview := map[string]BatchResult{}
	for _, kind := range kinds {
		result, e := s.scan(ctx, kind, report.Cutoffs, true)
		preview[kind] = result
		report.Results[kind] = result
		if e != nil {
			return report, e
		}
	}
	candidates := 0
	for _, r := range preview {
		candidates += r.Candidates
	}
	if !request.Apply || candidates == 0 {
		report.Complete = true
		return report, nil
	}
	if s.backup == nil {
		return report, errors.New("pre-purge backup unavailable")
	}
	path, err := s.backup.BeforePurge(ctx, report.StartedAt)
	if err != nil {
		return report, err
	}
	report.Backup = filepath.Base(path)
	report.Results = map[string]BatchResult{}
	for _, kind := range kinds {
		result, e := s.scan(ctx, kind, report.Cutoffs, false)
		report.Results[kind] = result
		if e != nil {
			return report, e
		}
	}
	afterCtx, endAfter := context.WithTimeout(ctx, 5*time.Second)
	after, afterErr := s.repository.RetentionInventory(afterCtx)
	endAfter()
	if afterErr == nil {
		report.InventoryAfter = &after
		s.metrics.SetMaintenanceInventory(after.AuditBytes, after.FreeBytes)
	} else {
		s.metrics.MarkMaintenanceInventoryUnknown()
		if s.logger != nil {
			s.logger.Warn("post-purge volume measurement unavailable", "component", "maintenance", "reason", "inventory_unavailable")
		}
	}
	report.Complete = true
	return report, nil
}

type actorKey struct{}

func WithActor(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, actorKey{}, id)
}
func (s *Service) scan(ctx context.Context, kind string, cutoffs map[string]time.Time, dry bool) (total BatchResult, err error) {
	cursor := ""
	limit := s.config.BatchSize
	for {
		if err = ctx.Err(); err != nil {
			return
		}
		request := BatchRequest{Before: cutoffs[kind], AfterID: cursor, Limit: limit, DryRun: dry}
		if dry {
			if at, ok := cutoffs["audit"]; ok {
				request.ProjectAuditBefore = &at
			}
			if at, ok := cutoffs["leases"]; ok {
				request.ProjectLeaseBefore = &at
			}
		}
		var result BatchResult
		for attempt := 0; ; attempt++ {
			request.Limit = limit
			batchCtx, cancel := context.WithTimeout(ctx, BatchBudget)
			switch kind {
			case "audit":
				result, err = s.repository.PurgeAuditBatch(batchCtx, request)
			case "leases":
				result, err = s.repository.PurgeLeaseBatch(batchCtx, request)
			case "sessions":
				result, err = s.sessions.Batch(batchCtx, request)
			}
			cancel()
			// Only retry a deadline after a confirmed rollback. Retain the same
			// cursor and discard rolled-back counts; never replay an uncertain
			// or partially committed result. All attempts keep the 50 ms budget.
			if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || result.Uncertain || errors.Is(err, faults.ErrTransactionUncertain) || result.Deleted != 0 || attempt >= 3 {
				break
			}
			limit = max(1, limit/2)
			if s.logger != nil {
				s.logger.Warn("retrying retention batch", "component", "maintenance", "reason", "batch_timeout", "batch_size", limit)
			}
			if err = yieldBatch(ctx); err != nil {
				return total, err
			}
		}
		total.Scanned += result.Scanned
		total.Candidates += result.Candidates
		total.Deleted += result.Deleted
		total.Protected += result.Protected
		total.Uncertain = total.Uncertain || result.Uncertain
		if !dry {
			s.metrics.ObserveMaintenanceRecords(kind, result.Deleted, result.Protected)
		}
		if err != nil {
			return
		}
		if result.Done {
			total.Done = true
			return
		}
		if result.AfterID <= cursor {
			return total, errors.New("retention cursor made no progress")
		}
		cursor = result.AfterID
		// Yield the connection pool between batches; no database lock spans this wait.
		if err = yieldBatch(ctx); err != nil {
			return total, err
		}
	}
}

func yieldBatch(ctx context.Context) error {
	timer := time.NewTimer(5 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *Service) Start(ctx context.Context) {
	workerCtx, ok := s.workers.Begin(ctx)
	if !ok {
		return
	}
	next, err := NextDailyRun(s.clock.Now(), s.config.RunAt, s.location)
	if err != nil {
		return
	}
	s.workers.Go(func(context.Context) {
		for {
			if err = waitUntil(workerCtx, s.clock, next); err != nil {
				return
			}
			_, _ = s.run(workerCtx, Request{Types: []string{"all"}, Apply: true}, "scheduled")
			next, err = NextDailyRun(next, s.config.RunAt, s.location)
			if err == nil && next.Before(s.clock.Now()) {
				next, err = NextDailyRun(s.clock.Now(), s.config.RunAt, s.location)
			}
			if err != nil {
				return
			}
		}
	})
}
func (s *Service) Startup(ctx context.Context) (Report, error) {
	return s.run(ctx, Request{Types: []string{"all"}, Apply: true}, "startup")
}
func (s *Service) Close(ctx context.Context) error { s.workers.Cancel(); return s.workers.Wait(ctx) }
