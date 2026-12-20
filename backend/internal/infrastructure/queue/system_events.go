package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"knowledge-graph/internal/application/common"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

const (
	systemEventQueueNoteTaskEnqueued      = "queue.note_task.enqueued"
	systemEventQueueNoteTaskEnqueueFailed = "queue.note_task.enqueue_failed"
	systemEventWorkerTaskStarted          = "worker.task.started"
	systemEventWorkerTaskCompleted        = "worker.task.completed"
	systemEventWorkerTaskFailed           = "worker.task.failed"
	systemEventWorkerEmbeddingRequested   = "worker.embedding.requested"
	systemEventWorkerEmbeddingCompleted   = "worker.embedding.completed"
	systemEventWorkerEmbeddingFailed      = "worker.embedding.failed"
	systemEventWorkerAutosyncStarted      = "worker.autosync.started"
	systemEventWorkerAutosyncCompleted    = "worker.autosync.completed"
	systemEventWorkerAutosyncFailed       = "worker.autosync.failed"
)

// UseSystemEvents installs the VERIFY-LOG-1 decision-event port on the queue
// client. service identifies the emitting process; in the VERIFY-LOG-1
// inventory DP-020/DP-021 are emitted by the backend contour.
func (c *AsynqClient) UseSystemEvents(logger common.SystemEventLogger, service string) {
	c.systemEventLogger = logger
	c.systemEventService = service
}

func (c *AsynqClient) systemEventsService() string {
	if c.systemEventService != "" {
		return c.systemEventService
	}
	return "backend"
}

func noteTaskHeaders(ctx context.Context) map[string]string {
	requestID := common.RequestIDFromContext(ctx)
	if requestID == "" {
		return nil
	}
	return map[string]string{common.RequestIDHeader: requestID}
}

func enqueueErrorClass(err error) string {
	switch {
	case errors.Is(err, asynq.ErrDuplicateTask):
		return "duplicate_task"
	case errors.Is(err, asynq.ErrTaskIDConflict):
		return "task_id_conflict"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	default:
		return "enqueue_error"
	}
}

func (c *AsynqClient) emitQueueNoteTaskEvent(ctx context.Context, level, eventName, msg string, data map[string]any) {
	common.EmitSystemEvent(ctx, c.systemEventLogger, common.SystemEvent{
		Level: level, Service: c.systemEventsService(), Event: eventName, Msg: msg, Layer: "infrastructure", Data: data,
	})
}

func (c *AsynqClient) emitQueueEnqueueFailed(ctx context.Context, taskType, noteID, errorClass string, delay time.Duration) {
	c.emitQueueNoteTaskEvent(ctx, "error", systemEventQueueNoteTaskEnqueueFailed, "note task enqueue failed", map[string]any{
		"task_type":   taskType,
		"note_id":     noteID,
		"error_class": errorClass,
		"delay_ms":    delay.Milliseconds(),
	})
}

// enqueueBuiltNoteTask is the single decision point for DP-020/DP-021: every
// instrumented note post-processing task either receives a queue id here or
// leaves an explicit enqueue-failure event. The payload itself is deliberately
// absent from event data because several task types carry user text downstream.
func (c *AsynqClient) enqueueBuiltNoteTask(ctx context.Context, taskType, noteID string, delay time.Duration, task *asynq.Task, buildErr error, opts ...asynq.Option) error {
	if buildErr != nil {
		c.emitQueueEnqueueFailed(ctx, taskType, noteID, "marshal_error", delay)
		return buildErr
	}
	if task == nil {
		err := errors.New("note task is nil")
		c.emitQueueEnqueueFailed(ctx, taskType, noteID, "missing_task", delay)
		return err
	}

	info, err := c.client.EnqueueContext(ctx, task, opts...)
	if err != nil {
		c.emitQueueEnqueueFailed(ctx, taskType, noteID, enqueueErrorClass(err), delay)
		return err
	}

	data := map[string]any{
		"task_type": taskType,
		"note_id":   noteID,
		"delay_ms":  delay.Milliseconds(),
	}
	if info != nil {
		data["queue_task_id"] = info.ID
	}
	c.emitQueueNoteTaskEvent(ctx, "info", systemEventQueueNoteTaskEnqueued, "note task enqueued", data)
	return nil
}

func (c *AsynqClient) enqueueNoteTaskPayload(ctx context.Context, taskType, noteID string, payload any, delay time.Duration, opts ...asynq.Option) error {
	body, err := json.Marshal(payload)
	if err != nil {
		c.emitQueueEnqueueFailed(ctx, taskType, noteID, "marshal_error", delay)
		return err
	}
	if delay > 0 {
		opts = append([]asynq.Option{asynq.ProcessIn(delay)}, opts...)
	}
	task := asynq.NewTaskWithHeaders(taskType, body, noteTaskHeaders(ctx), opts...)
	return c.enqueueBuiltNoteTask(ctx, taskType, noteID, delay, task, nil)
}

