// Package systemlog renders VERIFY-LOG-1 system decision events as JSON.
package systemlog

import (
	"context"
	"io"
	"log/slog"
	"math"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"knowledge-graph/internal/application/common"
)

const (
	// RedactedValue is deliberately stable so tests and audits can distinguish
	// a policy decision from accidental absence of a field.
	RedactedValue       = "[redacted]"
	maxDataStringLength = 512
	maxDataDepth        = 8
)

// DurableSink is the minimal contract of the durable consumer. *EventLogWriter
// implements it; tests substitute fakes. Enqueue must never block the caller.
type DurableSink interface {
	Enqueue(ev DurableEvent)
}

// Logger is the infrastructure implementation of common.SystemEventLogger.
type Logger struct {
	logger *slog.Logger
	sink   atomic.Value // stores DurableSink; nil until AttachDurableSink
}

// AttachDurableSink installs the durable consumer. Events whose names are
// durable=yes in docs/verify/decision-inventory.md are mirrored into event_log
// in addition to stdout. Called once during wiring, before traffic starts.
func (l *Logger) AttachDurableSink(sink DurableSink) {
	if sink == nil {
		return
	}
	l.sink.Store(sink)
}

func (l *Logger) durableSink() DurableSink {
	if v := l.sink.Load(); v != nil {
		if sink, ok := v.(DurableSink); ok {
			return sink
		}
	}
	return nil
}

// NewLogger creates a JSON system-event logger writing to w.
func NewLogger(w io.Writer, level slog.Level) *Logger {
	return &Logger{logger: slog.New(NewJSONHandler(w, level))}
}

// NewWithSlog adapts an existing slog logger. It is primarily useful in tests.
func NewWithSlog(logger *slog.Logger) *Logger {
	return &Logger{logger: logger}
}

// NewJSONHandler returns a slog handler whose envelope names match VERIFY-LOG-1:
// time is emitted as ts and levels are lowercase.
func NewJSONHandler(w io.Writer, level slog.Level) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey:
				a.Key = "ts"
			case slog.LevelKey:
				if lvl, ok := a.Value.Any().(slog.Level); ok {
					a.Value = slog.StringValue(levelName(lvl))
				}
			}
			return a
		},
	})
}

func levelName(level slog.Level) string {
	switch {
	case level <= slog.LevelDebug:
		return "debug"
	case level >= slog.LevelError:
		return "error"
	case level >= slog.LevelWarn:
		return "warn"
	default:
		return "info"
	}
}

// ParseLevel maps the VERIFY-LOG-1 level vocabulary to slog. Unknown values fall back to info.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// EmitSystemEvent emits one decision event. The request id embedded in the
// event wins; otherwise the id is read from context. Background events keep an
// empty request_id as required by the schema.
func (l *Logger) EmitSystemEvent(ctx context.Context, event common.SystemEvent) {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := l.logger
	if logger == nil {
		logger = slog.Default()
	}
	requestID := event.RequestID
	if requestID == "" {
		requestID = common.RequestIDFromContext(ctx)
	}
	emittedAt := time.Now()
	sanitized := SanitizeData(event.Data)
	logger.LogAttrs(ctx, ParseLevel(event.Level), event.Msg,
		slog.String("service", event.Service),
		slog.String("event", event.Event),
		slog.String("layer", event.Layer),
		slog.String("request_id", requestID),
		slog.Any("data", sanitized),
	)
	// VERIFY-LOG-1 stage A: durable events are mirrored into event_log. The
	// sink receives the same sanitized payload stdout just rendered — user
	// content and secrets must not exist in a form that could reach the table.
	if sink := l.durableSink(); sink != nil && IsDurableEvent(event.Event) {
		sink.Enqueue(DurableEvent{
			TS:        emittedAt,
			Level:     levelName(ParseLevel(event.Level)),
			Service:   event.Service,
			Event:     event.Event,
			Msg:       event.Msg,
			Layer:     event.Layer,
			RequestID: requestID,
			Data:      sanitized,
		})
	}
}

// SanitizeData applies the VERIFY-LOG-1 data policy recursively. It is
// intentionally conservative: event payloads should carry ids, sizes, codes
// and technical flags, not user text or credentials.
func SanitizeData(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = sanitizeKeyedValue(key, value, 0)
	}
	return out
}

