package middleware

import (
	"context"
	"net/http"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/domain/note"
	apicommon "knowledge-graph/internal/interfaces/api/common"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// NoteAccessLevel selects how a /notes/:id route is authorized.
type NoteAccessLevel int

const (
	// NoteAccessRead allows the owner and, for public notes, any caller —
	// including anonymous ones once the route leaves JWT protection.
	NoteAccessRead NoteAccessLevel = iota
	// NoteAccessWrite allows only the owner, regardless of visibility.
	// Use it for mutations and for owner-scoped views (shares, drafts).
	NoteAccessWrite
	// NoteAccessWriteIncludeDeleted is owner-only like NoteAccessWrite, but
	// the lookup sees soft-deleted notes — the restore route's target sits
	// in the trash. It needs a repository that implements
	// FindByIDIncludingDeleted; one that does not fails loudly with 500.
	NoteAccessWriteIncludeDeleted
)

// deletedAwareNoteRepo is the extra lookup the trash-level access check asks
// for. It lives on the concrete repositories (PurgeDeletedBefore precedent)
// rather than the domain interface.
type deletedAwareNoteRepo interface {
	FindByIDIncludingDeleted(ctx context.Context, id uuid.UUID) (*note.Note, error)
}

// RequireNoteAccess enforces object-level authorization on routes carrying
// a note id in the `:id` param. Every refusal answers 404 — the existence of
// someone else's private note must not be confirmable. The SKIP_AUTH test
// bypass is honored so the E2E suite keeps working against seeded data.
func RequireNoteAccess(noteRepo note.Repository, access NoteAccessLevel, loggers ...common.SystemEventLogger) gin.HandlerFunc {
	var systemEventLogger common.SystemEventLogger
	if len(loggers) > 0 {
		systemEventLogger = loggers[0]
	}
	return func(c *gin.Context) {
		if IsSkipAuth(c.Request.Context()) {
			c.Next()
			return
		}

		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			// Not a UUID — let the handler keep producing its 400.
			c.Next()
			return
		}

		var n *note.Note
		if access == NoteAccessWriteIncludeDeleted {
			dr, ok := noteRepo.(deletedAwareNoteRepo)
			if !ok {
				apicommon.InternalErrorWithMessage(c, "note repository cannot see deleted notes")
				c.Abort()
				return
			}
			n, err = dr.FindByIDIncludingDeleted(c.Request.Context(), id)
		} else {
			n, err = noteRepo.FindByID(c.Request.Context(), id)
		}
		if err != nil {
			apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
			c.Abort()
			return
		}
		if n == nil {
			_, authed := GetUserID(c)
			emitNoteAccessDenied(c, systemEventLogger, id.String(), "not_found", access, authed, false)
			apicommon.NotFound(c, "Note")
			c.Abort()
			return
		}

		// Ownership requires an authenticated identity: the test stack's
		// seeded user legitimately authenticates as uuid.Nil, while an
		// anonymous request has no identity at all and owns nothing.
		userID, authed := GetUserID(c)
		owned := authed && n.IsOwnedBy(userID)
		allowed := owned ||
			(access == NoteAccessRead && c.Request.Method == http.MethodGet && n.IsPublic())
		if !allowed {
			reasonClass := "access_level_denied"
			if access == NoteAccessRead && c.Request.Method == http.MethodGet && !n.IsPublic() {
				reasonClass = "foreign_private"
			}
			emitNoteAccessDenied(c, systemEventLogger, id.String(), reasonClass, access, authed, n.IsPublic())
			apicommon.NotFound(c, "Note")
			c.Abort()
			return
		}

		c.Next()
	}
}
