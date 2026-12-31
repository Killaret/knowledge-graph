package notehandler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"knowledge-graph/internal/application/achievement"
	appcache "knowledge-graph/internal/application/cache"
	"knowledge-graph/internal/application/comet"
	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/application/contentstatus"
	importer "knowledge-graph/internal/application/import"
	graphQueries "knowledge-graph/internal/application/queries/graph"
	"knowledge-graph/internal/application/recommendation"
	"knowledge-graph/internal/config"
	dcache "knowledge-graph/internal/domain/cache"
	graphdomain "knowledge-graph/internal/domain/graph"
	"knowledge-graph/internal/domain/link"
	"knowledge-graph/internal/domain/note"
	apicommon "knowledge-graph/internal/interfaces/api/common"
	"knowledge-graph/internal/interfaces/api/common/validation"
	"knowledge-graph/internal/interfaces/api/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	repo               note.Repository
	linkRepo           link.Repository
	taskQueue          common.TaskQueue
	suggestionsHandler *graphQueries.GetSuggestionsHandler
	affectedNotesSvc   *recommendation.AffectedNotesService
	taskDelay          time.Duration
	recRepo            recommendation.Repository
	embeddingRepo      recommendation.EmbeddingRepository
	cacheClient        dcache.CacheClient
	cfg                *config.Config
	graphCache         *appcache.GraphCache
	achievementService *achievement.Service
	importSvc          *importer.Service

	// NOTE-QUALITY-1 — installed by SetQuality; disabled = zero deps.
	qualityEnabled bool
	qualityReader  QualityReader
	qualityEnq     QualityEnqueuer

	// Re-fetch (NOTE-QUALITY-1 part 3) — installed by SetRefetch.
	refetchExtractor RefetchExtractor

	systemEventLogger common.SystemEventLogger
}

// SuggestionsResponse represents the response for recommendations
type SuggestionsResponse struct {
	Suggestions []Suggestion `json:"suggestions"`
	GeneratedAt time.Time    `json:"generated_at,omitempty"`
}

// Suggestion represents a single recommendation
type Suggestion struct {
	NoteID string  `json:"note_id"`
	Title  string  `json:"title"`
	Score  float64 `json:"score"`
}

func getUserIDString(c *gin.Context) string {
	if userID, exists := middleware.GetUserID(c); exists && userID != uuid.Nil {
		return userID.String()
	}
	return ""
}

func New(repo note.Repository, taskQueue common.TaskQueue, suggestionsHandler *graphQueries.GetSuggestionsHandler, affectedNotesSvc *recommendation.AffectedNotesService, taskDelay time.Duration, recRepo recommendation.Repository, embeddingRepo recommendation.EmbeddingRepository, cacheClient dcache.CacheClient, cfg *config.Config, graphCache *appcache.GraphCache, achievementService *achievement.Service, importSvc *importer.Service) *Handler {
	return &Handler{
		repo:               repo,
		taskQueue:          taskQueue,
		suggestionsHandler: suggestionsHandler,
		affectedNotesSvc:   affectedNotesSvc,
		taskDelay:          taskDelay,
		recRepo:            recRepo,
		embeddingRepo:      embeddingRepo,
		cacheClient:        cacheClient,
		cfg:                cfg,
		graphCache:         graphCache,
		achievementService: achievementService,
		importSvc:          importSvc,
	}
}

// SetLinkRepository sets the optional link repository used by batch/import handlers.
func (h *Handler) SetLinkRepository(repo link.Repository) {
	h.linkRepo = repo
}

// enqueueRecommendationTasks queues recommendation refresh tasks for affected notes
func (h *Handler) enqueueRecommendationTasks(ctx context.Context, noteID uuid.UUID) {
	if h.affectedNotesSvc == nil || h.taskQueue == nil {
		return
	}

	affected, err := h.affectedNotesSvc.GetAffectedNotes(ctx, noteID)
	if err != nil {
		// Log error but don't fail the request
		return
	}

	for _, nid := range affected {
		if err := h.taskQueue.EnqueueRefreshRecommendations(ctx, nid, h.taskDelay); err != nil {
			// Log error but continue
			_ = err
		}
	}
}

// enqueueBackupOnNoteChange schedules a database backup after note mutations.
// Multiple changes within the unique window are deduplicated by the task queue.
func (h *Handler) enqueueBackupOnNoteChange(ctx context.Context) {
	if h.taskQueue == nil {
		return
	}
	if err := h.taskQueue.EnqueueBackupOnNoteChange(ctx); err != nil {
		log.Printf("[NoteHandler] Failed to enqueue backup on note change: %v", err)
	}
}

// enqueueCometReminder schedules comet:remind when the note has a reminder
// moment (COMET-1 stage C). Stale tasks no-op at fire time, so re-enqueueing
// on every save is the reschedule mechanism — no cancellation needed.
func (h *Handler) enqueueCometReminder(ctx context.Context, n *note.Note) {
	if h.taskQueue == nil || n == nil || n.DoneAt() != nil {
		return
	}
	remindAt := n.RemindAt()
	if remindAt == nil {
		return
	}
	if err := h.taskQueue.EnqueueCometRemind(ctx, n.ID(), *remindAt); err != nil {
		log.Printf("[NoteHandler] Failed to enqueue comet reminder for %s: %v", n.ID(), err)
	}
}

// nullableTime distinguishes "key absent" from "key null" in JSON: absent keeps
// the stored value, null or "" clears it, an RFC 3339 string sets it.
// COMET-1 этап A.
type nullableTime struct {
	present bool
	value   *time.Time
}

func (n *nullableTime) UnmarshalJSON(b []byte) error {
	n.present = true
	var s string
	if string(b) != "null" {
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("must be an RFC 3339 datetime string or null")
		}
	}
	if s == "" {
		n.value = nil
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return fmt.Errorf("must be an RFC 3339 datetime: %w", err)
	}
	n.value = &t
	return nil
}

// nullableInt64 — same presence semantics for integer fields; rejects negative
// values (a reminder offset cannot be negative).
type nullableInt64 struct {
	present bool
	value   *int64
}

func (n *nullableInt64) UnmarshalJSON(b []byte) error {
	n.present = true
	if string(b) == "null" {
		n.value = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("must be a non-negative integer number of seconds or null")
	}
	if v < 0 {
		return fmt.Errorf("must not be negative")
	}
	n.value = &v
	return nil
}

type createNoteRequest struct {
	Title               string                 `json:"title" binding:"required,max=200"`
	Content             string                 `json:"content" binding:"omitempty,max=50000"`
	Type                string                 `json:"type" binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
	Metadata            map[string]interface{} `json:"metadata"`
	DueAt               nullableTime           `json:"due_at"`
	RemindBeforeSeconds nullableInt64          `json:"remind_before_seconds"`
	DoneAt              nullableTime           `json:"done_at"`
}

type deleteBatchRequest struct {
	IDs []string `json:"ids" binding:"required,dive,uuid"`
}

type batchNoteItem struct {
	Title    string                 `json:"title" binding:"required,max=200"`
	Content  string                 `json:"content" binding:"omitempty,max=50000"`
	Type     string                 `json:"type" binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
	Metadata map[string]interface{} `json:"metadata"`
}

type createNotesBatchRequest struct {
	Notes []batchNoteItem `json:"notes" binding:"required,max=50,dive"`
}

type batchItemError struct {
	Index   int    `json:"index"`
	Field   string `json:"field,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

type createNotesBatchResponse struct {
	Notes  []noteResponse   `json:"notes"`
	Failed []batchItemError `json:"failed"`
}

type importBatchNoteItem struct {
	ID        string                 `json:"id" binding:"omitempty,uuid"`
	Title     string                 `json:"title" binding:"required,max=200"`
	Content   string                 `json:"content" binding:"omitempty,max=50000"`
	Type      string                 `json:"type" binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
	IsPublic  bool                   `json:"is_public"`
	SourceURL string                 `json:"source_url" binding:"omitempty,url,max=16384"`
	Metadata  map[string]interface{} `json:"metadata"`
}

