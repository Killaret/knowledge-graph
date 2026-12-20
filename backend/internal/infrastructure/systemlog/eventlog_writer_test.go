package systemlog

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func testEvent(name string) DurableEvent {
	return DurableEvent{
		TS:        time.Now(),
		Level:     "info",
		Service:   "backend",
		Event:     name,
		Msg:       "test",
		Layer:     "interfaces",
		RequestID: "r1",
		Data:      map[string]any{"note_id": "n1"},
	}
}

type insertRecorder struct {
	mu     sync.Mutex
	events []DurableEvent
	err    error
	// failFirstTimes makes the first N attempts fail, even across events.
	failFirstTimes int
	attempts       int
	blockCh        chan struct{}
	// startedCh, when set, receives one non-blocking signal per insert start
	// so tests can wait until an insert is genuinely in flight.
	startedCh chan struct{}
}

func (r *insertRecorder) insert(_ context.Context, ev DurableEvent) error {
	if r.startedCh != nil {
		select {
		case r.startedCh <- struct{}{}:
		default:
		}
	}
	if r.blockCh != nil {
		<-r.blockCh
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts++
	r.events = append(r.events, ev)
	if r.failFirstTimes > 0 {
		r.failFirstTimes--
		return errors.New("transient insert failure")
	}
	return r.err
}

func (r *insertRecorder) insertedEvents() []DurableEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DurableEvent, len(r.events))
	copy(out, r.events)
	return out
}

func newTestWriter(rec *insertRecorder, opts ...EventLogWriterOption) *EventLogWriter {
	base := []EventLogWriterOption{
		withEventLogInsertFunc(rec.insert),
		withEventLogPurgeFunc(func(context.Context, time.Time) (int64, error) { return 0, nil }),
		WithEventLogRetentionDays(0),
		withEventLogErrorLog(func(string, ...any) {}),
	}
	return NewEventLogWriter(nil, append(base, opts...)...)
}

func closeWriter(t *testing.T, w *EventLogWriter) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Close(ctx); err != nil {
		t.Fatalf("writer close: %v", err)
	}
}

