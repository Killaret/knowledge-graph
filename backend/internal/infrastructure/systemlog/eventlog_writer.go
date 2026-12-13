package systemlog

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

// EventLogWriter is the VERIFY-LOG-1 durable consumer: it drains sanitized
// decision events into the PostgreSQL event_log table on its own goroutine,
// outside the critical path of HTTP requests and worker handlers.
//
// Design decisions fixed by the VERIFY-LOG-1 remainder spec:
//   - Logging never changes business outcomes, so Enqueue is non-blocking and
//     insert failures are counted and dropped after one retry — stdout remains
//     the authoritative full stream, event_log is a searchable replica.
//   - Inserts run on the writer's own background context: the request context
//     that carried an event dies with the response and must not cancel storage.
//   - Retention: rows older than RetentionDays are purged at startup and then
//     once per PurgeInterval; zero days disables the purge.
type EventLogWriter struct {
	insert        insertFunc
	purge         purgeFunc
	insertTimeout time.Duration
	retryDelay    time.Duration
	retentionDays int
	purgeInterval time.Duration
	errLog        func(format string, args ...any)

	ch     chan writerRequest
	done   chan struct{}
	closed atomic.Bool

	inserted atomic.Uint64
	dropped  atomic.Uint64
	failed   atomic.Uint64
	purged   atomic.Int64

	closeOnce sync.Once
}

type writerRequest struct {
	event    *DurableEvent
	flushAck chan struct{}
	stop     bool
}

type insertFunc func(ctx context.Context, ev DurableEvent) error
type purgeFunc func(ctx context.Context, olderThan time.Time) (int64, error)

// EventLogWriterOption customizes the writer; production wiring uses defaults.
type EventLogWriterOption func(*EventLogWriter)

// WithEventLogBuffer overrides the pending-events channel capacity.
func WithEventLogBuffer(size int) EventLogWriterOption {
	return func(w *EventLogWriter) {
		if size > 0 {
			w.ch = make(chan writerRequest, size)
		}
	}
}

// WithEventLogInsertTimeout bounds a single INSERT attempt.
func WithEventLogInsertTimeout(timeout time.Duration) EventLogWriterOption {
	return func(w *EventLogWriter) {
		if timeout > 0 {
			w.insertTimeout = timeout
		}
	}
}

// WithEventLogRetentionDays sets the retention window; zero disables purging.
func WithEventLogRetentionDays(days int) EventLogWriterOption {
	return func(w *EventLogWriter) {
		w.retentionDays = days
	}
}

// WithEventLogPurgeInterval overrides how often the retention purge runs.
func WithEventLogPurgeInterval(interval time.Duration) EventLogWriterOption {
	return func(w *EventLogWriter) {
		if interval > 0 {
			w.purgeInterval = interval
		}
	}
}

// withEventLogInsertFunc replaces the insert path; unit tests only.
func withEventLogInsertFunc(fn insertFunc) EventLogWriterOption {
	return func(w *EventLogWriter) { w.insert = fn }
}

// withEventLogPurgeFunc replaces the purge path; unit tests only.
func withEventLogPurgeFunc(fn purgeFunc) EventLogWriterOption {
	return func(w *EventLogWriter) { w.purge = fn }
}

// withEventLogErrorLog redirects operational failure output; tests only.
func withEventLogErrorLog(fn func(format string, args ...any)) EventLogWriterOption {
	return func(w *EventLogWriter) { w.errLog = fn }
}

