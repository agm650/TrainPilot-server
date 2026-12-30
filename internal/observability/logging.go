package observability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/prometheus/client_golang/prometheus"
)

const diagnosticQueueSize = 512
const maxDiagnosticRecord = 16 * 1024

type DiagnosticLog struct {
	Logger *slog.Logger
	writer *diagnosticWriter
}

type diagnosticWriter struct {
	mu      sync.RWMutex
	queue   chan []byte
	done    chan struct{}
	closed  bool
	dropped atomic.Uint64
	failed  atomic.Uint64
}

// NewDiagnosticLog formats structured records locally and queues them without
// waiting for the sink. The writer has a fixed number and size of records.
func NewDiagnosticLog(output io.Writer, format string, level slog.Level) *DiagnosticLog {
	w := &diagnosticWriter{queue: make(chan []byte, diagnosticQueueSize), done: make(chan struct{})}
	options := &slog.HandlerOptions{Level: level, ReplaceAttr: sanitizeDiagnosticAttr}
	summaryOptions := &slog.HandlerOptions{Level: slog.LevelWarn, ReplaceAttr: sanitizeDiagnosticAttr}
	var handler slog.Handler
	var direct slog.Handler
	if format == "json" {
		handler = slog.NewJSONHandler(w, options)
		direct = slog.NewJSONHandler(output, summaryOptions)
	} else {
		handler = slog.NewTextHandler(w, options)
		direct = slog.NewTextHandler(output, summaryOptions)
	}
	version := buildinfo.Current()
	logger := slog.New(handler).With("version", version.Version, "commit", version.Commit)
	reporter := slog.New(direct).With("component", "logging", "version", version.Version, "commit", version.Commit)
	go w.run(output, reporter)
	return &DiagnosticLog{Logger: logger, writer: w}
}

func sanitizeDiagnosticAttr(_ []string, attr slog.Attr) slog.Attr {
	key := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(attr.Key))
	switch {
	case attr.Key == slog.TimeKey && attr.Value.Kind() == slog.KindTime:
		return slog.Time(attr.Key, attr.Value.Time().UTC())
	case strings.Contains(key, "password"), strings.Contains(key, "token"), strings.Contains(key, "secret"),
		strings.Contains(key, "authorization"), strings.Contains(key, "cookie"), strings.Contains(key, "hash"),
		strings.Contains(key, "dsn"), strings.Contains(key, "connectionstring"), strings.Contains(key, "credential"), key == "apikey", key == "query", key == "body":
		return slog.Attr{}
	case key == "error", key == "err":
		// Driver errors can contain credentials, file paths or request data.
		return slog.String(attr.Key, "details_redacted")
	}
	if attr.Value.Kind() == slog.KindAny {
		if _, ok := attr.Value.Any().(error); ok {
			return slog.String(attr.Key, "details_redacted")
		}
		if _, ok := attr.Value.Any().([]int); ok {
			return attr
		}
		// Permit scalar diagnostic enums, but never arbitrary request
		// structs, maps or collections whose fields bypass ReplaceAttr.
		kind := reflect.ValueOf(attr.Value.Any()).Kind()
		switch kind {
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		default:
			return slog.String(attr.Key, "details_redacted")
		}
	}
	return attr
}

func (w *diagnosticWriter) Write(p []byte) (int, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed || len(p) > maxDiagnosticRecord {
		w.dropped.Add(1)
		return len(p), nil
	}
	select {
	case w.queue <- append([]byte(nil), p...):
	default:
		w.dropped.Add(1)
	}
	return len(p), nil
}

func (w *diagnosticWriter) run(output io.Writer, reporter *slog.Logger) {
	defer close(w.done)
	var reportedDropped, reportedFailed uint64
	for record := range w.queue {
		n, err := output.Write(record)
		if err != nil || n != len(record) {
			w.failed.Add(1)
			continue
		}
		dropped, failed := w.dropped.Load(), w.failed.Load()
		if dropped != reportedDropped || failed != reportedFailed {
			// A resumed sink gets a cumulative loss report. Metrics expose
			// the counters even while writes continue to fail.
			reporter.Warn("diagnostic log loss", "phase", "result", "result", "degraded",
				"dropped_total", dropped, "write_errors_total", failed)
			reportedDropped, reportedFailed = dropped, failed
		}
	}
}

func (l *DiagnosticLog) Close(ctx context.Context) error {
	w := l.writer
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.queue)
	}
	w.mu.Unlock()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *DiagnosticLog) Stats() (dropped, failed uint64) {
	return l.writer.dropped.Load(), l.writer.failed.Load()
}

