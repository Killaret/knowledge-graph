package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/auth"
	"knowledge-graph/internal/domain/note"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type captureMiddlewareEvents struct {
	events []common.SystemEvent
}

func (l *captureMiddlewareEvents) EmitSystemEvent(_ context.Context, event common.SystemEvent) {
	l.events = append(l.events, event)
}

func TestJWTAuthEmitsTokenRejectedWithoutTokenValue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	jwtManager := auth.NewJWTManager("test-secret", 24*3600, 7*24*3600)
	logger := &captureMiddlewareEvents{}
	config := DefaultJWTConfig(jwtManager, nil)
	config.SystemEventLogger = logger

	r := gin.New()
	r.Use(RequestIDMiddleware(), JWTAuth(config))
	r.GET("/api/v1/notes", func(c *gin.Context) { c.Status(http.StatusOK) })

	const secretToken = "invalid-token-value-that-must-not-be-logged"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notes", nil)
	req.Header.Set("Authorization", "Bearer "+secretToken)
	req.Header.Set(common.RequestIDHeader, "req-auth-reject-1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "auth.token.rejected", event.Event)
	assert.Equal(t, "warn", event.Level)
	assert.Equal(t, "backend", event.Service)
	assert.Equal(t, "interfaces", event.Layer)
	assert.Equal(t, "req-auth-reject-1", event.RequestID)
	assert.Equal(t, "/api/v1/notes", event.Data["route_template"])
	assert.Equal(t, "invalid_or_expired", event.Data["reason_class"])
	assert.Equal(t, "header", event.Data["token_lookup_type"])
	for key, value := range event.Data {
		assert.NotContains(t, value, secretToken, "key %s must not carry token material", key)
	}
}

func TestRequireNoteAccessEmitsDeniedWithoutContent(t *testing.T) {
	owner := uuid.New()
	stranger := uuid.New()
	private := makeNote(t, owner, false)
	repo := &stubNoteRepo{byID: map[uuid.UUID]*note.Note{private.ID(): private}, deleted: map[uuid.UUID]bool{}}
	logger := &captureMiddlewareEvents{}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestIDMiddleware(), func(c *gin.Context) {
		c.Set(ContextUserIDKey, stranger)
		c.Next()
	})
	r.GET("/notes/:id", RequireNoteAccess(repo, NoteAccessRead, logger), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/notes/"+private.ID().String(), nil)
	req.Header.Set(common.RequestIDHeader, "req-note-denied-1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusNotFound, w.Code)
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "note.access.denied", event.Event)
	assert.Equal(t, "warn", event.Level)
	assert.Equal(t, "req-note-denied-1", event.RequestID)
	assert.Equal(t, private.ID().String(), event.Data["note_id"])
	assert.Equal(t, "/notes/:id", event.Data["route_template"])
	assert.Equal(t, "read", event.Data["access_level"])
	assert.Equal(t, true, event.Data["authenticated"])
	assert.Equal(t, false, event.Data["public"])
	assert.NotContains(t, event.Data, "title")
	assert.NotContains(t, event.Data, "content")
}
