package notehandler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"knowledge-graph/internal/application/common"
	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/config"
	"knowledge-graph/internal/domain/cache/cachetest"
	"knowledge-graph/internal/domain/link"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/interfaces/api/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubTaskQueue is a no-op task queue for handler tests.
type stubTaskQueue struct{}

func (q *stubTaskQueue) EnqueueBackupToCloud(ctx context.Context, localPath, remoteKey, backupDate string) error {
	return nil
}

func (q *stubTaskQueue) EnqueueRefreshRecommendations(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	return nil
}

func (q *stubTaskQueue) EnqueueExtractKeywords(ctx context.Context, noteID string, topN int) error {
	return nil
}

func (q *stubTaskQueue) EnqueueComputeEmbedding(ctx context.Context, noteID string) error {
	return nil
}

func (q *stubTaskQueue) EnqueueExtractKeywordsDelayed(ctx context.Context, noteID string, topN int, delay time.Duration) error {
	return nil
}

func (q *stubTaskQueue) EnqueueComputeEmbeddingDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	return nil
}

func (q *stubTaskQueue) EnqueueRecalculateLinkWeights(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	return nil
}

func (q *stubTaskQueue) EnqueueNotification(ctx context.Context, payload []byte) error {
	return nil
}

func (q *stubTaskQueue) EnqueueBackupOnNoteChange(ctx context.Context) error {
	return nil
}

func (q *stubTaskQueue) EnqueueImportBookmarks(ctx context.Context, userID uuid.UUID, taskID string, items []byte) error {
	return nil
}

var _ common.TaskQueue = (*stubTaskQueue)(nil)

func setupImportRouter() (*gin.Engine, *mockNoteRepo, *mockLinkRepo, uuid.UUID) {
	gin.SetMode(gin.TestMode)

	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	repo := newMockNoteRepo()
	linkRepo := newMockLinkRepo()
	cache := cachetest.NewFakeCacheClient()
	importSvc := importer.NewService(repo, cache, &stubTaskQueue{}, nil)

	cfg := &config.Config{
		RecommendationTopN:                    10,
		RecommendationFallbackSemanticEnabled: false,
		RecommendationFallbackEnabled:         false,
		RecommendationTaskDelaySeconds:        1,
		PaginationDefaultLimit:                20,
		PaginationMaxLimit:                    100,
	}
	handler := New(repo, nil, nil, nil, 0, nil, nil, nil, cfg, nil, nil, importSvc)
	handler.SetLinkRepository(linkRepo)

	r := gin.Default()
	r.Use(func(c *gin.Context) {
		c.Set(middleware.ContextUserIDKey, userID)
		c.Next()
	})
	r.POST("/api/v1/import/bookmarks/preview", handler.ImportBookmarksPreview)
	r.POST("/api/v1/import/bookmarks", handler.ImportBookmarks)
	r.POST("/api/v1/import/batch", handler.ImportBatch)
	r.GET("/api/v1/import/:task_id/status", handler.ImportBookmarksStatus)

	return r, repo, linkRepo, userID
}