type importBatchLinkItem struct {
	SourceNoteID string                 `json:"source_note_id" binding:"required,uuid"`
	TargetNoteID string                 `json:"target_note_id" binding:"required,uuid"`
	LinkType     string                 `json:"link_type" binding:"omitempty,oneof=reference dependency related custom parent child"`
	Weight       float64                `json:"weight" binding:"omitempty,min=0,max=1"`
	Metadata     map[string]interface{} `json:"metadata"`
}

type importBatchRequest struct {
	Notes []importBatchNoteItem `json:"notes" binding:"required,max=50,dive"`
	Links []importBatchLinkItem `json:"links" binding:"max=50,dive"`
}

type importBatchLinkResponse struct {
	ID           string                 `json:"id"`
	SourceNoteID string                 `json:"source_note_id"`
	TargetNoteID string                 `json:"target_note_id"`
	LinkType     string                 `json:"link_type"`
	Weight       float64                `json:"weight"`
	Metadata     map[string]interface{} `json:"metadata"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
}

type importBatchResponse struct {
	CreatedNotes []noteResponse            `json:"created_notes"`
	CreatedLinks []importBatchLinkResponse `json:"created_links"`
	FailedNotes  []batchItemError          `json:"failed_notes"`
	FailedLinks  []batchItemError          `json:"failed_links"`
	NeedsReview  int                       `json:"needs_review"`
}

type noteResponse struct {
	ID                  string                 `json:"id"`
	Title               string                 `json:"title"`
	Content             string                 `json:"content"`
	Type                string                 `json:"type"`
	Metadata            map[string]interface{} `json:"metadata"`
	IsPublic            bool                   `json:"is_public"`
	IsImported          bool                   `json:"is_imported"`
	ContentStatus       *string                `json:"content_status"`
	DueAt               *time.Time             `json:"due_at"`
	RemindBeforeSeconds *int64                 `json:"remind_before_seconds"`
	DoneAt              *time.Time             `json:"done_at"`
	CreatedAt           time.Time              `json:"created_at"`
	UpdatedAt           time.Time              `json:"updated_at"`
}

//nolint:unused
var noteValidationMessages = map[string]string{
	"title.required": "Title is required",
	"title.max":      "Title must not exceed 200 characters",
	"content.max":    "Content must not exceed 50000 characters",
	"type.oneof":     "Type must be one of: galaxy, nebula, blackhole, star, planet, moon, comet, satellite, asteroid, dust, debris, technical, unknown, reality_rift, chromatic_maw, void_whisper, cosmic_abomination",
}

// NoteValidationErrors defines human-readable error messages for note validation
var NoteValidationErrors = map[string]string{
	"title.required": "Title is required",
	"title.max":      "Title must not exceed 200 characters",
	"content.max":    "Content must not exceed 50000 characters",
	"type.oneof":     "Type must be one of: galaxy, nebula, blackhole, star, planet, moon, comet, satellite, asteroid, dust, debris, technical, unknown, reality_rift, chromatic_maw, void_whisper, cosmic_abomination",
}

// LinkValidationErrors defines human-readable error messages for link validation (used by import batch).
var LinkValidationErrors = map[string]string{
	"source_note_id.required": "Source note ID is required",
	"source_note_id.uuid":     "Source note ID must be a valid UUID",
	"target_note_id.required": "Target note ID is required",
	"target_note_id.uuid":     "Target note ID must be a valid UUID",
	"link_type.required":      "Link type is required",
	"link_type.oneof":         "Link type must be one of: reference, dependency, related, custom, parent, child",
	"weight.min":              "Weight must be between 0 and 1",
	"weight.max":              "Weight must be between 0 and 1",
}

func (h *Handler) Create(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "create")

	var req createNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// Provide structured validation error response
		errStr := err.Error()
		var details []apicommon.FieldError
		for key, msg := range NoteValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		if len(details) == 0 {
			details = append(details, apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, errStr))
		}
		h.emitNoteCreateRejected(c.Request.Context(), "validation", noteValidationFields(errStr), noteContentLength(req.Content))
		apicommon.BadRequest(c, details)
		return
	}

	title, err := note.NewTitle(req.Title)
	if err != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "validation", []string{"title"}, noteContentLength(req.Content))
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), req.Title),
		})
		return
	}
	content, err := note.NewContent(req.Content)
	if err != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "validation", []string{"content"}, noteContentLength(req.Content))
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), req.Content),
		})
		return
	}
	metadata, err := note.NewMetadata(req.Metadata)
	if err != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "validation", []string{"metadata"}, noteContentLength(req.Content))
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), req.Metadata),
		})
		return
	}

	noteType, fe := resolveNoteType(req.Type, req.Metadata)
	if fe != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "validation", []string{"type"}, noteContentLength(req.Content))
		apicommon.BadRequest(c, fe)
		return
	}

	// Get authenticated user ID if available
	var newNote *note.Note
	if userID, exists := middleware.GetUserID(c); exists {
		newNote = note.NewNoteWithCreator(title, content, noteType, metadata, userID)
	} else {
		newNote = note.NewNote(title, content, noteType, metadata)
	}

	// COMET-1: scheduling fields — validated even for non-comet types so a
	// reminder can never exist without a date.
	if err := newNote.SetCometFields(req.DueAt.value, req.RemindBeforeSeconds.value, req.DoneAt.value); err != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "validation", []string{"remind_before_seconds"}, noteContentLength(req.Content))
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("remind_before_seconds", apicommon.ReasonInvalidValue, err.Error(), req.RemindBeforeSeconds.value),
		})
		return
	}

	if err := h.repo.Save(c.Request.Context(), newNote); err != nil {
		h.emitNoteCreateRejected(c.Request.Context(), "save_failed", nil, noteContentLength(req.Content))
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedSaveNote)
		return
	}

	// Notify graph-service cache invalidation subscribers

	// Ставим задачи в очередь
	log.Printf("taskQueue is nil? %v", h.taskQueue == nil)
	if h.taskQueue != nil {
		noteID := newNote.ID().String()
		log.Printf("Enqueuing tasks for note %s", noteID)
		if err := h.taskQueue.EnqueueExtractKeywords(c.Request.Context(), noteID, 10); err != nil {
			log.Printf("Failed to enqueue extract keywords: %v", err)
		}
		if !newNote.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueComputeEmbedding(c.Request.Context(), noteID); err != nil {
				log.Printf("Failed to enqueue compute embedding: %v", err)
			}
		}
		if err := h.taskQueue.EnqueueNormalizeNote(c.Request.Context(), noteID); err != nil {
			log.Printf("Failed to enqueue normalize note: %v", err)
		}
		if !newNote.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueRecalculateLinkWeights(c.Request.Context(), newNote.ID(), h.taskDelay); err != nil {
				log.Printf("Failed to enqueue link weight recalculation: %v", err)
			}
		}
	} else {
		log.Println("taskQueue is nil, tasks not enqueued")
	}

	// Enqueue recommendation refresh tasks for affected notes
	h.enqueueRecommendationTasks(c.Request.Context(), newNote.ID())

	// COMET-1 stage C: schedule the reminder when the comet has one.
	h.enqueueCometReminder(c.Request.Context(), newNote)

	// Schedule backup after note change
	h.enqueueBackupOnNoteChange(c.Request.Context())

	// Invalidate graph cache for the user
	if userID, exists := middleware.GetUserID(c); exists && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.emitNoteCreateAccepted(c.Request.Context(), newNote, getUserIDString(c))
	apicommon.JSONWithMessage(c, 201, noteResponseData(newNote), apicommon.MsgResourceCreated)
}

// noteResponseData renders a domain note as the response payload. Used by
// Create, Update and publish toggles so new fields land in all three.
func noteResponseData(n *note.Note) gin.H {
	return gin.H{
		"id":                    n.ID(),
		"title":                 n.Title().String(),
		"content":               n.Content().String(),
		"type":                  n.Type(),
		"metadata":              n.Metadata().Value(),
		"is_public":             n.IsPublic(),
		"is_imported":           n.IsImported(),
		"content_status":        contentStatusJSON(n),
		"due_at":                n.DueAt(),
		"remind_before_seconds": n.RemindBeforeSeconds(),
		"done_at":               n.DoneAt(),
		"created_at":            n.CreatedAt(),
		"updated_at":            n.UpdatedAt(),
	}
}

// toNoteResponse converts a domain note to the handler note response.
func toNoteResponse(n *note.Note) noteResponse {
	return noteResponse{
		ID:                  n.ID().String(),
		Title:               n.Title().String(),
		Content:             n.Content().String(),
		Type:                n.Type(),
		Metadata:            n.Metadata().Value(),
		IsPublic:            n.IsPublic(),
		IsImported:          n.IsImported(),
		ContentStatus:       contentStatusJSON(n),
		DueAt:               n.DueAt(),
		RemindBeforeSeconds: n.RemindBeforeSeconds(),
		DoneAt:              n.DoneAt(),
		CreatedAt:           n.CreatedAt(),
		UpdatedAt:           n.UpdatedAt(),
	}
}

// contentStatusJSON renders the server-owned content status as the API value:
// nil for normal notes, the status string otherwise. The raw field is read-only;
// update requests may carry only the separate explicit reviewed decision.
func contentStatusJSON(n *note.Note) *string {
	if n.ContentStatus() == note.ContentStatusNone {
		return nil
	}
	v := string(n.ContentStatus())
	return &v
}

// resolveNoteType determines the final note type from the explicit value or metadata,
// validates it through the domain NoteType value object, and returns structured errors.
func resolveNoteType(value string, metadata map[string]interface{}) (note.NoteType, []apicommon.FieldError) {
	if value == "" && metadata != nil {
		if t, ok := metadata["type"]; ok {
			if ts, ok := t.(string); ok && ts != "" {
				value = ts
			}
		}
	}
	if value == "" {
		value = note.Default().String()
	}
	noteType, err := note.NewType(value)
	if err != nil {
		return note.NoteType{}, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("type", apicommon.ReasonInvalidValue, err.Error(), value),
		}
	}
	return noteType, nil
}

// buildNoteFromBatchItem validates an item and builds a domain note.
func buildNoteFromBatchItem(item batchNoteItem, userID *uuid.UUID) (*note.Note, []apicommon.FieldError) {
	title, err := note.NewTitle(item.Title)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), item.Title)}
	}
	content, err := note.NewContent(item.Content)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), item.Content)}
	}
	metadata, err := note.NewMetadata(item.Metadata)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), item.Metadata)}
	}

	noteType, fe := resolveNoteType(item.Type, item.Metadata)
	if fe != nil {
		return nil, fe
	}

	if userID != nil {
		return note.NewNoteWithCreator(title, content, noteType, metadata, *userID), nil
	}
	return note.NewNote(title, content, noteType, metadata), nil
}

// buildImportNote validates an import item and builds a domain note.
// When the client provides an explicit id, it is used so links in the same batch can reference it.
func buildImportNote(item importBatchNoteItem, userID *uuid.UUID) (*note.Note, []apicommon.FieldError) {
	title, err := note.NewTitle(item.Title)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), item.Title)}
	}
	content, err := note.NewContent(item.Content)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), item.Content)}
	}

	noteType, fe := resolveNoteType(item.Type, item.Metadata)
	if fe != nil {
		return nil, fe
	}

	// Preserve the source URL inside metadata so the client can query it later.
	mergedMetadata := item.Metadata
	if mergedMetadata == nil {
		mergedMetadata = make(map[string]interface{})
	}
	if item.SourceURL != "" {
		mergedMetadata["source_url"] = item.SourceURL
	}
	metadata, err := note.NewMetadata(mergedMetadata)
	if err != nil {
		return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), mergedMetadata)}
	}

	opts := []note.NoteOption{note.WithIsPublic(item.IsPublic), note.WithIsImported(true)}
	verdict := contentstatus.Classify(item.Title, item.Content, item.SourceURL, true)
	if verdict.Status != contentstatus.StatusNone {
		opts = append(opts, note.WithContentStatus(note.ContentStatus(verdict.Status)))
	}
	if item.ID != "" {
		id, err := uuid.Parse(item.ID)
		if err != nil {
			return nil, []apicommon.FieldError{apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, item.ID)}
		}
		opts = append(opts, note.WithID(id))
	}

	if userID != nil {
		return note.NewNoteWithCreator(title, content, noteType, metadata, *userID, opts...), nil
	}
	return note.NewNote(title, content, noteType, metadata, opts...), nil
}

// postprocessCreatedNote runs the standard background pipeline for a single note.
func (h *Handler) postprocessCreatedNote(c *gin.Context, n *note.Note) {

	if h.taskQueue != nil {
		noteID := n.ID().String()
		if err := h.taskQueue.EnqueueExtractKeywords(c.Request.Context(), noteID, 10); err != nil {
			log.Printf("[NoteHandler] Failed to enqueue extract keywords for batch: %v", err)
		}
		if !n.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueComputeEmbedding(c.Request.Context(), noteID); err != nil {
				log.Printf("[NoteHandler] Failed to enqueue compute embedding for batch: %v", err)
			}
		}
		if err := h.taskQueue.EnqueueNormalizeNote(c.Request.Context(), noteID); err != nil {
			log.Printf("[NoteHandler] Failed to enqueue normalize note for batch: %v", err)
		}
		if !n.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueRecalculateLinkWeights(c.Request.Context(), n.ID(), h.taskDelay); err != nil {
				log.Printf("[NoteHandler] Failed to enqueue link weight recalculation for batch: %v", err)
			}
		}
	}

	h.enqueueRecommendationTasks(c.Request.Context(), n.ID())
	h.enqueueCometReminder(c.Request.Context(), n)
}

// CreateBatch creates a batch of notes synchronously.
// It is best-effort: each note is validated, saved and post-processed independently.
func (h *Handler) CreateBatch(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "create_batch")

	var req createNotesBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errStr := err.Error()
		var details []apicommon.FieldError
		for key, msg := range NoteValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		if len(details) == 0 {
			details = append(details, apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, errStr))
		}
		apicommon.BadRequest(c, details)
		return
	}

	if len(req.Notes) == 0 {
		apicommon.BadRequest(c, []apicommon.FieldError{apicommon.NewFieldError("notes", apicommon.ReasonInvalidValue, "notes must be a non-empty array")})
		return
	}

	var userID *uuid.UUID
	if uid, exists := middleware.GetUserID(c); exists {
		userID = &uid
	}

	created := make([]noteResponse, 0, len(req.Notes))
	failed := make([]batchItemError, 0)

	for i, item := range req.Notes {
		n, errs := buildNoteFromBatchItem(item, userID)
		if errs != nil {
			errs[0].Field = fmt.Sprintf("notes[%d].%s", i, errs[0].Field)
			failed = append(failed, batchItemError{Index: i, Field: errs[0].Field, Reason: string(errs[0].Reason), Message: errs[0].Message})
			continue
		}

		if err := h.repo.Save(c.Request.Context(), n); err != nil {
			failed = append(failed, batchItemError{Index: i, Message: apicommon.MsgFailedSaveNote})
			continue
		}

		h.postprocessCreatedNote(c, n)
		created = append(created, toNoteResponse(n))
	}

	if userID != nil && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.enqueueBackupOnNoteChange(c.Request.Context())

	apicommon.JSONWithMessage(c, 201, createNotesBatchResponse{Notes: created, Failed: failed}, apicommon.MsgResourceCreated)
}

// ImportBatch creates a batch of notes and links synchronously.
// Notes are created first. Links may reference notes via explicit ids supplied in the request
// or existing notes already in the repository.
func (h *Handler) ImportBatch(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "import_batch")

	var req importBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errStr := err.Error()
		var details []apicommon.FieldError
		for key, msg := range NoteValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		for key, msg := range LinkValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		if len(details) == 0 {
			details = append(details, apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, errStr))
		}
		apicommon.BadRequest(c, details)
		return
	}

	if len(req.Notes) == 0 {
		apicommon.BadRequest(c, []apicommon.FieldError{apicommon.NewFieldError("notes", apicommon.ReasonInvalidValue, "notes must be a non-empty array")})
		return
	}

	var userID *uuid.UUID
	if uid, exists := middleware.GetUserID(c); exists {
		userID = &uid
	}

	createdNotes := make([]noteResponse, 0, len(req.Notes))
	createdLinks := make([]importBatchLinkResponse, 0, len(req.Links))
	failedNotes := make([]batchItemError, 0)
	failedLinks := make([]batchItemError, 0)
	createdNoteIDs := make(map[uuid.UUID]bool)
	needsReview := 0

	// First pass: create notes.
	for i, item := range req.Notes {
		n, errs := buildImportNote(item, userID)
		if errs != nil {
			errs[0].Field = fmt.Sprintf("notes[%d].%s", i, errs[0].Field)
			failedNotes = append(failedNotes, batchItemError{Index: i, Field: errs[0].Field, Reason: string(errs[0].Reason), Message: errs[0].Message})
			continue
		}

		if item.ID != "" {
			existing, err := h.repo.FindByID(c.Request.Context(), n.ID())
			if err != nil {
				failedNotes = append(failedNotes, batchItemError{Index: i, Message: apicommon.MsgFailedFetchNote})
				continue
			}
			if existing != nil {
				failedNotes = append(failedNotes, batchItemError{Index: i, Field: "id", Message: "note with this id already exists"})
				continue
			}
		}

		if err := h.repo.Save(c.Request.Context(), n); err != nil {
			failedNotes = append(failedNotes, batchItemError{Index: i, Message: apicommon.MsgFailedSaveNote})
			continue
		}

		h.postprocessCreatedNote(c, n)
		createdNoteIDs[n.ID()] = true
		if n.ContentStatus() == note.ContentStatusNeedsReview {
			needsReview++
		}
		createdNotes = append(createdNotes, toNoteResponse(n))
	}

	// Second pass: create links.
	if h.linkRepo != nil {
		for i, item := range req.Links {
			sourceID, err := uuid.Parse(item.SourceNoteID)
			if err != nil {
				failedLinks = append(failedLinks, batchItemError{Index: i, Field: "source_note_id", Reason: string(apicommon.ReasonInvalidFormat), Message: apicommon.MsgInvalidUUID})
				continue
			}
			targetID, err := uuid.Parse(item.TargetNoteID)
			if err != nil {
				failedLinks = append(failedLinks, batchItemError{Index: i, Field: "target_note_id", Reason: string(apicommon.ReasonInvalidFormat), Message: apicommon.MsgInvalidUUID})
				continue
			}

			// Both endpoints must exist or have just been created.
			if !createdNoteIDs[sourceID] {
				existing, err := h.repo.FindByID(c.Request.Context(), sourceID)
				if err != nil || existing == nil {
					failedLinks = append(failedLinks, batchItemError{Index: i, Field: "source_note_id", Message: apicommon.MsgSourceNotFound})
					continue
				}
			}
			if !createdNoteIDs[targetID] {
				existing, err := h.repo.FindByID(c.Request.Context(), targetID)
				if err != nil || existing == nil {
					failedLinks = append(failedLinks, batchItemError{Index: i, Field: "target_note_id", Message: apicommon.MsgTargetNotFound})
					continue
				}
			}

			rawType := item.LinkType
			if rawType == "" {
				rawType = "related"
			}
			linkType, err := link.NewLinkType(link.NormalizeLinkTypeValue(rawType))
			if err != nil {
				failedLinks = append(failedLinks, batchItemError{Index: i, Field: "link_type", Reason: string(apicommon.ReasonInvalidValue), Message: err.Error()})
				continue
			}

			weight := 1.0
			if item.Weight > 0 {
				weight = item.Weight
			}
			weightVO, err := link.NewWeight(weight)
			if err != nil {
				failedLinks = append(failedLinks, batchItemError{Index: i, Field: "weight", Reason: string(apicommon.ReasonOutOfRange), Message: err.Error()})
				continue
			}

			metadata, err := link.NewMetadata(item.Metadata)
			if err != nil {
				failedLinks = append(failedLinks, batchItemError{Index: i, Field: "metadata", Reason: string(apicommon.ReasonInvalidValue), Message: err.Error()})
				continue
			}

			var newLink *link.Link
			if userID != nil {
				newLink = link.NewLinkWithCreator(sourceID, targetID, *userID, linkType, weightVO, metadata)
			} else {
				newLink = link.NewLink(sourceID, targetID, linkType, weightVO, metadata)
			}

			savedLink, _, err := h.linkRepo.SaveUserLink(c.Request.Context(), newLink)
			if err != nil {
				if errors.Is(err, link.ErrDuplicateLink) {
					failedLinks = append(failedLinks, batchItemError{Index: i, Field: "link", Message: apicommon.MsgDuplicateLink})
					continue
				}
				failedLinks = append(failedLinks, batchItemError{Index: i, Message: apicommon.MsgFailedSaveLink})
				continue
			}

			createdLinks = append(createdLinks, importBatchLinkResponse{
				ID:           savedLink.ID().String(),
				SourceNoteID: savedLink.SourceNoteID().String(),
				TargetNoteID: savedLink.TargetNoteID().String(),
				LinkType:     savedLink.LinkType().String(),
				Weight:       savedLink.Weight().Value(),
				Metadata:     savedLink.Metadata().Value(),
				CreatedAt:    savedLink.CreatedAt(),
				UpdatedAt:    savedLink.UpdatedAt(),
			})
		}
	} else if len(req.Links) > 0 {
		for i := range req.Links {
			failedLinks = append(failedLinks, batchItemError{Index: i, Message: "link repository not configured"})
		}
	}

	if userID != nil && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.enqueueBackupOnNoteChange(c.Request.Context())

	apicommon.JSONWithMessage(c, 200, importBatchResponse{
		CreatedNotes: createdNotes,
		CreatedLinks: createdLinks,
		FailedNotes:  failedNotes,
		FailedLinks:  failedLinks,
		NeedsReview:  needsReview,
	}, apicommon.MsgResourceCreated)
}

type bookmarkletRequest struct {
	Title string `json:"title" binding:"required,max=200"`
	URL   string `json:"url"   binding:"required,url,max=16384"`
	Text  string `json:"text"  binding:"max=50000"`
	Type  string `json:"type"  binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
}