func TestWriterStoresEnqueuedEventsInOrder(t *testing.T) {
	rec := &insertRecorder{}
	w := newTestWriter(rec)
	defer closeWriter(t, w)

	names := []string{"auth.login.succeeded", "note.create.accepted", "note.delete.accepted"}
	for _, name := range names {
		w.Enqueue(testEvent(name))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}

	got := rec.insertedEvents()
	if len(got) != len(names) {
		t.Fatalf("expected %d inserts, got %d", len(names), len(got))
	}
	for i, name := range names {
		if got[i].Event != name {
			t.Fatalf("insert %d: expected %s, got %s — ordering violated", i, name, got[i].Event)
		}
	}
	if stats := w.Stats(); stats.Inserted != uint64(len(names)) || stats.Failed != 0 || stats.Dropped != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestWriterFlushWaitsForPreviouslyEnqueuedEvents(t *testing.T) {
	// The insert is genuinely in flight and blocked when Flush starts: a
	// correct flush must not return before that insert finishes.
	rec := &insertRecorder{blockCh: make(chan struct{}), startedCh: make(chan struct{}, 1)}
	w := newTestWriter(rec)
	defer closeWriter(t, w)

	w.Enqueue(testEvent("auth.login.failed"))

	select {
	case <-rec.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("insert never started")
	}

	flushDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		flushDone <- w.Flush(ctx)
	}()

	select {
	case err := <-flushDone:
		t.Fatalf("flush returned while the insert was still blocked: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(rec.blockCh)

	select {
	case err := <-flushDone:
		if err != nil {
			t.Fatalf("flush: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("flush never returned after the insert was released")
	}
	if got := len(rec.insertedEvents()); got != 1 {
		t.Fatalf("flush returned before the in-flight insert finished: %d inserts", got)
	}
}

func TestWriterRetriesTransientFailureOnce(t *testing.T) {
	rec := &insertRecorder{failFirstTimes: 1}
	w := newTestWriter(rec)
	defer closeWriter(t, w)

	w.Enqueue(testEvent("worker.task.failed"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}

	if got := len(rec.insertedEvents()); got != 2 {
		t.Fatalf("expected 1 initial attempt + 1 retry, got %d attempts", got)
	}
	if stats := w.Stats(); stats.Inserted != 1 || stats.Failed != 0 {
		t.Fatalf("retry success must count as inserted, not failed: %+v", stats)
	}
}

func TestWriterDropsAfterRetryExhaustedAndContinues(t *testing.T) {
	rec := &insertRecorder{err: errors.New("permanent insert failure")}
	w := newTestWriter(rec)
	defer closeWriter(t, w)

	w.Enqueue(testEvent("worker.task.failed"))
	w.Enqueue(testEvent("auth.login.failed"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}

	stats := w.Stats()
	if stats.Failed != 2 || stats.Inserted != 0 {
		t.Fatalf("both events must fail exactly once after retry: %+v", stats)
	}
	// Each event: initial attempt + one retry = 4 attempts total.
	if got := len(rec.insertedEvents()); got != 4 {
		t.Fatalf("expected 4 attempts for 2 permanently failing events, got %d", got)
	}
}

func TestWriterEnqueueNeverBlocksWhenBufferFull(t *testing.T) {
	// One in-flight insert that never finishes plus a tiny buffer: overflow
	// must drop events instead of blocking the caller.
	rec := &insertRecorder{blockCh: make(chan struct{})}
	w := newTestWriter(rec, WithEventLogBuffer(1))
	defer func() {
		close(rec.blockCh)
		closeWriter(t, w)
	}()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 20; i++ {
			w.Enqueue(testEvent("auth.login.failed"))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Enqueue blocked on a full buffer — durable logging must never stall the caller")
	}
	if stats := w.Stats(); stats.Dropped == 0 {
		t.Fatal("overflowing events must be counted as dropped")
	}
}

func TestWriterCloseDrainsPendingEvents(t *testing.T) {
	rec := &insertRecorder{}
	w := newTestWriter(rec)

	for i := 0; i < 5; i++ {
		w.Enqueue(testEvent("note.create.accepted"))
	}
	closeWriter(t, w)

	if got := len(rec.insertedEvents()); got != 5 {
		t.Fatalf("close must drain pending events: %d/5 inserted", got)
	}
}

func TestWriterDoubleCloseIsSafe(t *testing.T) {
	rec := &insertRecorder{}
	w := newTestWriter(rec)
	closeWriter(t, w)
	closeWriter(t, w)
}

func TestWriterPurgeRunsAtStartupWhenEnabled(t *testing.T) {
	rec := &insertRecorder{}
	purgeCalls := make(chan time.Time, 1)
	w := NewEventLogWriter(nil,
		withEventLogInsertFunc(rec.insert),
		withEventLogPurgeFunc(func(_ context.Context, cutoff time.Time) (int64, error) {
			purgeCalls <- cutoff
			return 3, nil
		}),
		WithEventLogRetentionDays(30),
		withEventLogErrorLog(func(string, ...any) {}),
	)
	defer closeWriter(t, w)

	select {
	case cutoff := <-purgeCalls:
		if age := time.Since(cutoff); age < 29*24*time.Hour {
			t.Fatalf("purge cutoff too recent for 30-day retention: %v", age)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("startup purge did not run")
	}
}

func TestWriterPurgeDisabledWithZeroRetention(t *testing.T) {
	rec := &insertRecorder{}
	purged := make(chan struct{}, 1)
	w := NewEventLogWriter(nil,
		withEventLogInsertFunc(rec.insert),
		withEventLogPurgeFunc(func(context.Context, time.Time) (int64, error) {
			purged <- struct{}{}
			return 0, nil
		}),
		WithEventLogRetentionDays(0),
		withEventLogErrorLog(func(string, ...any) {}),
	)
	defer closeWriter(t, w)

	select {
	case <-purged:
		t.Fatal("purge ran despite zero retention")
	case <-time.After(150 * time.Millisecond):
	}
}

func TestWriterFlushHonorsContextDeadline(t *testing.T) {
	// An insert that never finishes must not turn Flush into a permanent hang:
	// shutdown paths have bounded patience by design.
	rec := &insertRecorder{blockCh: make(chan struct{})}
	w := newTestWriter(rec)
	defer func() {
		close(rec.blockCh)
		closeWriter(t, w)
	}()

	w.Enqueue(testEvent("auth.login.failed"))
	time.Sleep(30 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := w.Flush(ctx)
	if err == nil {
		t.Fatal("flush must report failure when the writer cannot drain in time")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("flush ignored the context deadline: %v", elapsed)
	}
}

func TestWriterEnqueueAfterCloseDoesNotPanic(t *testing.T) {
	rec := &insertRecorder{}
	w := newTestWriter(rec)
	closeWriter(t, w)
	// Emitters do not track writer lifecycle; a late event during shutdown
	// must be silently dropped, never a panic or a block.
	w.Enqueue(testEvent("auth.login.succeeded"))
	w.Enqueue(testEvent("note.create.accepted"))
}

func TestWriterFlushAfterCloseReportsInsteadOfHanging(t *testing.T) {
	rec := &insertRecorder{}
	w := newTestWriter(rec)
	closeWriter(t, w)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := w.Flush(ctx); err == nil {
		t.Fatal("flush on a stopped writer must report instead of hanging forever")
	}
}

func TestWriterDrainStoresEventsThatRacedBehindStop(t *testing.T) {
	// The honest drain scenario: an enqueue that passed the closed-check just
	// before Close can land in the channel BEHIND the stop request. Without
	// drain that event is silently lost. The test reproduces the ordering
	// deterministically by injecting into the writer channel directly.
	rec := &insertRecorder{blockCh: make(chan struct{}), startedCh: make(chan struct{}, 1)}
	w := newTestWriter(rec)

	w.Enqueue(testEvent("auth.login.failed"))
	select {
	case <-rec.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("insert never started")
	}

	closeDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		closeDone <- w.Close(ctx)
	}()

	// Give Close a moment to publish the stop request, then inject the racing
	// event behind it — the exact ordering drain exists for.
	time.Sleep(30 * time.Millisecond)
	racer := testEvent("worker.task.failed")
	w.ch <- writerRequest{event: &racer}

	close(rec.blockCh)
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("close never returned")
	}

	got := rec.insertedEvents()
	if len(got) != 2 {
		t.Fatalf("expected both the in-flight and the racing event, got %d inserts", len(got))
	}
	if got[1].Event != "worker.task.failed" {
		t.Fatalf("the event behind stop was lost instead of drained: %+v", got)
	}
}
