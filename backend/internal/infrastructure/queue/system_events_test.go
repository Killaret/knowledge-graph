//go:build !integration
// +build !integration

package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"knowledge-graph/internal/application/common"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func TestAsynqClientEnqueueSuccessEmitsEventAndPropagatesRequestID(t *testing.T) {
	mr := miniredis.RunT(t)
	client, err := NewAsynqClient(mr.Addr(), false, false, false)
	require.NoError(t, err)
	defer client.Close()

	logger := &captureQueueEventLogger{}
	client.UseSystemEvents(logger, "backend")

	noteID := uuid.NewString()
	ctx := common.WithRequestID(context.Background(), "req-queue-1")
	require.NoError(t, client.EnqueueComputeEmbedding(ctx, noteID))

	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "queue.note_task.enqueued", event.Event)
	assert.Equal(t, "info", event.Level)
	assert.Equal(t, "backend", event.Service)
	assert.Equal(t, "infrastructure", event.Layer)
	assert.Equal(t, "req-queue-1", event.RequestID)
	assert.Equal(t, TypeComputeEmbedding, event.Data["task_type"])
	assert.Equal(t, noteID, event.Data["note_id"])
	assert.Equal(t, int64(0), event.Data["delay_ms"])
	assert.NotEmpty(t, event.Data["queue_task_id"])
	assert.NotContains(t, event.Data, "payload")
	assert.NotContains(t, event.Data, "content")
	assert.NotContains(t, event.Data, "title")

	inspector := asynq.NewInspector(asynq.RedisClientOpt{Addr: mr.Addr()})
	defer inspector.Close()
	tasks, err := inspector.ListPendingTasks("default")
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	assert.Equal(t, "req-queue-1", tasks[0].Headers[common.RequestIDHeader])
}

func TestAsynqClientImportBookmarksPropagatesRequestIDHeader(t *testing.T) {
	mr := miniredis.RunT(t)
	client, err := NewAsynqClient(mr.Addr(), false, false, false)
	require.NoError(t, err)
	defer client.Close()

	ctx := common.WithRequestID(context.Background(), "req-import-enqueue")
	require.NoError(t, client.EnqueueImportBookmarks(ctx, uuid.New(), "import-task-1", []byte(`[]`)))

	inspector := asynq.NewInspector(asynq.RedisClientOpt{Addr: mr.Addr()})
	defer inspector.Close()
	tasks, err := inspector.ListPendingTasks("default")
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	assert.Equal(t, TypeImportBookmarks, tasks[0].Type)
	assert.Equal(t, "req-import-enqueue", tasks[0].Headers[common.RequestIDHeader])
}

func TestAsynqClientRefreshRecommendationsPropagatesRequestID(t *testing.T) {
	mr := miniredis.RunT(t)
	client, err := NewAsynqClient(mr.Addr(), false, false, false)
	require.NoError(t, err)
	defer client.Close()

	logger := &captureQueueEventLogger{}
	client.UseSystemEvents(logger, "backend")

	noteID := uuid.New()
	ctx := common.WithRequestID(context.Background(), "req-refresh-1")
	require.NoError(t, client.EnqueueRefreshRecommendations(ctx, noteID, 0))

	require.Len(t, logger.events, 1)
	assert.Equal(t, "queue.note_task.enqueued", logger.events[0].Event)
	assert.Equal(t, TypeRefreshRecommendations, logger.events[0].Data["task_type"])
	assert.Equal(t, noteID.String(), logger.events[0].Data["note_id"])

	inspector := asynq.NewInspector(asynq.RedisClientOpt{Addr: mr.Addr()})
	defer inspector.Close()
	tasks, err := inspector.ListPendingTasks("default")
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	assert.Equal(t, "req-refresh-1", tasks[0].Headers[common.RequestIDHeader])
}

