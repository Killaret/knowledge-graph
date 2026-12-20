//go:build !integration
// +build !integration

package notehandler

import (
	"context"
	"net/http"
	"testing"

	"knowledge-graph/internal/application/common"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type captureNoteEventLogger struct {
	events []common.SystemEvent
}

func (l *captureNoteEventLogger) EmitSystemEvent(_ context.Context, event common.SystemEvent) {
	l.events = append(l.events, event)
}

func installCaptureNoteLogger(h *Handler) *captureNoteEventLogger {
	logger := &captureNoteEventLogger{}
	h.SetSystemEventLogger(logger)
	return logger
}

func TestEnqueueRefreshWithDelayPreservesRequestContext(t *testing.T) {
	h, _, tq, _, _, _ := setupUnitHandler(t)
	noteID := uuid.New()
	ctx := common.WithRequestID(context.Background(), "req-refresh-suggestions")

	tq.On("EnqueueRefreshRecommendations", mock.MatchedBy(func(got context.Context) bool {
		return common.RequestIDFromContext(got) == "req-refresh-suggestions"
	}), noteID, mock.AnythingOfType("time.Duration")).Return(nil).Once()

	h.enqueueRefreshWithDelay(ctx, noteID)
	tq.AssertExpectations(t)
}

func TestCreateNoteEmitsAcceptedSystemEventWithoutUserContent(t *testing.T) {
	h, repo, tq, _, _, _ := setupUnitHandler(t)
	logger := installCaptureNoteLogger(h)
	userID := uuid.New()

	repo.On("Save", mock.Anything, mock.AnythingOfType("*note.Note")).Return(nil)
	tq.On("EnqueueExtractKeywords", mock.Anything, mock.AnythingOfType("string"), 10).Return(nil)
	tq.On("EnqueueComputeEmbedding", mock.Anything, mock.AnythingOfType("string")).Return(nil)
	tq.On("EnqueueRecalculateLinkWeights", mock.Anything, mock.AnythingOfType("uuid.UUID"), mock.AnythingOfType("time.Duration")).Return(nil)

	body := `{"title":"Private title","content":"secret body","type":"star"}`
	_, c := newContext(t, http.MethodPost, "/notes", body, userID)
	c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), "req-note-create"))
	h.Create(c)

	require.Equal(t, http.StatusCreated, c.Writer.Status())
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.create.accepted", event.Event)
	assert.Equal(t, "info", event.Level)
	assert.Equal(t, "backend", event.Service)
	assert.Equal(t, "interfaces", event.Layer)
	assert.Equal(t, "req-note-create", event.RequestID)
	assert.Equal(t, userID.String(), event.Data["user_id"])
	assert.Equal(t, "star", event.Data["type"])
	assert.Equal(t, 11, event.Data["content_length"])
	_, hasTitle := event.Data["title"]
	_, hasContent := event.Data["content"]
	assert.False(t, hasTitle)
	assert.False(t, hasContent)
}

func TestCreateNoteEmitsRejectedSystemEventWithoutUserContent(t *testing.T) {
	h, _, _, _, _, _ := setupUnitHandler(t)
	logger := installCaptureNoteLogger(h)

	body := `{"title":"","content":"secret body","type":"star"}`
	_, c := newContext(t, http.MethodPost, "/notes", body)
	c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), "req-note-reject"))
	h.Create(c)

	require.Equal(t, http.StatusBadRequest, c.Writer.Status())
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.create.rejected", event.Event)
	assert.Equal(t, "warn", event.Level)
	assert.Equal(t, "validation", event.Data["reason_class"])
	assert.Equal(t, "req-note-reject", event.RequestID)
	assert.NotContains(t, event.Data, "title")
	assert.NotContains(t, event.Data, "content")
}

func TestUpdateNoteEmitsAcceptedSystemEvent(t *testing.T) {
	h, repo, tq, _, _, _ := setupUnitHandler(t)
	logger := installCaptureNoteLogger(h)
	userID := uuid.New()
	existing := newTestNote(t, "before", "old", "star")

	repo.On("FindByID", mock.Anything, existing.ID()).Return(existing, nil)
	repo.On("Save", mock.Anything, existing).Return(nil)
	tq.On("EnqueueExtractKeywords", mock.Anything, existing.ID().String(), 10).Return(nil)
	tq.On("EnqueueComputeEmbedding", mock.Anything, existing.ID().String()).Return(nil)
	tq.On("EnqueueRecalculateLinkWeights", mock.Anything, existing.ID(), mock.AnythingOfType("time.Duration")).Return(nil)

	body := `{"title":"after"}`
	_, c := newContext(t, http.MethodPut, "/notes/"+existing.ID().String(), body, userID)
	withID(c, existing.ID())
	h.Update(c)

	require.Equal(t, http.StatusOK, c.Writer.Status())
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.update.accepted", event.Event)
	assert.Equal(t, existing.ID().String(), event.Data["note_id"])
	assert.Equal(t, userID.String(), event.Data["user_id"])
	assert.Equal(t, true, event.Data["text_changed"])
	assert.Contains(t, event.Data["changed_fields"], "title")
	assert.NotContains(t, event.Data, "title")
}

func TestDeleteNoteEmitsAcceptedSystemEvent(t *testing.T) {
	h, repo, _, _, _, _ := setupUnitHandler(t)
	logger := installCaptureNoteLogger(h)
	userID := uuid.New()
	existing := newTestNote(t, "delete me", "old", "star")

	repo.On("FindByID", mock.Anything, existing.ID()).Return(existing, nil)
	repo.On("Delete", mock.Anything, existing.ID()).Return(nil)

	_, c := newContext(t, http.MethodDelete, "/notes/"+existing.ID().String(), "", userID)
	withID(c, existing.ID())
	c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), "req-note-delete"))
	h.Delete(c)

	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.delete.accepted", event.Event)
	assert.Equal(t, existing.ID().String(), event.Data["note_id"])
	assert.Equal(t, userID.String(), event.Data["user_id"])
	assert.Equal(t, "req-note-delete", event.RequestID)
}

func TestRestoreNoteEmitsAcceptedSystemEvent(t *testing.T) {
	h, repo, _, _, _, _ := setupUnitHandler(t)
	logger := installCaptureNoteLogger(h)
	userID := uuid.New()
	id := uuid.New()

	repo.On("Restore", mock.Anything, id).Return(nil)

	_, c := newContext(t, http.MethodPost, "/notes/"+id.String()+"/restore", "", userID)
	withID(c, id)
	h.Restore(c)

	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.restore.accepted", event.Event)
	assert.Equal(t, id.String(), event.Data["note_id"])
	assert.Equal(t, userID.String(), event.Data["user_id"])
}