type bookmarkletResponse struct {
	NoteID        string  `json:"note_id"`
	Title         string  `json:"title"`
	Type          string  `json:"type"`
	IsImported    bool    `json:"is_imported"`
	ContentStatus *string `json:"content_status"`
	Reason        string  `json:"reason,omitempty"`
}

// Bookmarklet creates a note from a captured web page.
func (h *Handler) Bookmarklet(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "create")

	var req bookmarkletRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errStr := err.Error()
		var details []apicommon.FieldError
		for key, msg := range NoteValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		if len(details) == 0 {
			details = append(details, apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, errStr))
		}
		apicommon.BadRequest(c, details)
		return
	}

	userID, exists := middleware.GetUserID(c)
	if !exists {
		apicommon.Unauthorized(c)
		return
	}

	noteTypeValue := req.Type
	if noteTypeValue == "" {
		noteTypeValue = "asteroid"
	}
	noteType, err := note.NewType(noteTypeValue)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("type", apicommon.ReasonInvalidValue, err.Error(), noteTypeValue),
		})
		return
	}

	content := importer.BuildContent(req.Title, req.URL, req.Text)

	title, err := note.NewTitle(req.Title)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), req.Title),
		})
		return
	}

	contentVO, err := note.NewContent(content)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), content),
		})
		return
	}

	metadata, err := note.NewMetadata(map[string]interface{}{
		"source_url": req.URL,
		"type":       noteType,
	})
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), nil),
		})
		return
	}

	verdict := contentstatus.Classify(req.Title, content, req.URL, true)
	opts := []note.NoteOption{note.WithIsImported(true)}
	if verdict.Status != contentstatus.StatusNone {
		opts = append(opts, note.WithContentStatus(note.ContentStatus(verdict.Status)))
	}
	newNote := note.NewNoteWithCreator(title, contentVO, noteType, metadata, userID, opts...)

	if err := h.repo.Save(c.Request.Context(), newNote); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedSaveNote)
		return
	}

	if h.taskQueue != nil {
		noteID := newNote.ID().String()
		if err := h.taskQueue.EnqueueExtractKeywords(c.Request.Context(), noteID, 10); err != nil {
			log.Printf("Failed to enqueue extract keywords: %v", err)
		}
		if !newNote.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueComputeEmbedding(c.Request.Context(), noteID); err != nil {
				log.Printf("Failed to enqueue compute embedding: %v", err)
			}
		}
		if err := h.taskQueue.EnqueueNormalizeNote(c.Request.Context(), noteID); err != nil {
			log.Printf("Failed to enqueue normalize note: %v", err)
		}
		if !newNote.ContentStatus().ExcludesFromEmbedding() {
			if err := h.taskQueue.EnqueueRecalculateLinkWeights(c.Request.Context(), newNote.ID(), h.taskDelay); err != nil {
				log.Printf("Failed to enqueue link weight recalculation: %v", err)
			}
		}
	}

	h.enqueueRecommendationTasks(c.Request.Context(), newNote.ID())
	h.enqueueBackupOnNoteChange(c.Request.Context())

	if h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	c.JSON(201, bookmarkletResponse{
		NoteID:        newNote.ID().String(),
		Title:         newNote.Title().String(),
		Type:          newNote.Type(),
		IsImported:    newNote.IsImported(),
		ContentStatus: contentStatusJSON(newNote),
		Reason:        verdict.Reason,
	})
}

