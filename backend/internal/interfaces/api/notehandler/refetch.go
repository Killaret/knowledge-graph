package notehandler

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	apprefetch "knowledge-graph/internal/application/refetch"
	"knowledge-graph/internal/domain/note"
	apicommon "knowledge-graph/internal/interfaces/api/common"
)

// RefetchExtractor fetches and re-extracts the note's source URL with the
// stage-A pipeline. It is an alias of the shared application port so HTTP and
// the batch driver cannot diverge.
type RefetchExtractor = apprefetch.Extractor

// SetRefetch installs the extractor used by the re-fetch endpoints. Without
// it the endpoints answer 503 — same shape as other optional deps.
func (h *Handler) SetRefetch(x RefetchExtractor) {
	h.refetchExtractor = x
}

func (h *Handler) answerRefetchError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, apprefetch.ErrNoSourceURL):
		c.JSON(http.StatusBadRequest, gin.H{"error": "note has no source_url"})
	case errors.Is(err, apprefetch.ErrFetchFailed):
		log.Printf("Refetch: extract failed: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to fetch source page"})
	case errors.Is(err, apprefetch.ErrSaveFailed):
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
	default:
		apicommon.InternalErrorWithMessage(c, "refetched content is invalid")
	}
}

func (h *Handler) loadNoteForRefetch(c *gin.Context) (*note.Note, uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, c.Param("id")),
		})
		return nil, uuid.Nil, false
	}
	n, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return nil, uuid.Nil, false
	}
	if n == nil {
		apicommon.NotFound(c, "Note")
		return nil, uuid.Nil, false
	}
	return n, id, true
}

// RefetchPreview — POST /api/v1/notes/:id/refetch/preview
// Fetches the source page and answers with what the new version would look
// like. Pure read: nothing is written until RefetchApply.
func (h *Handler) RefetchPreview(c *gin.Context) {
	n, _, ok := h.loadNoteForRefetch(c)
	if !ok {
		return
	}
	if h.refetchExtractor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "refetch unavailable"})
		return
	}
	preview, err := apprefetch.NewService(h.refetchExtractor).Preview(c.Request.Context(), n)
	if err != nil {
		h.answerRefetchError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"suggested_title":  preview.SuggestedTitle,
		"title_candidates": preview.TitleCandidates,
		"title_source":     preview.TitleSource,
		"outline":          preview.Outline,
		"noise_dropped":    preview.NoiseDropped,
		"sections_dropped": preview.SectionsDropped,
		"length_runes":     preview.ContentRunes,
		"current_runes":    preview.CurrentRunes,
	})
}

// enqueueRefetchDerivatives spreads the post-write NLP fan-out instead of
// firing four tasks in the same instant (review 77, blocker 3: a mass run of
// 35 notes × 4 immediate tasks deadlocked the NLP service). Keywords start at
// once — nothing downstream depends on them; embedding is delayed by one
// taskDelay so the first heavy burst never coincides with normalize; normalize
// waits two taskDelays because it heads the normalize → embedding → gamma
// cascade, which then runs staggered per note. Link weights keep their
// historical taskDelay — "as is" per the recorded reconnaissance.
func (h *Handler) enqueueRefetchDerivatives(ctx context.Context, id uuid.UUID) {
	if h.taskQueue == nil {
		return
	}
	noteID := id.String()
	_ = h.taskQueue.EnqueueExtractKeywordsDelayed(ctx, noteID, 10, 0)
	_ = h.taskQueue.EnqueueComputeEmbeddingDelayed(ctx, noteID, h.taskDelay)
	_ = h.taskQueue.EnqueueNormalizeNoteDelayed(ctx, noteID, 2*h.taskDelay)
	_ = h.taskQueue.EnqueueRecalculateLinkWeights(ctx, id, h.taskDelay)
}

// RefetchApply — POST /api/v1/notes/:id/refetch
// Replaces the note content with a fresh stage-A extraction. The previous
// title+content move to metadata.previous_content — byte-for-byte for
// RefetchRestore. Optional body {"title": "..."} overrides the suggestion.
func (h *Handler) RefetchApply(c *gin.Context) {
	n, id, ok := h.loadNoteForRefetch(c)
	if !ok {
		return
	}
	if h.refetchExtractor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "refetch unavailable"})
		return
	}

	var req struct {
		Title string `json:"title"`
	}
	// Body is optional — ignore bind errors on empty bodies.
	_ = c.ShouldBindJSON(&req)

	result, err := apprefetch.NewService(h.refetchExtractor).Apply(c.Request.Context(), h.repo, n, req.Title)
	if err != nil {
		h.answerRefetchError(c, err)
		return
	}

	// Same text-changed triggers as Update: keywords, embedding, normalize,
	// link weights — the worker then re-assesses quality itself.
	h.enqueueRefetchDerivatives(c.Request.Context(), id)

	c.JSON(http.StatusOK, gin.H{
		"title":         result.Title,
		"content_runes": result.ContentRunes,
		"restorable":    result.Restorable,
	})
}

// RefetchRestore — POST /api/v1/notes/:id/refetch/restore
// Byte-for-byte restore from metadata.previous_content; drops the key so a
// second restore is a no-op answered with 404.
func (h *Handler) RefetchRestore(c *gin.Context) {
	n, id, ok := h.loadNoteForRefetch(c)
	if !ok {
		return
	}
	prev, ok := n.Metadata().Value()["previous_content"].(map[string]any)
	if !ok || prev == nil {
		apicommon.NotFound(c, "previous_content")
		return
	}
	oldContent, _ := prev["content"].(string)
	oldTitle, _ := prev["title"].(string)

	content, err := note.NewContent(oldContent)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}
	if err := n.UpdateContent(content); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}
	if oldTitle != "" {
		if title, err := note.NewTitle(oldTitle); err == nil {
			if err := n.UpdateTitle(title); err != nil {
				apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
				return
			}
		}
	}
	meta := n.Metadata().Value()
	delete(meta, "previous_content")
	newMeta, err := note.NewMetadata(meta)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}
	if err := n.UpdateMetadata(newMeta); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}
	if err := h.repo.Save(c.Request.Context(), n); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}

	h.enqueueRefetchDerivatives(c.Request.Context(), id)

	c.JSON(http.StatusOK, gin.H{"restored": true})
}
