package queue

import (
	"context"

	"knowledge-graph/internal/application/common"
)

// captureQueueEventLogger is shared by unit (!integration) and integration-tagged
// tests in this package, so it must live in an untagged test file: under
// `go test -tags=integration` the !integration files are not compiled.
type captureQueueEventLogger struct {
	events  []common.SystemEvent
	onEvent func(common.SystemEvent)
}

func (l *captureQueueEventLogger) EmitSystemEvent(_ context.Context, event common.SystemEvent) {
	l.events = append(l.events, event)
	if l.onEvent != nil {
		l.onEvent(event)
	}
}
