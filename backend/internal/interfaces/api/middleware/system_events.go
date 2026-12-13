package middleware

import (
	"context"

	"knowledge-graph/internal/application/common"

	"github.com/gin-gonic/gin"
)

func emitMiddlewareSystemEvent(ctx context.Context, logger common.SystemEventLogger, event common.SystemEvent) {
	common.EmitSystemEvent(ctx, logger, event)
}

func middlewareRouteTemplate(c *gin.Context) string {
	if path := c.FullPath(); path != "" {
		return path
	}
	return "unmatched"
}

func emitAuthTokenRejected(c *gin.Context, logger common.SystemEventLogger, reasonClass, tokenLookup string) {
	emitMiddlewareSystemEvent(c.Request.Context(), logger, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "auth.token.rejected", Msg: "token rejected", Layer: "interfaces",
		Data: map[string]any{
			"route_template":    middlewareRouteTemplate(c),
			"reason_class":      reasonClass,
			"token_lookup_type": tokenLookup,
		},
	})
}

func noteAccessLevelName(access NoteAccessLevel) string {
	switch access {
	case NoteAccessRead:
		return "read"
	case NoteAccessWrite:
		return "write"
	case NoteAccessWriteIncludeDeleted:
		return "write_include_deleted"
	default:
		return "unknown"
	}
}

func emitNoteAccessDenied(c *gin.Context, logger common.SystemEventLogger, noteID, reasonClass string, access NoteAccessLevel, authenticated, public bool) {
	emitMiddlewareSystemEvent(c.Request.Context(), logger, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.access.denied", Msg: "note access denied", Layer: "interfaces",
		Data: map[string]any{
			"note_id":        noteID,
			"route_template": middlewareRouteTemplate(c),
			"access_level":   noteAccessLevelName(access),
			"authenticated":  authenticated,
			"public":         public,
			"reason_class":   reasonClass,
		},
	})
}
