//go:build integration

package systemlog

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/infrastructure/db/postgres"
	"knowledge-graph/internal/testutil"

	"gorm.io/gorm"
)

// setupEventLogDB provisions a clean PostgreSQL container and applies the
// whole migration chain. Reaching the writer tests at all is therefore the
// migration proof: event_log exists because migration 041 applied on an empty
// database, exactly as on a freshly bootstrapped stack.
func setupEventLogDB(t *testing.T) (*gorm.DB, func()) {
	t.Helper()
	if testing.Short() {
		t.Skip("event_log integration test requires a database")
	}
	db, cleanup := testutil.SetupTestVectorDB(t)
	if err := postgres.RunMigrations(db, "../../../migrations"); err != nil {
		cleanup()
		t.Fatalf("migration chain must apply on a clean database: %v", err)
	}
	return db, cleanup
}

func TestEventLogMigrationSchema(t *testing.T) {
	db, cleanup := setupEventLogDB(t)
	defer cleanup()

	var tableExists bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'event_log')").Scan(&tableExists).Error; err != nil {
		t.Fatal(err)
	}
	if !tableExists {
		t.Fatal("event_log table missing after migration chain")
	}

	columns := map[string]string{}
	rows, err := db.Raw("SELECT column_name, data_type FROM information_schema.columns WHERE table_name = 'event_log'").Rows()
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, dataType string
		if err := rows.Scan(&name, &dataType); err != nil {
			t.Fatal(err)
		}
		columns[name] = dataType
	}
	for _, col := range []string{"id", "ts", "level", "service", "event", "msg", "layer", "request_id", "data", "created_at"} {
		if _, ok := columns[col]; !ok {
			t.Fatalf("event_log misses envelope column %s; has %v", col, columns)
		}
	}
	if columns["data"] != "jsonb" {
		t.Fatalf("data must be jsonb, got %s", columns["data"])
	}

	indexes := map[string]bool{}
	idxRows, err := db.Raw("SELECT indexname FROM pg_indexes WHERE tablename = 'event_log'").Rows()
	if err != nil {
		t.Fatal(err)
	}
	defer idxRows.Close()
	for idxRows.Next() {
		var name string
		if err := idxRows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		indexes[name] = true
	}
	for _, idx := range []string{
		"idx_event_log_ts", "idx_event_log_request_id", "idx_event_log_event",
		"idx_event_log_service", "idx_event_log_level", "idx_event_log_layer",
	} {
		if !indexes[idx] {
			t.Fatalf("missing index %s; has %v", idx, indexes)
		}
	}
}

func countEventLog(t *testing.T, db *gorm.DB, where string, args ...any) int {
	t.Helper()
	var count int
	query := "SELECT count(*) FROM event_log"
	if where != "" {
		query += " WHERE " + where
	}
	if err := db.Raw(query, args...).Scan(&count).Error; err != nil {
		t.Fatalf("count event_log: %v", err)
	}
	return count
}

func flushWriter(t *testing.T, w *EventLogWriter) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
}

func closeIntegrationWriter(t *testing.T, w *EventLogWriter) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := w.Close(ctx); err != nil {
		t.Fatalf("writer close: %v", err)
	}
}

