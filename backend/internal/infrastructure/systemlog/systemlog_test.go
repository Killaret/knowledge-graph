package systemlog

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"knowledge-graph/internal/application/common"
)

func emitOne(t *testing.T, event common.SystemEvent) (string, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelDebug)
	logger.EmitSystemEvent(context.Background(), event)
	line := buf.String()
	if line == "" {
		t.Fatal("no event emitted")
	}
	var obj map[string]any
	if err := json.Unmarshal(buf.Bytes(), &obj); err != nil {
		t.Fatalf("invalid JSON event: %v\n%s", err, line)
	}
	return line, obj
}

func TestEmitWritesSchemaEnvelope(t *testing.T) {
	_, obj := emitOne(t, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.create.accepted", Msg: "created",
		Layer: "interfaces", RequestID: "r1", Data: map[string]any{"note_id": "n1"},
	})
	for _, key := range []string{"ts", "level", "msg", "event", "layer", "service", "request_id", "data"} {
		if _, ok := obj[key]; !ok {
			t.Fatalf("missing %s in %v", key, obj)
		}
	}
	if _, ok := obj["time"]; ok {
		t.Fatalf("slog time key was not renamed to ts: %v", obj)
	}
	if obj["level"] != "info" {
		t.Fatalf("level is not lowercase info: %v", obj["level"])
	}
	if obj["request_id"] != "r1" {
		t.Fatalf("request_id mismatch: %v", obj["request_id"])
	}
}

func TestEmitUsesRequestIDFromContext(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, slog.LevelInfo)
	ctx := common.WithRequestID(context.Background(), "ctx-req-1")
	logger.EmitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.create.accepted", Msg: "created", Layer: "interfaces",
		Data: map[string]any{},
	})
	var obj map[string]any
	if err := json.Unmarshal(buf.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["request_id"] != "ctx-req-1" {
		t.Fatalf("context request_id not propagated: %v", obj)
	}
}

func TestEmitRedactsSecretsAndUserContentRecursively(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.signature"
	line, obj := emitOne(t, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.create.accepted", Msg: "created",
		Layer: "interfaces", RequestID: "r1",
		Data: map[string]any{
			"note_id":           "n1",
			"content_length":    42,
			"token_lookup_type": "cache",
			"password":          "secret-value",
			"title":             "private-title",
			"nested": map[string]any{
				"authorization": "Bearer very-secret",
				"note_id":       "nested-id",
			},
			"jwt_value":  jwt,
			"long_value": strings.Repeat("x", maxDataStringLength+1),
			"bytes":      []byte("payload bytes"),
		},
	})

	for _, leaked := range []string{"secret-value", "private-title", "very-secret", jwt, "payload bytes", strings.Repeat("x", 40)} {
		if strings.Contains(line, leaked) {
			t.Fatalf("sensitive value %q leaked in %s", leaked, line)
		}
	}
	data := obj["data"].(map[string]any)
	if data["note_id"] != "n1" || data["content_length"] != float64(42) || data["token_lookup_type"] != "cache" {
		t.Fatalf("safe technical data was over-redacted: %v", data)
	}
	for _, key := range []string{"password", "title", "jwt_value", "long_value", "bytes"} {
		if data[key] != RedactedValue {
			t.Fatalf("%s was not redacted: %v", key, data[key])
		}
	}
	nested := data["nested"].(map[string]any)
	if nested["authorization"] != RedactedValue || nested["note_id"] != "nested-id" {
		t.Fatalf("nested redaction mismatch: %v", nested)
	}
}

func TestNilDataIsEmptyObject(t *testing.T) {
	_, obj := emitOne(t, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.create.rejected", Msg: "rejected", Layer: "interfaces", RequestID: "r1",
	})
	data, ok := obj["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is not an object: %#v", obj["data"])
	}
	if len(data) != 0 {
		t.Fatalf("nil data should become empty object, got %v", data)
	}
	if obj["level"] != "warn" {
		t.Fatalf("warn level mismatch: %v", obj["level"])
	}
}

func TestSensitiveKeyPolicy(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"password", true},
		{"access_token", true},
		{"authorization", true},
		{"note_title", true},
		{"request_body", true},
		{"source_url", true},
		{"note_id", false},
		{"user_id", false},
		{"content_length", false},
		{"payload_size", false},
		{"token_lookup_type", false},
		{"error_class", false},
		{"text_length", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if got := IsSensitiveKey(tt.key); got != tt.want {
				t.Fatalf("IsSensitiveKey(%q)=%v, want %v", tt.key, got, tt.want)
			}
		})
	}
}