func TestImportBookmarksPreview(t *testing.T) {
	r, repo, _, userID := setupImportRouter()
	ctx := context.Background()

	// Seed an existing note with the same source URL.
	title, _ := note.NewTitle("Existing")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com/existing"})
	existing := note.NewNoteWithCreator(title, content, note.MustType("asteroid"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	body := `{
		"items": [
			{"title": "Existing", "url": "https://example.com/existing", "type": "asteroid"},
			{"title": "New", "url": "https://example.com/new", "type": "asteroid"},
			{"title": "Bad URL", "url": "http://localhost"}
		],
		"options": {"default_type": "planet"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/bookmarks/preview", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data, ok := resp["data"].(map[string]interface{})
	require.True(t, ok)
	items, ok := data["items"].([]interface{})
	require.True(t, ok)
	require.Len(t, items, 3)

	first := items[0].(map[string]interface{})
	assert.False(t, first["is_new"].(bool))
	assert.Equal(t, existing.ID().String(), first["existing_note_id"])

	second := items[1].(map[string]interface{})
	assert.True(t, second["is_new"].(bool))
	assert.Empty(t, second["existing_note_id"])

	third := items[2].(map[string]interface{})
	assert.NotEmpty(t, third["error"])
}

func TestImportBookmarksPreview_NonHTTPScheme(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	// A bookmark file may contain javascript: bookmarklets or other non-http
	// schemes. They must be flagged per item, not reject the whole batch.
	body := `{
		"items": [
			{"title": "Good", "url": "https://example.com/good", "type": "asteroid"},
			{"title": "Bookmarklet", "url": "javascript:(function(){})();", "type": "asteroid"}
		]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/bookmarks/preview", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data, ok := resp["data"].(map[string]interface{})
	require.True(t, ok)
	items, ok := data["items"].([]interface{})
	require.True(t, ok)
	require.Len(t, items, 2)

	first := items[0].(map[string]interface{})
	assert.Empty(t, first["error"])
	assert.True(t, first["is_new"].(bool))

	second := items[1].(map[string]interface{})
	assert.NotEmpty(t, second["error"])
}

// IMP-6 fix 2 guard: a schemeless address (`www.example.com`) is invalid input,
// but it must produce a per-item error, not reject the whole batch. With the
// `url` binding validator restored on importItem this test goes red — the
// validator would return 400 for the entire request.
func TestImportBookmarksPreview_SchemelessURL(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	body := `{
		"items": [
			{"title": "Good", "url": "https://example.com/good", "type": "asteroid"},
			{"title": "No scheme", "url": "www.example.com", "type": "asteroid"}
		]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/bookmarks/preview", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data, ok := resp["data"].(map[string]interface{})
	require.True(t, ok)
	items, ok := data["items"].([]interface{})
	require.True(t, ok)
	require.Len(t, items, 2)

	first := items[0].(map[string]interface{})
	assert.Empty(t, first["error"])

	second := items[1].(map[string]interface{})
	assert.NotEmpty(t, second["error"])
}

func TestImportBookmarksPreview_BatchTooLarge(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	items := make([]map[string]string, 51)
	for i := range items {
		items[i] = map[string]string{"title": fmt.Sprintf("T%d", i), "url": fmt.Sprintf("https://example.com/%d", i)}
	}
	bodyBytes, _ := json.Marshal(map[string]interface{}{"items": items})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/bookmarks/preview", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBookmarks_CreateAndStatus(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	body := `{
		"items": [
			{"title": "One", "url": "https://example.com/one", "type": "asteroid"},
			{"title": "Two", "url": "https://example.com/two", "type": "planet"}
		]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/bookmarks", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data, ok := resp["data"].(map[string]interface{})
	require.True(t, ok)
	taskID, ok := data["task_id"].(string)
	require.True(t, ok)
	assert.NotEmpty(t, taskID)

	// Check status endpoint.
	statusReq := httptest.NewRequest(http.MethodGet, "/api/v1/import/"+taskID+"/status", nil)
	statusW := httptest.NewRecorder()
	r.ServeHTTP(statusW, statusReq)

	assert.Equal(t, http.StatusOK, statusW.Code)
	var statusResp map[string]interface{}
	require.NoError(t, json.Unmarshal(statusW.Body.Bytes(), &statusResp))
	statusData, ok := statusResp["data"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, taskID, statusData["task_id"])
	assert.Equal(t, "pending", statusData["status"])
}

func TestImportBookmarksStatus_NotFound(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/import/"+uuid.New().String()+"/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestImportBookmarksStatus_InvalidTaskID(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/import/not-a-uuid/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBatch_NotesOnly(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	body := `{"notes":[{"title":"Note A","content":"content A","type":"star"},{"title":"Note B","content":"content B","type":"planet"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedNotes := data["failed_notes"].([]interface{})
	assert.Len(t, createdNotes, 2)
	assert.Len(t, failedNotes, 0)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

func TestImportBatch_NotesAndLinks(t *testing.T) {
	r, repo, linkRepo, _ := setupImportRouter()
	ctx := context.Background()

	idA := uuid.New().String()
	idB := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "Note A", "content": "content A", "type": "star"},
			{"id": "%s", "title": "Note B", "content": "content B", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "reference", "weight": 0.75}
		]
	}`, idA, idB, idA, idB)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	createdLinks := data["created_links"].([]interface{})
	assert.Len(t, createdNotes, 2)
	assert.Len(t, createdLinks, 1)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 2)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, links, 1)
	assert.Equal(t, idA, links[0].SourceNoteID().String())
	assert.Equal(t, idB, links[0].TargetNoteID().String())
}

func TestImportBatch_WithExistingNoteLink(t *testing.T) {
	r, repo, linkRepo, userID := setupImportRouter()
	ctx := context.Background()

	title, _ := note.NewTitle("Existing")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(nil)
	existing := note.NewNoteWithCreator(title, content, note.MustType("star"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	newID := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "New Note", "content": "content", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "related", "weight": 0.9}
		]
	}`, newID, newID, existing.ID().String())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	createdLinks := data["created_links"].([]interface{})
	assert.Len(t, createdNotes, 1)
	assert.Len(t, createdLinks, 1)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, links, 1)
}

// A manual batch-import link is a human decision on the unordered pair: it
// must consume an existing gamma row instead of coexisting with it.
func TestImportBatch_ManualLinkReplacesGammaOnPair(t *testing.T) {
	r, repo, linkRepo, userID := setupImportRouter()
	ctx := context.Background()

	meta, _ := note.NewMetadata(nil)
	titleA, _ := note.NewTitle("Existing A")
	contentA, _ := note.NewContent("content A")
	noteA := note.NewNoteWithCreator(titleA, contentA, note.MustType("star"), meta, userID)
	require.NoError(t, repo.Save(ctx, noteA))
	titleB, _ := note.NewTitle("Existing B")
	contentB, _ := note.NewContent("content B")
	noteB := note.NewNoteWithCreator(titleB, contentB, note.MustType("star"), meta, userID)
	require.NoError(t, repo.Save(ctx, noteB))

	relatedType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.6)
	gammaMD, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(noteB.ID(), noteA.ID(), relatedType, gammaWeight, gammaMD)
	require.NoError(t, linkRepo.Save(ctx, gamma))

	dummyID := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "Dummy", "content": "content", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "parent", "weight": 0.9}
		]
	}`, dummyID, noteA.ID().String(), noteB.ID().String())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdLinks := data["created_links"].([]interface{})
	require.Len(t, createdLinks, 1)
	createdLink := createdLinks[0].(map[string]interface{})
	assert.Equal(t, noteA.ID().String(), createdLink["source_note_id"], "the response must describe the manual direction")
	assert.Equal(t, noteB.ID().String(), createdLink["target_note_id"])
	assert.Len(t, data["failed_links"].([]interface{}), 0)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	require.Len(t, links, 1, "manual parent and gamma related must not coexist on the pair")
	assert.Equal(t, "user", links[0].SourceType().String())
	assert.Equal(t, "parent", links[0].LinkType().String())
	assert.Equal(t, createdLink["id"], links[0].ID().String(), "the response must identify the surviving manual row")
	assert.True(t, links[0].HasGammaProvenance(), "the manual row must inherit gamma provenance")
}

// LINK-TYPES-1-TAIL: a batch-import link without link_type defaults to
// `related`, same as POST /links. Mutation "remove the empty-type default"
// turns this red — link.NewLinkType("") rejects the empty string.
func TestImportBatch_LinkWithoutTypeDefaultsToRelated(t *testing.T) {
	r, repo, linkRepo, userID := setupImportRouter()
	ctx := context.Background()

	title, _ := note.NewTitle("Existing")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(nil)
	existing := note.NewNoteWithCreator(title, content, note.MustType("star"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	newID := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "New Note", "content": "content", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "weight": 0.9}
		]
	}`, newID, newID, existing.ID().String())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, "related", links[0].LinkType().String())
}

func TestImportBatch_ClientIDCollisionWithExisting(t *testing.T) {
	r, repo, _, userID := setupImportRouter()
	ctx := context.Background()

	title, _ := note.NewTitle("Original")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(nil)
	existing := note.NewNoteWithCreator(title, content, note.MustType("star"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	body := fmt.Sprintf(`{"notes":[{"id":"%s","title":"Overwritten","content":"new","type":"planet"}]}`, existing.ID().String())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedNotes := data["failed_notes"].([]interface{})
	assert.Len(t, createdNotes, 0)
	assert.Len(t, failedNotes, 1)

	saved, err := repo.FindByID(ctx, existing.ID())
	require.NoError(t, err)
	assert.Equal(t, "Original", saved.Title().String())
}

func TestImportBatch_ClientIDCollisionWithinRequest(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	sharedID := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "First", "content": "content", "type": "star"},
			{"id": "%s", "title": "Second", "content": "content", "type": "planet"}
		]
	}`, sharedID, sharedID)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedNotes := data["failed_notes"].([]interface{})
	assert.Len(t, createdNotes, 1)
	assert.Len(t, failedNotes, 1)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestImportBatch_LinkToMissingNote(t *testing.T) {
	r, repo, linkRepo, _ := setupImportRouter()
	ctx := context.Background()

	body := `{
		"notes": [{"title": "Only Note", "content": "content", "type": "star"}],
		"links": [{"source_note_id": "11111111-1111-1111-1111-111111111111", "target_note_id": "22222222-2222-2222-2222-222222222222", "link_type": "reference", "weight": 0.5}]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedLinks := data["failed_links"].([]interface{})
	assert.Len(t, createdNotes, 1)
	assert.Len(t, failedLinks, 1)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, links, 0)
}

func TestImportBatch_LinkToFailedNote(t *testing.T) {
	r, repo, linkRepo, _ := setupImportRouter()
	ctx := context.Background()

	missingID := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"title": "Valid Note", "content": "content", "type": "star"},
			{"title": "   ", "content": "whitespace title", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "reference", "weight": 0.5}
		]
	}`, missingID, missingID)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedNotes := data["failed_notes"].([]interface{})
	failedLinks := data["failed_links"].([]interface{})
	assert.Len(t, createdNotes, 1)
	assert.Len(t, failedNotes, 1)
	assert.Len(t, failedLinks, 1)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, links, 0)
}

