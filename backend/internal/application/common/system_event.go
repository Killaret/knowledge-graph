package common

import "context"

// SystemEvent is the application-level decision event envelope defined by
// VERIFY-LOG-1. Infrastructure adapters render it to stdout or durable storage.
type SystemEvent struct {
	Level     string
	Service   string
	Event     string
	Msg       string
	Layer     string
	RequestID string
	Data      map[string]any
}

// SystemEventLogger is the application port for decision events. Logging must
// never change the outcome of business logic, so emission has no error return.
type SystemEventLogger interface {
	EmitSystemEvent(ctx context.Context, event SystemEvent)
}

// NoopSystemEventLogger is used in tests and optional wiring paths where no
// decision-event backend is installed.
type NoopSystemEventLogger struct{}

func (NoopSystemEventLogger) EmitSystemEvent(context.Context, SystemEvent) {}

// EmitSystemEvent fills the correlation id from context and emits through the
// installed port. A nil logger means instrumentation is intentionally disabled
// in a unit test wiring path.
func EmitSystemEvent(ctx context.Context, logger SystemEventLogger, event SystemEvent) {
	if logger == nil {
		return
	}
	if event.RequestID == "" {
		event.RequestID = RequestIDFromContext(ctx)
	}
	logger.EmitSystemEvent(ctx, event)
}