// --- Mass bookmark import handlers ---

type importItem struct {
	Title string `json:"title" binding:"max=1000"`
	URL   string `json:"url"   binding:"required,max=16384"`
	Text  string `json:"text"  binding:"max=50000"`
	Type  string `json:"type"  binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
}

type importOptions struct {
	DefaultType    string `json:"default_type" binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
	ExtractContent bool   `json:"extract_content"`
}

type importBookmarksPreviewRequest struct {
	Items   []importItem  `json:"items" binding:"required,max=50,dive"`
	Options importOptions `json:"options"`
}

type importBookmarksCreateRequest struct {
	Items   []importItem  `json:"items" binding:"required,max=50,dive"`
	Options importOptions `json:"options"`
}

func resolveImportType(itemType, defaultType string) string {
	if itemType != "" {
		return itemType
	}
	if defaultType != "" {
		return defaultType
	}
	return "asteroid"
}

// ImportBookmarksPreview returns a preview with titles, normalized URLs,
// duplicates and per-item validation errors.
func (h *Handler) ImportBookmarksPreview(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "import_preview")

	userID, exists := middleware.GetUserID(c)
	if !exists {
		apicommon.Unauthorized(c)
		return
	}

	var req importBookmarksPreviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, err.Error()),
		})
		return
	}

	if len(req.Items) == 0 {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("items", apicommon.ReasonInvalidValue, "at least one item is required"),
		})
		return
	}
	if len(req.Items) > 50 {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("items", apicommon.ReasonInvalidValue, "max 50 items per batch"),
		})
		return
	}

	if h.importSvc == nil {
		apicommon.InternalErrorWithMessage(c, "Import service is not configured")
		return
	}

	items := make([]importer.Item, len(req.Items))
	for i, it := range req.Items {
		items[i] = importer.Item{
			Title:          it.Title,
			URL:            it.URL,
			Text:           it.Text,
			Type:           resolveImportType(it.Type, req.Options.DefaultType),
			ExtractContent: req.Options.ExtractContent,
		}
	}

	preview, err := h.importSvc.Preview(c.Request.Context(), userID, items)
	if err != nil {
		apicommon.BadRequestSimple(c, err.Error())
		return
	}

	apicommon.JSON(c, 200, gin.H{"items": preview})
}

