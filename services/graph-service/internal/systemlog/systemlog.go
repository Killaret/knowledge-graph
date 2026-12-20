// Package systemlog provides the VERIFY-LOG-1 JSON envelope for graph-service.
// Graph-service has no decision events in the current inventory; this package
// is the aligned seam future emitters must use instead of inventing a second
// envelope.
package systemlog

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"time"
)

// Event is the VERIFY-LOG-1 decision-event envelope. It intentionally mirrors
// scripts/verify/event-schema.json field for field.
type Event struct {
	TS        string         `json:"ts"`
	Level     string         `json:"level"`
	Service   string         `json:"service"`
	Event     string         `json:"event"`
	Msg       string         `json:"msg"`
	Layer     string         `json:"layer"`
	RequestID string         `json:"request_id"`
	Data      map[string]any `json:"data"`
}

// NewEvent constructs an envelope with the graph-service identity filled in.
func NewEvent(level, eventName, msg, layer, requestID string, data map[string]any) Event {
	if data == nil {
		data = map[string]any{}
	}
	return Event{
		TS:        time.Now().UTC().Format(time.RFC3339Nano),
		Level:     level,
		Service:   "graph-service",
		Event:     eventName,
		Msg:       msg,
		Layer:     layer,
		RequestID: requestID,
		Data:      data,
	}
}

// Emit renders one event through a slog logger already configured with
// NewJSONHandler. It is not used for ordinary operational chatter: only
// events present in docs/verify/decision-inventory.md may be emitted.
func Emit(ctx context.Context, logger *slog.Logger, event Event) {
	if logger == nil {
		logger = slog.Default()
	}
	logger.LogAttrs(ctx, parseLevel(event.Level), event.Msg,
		slog.String("service", event.Service),
		slog.String("event", event.Event),
		slog.String("layer", event.Layer),
		slog.String("request_id", event.RequestID),
		slog.Any("data", event.Data),
	)
}

// NewJSONHandler returns the same envelope naming as backend systemlog:
// time is ts and levels are lowercase.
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

func parseLevel(level string) slog.Level {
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
