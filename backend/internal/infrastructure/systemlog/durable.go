package systemlog

import "time"

// DurableEvent is one sanitized decision event on its way into the event_log
// table. It mirrors the VERIFY-LOG-1 envelope column by column; the writer
// stores exactly what the stdout renderer produced, never the pre-sanitization
// input.
type DurableEvent struct {
	TS        time.Time
	Level     string
	Service   string
	Event     string
	Msg       string
	Layer     string
	RequestID string
	Data      map[string]any
}

// durableEvents is the Go mirror of the durable=yes rows in
// docs/verify/decision-inventory.md. The inventory is the normative source;
// TestDurableSetMatchesInventory keeps this set honest in both directions, so
// adding or removing an event here without updating the inventory fails the
// unit suite.
//
// The first durable set is deliberately small: security/data mutations and
// operational failures. High-frequency success events stay stdout-only so the
// table never becomes a second queue.
var durableEvents = map[string]struct{}{
	// Security and data mutations (DP-001..DP-016).
	"auth.login.succeeded":  {},
	"auth.login.failed":     {},
	"auth.token.rejected":   {},
	"note.access.denied":    {},
	"note.create.accepted":  {},
	"note.update.accepted":  {},
	"note.delete.accepted":  {},
	"note.restore.accepted": {},
	// Operational divergences and failures (DP-021..DP-042).
	"queue.note_task.enqueue_failed": {},
	"worker.task.failed":             {},
	"worker.embedding.failed":        {},
	"nlp.embed.failed":               {},
	"nlp.model.unready":              {},
	"worker.autosync.failed":         {},
}

// IsDurableEvent reports whether the inventory marks this decision event for
// durable storage in event_log in addition to stdout.
func IsDurableEvent(event string) bool {
	_, ok := durableEvents[event]
	return ok
}
