package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

type Store struct {
	audit                       auditQueue
	logger                      *slog.Logger
	DB                          *sqlite.DB
	metrics                     *observability.Metrics
	readinessProbeFailed        atomic.Bool
	routingMu                   sync.RWMutex
	routingLeaseMu              sync.Mutex
	routingWriters              int
	routingLeaseID              uint64
	routingLeases               map[uint64]context.CancelFunc
	turnoutConfigurationMu      sync.RWMutex
	turnoutConfigurationLeaseMu sync.Mutex
	turnoutConfigurationWriters int
	turnoutConfigurationLeaseID uint64
	turnoutConfigurationLeases  map[uint64]context.CancelFunc
}

func Open(path string) (*Store, error) {
	return OpenWithJournalMode(path, "wal")
}

func OpenWithJournalMode(path, journalMode string) (*Store, error) {
	db, err := sqlite.OpenWithJournalMode(path, journalMode)
	if err != nil {
		return nil, err
	}
	s := &Store{DB: db}
	if err := s.Migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.closeAudit()
	return s.DB.Close()
}

// CheckReady verifies the management tables and commits a small write to a
// dedicated single-row table. No application data is changed.
func (s *Store) CheckReady(ctx context.Context) (err error) {
	started := time.Now()
	defer func() {
		s.readinessProbeFailed.Store(err != nil)
		s.observe(ctx, "check_ready", started, err)
	}()
	return s.DB.WithBusyTimeout(ctx, 50*time.Millisecond, func(conn *sql.Conn) error {
		var users, sessions, leases bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users), EXISTS(SELECT 1 FROM sessions), EXISTS(SELECT 1 FROM control_leases)`).Scan(&users, &sessions, &leases); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO readiness_probe(id,nonce) VALUES(1,randomblob(32))
			ON CONFLICT(id) DO UPDATE SET nonce=excluded.nonce`)
		return err
	})
}

// ReadinessProbeFailed reports a known failure until the next successful probe.
func (s *Store) ReadinessProbeFailed() bool { return s.readinessProbeFailed.Load() }

func (s *Store) SetLogger(logger *slog.Logger) { s.logger = logger }
func (s *Store) SetMetrics(metrics *observability.Metrics) {
	s.metrics = metrics
	s.DB.SetTransactionObserver(metrics)
	if metrics != nil {
		metrics.RegisterSQLiteStats(s.DB.Stats)
		metrics.RegisterAuditStats(func() (uint64, uint64, uint64, uint64) {
			v := s.AuditStats()
			return v.Queued, v.Written, v.Failed, v.Dropped
		})
		metrics.RegisterAuditAggregation(func() uint64 { return s.AuditStats().Aggregated })
	}
}

func (s *Store) observe(ctx context.Context, operation string, started time.Time, err error) {
	result := observability.Result(err)
	switch {
	case errors.Is(err, ErrNotFound):
		result = "not_found"
	case errors.Is(err, ErrConflict), errors.Is(err, ErrSessionExpired):
		result = "conflict"
	case errors.Is(err, context.Canceled):
		result = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		result = "timeout"
	}
	duration := time.Since(started)
	if s.metrics != nil {
		s.metrics.ObserveStoreOperationResult(operation, result, duration)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		observability.LogOperation(ctx, s.logger, "store", operation, "result", result, duration)
	}
}

func (s *Store) ensureDefaultOccupancyProvider(ctx context.Context, providerID string) error {
	providerType := "current-detection"
	if providerID == "simulator" {
		providerType = "simulator"
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO occupancy_providers(id,type,priority,required,stale_after_ns,freshness_required)
		VALUES(?,?,100,1,0,0)`, providerID, providerType)
	return err
}

func parseTime(value string) (time.Time, error) { return time.Parse(time.RFC3339Nano, value) }
func nullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	t, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrRouteOccupied = errors.New("route contains an occupied block")
var ErrRouteOccupancyUnknown = errors.New("route contains a block with unknown occupancy")
var ErrRouteConflict = errors.New("route conflicts with another reserved or active route")
var ErrTurnoutConfigurationPending = fmt.Errorf("%w: turnout configuration is pending", ErrConflict)
var ErrAccessoryAddressConflict = fmt.Errorf("%w: accessory address is already assigned", ErrConflict)