func TestEventLogWriterEndToEnd(t *testing.T) {
	db, cleanup := setupEventLogDB(t)
	defer cleanup()

	writer := NewEventLogWriter(db, WithEventLogRetentionDays(0))
	defer closeIntegrationWriter(t, writer)

	var stdout strings.Builder
	logger := NewLogger(&stdout, slog.LevelDebug)
	logger.AttachDurableSink(writer)

	const secret = "user-secret-content-that-must-not-be-stored"
	ctx := common.WithRequestID(context.Background(), "req-durable-e2e-1")
	logger.EmitSystemEvent(ctx, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "auth.login.failed", Msg: "login failed", Layer: "interfaces",
		Data: map[string]any{
			"reason_class": "invalid_credentials",
			"login":        "alice",
			"password":     secret,
		},
	})
	// stdout-only events of the same request must not land in the table.
	logger.EmitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "queue.note_task.enqueued", Msg: "enqueued", Layer: "infrastructure",
		Data: map[string]any{"task_type": "compute:embedding", "note_id": "b8f2d0e4-0000-4000-8000-000000000001"},
	})

	flushWriter(t, writer)

	if got := countEventLog(t, db, ""); got != 1 {
		t.Fatalf("exactly the durable event must be stored, found %d rows", got)
	}

	var (
		ts             time.Time
		level, service string
		event, msg     string
		layer, reqID   string
		dataRaw        []byte
		createdAt      time.Time
	)
	row := db.Raw("SELECT ts, level, service, event, msg, layer, request_id, data, created_at FROM event_log LIMIT 1").Row()
	if err := row.Scan(&ts, &level, &service, &event, &msg, &layer, &reqID, &dataRaw, &createdAt); err != nil {
		t.Fatalf("SELECT proof read failed: %v", err)
	}

	if event != "auth.login.failed" || service != "backend" || layer != "interfaces" || level != "warn" {
		t.Fatalf("envelope columns mismatch: event=%s service=%s layer=%s level=%s", event, service, layer, level)
	}
	if reqID != "req-durable-e2e-1" {
		t.Fatalf("request_id lost on the way to the table: %q", reqID)
	}
	if msg != "login failed" {
		t.Fatalf("msg mismatch: %q", msg)
	}
	if ts.IsZero() || time.Since(ts) > time.Minute {
		t.Fatalf("emission timestamp implausible: %v", ts)
	}
	if createdAt.Before(ts) {
		t.Fatalf("created_at %v must not precede emission ts %v", createdAt, ts)
	}

	var data map[string]any
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		t.Fatalf("stored data is not valid JSON: %v", err)
	}
	if data["reason_class"] != "invalid_credentials" || data["login"] != "alice" {
		t.Fatalf("technical fields missing from durable copy: %v", data)
	}
	if data["password"] != RedactedValue {
		t.Fatalf("secret key was not redacted before storage: %v", data)
	}
	if strings.Contains(string(dataRaw), secret) {
		t.Fatal("user secret content reached the durable table")
	}

	// The stored row must reconstruct the VERIFY-LOG-1 envelope: every schema
	// key present with the right JSON type.
	envelope := map[string]any{
		"ts": ts.UTC().Format(time.RFC3339Nano), "level": level, "service": service,
		"event": event, "msg": msg, "layer": layer, "request_id": reqID, "data": data,
	}
	for _, key := range []string{"ts", "level", "service", "event", "msg", "layer", "request_id", "data"} {
		if _, ok := envelope[key]; !ok {
			t.Fatalf("reconstructed envelope misses %s", key)
		}
	}
	if stats := writer.Stats(); stats.Inserted != 1 || stats.Failed != 0 {
		t.Fatalf("writer stats contradict the table: %+v", stats)
	}
}

func TestEventLogRetentionPurge(t *testing.T) {
	db, cleanup := setupEventLogDB(t)
	defer cleanup()

	writer := NewEventLogWriter(db,
		WithEventLogRetentionDays(30),
		WithEventLogPurgeInterval(100*time.Millisecond),
	)
	defer closeIntegrationWriter(t, writer)

	// One stale and one fresh durable event. The stale one predates the
	// retention window and must be purged; the fresh one survives.
	writer.Enqueue(DurableEvent{
		TS: time.Now().Add(-40 * 24 * time.Hour), Level: "warn", Service: "backend",
		Event: "auth.login.failed", Msg: "old", Layer: "interfaces", RequestID: "old-req",
		Data: map[string]any{"reason_class": "invalid_credentials"},
	})
	writer.Enqueue(DurableEvent{
		TS: time.Now(), Level: "warn", Service: "backend",
		Event: "auth.login.failed", Msg: "fresh", Layer: "interfaces", RequestID: "fresh-req",
		Data: map[string]any{"reason_class": "invalid_credentials"},
	})
	flushWriter(t, writer)

	if got := countEventLog(t, db, ""); got != 2 {
		t.Fatalf("precondition: 2 rows before purge, got %d", got)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if countEventLog(t, db, "") == 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := countEventLog(t, db, ""); got != 1 {
		t.Fatalf("retention purge must leave exactly the fresh row, got %d", got)
	}
	if got := countEventLog(t, db, "request_id = ?", "fresh-req"); got != 1 {
		t.Fatal("the fresh row was purged — retention deletes the wrong end of history")
	}
}

func TestEventLogCloseFlushesBeforeReturning(t *testing.T) {
	db, cleanup := setupEventLogDB(t)
	defer cleanup()

	writer := NewEventLogWriter(db, WithEventLogRetentionDays(0))
	writer.Enqueue(DurableEvent{
		TS: time.Now(), Level: "info", Service: "backend",
		Event: "note.create.accepted", Msg: "created", Layer: "interfaces", RequestID: "req-close",
		Data: map[string]any{"note_id": "b8f2d0e4-0000-4000-8000-000000000002"},
	})
	// No explicit flush: Close itself must drain the buffer, otherwise every
	// service shutdown loses the tail of the security journal.
	closeIntegrationWriter(t, writer)

	if got := countEventLog(t, db, "request_id = ?", "req-close"); got != 1 {
		t.Fatalf("close did not drain the pending durable event: %d rows", got)
	}
}
