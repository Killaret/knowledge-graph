package systemlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// parseInventoryDurableEvents reads the normative catalog table and returns
// the event names of every durable=yes row. The inventory is the source of
// truth; the Go set is its executable mirror.
func parseInventoryDurableEvents(t *testing.T, path string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("inventory file unreadable at %s: %v — the durable set cannot be verified without it", path, err)
	}
	lines := strings.Split(string(raw), "\n")
	headerIndex := -1
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "| ID |") {
			headerIndex = i
			break
		}
	}
	if headerIndex == -1 {
		t.Fatalf("inventory table header not found in %s", path)
	}

	durable := map[string]bool{}
	for i := headerIndex + 2; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 11 {
			continue
		}
		for c := range cells {
			cells[c] = strings.TrimSpace(cells[c])
		}
		event := strings.Trim(cells[6], "`")
		flag := cells[8]
		if flag == "yes" {
			durable[event] = true
		}
	}
	if len(durable) == 0 {
		t.Fatalf("no durable=yes rows parsed from %s — parsing is broken, not the inventory", path)
	}
	return durable
}

// TestDurableSetMatchesInventory guards the two-directional contract: the Go
// durable gate and the normative inventory must name exactly the same events.
// A drift either way means events silently land in event_log against the
// catalog, or documented durable events never reach the table.
func TestDurableSetMatchesInventory(t *testing.T) {
	inventoryPath := filepath.Join("..", "..", "..", "..", "docs", "verify", "decision-inventory.md")
	catalog := parseInventoryDurableEvents(t, inventoryPath)

	for event := range durableEvents {
		if !catalog[event] {
			t.Errorf("Go durable set has %s, but the inventory does not mark it durable=yes", event)
		}
	}
	for event := range catalog {
		if _, ok := durableEvents[event]; !ok {
			t.Errorf("inventory marks %s durable=yes, but the Go durable set does not know it", event)
		}
	}
}

func TestIsDurableEvent(t *testing.T) {
	tests := []struct {
		event string
		want  bool
	}{
		{"auth.login.succeeded", true},
		{"auth.login.failed", true},
		{"auth.token.rejected", true},
		{"note.access.denied", true},
		{"note.create.accepted", true},
		{"note.update.accepted", true},
		{"note.delete.accepted", true},
		{"note.restore.accepted", true},
		{"queue.note_task.enqueue_failed", true},
		{"worker.task.failed", true},
		{"worker.embedding.failed", true},
		{"nlp.embed.failed", true},
		{"nlp.model.unready", true},
		{"worker.autosync.failed", true},
		// stdout-only high-frequency events stay out of the table
		{"queue.note_task.enqueued", false},
		{"worker.task.started", false},
		{"worker.task.completed", false},
		{"note.create.rejected", false},
		{"", false},
		{"unknown.event.name", false},
	}
	for _, tt := range tests {
		if got := IsDurableEvent(tt.event); got != tt.want {
			t.Errorf("IsDurableEvent(%q) = %v, want %v", tt.event, got, tt.want)
		}
	}
}