func TestAsynqClientEnqueueFailureEmitsEventWithoutPayload(t *testing.T) {
	client, err := NewAsynqClient("127.0.0.1:1", false, false, false)
	require.NoError(t, err)
	defer client.Close()

	logger := &captureQueueEventLogger{}
	client.UseSystemEvents(logger, "backend")

	ctx, cancel := context.WithTimeout(common.WithRequestID(context.Background(), "req-queue-fail"), 300*time.Millisecond)
	defer cancel()
	noteID := uuid.NewString()
	err = client.EnqueueComputeEmbedding(ctx, noteID)
	require.Error(t, err)

	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "queue.note_task.enqueue_failed", event.Event)
	assert.Equal(t, "error", event.Level)
	assert.Equal(t, "backend", event.Service)
	assert.Equal(t, "infrastructure", event.Layer)
	assert.Equal(t, "req-queue-fail", event.RequestID)
	assert.Equal(t, TypeComputeEmbedding, event.Data["task_type"])
	assert.Equal(t, noteID, event.Data["note_id"])
	assert.NotEmpty(t, event.Data["error_class"])
	assert.NotContains(t, event.Data, "payload")
	assert.NotContains(t, event.Data, "error")
	assert.NotContains(t, event.Data, "content")
}

func TestQueueToWorkerKeepsRequestIDAndQueueTaskID(t *testing.T) {
	mr := miniredis.RunT(t)
	client, err := NewAsynqClient(mr.Addr(), false, false, false)
	require.NoError(t, err)
	defer client.Close()

	enqueueLogger := &captureQueueEventLogger{}
	client.UseSystemEvents(enqueueLogger, "backend")
	workerLogger := &captureQueueEventLogger{}
	workerDone := make(chan struct{}, 1)
	workerLogger.onEvent = func(event common.SystemEvent) {
		if event.Event == "worker.task.completed" {
			select {
			case workerDone <- struct{}{}:
			default:
			}
		}
	}

	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeComputeEmbedding, InstrumentNoteTaskHandler(TypeComputeEmbedding, workerLogger, func(context.Context, *asynq.Task) error {
		return nil
	}))
	server := asynq.NewServer(asynq.RedisClientOpt{Addr: mr.Addr()}, asynq.Config{
		Concurrency:       1,
		Queues:            map[string]int{"default": 1},
		TaskCheckInterval: 10 * time.Millisecond,
		ShutdownTimeout:   100 * time.Millisecond,
	})
	require.NoError(t, server.Start(mux))
	t.Cleanup(server.Shutdown)

	noteID := uuid.NewString()
	ctx := common.WithRequestID(context.Background(), "req-end-to-end-1")
	require.NoError(t, client.EnqueueComputeEmbedding(ctx, noteID))

	select {
	case <-workerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not complete the enqueued note task")
	}

	require.Len(t, enqueueLogger.events, 1)
	require.Len(t, workerLogger.events, 2)
	enqueued := enqueueLogger.events[0]
	started := workerLogger.events[0]
	completed := workerLogger.events[1]
	assert.Equal(t, "req-end-to-end-1", enqueued.RequestID)
	assert.Equal(t, enqueued.RequestID, started.RequestID)
	assert.Equal(t, enqueued.RequestID, completed.RequestID)
	assert.NotEmpty(t, enqueued.Data["queue_task_id"])
	assert.Equal(t, enqueued.Data["queue_task_id"], started.Data["queue_task_id"])
	assert.Equal(t, enqueued.Data["queue_task_id"], completed.Data["queue_task_id"])
	assert.Equal(t, noteID, started.Data["note_id"])
}