func sanitizeKeyedValue(key string, value any, depth int) any {
	if IsSensitiveKey(key) {
		return RedactedValue
	}
	return sanitizeValue(value, depth)
}

func sanitizeValue(value any, depth int) any {
	if depth > maxDataDepth {
		return RedactedValue
	}
	if value == nil {
		return nil
	}

	switch v := value.(type) {
	case string:
		return sanitizeString(v)
	case bool:
		return v
	case float32:
		// Non-finite floats are unmarshalable by encoding/json: left as-is they
		// would break the stdout render and make every durable insert fail.
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return RedactedValue
		}
		return v
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return RedactedValue
		}
		return v
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return v
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano)
	case map[string]any:
		return sanitizeMap(v, depth+1)
	case map[string]string:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = sanitizeKeyedValue(key, item, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sanitizeValue(item, depth+1)
		}
		return out
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sanitizeString(item)
		}
		return out
	}

	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		// Raw bytes are payload-like by default; binary bodies do not belong in
		// the system journal even when a caller uses an innocent key.
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return RedactedValue
		}
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = sanitizeValue(rv.Index(i).Interface(), depth+1)
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return RedactedValue
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			key := iter.Key().String()
			out[key] = sanitizeKeyedValue(key, iter.Value().Interface(), depth+1)
		}
		return out
	}

	// Structs and other composite values are not rendered with fmt.Stringer:
	// domain value objects can expose user content through String().
	return RedactedValue
}

func sanitizeMap(in map[string]any, depth int) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = sanitizeKeyedValue(key, value, depth)
	}
	return out
}

func sanitizeString(value string) any {
	trimmed := strings.TrimSpace(value)
	if len(value) > maxDataStringLength || strings.HasPrefix(strings.ToLower(trimmed), "bearer ") || looksLikeJWT(trimmed) {
		return RedactedValue
	}
	return value
}

func looksLikeJWT(value string) bool {
	if !strings.HasPrefix(value, "eyJ") {
		return false
	}
	parts := strings.Split(value, ".")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] != ""
}

var exactSensitiveKeys = map[string]struct{}{
	"password": {}, "passwd": {}, "pwd": {},
	"token": {}, "access_token": {}, "refresh_token": {}, "jwt": {},
	"secret": {}, "api_key": {}, "cookie": {}, "cookies": {}, "authorization": {},
	"content": {}, "title": {}, "text": {}, "payload": {}, "body": {},
	"request_body": {}, "response_body": {}, "request_data": {}, "response_data": {},
	"headers": {}, "metadata": {},
	"error": {}, "err": {}, "traceback": {}, "stack": {},
	"url": {}, "uri": {}, "path": {},
}

var sensitiveBoundaryWords = []string{
	"password", "passwd", "pwd", "token", "jwt", "secret", "api_key", "cookie", "authorization",
	"content", "title", "text", "payload", "body", "headers", "metadata",
	"traceback", "url", "uri", "path",
}

var technicalKeySuffixes = []string{
	"_id", "_ids", "_type", "_types", "_kind", "_count", "_counts", "_length", "_len", "_size", "_bytes",
	"_ms", "_duration_ms", "_reason", "_class", "_code", "_status", "_flag", "_hit", "_attempt", "_attempts",
	"_enabled", "_disabled", "_method", "_fields", "_keys", "_present", "_retryable",
}

// IsSensitiveKey reports whether a key is payload-like under the VERIFY-LOG-1
// policy. Technical suffixes are checked first so token_lookup_type and
// content_length remain available while token/content themselves are redacted.
func IsSensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.NewReplacer("-", "_", ".", "_", " ", "_").Replace(normalized)
	if normalized == "" {
		return true
	}
	for _, suffix := range technicalKeySuffixes {
		if strings.HasSuffix(normalized, suffix) {
			return false
		}
	}
	if _, ok := exactSensitiveKeys[normalized]; ok {
		return true
	}
	for _, word := range sensitiveBoundaryWords {
		if strings.HasPrefix(normalized, word+"_") || strings.HasSuffix(normalized, "_"+word) {
			return true
		}
	}
	return false
}