const insertEventLogSQL = `INSERT INTO event_log (ts, level, service, event, msg, layer, request_id, data)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

// NewEventLogWriter starts the durable consumer against db. The constructor
// never blocks on the database and never fails: a missing table or a degraded
// connection surfaces as counted insert errors, not as a startup failure,
// because decision logging must not decide whether the service runs.
func NewEventLogWriter(db *gorm.DB, opts ...EventLogWriterOption) *EventLogWriter {
	w := &EventLogWriter{
		insertTimeout: 5 * time.Second,
		retryDelay:    250 * time.Millisecond,
		retentionDays: 30,
		purgeInterval: 24 * time.Hour,
		errLog:        log.Printf,
		ch:            make(chan writerRequest, 1024),
		done:          make(chan struct{}),
	}
	if db != nil {
		w.insert = gormEventLogInsert(db)
		w.purge = gormEventLogPurge(db)
	} else {
		w.insert = func(context.Context, DurableEvent) error { return errors.New("event_log writer has no database") }
		w.purge = func(context.Context, time.Time) (int64, error) {
			return 0, errors.New("event_log writer has no database")
		}
	}
	for _, opt := range opts {
		opt(w)
	}
	go w.run()
	return w
}

func gormEventLogInsert(db *gorm.DB) insertFunc {
	return func(ctx context.Context, ev DurableEvent) error {
		payload, err := json.Marshal(ev.Data)
		if err != nil {
			return err
		}
		if ev.Data == nil {
			payload = []byte("{}")
		}
		return db.WithContext(ctx).Exec(insertEventLogSQL,
			ev.TS.UTC(), ev.Level, ev.Service, ev.Event, ev.Msg, ev.Layer, ev.RequestID, string(payload),
		).Error
	}
}

func gormEventLogPurge(db *gorm.DB) purgeFunc {
	return func(ctx context.Context, olderThan time.Time) (int64, error) {
		result := db.WithContext(ctx).Exec("DELETE FROM event_log WHERE ts < ?", olderThan.UTC())
		return result.RowsAffected, result.Error
	}
}

// Enqueue offers one durable event to the writer. It never blocks the caller:
// a full channel drops the event and counts it, because blocking an HTTP
// request on journal storage would invert the priority of the system.
func (w *EventLogWriter) Enqueue(ev DurableEvent) {
	if w == nil || w.closed.Load() {
		return
	}
	req := writerRequest{event: &ev}
	select {
	case w.ch <- req:
	default:
		w.dropped.Add(1)
		w.errLog("[eventlog] WARNING: durable event dropped, buffer full (event=%s)", ev.Event)
	}
}

// Flush waits until every event enqueued before this call has been processed.
// It exists for graceful shutdown and for tests; it is not part of the
// emission path.
func (w *EventLogWriter) Flush(ctx context.Context) error {
	if w == nil {
		return nil
	}
	ack := make(chan struct{})
	req := writerRequest{flushAck: ack}
	select {
	case w.ch <- req:
	case <-ctx.Done():
		return ctx.Err()
	case <-w.done:
		return errors.New("event_log writer already stopped")
	}
	select {
	case <-ack:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-w.done:
		return errors.New("event_log writer stopped before flush completed")
	}
}

// Close stops accepting events, drains everything already enqueued and shuts
// the writer down. Safe to call more than once.
func (w *EventLogWriter) Close(ctx context.Context) error {
	if w == nil {
		return nil
	}
	var err error
	w.closeOnce.Do(func() {
		w.closed.Store(true)
		req := writerRequest{stop: true}
		select {
		case w.ch <- req:
		case <-ctx.Done():
			err = ctx.Err()
			return
		}
		select {
		case <-w.done:
		case <-ctx.Done():
			err = ctx.Err()
		}
	})
	return err
}

// EventLogStats is the operational counters snapshot of the writer.
type EventLogStats struct {
	Inserted uint64
	Dropped  uint64
	Failed   uint64
	Purged   int64
}

// Stats reports how the writer is doing. A growing Dropped or Failed counter
// is the operational signal that event_log is losing events stdout still has.
func (w *EventLogWriter) Stats() EventLogStats {
	return EventLogStats{
		Inserted: w.inserted.Load(),
		Dropped:  w.dropped.Load(),
		Failed:   w.failed.Load(),
		Purged:   w.purged.Load(),
	}
}

func (w *EventLogWriter) run() {
	defer close(w.done)
	if w.retentionDays > 0 {
		w.purgeOnce()
	}
	ticker := time.NewTicker(w.purgeInterval)
	defer ticker.Stop()
	for {
		select {
		case req := <-w.ch:
			if req.flushAck != nil {
				close(req.flushAck)
			}
			if req.event != nil {
				w.store(*req.event)
			}
			if req.stop {
				w.drain()
				return
			}
		case <-ticker.C:
			if w.retentionDays > 0 {
				w.purgeOnce()
			}
		}
	}
}

// drain processes everything still buffered when stop arrives. Events that
// raced in after the stop request are dropped — the writer is already closing.
func (w *EventLogWriter) drain() {
	for {
		select {
		case req := <-w.ch:
			if req.flushAck != nil {
				close(req.flushAck)
			}
			if req.event != nil {
				w.store(*req.event)
			}
		default:
			return
		}
	}
}

func (w *EventLogWriter) store(ev DurableEvent) {
	if err := w.insertOne(ev); err != nil {
		w.failed.Add(1)
		// The error text is operational detail on stderr, not a system-journal
		// field; at worst it echoes already sanitized values.
		w.errLog("[eventlog] WARNING: durable event %s dropped after retry: %v", ev.Event, err)
		return
	}
	w.inserted.Add(1)
}

func (w *EventLogWriter) insertOne(ev DurableEvent) error {
	if err := w.insertAttempt(ev); err == nil {
		return nil
	}
	timer := time.NewTimer(w.retryDelay)
	<-timer.C
	return w.insertAttempt(ev)
}

func (w *EventLogWriter) insertAttempt(ev DurableEvent) error {
	ctx, cancel := context.WithTimeout(context.Background(), w.insertTimeout)
	defer cancel()
	return w.insert(ctx, ev)
}

func (w *EventLogWriter) purgeOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), w.insertTimeout*2)
	defer cancel()
	cutoff := time.Now().Add(-time.Duration(w.retentionDays) * 24 * time.Hour)
	rows, err := w.purge(ctx, cutoff)
	if err != nil {
		w.errLog("[eventlog] WARNING: retention purge failed: %v", err)
		return
	}
	if rows > 0 {
		w.purged.Add(rows)
		w.errLog("[eventlog] retention purge removed %d rows older than %d days", rows, w.retentionDays)
	}
}
