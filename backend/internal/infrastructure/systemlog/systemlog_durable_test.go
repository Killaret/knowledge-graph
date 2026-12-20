package systemlog

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"sync"
	"testing"

	"knowledge-graph/internal/application/common"
)

type fakeSink struct {
	mu     sync.Mutex
	events []DurableEvent
}

func (s *fakeSink) Enqueue(ev DurableEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
}

func (s *fakeSink) captured() []DurableEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DurableEvent, len(s.events))
	copy(out, s.events)
	return out
}

func TestDurableEventReachesSinkWithSanitizedData(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelDebug)
	sink := &fakeSink{}
	logger.AttachDurableSink(sink)

	logger.EmitSystemEvent(context.Background(), common.SystemEvent{
		Level: "warn", Service: "backend", Event: "auth.token.rejected", Msg: "token rejected",
		Layer: "interfaces", RequestID: "r1",
		Data: map[string]any{
			"route_template":    "/api/v1/notes",
			"reason_class":      "invalid_or_expired",
			"token_lookup_type": "header",
			"password":          "must-never-survive",
		},
	})

	got := sink.captured()
	if len(got) != 1 {
		t.Fatalf("durable event did not reach the sink: %d events", len(got))
	}
	ev := got[0]
	if ev.Event != "auth.token.rejected" || ev.Service != "backend" || ev.Layer != "interfaces" || ev.RequestID != "r1" {
		t.Fatalf("envelope mismatch: %+v", ev)
	}
	if ev.Level != "warn" {
		t.Fatalf("level mismatch: %q", ev.Level)
	}
	if ev.TS.IsZero() {
		t.Fatal("durable event carries no emission timestamp")
	}
	if ev.Data["token_lookup_type"] != "header" || ev.Data["route_template"] != "/api/v1/notes" {
		t.Fatalf("technical fields must survive into durable storage: %+v", ev.Data)
	}
	if ev.Data["password"] != RedactedValue {
		t.Fatalf("secret reached durable storage unredacted: %+v", ev.Data)
	}
	for _, value := range ev.Data {
		if str, ok := value.(string); ok && strings.Contains(str, "must-never-survive") {
			t.Fatalf("secret value leaked into durable sink: %+v", ev.Data)
		}
	}
}

func TestNonDurableEventStaysOutOfSink(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelDebug)
	sink := &fakeSink{}
	logger.AttachDurableSink(sink)

	for _, event := range []string{"queue.note_task.enqueued", "worker.task.started", "worker.task.completed", "note.create.rejected"} {
		logger.EmitSystemEvent(context.Background(), common.SystemEvent{
			Level: "info", Service: "backend", Event: event, Msg: "x", Layer: "infrastructure", Data: map[string]any{},
		})
	}
	if got := sink.captured(); len(got) != 0 {
		t.Fatalf("stdout-only events reached durable storage: %+v", got)
	}
	// stdout still carries all four events — the sink filter must not eat the stream.
	if lines := strings.Count(strings.TrimSpace(buf.String()), "\n") + 1; lines != 4 {
		t.Fatalf("stdout lost events while filtering the sink: %d lines", lines)
	}
}

func TestEmitWithoutSinkDoesNotPanic(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelDebug)
	logger.EmitSystemEvent(context.Background(), common.SystemEvent{
		Level: "info", Service: "backend", Event: "auth.login.succeeded", Msg: "x", Layer: "interfaces", Data: map[string]any{},
	})
	if buf.Len() == 0 {
		t.Fatal("stdout emission broke without a sink")
	}
}

// TestTokenLookupTypeSurvivesRendering is the regression test for the
// token_lookup key defect: the DP-003 lookup detail used to be redacted by
// the sanitizer because the key started with token_, so neither stdout nor
// event_log ever saw it. The inventory allows the lookup type as technical
// metadata — the value must reach the rendered journal.
func TestTokenLookupTypeSurvivesRendering(t *testing.T) {
	line, obj := emitOne(t, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "auth.token.rejected", Msg: "token rejected",
		Layer: "interfaces", RequestID: "r1",
		Data: map[string]any{
			"token_lookup_type": "header",
			"reason_class":      "invalid_or_expired",
		},
	})
	data := obj["data"].(map[string]any)
	if data["token_lookup_type"] != "header" {
		t.Fatalf("token_lookup_type must survive rendering as a technical field: %v", data)
	}
	if strings.Contains(line, RedactedValue) {
		t.Fatalf("nothing in this event justifies redaction: %s", line)
	}
}

func TestDurableSinkSeesSameEnvelopeAsStdout(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelDebug)
	sink := &fakeSink{}
	logger.AttachDurableSink(sink)

	logger.EmitSystemEvent(context.Background(), common.SystemEvent{
		Level: "error", Service: "worker", Event: "worker.task.failed", Msg: "note task failed",
		Layer: "worker", RequestID: "req-9",
		Data: map[string]any{"task_type": "compute:embedding", "attempt": 2, "retryable": true, "duration_ms": 42},
	})

	var stdout map[string]any
	if err := json.Unmarshal(buf.Bytes(), &stdout); err != nil {
		t.Fatal(err)
	}
	got := sink.captured()
	if len(got) != 1 {
		t.Fatalf("sink got %d events", len(got))
	}
	ev := got[0]
	stdoutData := stdout["data"].(map[string]any)
	// JSON round-trip normalizes numeric types (int becomes float64), so the
	// comparison goes through canonical marshaling rather than reflect equality.
	sinkJSON, err := json.Marshal(ev.Data)
	if err != nil {
		t.Fatal(err)
	}
	stdoutJSON, err := json.Marshal(stdoutData)
	if err != nil {
		t.Fatal(err)
	}
	if string(sinkJSON) != string(stdoutJSON) {
		t.Fatalf("durable data diverges from stdout: sink=%s stdout=%s", sinkJSON, stdoutJSON)
	}
	if stdout["request_id"] != ev.RequestID || stdout["event"] != ev.Event || stdout["service"] != ev.Service {
		t.Fatalf("envelope divergence between stdout and durable copy: stdout=%v sink=%+v", stdout, ev)
	}
}

func TestNonFiniteFloatsAreRedactedBeforeStorage(t *testing.T) {
	// encoding/json cannot marshal NaN/Inf: a single non-finite metric would
	// otherwise make every durable insert of that event fail permanently.
	data := SanitizeData(map[string]any{
		"score":    math.NaN(),
		"inf":      math.Inf(1),
		"finite":   0.75,
		"duration": 42,
	})
	if data["score"] != RedactedValue || data["inf"] != RedactedValue {
		t.Fatalf("non-finite floats must be redacted: %v", data)
	}
	if data["finite"] != 0.75 {
		t.Fatalf("finite floats must survive: %v", data)
	}
	if _, err := json.Marshal(data); err != nil {
		t.Fatalf("sanitized data must always be json-marshalable: %v", err)
	}
}