type noteTaskPayloadEnvelope struct {
	NoteID string `json:"note_id"`
}

func inspectNoteTaskPayload(payload []byte) (noteID string, errorClass string) {
	var envelope noteTaskPayloadEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return "", "payload_invalid_json"
	}
	if envelope.NoteID == "" {
		return "", "missing_note_id"
	}
	if _, err := uuid.Parse(envelope.NoteID); err != nil {
		return "", "invalid_note_id"
	}
	return envelope.NoteID, ""
}

func requestIDFromAsynqTask(task *asynq.Task) string {
	if task == nil {
		return ""
	}
	for key, value := range task.Headers() {
		if strings.EqualFold(key, common.RequestIDHeader) {
			return value
		}
	}
	return ""
}

func workerTaskAttempt(ctx context.Context) int {
	retried, ok := asynq.GetRetryCount(ctx)
	if !ok {
		return 1
	}
	return retried + 1
}

func workerTaskRetryable(ctx context.Context, err error) bool {
	if err != nil && errors.Is(err, asynq.SkipRetry) {
		return false
	}
	maxRetry, maxOK := asynq.GetMaxRetry(ctx)
	retried, retryOK := asynq.GetRetryCount(ctx)
	if !maxOK || !retryOK {
		// Unit tests invoke handlers without asynq metadata. Asynq's production
		// default is retryable, so absence of metadata must not understate risk.
		return true
	}
	return retried < maxRetry
}

func workerErrorClass(err error) string {
	switch {
	case errors.Is(err, asynq.SkipRetry):
		return "non_retryable_handler_error"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	default:
		return "handler_error"
	}
}

func emitWorkerTaskEvent(ctx context.Context, logger common.SystemEventLogger, level, eventName, msg string, data map[string]any) {
	common.EmitSystemEvent(ctx, logger, common.SystemEvent{
		Level: level, Service: "worker", Event: eventName, Msg: msg, Layer: "worker", Data: data,
	})
}

func workerTaskBaseData(ctx context.Context, taskType, noteID string) map[string]any {
	data := map[string]any{
		"task_type": taskType,
		"attempt":   workerTaskAttempt(ctx),
	}
	if noteID != "" {
		data["note_id"] = noteID
	}
	if queueTaskID, ok := asynq.GetTaskID(ctx); ok {
		data["queue_task_id"] = queueTaskID
	}
	return data
}

// InstrumentNoteTaskHandler wraps one asynq note-task handler with the
// DP-022/023/024 lifecycle events. The request id travels in asynq headers,
// not in the payload, so older queued payloads remain compatible and user text
// never becomes correlation metadata.
func InstrumentNoteTaskHandler(taskType string, logger common.SystemEventLogger, handler func(context.Context, *asynq.Task) error) func(context.Context, *asynq.Task) error {
	return func(ctx context.Context, task *asynq.Task) error {
		if ctx == nil {
			ctx = context.Background()
		}
		if requestID := requestIDFromAsynqTask(task); requestID != "" {
			ctx = common.WithRequestID(ctx, requestID)
		}

		noteID, payloadErrorClass := inspectNoteTaskPayload(task.Payload())
		startedAt := time.Now()
		if payloadErrorClass != "" {
			data := workerTaskBaseData(ctx, taskType, "")
			data["error_class"] = payloadErrorClass
			data["retryable"] = workerTaskRetryable(ctx, nil)
			emitWorkerTaskEvent(ctx, logger, "error", systemEventWorkerTaskFailed, "note task failed", data)
			return fmt.Errorf("%s payload invalid: %s", taskType, payloadErrorClass)
		}

		startData := workerTaskBaseData(ctx, taskType, noteID)
		emitWorkerTaskEvent(ctx, logger, "info", systemEventWorkerTaskStarted, "note task started", startData)

		err := handler(ctx, task)
		durationMS := time.Since(startedAt).Milliseconds()
		if err != nil {
			data := workerTaskBaseData(ctx, taskType, noteID)
			data["error_class"] = workerErrorClass(err)
			data["retryable"] = workerTaskRetryable(ctx, err)
			data["duration_ms"] = durationMS
			emitWorkerTaskEvent(ctx, logger, "error", systemEventWorkerTaskFailed, "note task failed", data)
			return err
		}

		data := workerTaskBaseData(ctx, taskType, noteID)
		data["outcome"] = "success"
		data["duration_ms"] = durationMS
		emitWorkerTaskEvent(ctx, logger, "info", systemEventWorkerTaskCompleted, "note task completed", data)
		return nil
	}
}