// ImportBookmarks starts an async import task and returns its task_id.
func (h *Handler) ImportBookmarks(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "import_create")

	userID, exists := middleware.GetUserID(c)
	if !exists {
		apicommon.Unauthorized(c)
		return
	}

	var req importBookmarksCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, err.Error()),
		})
		return
	}

	if len(req.Items) == 0 {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("items", apicommon.ReasonInvalidValue, "at least one item is required"),
		})
		return
	}
	if len(req.Items) > 50 {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("items", apicommon.ReasonInvalidValue, "max 50 items per batch"),
		})
		return
	}

	if h.importSvc == nil {
		apicommon.InternalErrorWithMessage(c, "Import service is not configured")
		return
	}

	items := make([]importer.Item, len(req.Items))
	for i, it := range req.Items {
		items[i] = importer.Item{
			Title:          it.Title,
			URL:            it.URL,
			Text:           it.Text,
			Type:           resolveImportType(it.Type, req.Options.DefaultType),
			ExtractContent: req.Options.ExtractContent,
		}
	}

	taskID, err := h.importSvc.StartImport(c.Request.Context(), userID, items)
	if err != nil {
		apicommon.BadRequestSimple(c, err.Error())
		return
	}

	apicommon.JSON(c, 202, gin.H{"task_id": taskID})
}

// ImportBookmarksStatus returns the current status of an async import task.
// SMART-CREATE-1: statuses that carry an owner are served to the owner only —
// a foreign task answers 404.
func (h *Handler) ImportBookmarksStatus(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "import_status")

	userID, exists := middleware.GetUserID(c)
	if !exists {
		apicommon.Unauthorized(c)
		return
	}

	taskID := c.Param("task_id")
	if _, err := uuid.Parse(taskID); err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("task_id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, taskID),
		})
		return
	}

	if h.importSvc == nil {
		apicommon.InternalErrorWithMessage(c, "Import service is not configured")
		return
	}

	status, err := h.importSvc.GetTaskStatusForUser(c.Request.Context(), taskID, userID)
	if err != nil {
		if errors.Is(err, dcache.ErrCacheMiss) {
			apicommon.NotFound(c, "Import task")
			return
		}
		apicommon.InternalErrorWithMessage(c, "Failed to fetch import status")
		return
	}

	apicommon.JSON(c, 200, status)
}

type updateNoteRequest struct {
	Title               string                 `json:"title" binding:"omitempty,max=200"`
	Content             string                 `json:"content" binding:"omitempty,max=50000"`
	Type                string                 `json:"type" binding:"omitempty,oneof=galaxy nebula blackhole star planet moon comet satellite asteroid dust debris technical unknown reality_rift chromatic_maw void_whisper cosmic_abomination"`
	Metadata            map[string]interface{} `json:"metadata"`
	DueAt               nullableTime           `json:"due_at"`
	RemindBeforeSeconds nullableInt64          `json:"remind_before_seconds"`
	DoneAt              nullableTime           `json:"done_at"`
	// Reviewed is the explicit human review decision for a status-bearing
	// imported note. A nil pointer means "no decision": the status is preserved
	// even when title/content/type change in the same save.
	Reviewed *bool `json:"reviewed"`
}