func TestImportBatch_DuplicateLink(t *testing.T) {
	r, repo, linkRepo, _ := setupImportRouter()
	ctx := context.Background()

	idA := uuid.New().String()
	idB := uuid.New().String()
	body := fmt.Sprintf(`{
		"notes": [
			{"id": "%s", "title": "Note A", "content": "content", "type": "star"},
			{"id": "%s", "title": "Note B", "content": "content", "type": "planet"}
		],
		"links": [
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "reference", "weight": 0.8},
			{"source_note_id": "%s", "target_note_id": "%s", "link_type": "reference", "weight": 0.9}
		]
	}`, idA, idB, idA, idB, idA, idB)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdLinks := data["created_links"].([]interface{})
	failedLinks := data["failed_links"].([]interface{})
	assert.Len(t, createdLinks, 1)
	assert.Len(t, failedLinks, 1)

	links, err := linkRepo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, links, 1)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

func TestImportBatch_EmptyNotes(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(`{"notes":[]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBatch_TooManyNotes(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	notes := make([]map[string]string, 51)
	for i := range notes {
		notes[i] = map[string]string{"title": fmt.Sprintf("Note %d", i)}
	}
	bodyBytes, _ := json.Marshal(map[string]interface{}{"notes": notes})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBatch_InvalidLinkType(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	body := `{
		"notes": [{"title": "Note", "content": "content", "type": "star"}],
		"links": [{"source_note_id": "11111111-1111-1111-1111-111111111111", "target_note_id": "22222222-2222-2222-2222-222222222222", "link_type": "invalid", "weight": 0.5}]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBatch_InvalidLinkWeight(t *testing.T) {
	r, _, _, _ := setupImportRouter()

	body := `{
		"notes": [{"title": "Note", "content": "content", "type": "star"}],
		"links": [{"source_note_id": "11111111-1111-1111-1111-111111111111", "target_note_id": "22222222-2222-2222-2222-222222222222", "link_type": "reference", "weight": 2.5}]
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestImportBatch_Content_20000(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	body := `{"notes":[{"title":"Long content","content":"` + strings.Repeat("a", 20000) + `","type":"star"}]}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	assert.Equal(t, 20000, len(all[0].Content().String()))
}

func TestImportBatch_InvalidTypeInMetadata(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	body := `{"notes":[{"title":"Bad Type","content":"content","metadata":{"type":"not_a_valid_type"}}]}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 0)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]interface{})
	createdNotes := data["created_notes"].([]interface{})
	failedNotes := data["failed_notes"].([]interface{})
	assert.Len(t, createdNotes, 0)
	assert.Len(t, failedNotes, 1)
}

func TestImportBatch_PreservesSourceURL(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	body := `{"notes":[{"title":"Sourced","content":"content","type":"star","source_url":"https://example.com/source"}]}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	meta := all[0].Metadata().Value()
	assert.Equal(t, "https://example.com/source", meta["source_url"])
}

func TestImportBatch_MissingNoteTitle(t *testing.T) {
	r, repo, _, _ := setupImportRouter()
	ctx := context.Background()

	body := `{"notes":[{"content":"Missing title"}]}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	all, err := repo.FindAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 0)
}

func (q *stubTaskQueue) EnqueueNormalizeNote(ctx context.Context, noteID string) error {
	return nil
}

func (q *stubTaskQueue) EnqueueNormalizeNoteDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	return nil
}

func (q *stubTaskQueue) EnqueueNlpArtifactsCleanup(ctx context.Context, noteID string) error {
	return nil
}

func (q *stubTaskQueue) EnqueueCometRemind(ctx context.Context, noteID uuid.UUID, remindAt time.Time) error {
	return nil
}