func (m *Metrics) RegisterDiagnosticLog(l *DiagnosticLog, sink string) {
	if m == nil || l == nil {
		return
	}
	labels := prometheus.Labels{"sink": bounded(sink, "server", "feedback")}
	m.registry.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "trainpilot_diagnostic_log_dropped_total", Help: "Diagnostic records discarded by the bounded queue.", ConstLabels: labels}, func() float64 { dropped, _ := l.Stats(); return float64(dropped) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "trainpilot_diagnostic_log_write_errors_total", Help: "Diagnostic records whose sink write failed.", ConstLabels: labels}, func() float64 { _, failed := l.Stats(); return float64(failed) }),
	)
}

type operationIDKey struct{}
type operationStartedKey struct{}

var fallbackOperationID atomic.Uint64

// EnsureOperation creates a server-owned correlation identifier. Incoming
// request headers are not trusted as log identifiers.
func EnsureOperation(ctx context.Context) context.Context {
	if OperationID(ctx) != "" {
		return ctx
	}
	ctx = context.WithValue(ctx, operationStartedKey{}, time.Now())
	var id [16]byte
	if _, err := rand.Read(id[:]); err == nil {
		return context.WithValue(ctx, operationIDKey{}, hex.EncodeToString(id[:]))
	}
	return context.WithValue(ctx, operationIDKey{}, fmt.Sprintf("local-%d", fallbackOperationID.Add(1)))
}

func OperationID(ctx context.Context) string {
	id, _ := ctx.Value(operationIDKey{}).(string)
	return id
}

// OperationStarted returns the original API admission time when available.
func OperationStarted(ctx context.Context, fallback time.Time) time.Time {
	if at, ok := ctx.Value(operationStartedKey{}).(time.Time); ok {
		return at
	}
	return fallback
}

// CorrelateOperation carries only the correlation ID into an independently
// canceled worker context.
func CorrelateOperation(ctx, request context.Context) context.Context {
	ctx = context.WithValue(ctx, operationStartedKey{}, OperationStarted(request, time.Now()))
	return context.WithValue(ctx, operationIDKey{}, OperationID(request))
}

func LogOperation(ctx context.Context, logger *slog.Logger, component, operation, phase, result string, duration time.Duration) {
	if logger == nil {
		return
	}
	attrs := []any{"component", component, "operation", operation, "phase", phase, "result", result,
		"reason", result, "duration_ms", float64(duration) / float64(time.Millisecond)}
	if id := OperationID(ctx); id != "" {
		attrs = append(attrs, "operation_id", id)
	}
	level := slog.LevelInfo
	if operation == "heartbeat" && (result == "success" || result == "pending") {
		level = slog.LevelDebug
	}
	if phase == "refused" || (phase == "result" && result != "success" && result != "ok" && result != "reconciled") {
		level = slog.LevelWarn
	}
	logger.Log(ctx, level, operation, attrs...)
}

// BeginOperation captures the request/response lifecycle without logging inputs.
func BeginOperation(ctx context.Context, logger *slog.Logger, component, name string) (context.Context, func(string)) {
	if logger == nil {
		return ctx, func(string) {}
	}
	ctx = EnsureOperation(ctx)
	started := time.Now()
	LogOperation(ctx, logger, component, name, "requested", "pending", 0)
	return ctx, func(result string) { LogOperation(ctx, logger, component, name, "result", result, time.Since(started)) }
}

// LogHTTP uses the existing response wrapper, including Hijack, so an upgrade
// records the handshake immediately and retains the WebSocket protocol.
func LogHTTP(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := EnsureOperation(r.Context())
		r = r.WithContext(ctx)
		started := time.Now()
		writer := &metricsResponseWriter{ResponseWriter: w, status: http.StatusOK}
		LogOperation(ctx, logger, "api", "http_request", "requested", "pending", 0)
		var once sync.Once
		finish := func() {
			once.Do(func() {
				result := statusClass(writer.status)
				level := slog.LevelInfo
				if writer.status >= 400 {
					level = slog.LevelWarn
				}
				logger.Log(ctx, level, "http_request", "component", "api", "operation", "http_request", "phase", "result",
					"result", result, "reason", result, "operation_id", OperationID(ctx), "method", boundedMethod(r.Method),
					"route", routeLabel(r.Pattern), "status", writer.status, "duration_ms", float64(time.Since(started))/float64(time.Millisecond))
			})
		}
		writer.onHijack = finish
		defer finish()
		next.ServeHTTP(writer, r)
	})
}