func (h *Handler) Update(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "update")

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		h.emitNoteUpdateRejected(c.Request.Context(), "", "invalid_id", []string{"id"})
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	existing, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "fetch_failed", nil)
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return
	}
	if existing == nil {
		h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "not_found", nil)
		apicommon.NotFound(c, "Note")
		return
	}

	var req updateNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errStr := err.Error()
		var details []apicommon.FieldError
		for key, msg := range NoteValidationErrors {
			if strings.Contains(errStr, key) {
				parts := strings.Split(key, ".")
				if len(parts) >= 2 {
					details = append(details, apicommon.NewFieldError(parts[0], apicommon.ReasonInvalidValue, msg))
				}
			}
		}
		if len(details) == 0 {
			details = append(details, apicommon.NewFieldError("request", apicommon.ReasonInvalidValue, errStr))
		}
		h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", noteValidationFields(errStr))
		apicommon.BadRequest(c, details)
		return
	}

	textChanged := false
	changedFields := make([]string, 0, 5)

	// Update title if provided
	if req.Title != "" {
		title, err := note.NewTitle(req.Title)
		if err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"title"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), req.Title),
			})
			return
		}
		if err := existing.UpdateTitle(title); err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"title"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("title", apicommon.ReasonInvalidValue, err.Error(), req.Title),
			})
			return
		}
		textChanged = true
		changedFields = append(changedFields, "title")
	}
	// Update content if provided
	if req.Content != "" {
		content, err := note.NewContent(req.Content)
		if err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"content"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), req.Content),
			})
			return
		}
		if err := existing.UpdateContent(content); err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"content"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("content", apicommon.ReasonInvalidValue, err.Error(), req.Content),
			})
			return
		}
		textChanged = true
		changedFields = append(changedFields, "content")
	}
	if req.Metadata != nil {
		metadata, err := note.NewMetadata(req.Metadata)
		if err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"metadata"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), req.Metadata),
			})
			return
		}
		if err := existing.UpdateMetadata(metadata); err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"metadata"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("metadata", apicommon.ReasonInvalidValue, err.Error(), req.Metadata),
			})
			return
		}
		changedFields = append(changedFields, "metadata")
	}
	if req.Type != "" {
		noteType, err := note.NewType(req.Type)
		if err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"type"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("type", apicommon.ReasonInvalidValue, err.Error(), req.Type),
			})
			return
		}
		existing.SetType(noteType)
		changedFields = append(changedFields, "type")
	}

	reviewCleared := false
	if req.Reviewed != nil {
		if *req.Reviewed {
			reviewCleared = existing.ContentStatus() != note.ContentStatusNone
			existing.ClearContentStatus()
		} else if err := existing.SetContentStatus(note.ContentStatusUnavailable); err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"reviewed"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("reviewed", apicommon.ReasonInvalidValue, err.Error(), *req.Reviewed),
			})
			return
		}
		changedFields = append(changedFields, "reviewed")
	}

	// COMET-1: merge semantics — an absent key keeps the stored value, null or
	// "" clears it. remind_before merged against the resulting due_at.
	if req.DueAt.present || req.RemindBeforeSeconds.present || req.DoneAt.present {
		dueAt, doneAt := existing.DueAt(), existing.DoneAt()
		remindBefore := existing.RemindBeforeSeconds()
		if req.DueAt.present {
			dueAt = req.DueAt.value
		}
		if req.RemindBeforeSeconds.present {
			remindBefore = req.RemindBeforeSeconds.value
		}
		if req.DoneAt.present {
			doneAt = req.DoneAt.value
		}
		if err := existing.SetCometFields(dueAt, remindBefore, doneAt); err != nil {
			h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "validation", []string{"remind_before_seconds"})
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("remind_before_seconds", apicommon.ReasonInvalidValue, err.Error(), req.RemindBeforeSeconds.value),
			})
			return
		}
		changedFields = append(changedFields, "comet_fields")
	}

	if err := h.repo.Save(c.Request.Context(), existing); err != nil {
		h.emitNoteUpdateRejected(c.Request.Context(), id.String(), "save_failed", nil)
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}

	if h.taskQueue != nil {
		noteID := existing.ID().String()
		if textChanged {
			_ = h.taskQueue.EnqueueExtractKeywords(c.Request.Context(), noteID, 10)
			_ = h.taskQueue.EnqueueNormalizeNote(c.Request.Context(), noteID)
		}
		// Explicit verification is itself a recompute trigger even when the text
		// did not change in the same save. While any exclusion status remains,
		// silence must not enqueue embedding/gamma work.
		if (textChanged || reviewCleared) && !existing.ContentStatus().ExcludesFromEmbedding() {
			_ = h.taskQueue.EnqueueComputeEmbedding(c.Request.Context(), noteID)
			_ = h.taskQueue.EnqueueRecalculateLinkWeights(c.Request.Context(), existing.ID(), h.taskDelay)
		}
	}

	h.enqueueRecommendationTasks(c.Request.Context(), existing.ID())
	h.enqueueBackupOnNoteChange(c.Request.Context())
	h.enqueueCometReminder(c.Request.Context(), existing)

	// Invalidate graph cache for the user
	if userID, exists := middleware.GetUserID(c); exists && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.emitNoteUpdateAccepted(c.Request.Context(), existing, getUserIDString(c), changedFields, textChanged)
	apicommon.JSONWithMessage(c, 200, noteResponseData(existing), apicommon.MsgResourceUpdated)
}

// cometRepository — the narrow capability this endpoint needs. Implemented by
// the Postgres repository and its outbox decorator; kept out of
// note.Repository like FindByIDIncludingDeleted.
type cometRepository interface {
	FindComets(ctx context.Context, userID uuid.UUID) ([]*note.Note, error)
}

// cometsResponse — «Ближайшие дела»: overdue comets first (most overdue on
// top), then upcoming by date, then undated as a separate group.
type cometsResponse struct {
	Overdue  []noteResponse `json:"overdue"`
	Upcoming []noteResponse `json:"upcoming"`
	Undated  []noteResponse `json:"undated"`
}

// Comets lists the caller's non-done comets split into overdue/upcoming/undated.
// COMET-1 этап A.
func (h *Handler) Comets(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "list_comets")

	repo, ok := h.repo.(cometRepository)
	if !ok {
		apicommon.InternalErrorWithMessage(c, "Comets listing is not supported")
		return
	}

	userID, _ := middleware.GetUserID(c)
	comets, err := repo.FindComets(c.Request.Context(), userID)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNotes)
		return
	}

	now := time.Now()
	resp := cometsResponse{
		Overdue:  []noteResponse{},
		Upcoming: []noteResponse{},
		Undated:  []noteResponse{},
	}
	for _, n := range comets {
		switch {
		case n.DueAt() == nil:
			resp.Undated = append(resp.Undated, toNoteResponse(n))
		case n.DueAt().Before(now):
			resp.Overdue = append(resp.Overdue, toNoteResponse(n))
		default:
			resp.Upcoming = append(resp.Upcoming, toNoteResponse(n))
		}
	}
	apicommon.JSON(c, 200, resp)
}