func TestInstrumentNoteTaskHandlerEmitsStartedAndCompletedWithCorrelation(t *testing.T) {
	logger := &captureQueueEventLogger{}
	noteID := uuid.NewString()
	payload := []byte(`{"note_id":"` + noteID + `"}`)
	task := asynq.NewTaskWithHeaders(TypeComputeEmbedding, payload, map[string]string{
		common.RequestIDHeader: "req-worker-1",
	})

	handlerSawRequestID := ""
	handler := func(ctx context.Context, _ *asynq.Task) error {
		handlerSawRequestID = common.RequestIDFromContext(ctx)
		return nil
	}

	wrapped := InstrumentNoteTaskHandler(TypeComputeEmbedding, logger, handler)
	require.NoError(t, wrapped(context.Background(), task))
	assert.Equal(t, "req-worker-1", handlerSawRequestID)

	require.Len(t, logger.events, 2)
	started := logger.events[0]
	assert.Equal(t, "worker.task.started", started.Event)
	assert.Equal(t, "info", started.Level)
	assert.Equal(t, "worker", started.Service)
	assert.Equal(t, "worker", started.Layer)
	assert.Equal(t, "req-worker-1", started.RequestID)
	assert.Equal(t, TypeComputeEmbedding, started.Data["task_type"])
	assert.Equal(t, noteID, started.Data["note_id"])
	assert.Equal(t, 1, started.Data["attempt"])
	assert.NotContains(t, started.Data, "payload")

	completed := logger.events[1]
	assert.Equal(t, "worker.task.completed", completed.Event)
	assert.Equal(t, "info", completed.Level)
	assert.Equal(t, "worker", completed.Service)
	assert.Equal(t, "req-worker-1", completed.RequestID)
	assert.Equal(t, TypeComputeEmbedding, completed.Data["task_type"])
	assert.Equal(t, noteID, completed.Data["note_id"])
	assert.Equal(t, "success", completed.Data["outcome"])
	assert.Contains(t, completed.Data, "duration_ms")
	assert.NotContains(t, completed.Data, "payload")
	assert.NotContains(t, completed.Data, "content")
	assert.NotContains(t, completed.Data, "title")
}

func TestInstrumentNoteTaskHandlerFailureDoesNotLeakErrorOrPayload(t *testing.T) {
	logger := &captureQueueEventLogger{}
	noteID := uuid.NewString()
	payload := []byte(`{"note_id":"` + noteID + `","text":"secret payload text"}`)
	task := asynq.NewTaskWithHeaders(TypeExtractKeywords, payload, map[string]string{
		common.RequestIDHeader: "req-worker-fail",
	})

	handlerErr := errors.New("database password=secret-value")
	handler := func(context.Context, *asynq.Task) error { return handlerErr }
	wrapped := InstrumentNoteTaskHandler(TypeExtractKeywords, logger, handler)
	err := wrapped(context.Background(), task)
	require.ErrorIs(t, err, handlerErr)

	require.Len(t, logger.events, 2)
	assert.Equal(t, "worker.task.started", logger.events[0].Event)
	failed := logger.events[1]
	assert.Equal(t, "worker.task.failed", failed.Event)
	assert.Equal(t, "error", failed.Level)
	assert.Equal(t, "worker", failed.Service)
	assert.Equal(t, "worker", failed.Layer)
	assert.Equal(t, "req-worker-fail", failed.RequestID)
	assert.Equal(t, TypeExtractKeywords, failed.Data["task_type"])
	assert.Equal(t, noteID, failed.Data["note_id"])
	assert.Equal(t, "handler_error", failed.Data["error_class"])
	assert.Equal(t, 1, failed.Data["attempt"])
	assert.Equal(t, true, failed.Data["retryable"])
	assert.NotContains(t, failed.Data, "payload")
	assert.NotContains(t, failed.Data, "error")
	assert.NotContains(t, failed.Data, "text")
}

func TestInstrumentNoteTaskHandlerInvalidPayloadEmitsOnlyFailure(t *testing.T) {
	tests := []struct {
		name       string
		payload    string
		errorClass string
	}{
		{"invalid json", `not-json`, "payload_invalid_json"},
		{"invalid note id", `{"note_id":"not-a-uuid","text":"secret"}`, "invalid_note_id"},
		{"missing note id", `{"top_n":10}`, "missing_note_id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := &captureQueueEventLogger{}
			task := asynq.NewTask(TypeComputeEmbedding, []byte(tt.payload))
			called := false
			wrapped := InstrumentNoteTaskHandler(TypeComputeEmbedding, logger, func(context.Context, *asynq.Task) error {
				called = true
				return nil
			})

			err := wrapped(context.Background(), task)
			require.Error(t, err)
			assert.False(t, called)
			require.Len(t, logger.events, 1)
			failed := logger.events[0]
			assert.Equal(t, "worker.task.failed", failed.Event)
			assert.Equal(t, tt.errorClass, failed.Data["error_class"])
			assert.Equal(t, TypeComputeEmbedding, failed.Data["task_type"])
			assert.NotContains(t, failed.Data, "note_id")
			assert.NotContains(t, failed.Data, "payload")
			assert.NotContains(t, failed.Data, "text")
		})
	}
}
