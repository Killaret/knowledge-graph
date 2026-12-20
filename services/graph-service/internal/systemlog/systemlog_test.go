package systemlog

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestEmitMatchesVerifyLogEnvelope(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(NewJSONHandler(&out, slog.LevelDebug))
	Emit(context.Background(), logger, NewEvent("info", "test.event.emitted", "test message", "graph", "req-1", map[string]any{"key": "value"}))

	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("emitted record is not one JSON object: %v", err)
	}
	for _, key := range []string{"ts", "level", "service", "event", "msg", "layer", "request_id", "data"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("envelope misses %s: %v", key, got)
		}
	}
	if got["service"] != "graph-service" || got["request_id"] != "req-1" || got["layer"] != "graph" {
		t.Fatalf("unexpected envelope: %v", got)
	}
	data, ok := got["data"].(map[string]any)
	if !ok || data["key"] != "value" {
		t.Fatalf("data is not an object payload: %v", got["data"])
	}
}