// CalendarICS serves a dated comet as an iCalendar (.ics) download
// ("Add to calendar"). The due date becomes the VEVENT start/end and
// remind_before_seconds becomes a VALARM display trigger. Non-comet or
// undated comets answer 400 — a point-in-time export needs a due date.
func (h *Handler) CalendarICS(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "export_ics")

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	n, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return
	}
	if n == nil {
		apicommon.NotFound(c, "Note")
		return
	}
	ics := comet.BuildICS(n)
	if ics == "" {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("due_at", apicommon.ReasonRequired, "ICS export requires a due date", nil),
		})
		return
	}
	c.Header("Content-Type", "text/calendar; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+n.ID().String()+`.ics"`)
	c.String(http.StatusOK, ics)
}

// Publish makes a note publicly visible.
func (h *Handler) Publish(c *gin.Context) {
	h.setNotePublic(c, true)
}

// Unpublish hides a note from the public graph.
func (h *Handler) Unpublish(c *gin.Context) {
	h.setNotePublic(c, false)
}

func (h *Handler) setNotePublic(c *gin.Context, isPublic bool) {
	middleware.SetDBEntity(c, "notes")
	if isPublic {
		middleware.SetDBOperation(c, "publish")
	} else {
		middleware.SetDBOperation(c, "unpublish")
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	userID, exists := middleware.GetUserID(c)
	if !exists {
		apicommon.Unauthorized(c)
		return
	}

	existing, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return
	}
	if existing == nil {
		apicommon.NotFound(c, "Note")
		return
	}

	// SEC-1: a stranger's note is indistinguishable from a missing one.
	if !existing.IsOwnedBy(userID) { // userID comes from a JWT — identity is present here
		apicommon.NotFound(c, "Note")
		return
	}

	existing.SetIsPublic(isPublic)
	if err := h.repo.Save(c.Request.Context(), existing); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedUpdateNote)
		return
	}

	h.invalidateGraphServiceCaches(c.Request.Context(), userID.String(), id.String())

	if h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	apicommon.JSONWithMessage(c, 200, noteResponseData(existing), apicommon.MsgResourceUpdated)
}

func (h *Handler) invalidateGraphServiceCaches(ctx context.Context, userID, noteID string) {
	if h.cacheClient == nil {
		return
	}

	patterns := []string{
		fmt.Sprintf("graph-service:full:%s", userID),
		fmt.Sprintf("graph-service:delta:%s:*", userID),
		"graph-service:full:public",
		"graph-service:delta:public:*",
		"graph-service:public:*",
		fmt.Sprintf("graph-service:note:*:%s:*", noteID),
	}

	for _, pattern := range patterns {
		var cursor uint64
		for {
			keys, nextCursor, err := h.cacheClient.Scan(ctx, cursor, pattern, 100)
			if err != nil {
				log.Printf("[NoteHandler] Failed to scan cache pattern %s: %v", pattern, err)
				break
			}
			if len(keys) > 0 {
				if err := h.cacheClient.Del(ctx, keys...); err != nil {
					log.Printf("[NoteHandler] Failed to delete cache keys for pattern %s: %v", pattern, err)
				}
			}
			cursor = nextCursor
			if cursor == 0 {
				break
			}
		}
	}
}

func (h *Handler) Delete(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "delete")

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		h.emitNoteDeleteRejected(c.Request.Context(), "", "invalid_id")
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	existing, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		h.emitNoteDeleteRejected(c.Request.Context(), id.String(), "fetch_failed")
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return
	}
	if existing == nil {
		h.emitNoteDeleteRejected(c.Request.Context(), id.String(), "not_found")
		apicommon.NotFound(c, "Note")
		return
	}

	if err := h.repo.Delete(c.Request.Context(), id); err != nil {
		h.emitNoteDeleteRejected(c.Request.Context(), id.String(), "delete_failed")
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedDeleteNote)
		return
	}

	// NLP-4 cascade: drop the note's nlp_artifacts (no-op when absent).
	if h.taskQueue != nil {
		if err := h.taskQueue.EnqueueNlpArtifactsCleanup(c.Request.Context(), id.String()); err != nil {
			log.Printf("[NoteHandler] Failed to enqueue artifacts cleanup: %v", err)
		}
	}

	// Invalidate graph cache for the user
	if userID, exists := middleware.GetUserID(c); exists && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.enqueueBackupOnNoteChange(c.Request.Context())

	h.emitNoteDeleteAccepted(c.Request.Context(), id.String(), getUserIDString(c))
	apicommon.NoContent(c)
}

func (h *Handler) DeleteBatch(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "delete_batch")

	var req deleteBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("ids", apicommon.ReasonInvalidValue, "ids must be a non-empty array of valid UUIDs", req.IDs),
		})
		return
	}

	if len(req.IDs) == 0 {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldError("ids", apicommon.ReasonInvalidValue, "ids must be a non-empty array of valid UUIDs"),
		})
		return
	}

	ids := make([]uuid.UUID, 0, len(req.IDs))
	for _, idStr := range req.IDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			apicommon.BadRequest(c, []apicommon.FieldError{
				apicommon.NewFieldErrorWithValue("ids", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
			})
			return
		}
		ids = append(ids, id)
	}

	// SEC-1: refuse the whole batch when any id points at a note the
	// caller does not own. Missing ids keep their previous no-op
	// semantics; foreign ones answer 404 without deleting anything.
	if !middleware.IsSkipAuth(c.Request.Context()) {
		userID, authed := middleware.GetUserID(c)
		for _, id := range ids {
			n, err := h.repo.FindByID(c.Request.Context(), id)
			if err != nil {
				apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
				return
			}
			if n != nil && (!authed || !n.IsOwnedBy(userID)) {
				apicommon.NotFound(c, "Note")
				return
			}
		}
	}

	if err := h.repo.DeleteBatch(c.Request.Context(), ids); err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedDeleteNote)
		return
	}

	if h.taskQueue != nil {
		for _, id := range ids {
			if err := h.taskQueue.EnqueueNlpArtifactsCleanup(c.Request.Context(), id.String()); err != nil {
				log.Printf("[NoteHandler] Failed to enqueue artifacts cleanup for batch: %v", err)
			}
		}
	}

	// Invalidate graph cache for the user
	if userID, exists := middleware.GetUserID(c); exists && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.enqueueBackupOnNoteChange(c.Request.Context())

	apicommon.NoContent(c)
}

func (h *Handler) Restore(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "restore")

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		h.emitNoteRestoreRejected(c.Request.Context(), "", "invalid_id")
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	if err := h.repo.Restore(c.Request.Context(), id); err != nil {
		if errors.Is(err, note.ErrNoteNotFound) {
			h.emitNoteRestoreRejected(c.Request.Context(), id.String(), "not_found")
			apicommon.NotFound(c, "Note")
			return
		}
		h.emitNoteRestoreRejected(c.Request.Context(), id.String(), "restore_failed")
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedSaveNote)
		return
	}

	// Invalidate graph cache for the user
	if userID, exists := middleware.GetUserID(c); exists && h.graphCache != nil {
		if err := h.graphCache.InvalidateUserGraph(c.Request.Context(), userID.String()); err != nil {
			log.Printf("[NoteHandler] Failed to invalidate graph cache: %v", err)
		}
	}

	h.enqueueBackupOnNoteChange(c.Request.Context())

	h.emitNoteRestoreAccepted(c.Request.Context(), id.String(), getUserIDString(c))
	apicommon.NoContent(c)
}

func (h *Handler) Get(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "read")

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	n, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNote)
		return
	}
	if n == nil {
		apicommon.NotFound(c, "Note")
		return
	}

	// Shared builder: the single-note response shape lives in noteResponseData
	// so server-owned fields (content_status) cannot drift between paths.
	apicommon.JSON(c, 200, noteResponseData(n))
}

// GetSuggestions returns precomputed recommendations for a note
// with fallback to semantic neighbors and Redis cache
func (h *Handler) GetSuggestions(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse note ID
	idStr := c.Param("id")
	noteID, err := uuid.Parse(idStr)
	if err != nil {
		apicommon.BadRequest(c, []apicommon.FieldError{
			apicommon.NewFieldErrorWithValue("id", apicommon.ReasonInvalidFormat, apicommon.MsgInvalidUUID, idStr),
		})
		return
	}

	// Parse limit parameter (default from config)
	limit := h.cfg.RecommendationTopN
	if l := c.Query("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	// Pass the authenticated user ID to downstream graph-service calls.
	ctx = graphdomain.WithUserID(ctx, getUserIDString(c))

	// 1. Try to get precomputed recommendations from database
	if h.recRepo != nil {
		recs, err := h.recRepo.GetRecommendations(ctx, noteID, limit)
		if err == nil && len(recs) > 0 {
			// Check staleness by comparing recommendation timestamp with note update time
			stale := false
			note, _ := h.repo.FindByID(ctx, noteID)
			if note != nil && len(recs) > 0 {
				if recs[0].UpdatedAt.Before(note.UpdatedAt()) {
					stale = true
					// Trigger background refresh
					h.enqueueRefreshWithDelay(ctx, noteID)
				}
			}

			// Convert to response format
			suggestionsResp := SuggestionsResponse{
				Suggestions: make([]Suggestion, 0, len(recs)),
				GeneratedAt: recs[0].UpdatedAt,
			}
			for _, rec := range recs {
				noteEntity, err := h.repo.FindByID(ctx, rec.RecommendedNoteID)
				if err != nil || noteEntity == nil {
					// Deleted or gone — never suggest a trashed note.
					continue
				}
				suggestionsResp.Suggestions = append(suggestionsResp.Suggestions, Suggestion{
					NoteID: rec.RecommendedNoteID.String(),
					Title:  noteEntity.Title().String(),
					Score:  rec.Score,
				})
			}

			c.Header("X-Recommendations-Source", "table")
			if stale {
				c.Header("X-Recommendations-Stale", "true")
			}
			c.JSON(200, suggestionsResp)
			return
		}
	}

	// 2. Try live graph analytics via graph-service (with in-memory BFS fallback).
	if h.suggestionsHandler != nil {
		dtos, err := h.suggestionsHandler.Handle(ctx, graphQueries.GetSuggestionsQuery{NoteID: noteID, Limit: limit})
		if err == nil && len(dtos) > 0 {
			suggestions := make([]Suggestion, 0, len(dtos))
			for _, s := range dtos {
				suggestions = append(suggestions, Suggestion{
					NoteID: s.NoteID.String(),
					Title:  s.Title,
					Score:  s.Score,
				})
			}

			c.Header("X-Recommendations-Source", "graph-service")
			c.Header("X-Recommendations-Stale", "true")
			c.JSON(200, SuggestionsResponse{Suggestions: suggestions, GeneratedAt: time.Now()})
			return
		}
	}

	// 3. Fallback to semantic neighbors (if enabled)
	if h.cfg.RecommendationFallbackSemanticEnabled && h.embeddingRepo != nil {
		neighbors, err := h.embeddingRepo.FindSimilarNotes(ctx, noteID, limit)
		if err == nil && len(neighbors) > 0 {
			suggestions := make([]Suggestion, 0, len(neighbors))
			for _, n := range neighbors {
				noteEntity, err := h.repo.FindByID(ctx, n.NoteID)
				if err != nil || noteEntity == nil {
					continue
				}
				suggestions = append(suggestions, Suggestion{
					NoteID: n.NoteID.String(),
					Title:  noteEntity.Title().String(),
					Score:  n.Score,
				})
			}

			c.Header("X-Recommendations-Source", "semantic")
			c.Header("X-Recommendations-Stale", "true")
			c.JSON(200, SuggestionsResponse{Suggestions: suggestions, GeneratedAt: time.Now()})
			h.enqueueRefreshWithDelay(ctx, noteID)
			return
		}
	}

	// 3. Fallback to cache (if enabled)
	if h.cfg.RecommendationFallbackEnabled && h.cacheClient != nil {
		cacheKey := "recommendations:" + noteID.String()
		cached, err := h.cacheClient.Get(ctx, cacheKey)
		if err == nil && cached != "" {
			var suggestions []Suggestion
			if err := json.Unmarshal([]byte(cached), &suggestions); err == nil {
				// The cache predates deletions — drop entries whose note is
				// trashed or gone rather than serve a stale suggestion.
				live := make([]Suggestion, 0, len(suggestions))
				for _, s := range suggestions {
					if sid, err := uuid.Parse(s.NoteID); err == nil {
						if n, err := h.repo.FindByID(ctx, sid); err == nil && n != nil {
							live = append(live, s)
						}
					}
				}
				c.Header("X-Recommendations-Source", "redis")
				c.Header("X-Recommendations-Stale", "true")
				c.JSON(200, SuggestionsResponse{Suggestions: live})
				h.enqueueRefreshWithDelay(ctx, noteID)
				return
			}
		}
	}

	// 4. Nothing available - trigger background calculation and return Accepted
	h.enqueueRefreshWithDelay(ctx, noteID)
	c.Header("X-Recommendations-Source", "empty")
	c.Header("X-Recommendations-Stale", "true")
	c.JSON(202, SuggestionsResponse{Suggestions: []Suggestion{}})
}

// enqueueRefreshWithDelay creates and enqueues a refresh task with configured delay
func (h *Handler) enqueueRefreshWithDelay(ctx context.Context, noteID uuid.UUID) {
	if h.taskQueue == nil {
		return
	}

	delay := time.Duration(h.cfg.RecommendationTaskDelaySeconds) * time.Second
	if err := h.taskQueue.EnqueueRefreshRecommendations(context.WithoutCancel(ctx), noteID, delay); err != nil {
		log.Printf("failed to enqueue refresh task: %v", err)
	}
}

// SearchRequest - search query parameters
type SearchRequest struct {
	Q    string `form:"q"`    // search query
	Page int    `form:"page"` // page number (default 1)
	Size int    `form:"size"` // page size (default 20)
}

// SearchValidationErrors defines validation error messages
var SearchValidationErrors = map[string]string{
	"q.too_long":   "Search query too long (max 200 characters)",
	"page.invalid": "Invalid page number",
	"size.invalid": "Invalid page size",
}

// SearchResponse - search response structure
type SearchResponse struct {
	Data       []*note.Note `json:"data"`
	Total      int64        `json:"total"`
	Page       int          `json:"page"`
	Size       int          `json:"size"`
	TotalPages int          `json:"totalPages"`
}

// validateSearchQuery validates the search query for security
func validateSearchQuery(query string) []apicommon.FieldError {
	var errors []apicommon.FieldError
	maxQueryLength := 200

	if len(query) > maxQueryLength {
		errors = append(errors, apicommon.NewFieldErrorWithValue("q", apicommon.ReasonTooLong,
			SearchValidationErrors["q.too_long"], query))
	}

	// Check for potentially dangerous characters in search query
	sanitized := validation.SanitizeString(query)
	if sanitized != query {
		errors = append(errors, apicommon.NewFieldError("q", apicommon.ReasonInvalidValue,
			"Search query contains invalid characters"))
	}

	return errors
}

// Search performs full-text search on notes
func (h *Handler) Search(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "search")

	var req SearchRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		apicommon.BadRequestSimple(c, err.Error())
		return
	}

	// Validate search query
	if validationErrors := validateSearchQuery(req.Q); len(validationErrors) > 0 {
		apicommon.BadRequest(c, validationErrors)
		return
	}

	// Default values
	if req.Page == 0 {
		req.Page = 1
	}
	if req.Size == 0 {
		req.Size = h.cfg.PaginationDefaultLimit
	}

	// Validate pagination limits
	if req.Size > h.cfg.PaginationMaxLimit {
		req.Size = h.cfg.PaginationMaxLimit
	}

	// Perform search using repository directly (for simplicity, could use service layer).
	// Scope by current user: uuid.Nil for anonymous means public notes only.
	userID, _ := middleware.GetUserID(c)
	notes, total, err := h.repo.Search(c.Request.Context(), userID, req.Q, req.Size, (req.Page-1)*req.Size)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedSearchNotes)
		return
	}

	// Convert domain notes to JSON-структуры (как в методе List)
	responseNotes := make([]gin.H, len(notes))
	for i, n := range notes {
		responseNotes[i] = gin.H{
			"id":         n.ID(),
			"title":      n.Title().String(),
			"content":    n.Content().String(),
			"type":       n.Type(),
			"metadata":   n.Metadata().Value(),
			"is_public":  n.IsPublic(),
			"created_at": n.CreatedAt(),
			"updated_at": n.UpdatedAt(),
		}
	}

	// Calculate total pages
	totalPages := int((total + int64(req.Size) - 1) / int64(req.Size))

	c.JSON(200, gin.H{
		"data":       responseNotes,
		"total":      total,
		"page":       req.Page,
		"size":       req.Size,
		"totalPages": totalPages,
	})
}

// List возвращает список заметок с пагинацией
func (h *Handler) List(c *gin.Context) {
	middleware.SetDBEntity(c, "notes")
	middleware.SetDBOperation(c, "list")

	// Получаем параметры пагинации из query
	limitStr := c.DefaultQuery("limit", strconv.Itoa(h.cfg.PaginationDefaultLimit))
	offsetStr := c.DefaultQuery("offset", "0")

	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit <= 0 {
		limit = h.cfg.PaginationDefaultLimit
	}
	offset, err := strconv.Atoi(offsetStr)
	if err != nil || offset < 0 {
		offset = 0
	}

	if limit > h.cfg.PaginationMaxLimit {
		limit = h.cfg.PaginationMaxLimit
	}

	// Получаем заметки из репозитория с учётом текущего пользователя.
	// uuid.Nil для анонима — только публичные заметки.
	userID, _ := middleware.GetUserID(c)
	notes, total, err := h.repo.List(c.Request.Context(), userID, limit, offset)
	if err != nil {
		apicommon.InternalErrorWithMessage(c, apicommon.MsgFailedFetchNotes)
		return
	}

	// Преобразуем доменные модели в JSON-структуры. Используем тот же payload,
	// что у GET/Create/Update: поля кометы нужны fallback-графу фронтенда.
	responseNotes := make([]gin.H, len(notes))
	for i, n := range notes {
		responseNotes[i] = noteResponseData(n)
	}

	c.JSON(200, gin.H{
		"notes":  responseNotes,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}
