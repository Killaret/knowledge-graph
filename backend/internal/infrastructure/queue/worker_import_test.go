package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"sync"
	"testing"
	"time"

	"knowledge-graph/internal/application/common"
	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/domain/cache/cachetest"
	"knowledge-graph/internal/domain/note"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type importNoteRepo struct {
	mu    sync.RWMutex
	notes map[uuid.UUID]*note.Note
}

func newImportNoteRepo() *importNoteRepo {
	return &importNoteRepo{notes: make(map[uuid.UUID]*note.Note)}
}

func (r *importNoteRepo) Save(ctx context.Context, n *note.Note) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes[n.ID()] = n
	return nil
}

func (r *importNoteRepo) FindByID(ctx context.Context, id uuid.UUID) (*note.Note, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.notes[id], nil
}

func (r *importNoteRepo) Delete(ctx context.Context, id uuid.UUID) error         { return nil }
func (r *importNoteRepo) DeleteBatch(ctx context.Context, ids []uuid.UUID) error { return nil }
func (r *importNoteRepo) Restore(ctx context.Context, id uuid.UUID) error        { return nil }

func (r *importNoteRepo) List(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*note.Note, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var all []*note.Note
	for _, n := range r.notes {
		all = append(all, n)
	}
	total := int64(len(all))
	if offset >= len(all) {
		return nil, total, nil
	}
	end := offset + limit
	if limit <= 0 || end > len(all) || end < offset {
		end = len(all)
	}
	return all[offset:end], total, nil
}

func (r *importNoteRepo) Search(ctx context.Context, userID uuid.UUID, query string, limit, offset int) ([]*note.Note, int64, error) {
	return r.List(ctx, userID, limit, offset)
}

func (r *importNoteRepo) FindAll(ctx context.Context) ([]*note.Note, error) {
	notes, _, err := r.List(ctx, uuid.Nil, 0, 0)
	return notes, err
}

func (r *importNoteRepo) FindAllPaginated(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*note.Note, int64, error) {
	return r.List(ctx, userID, limit, offset)
}

type importCaptureTaskQueue struct {
	requestIDs []string
}

func (q *importCaptureTaskQueue) record(ctx context.Context) {
	q.requestIDs = append(q.requestIDs, common.RequestIDFromContext(ctx))
}

func (q *importCaptureTaskQueue) EnqueueBackupToCloud(context.Context, string, string, string) error {
	return nil
}
func (q *importCaptureTaskQueue) EnqueueBackupOnNoteChange(context.Context) error { return nil }
func (q *importCaptureTaskQueue) EnqueueRefreshRecommendations(ctx context.Context, _ uuid.UUID, _ time.Duration) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueExtractKeywords(ctx context.Context, _ string, _ int) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueComputeEmbedding(ctx context.Context, _ string) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueExtractKeywordsDelayed(ctx context.Context, _ string, _ int, _ time.Duration) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueComputeEmbeddingDelayed(ctx context.Context, _ string, _ time.Duration) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueRecalculateLinkWeights(ctx context.Context, _ uuid.UUID, _ time.Duration) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueNotification(context.Context, []byte) error { return nil }
func (q *importCaptureTaskQueue) EnqueueImportBookmarks(context.Context, uuid.UUID, string, []byte) error {
	return nil
}
func (q *importCaptureTaskQueue) EnqueueNormalizeNote(ctx context.Context, _ string) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueNormalizeNoteDelayed(ctx context.Context, _ string, _ time.Duration) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueNlpArtifactsCleanup(ctx context.Context, _ string) error {
	q.record(ctx)
	return nil
}
func (q *importCaptureTaskQueue) EnqueueCometRemind(context.Context, uuid.UUID, time.Time) error {
	return nil
}

func TestWorkerHandleImportBookmarksPropagatesRequestIDToNoteTasks(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newImportNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	taskQueue := &importCaptureTaskQueue{}
	importSvc := importer.NewService(repo, cache, taskQueue, nil)
	w := NewWorker(nil, nil, nil, nil, cache, importSvc, nil, nil, 0, nil, false, "")

	items := []importer.Item{{Title: "One", URL: "https://example.com/one", Type: "asteroid"}}
	itemsJSON, err := json.Marshal(items)
	require.NoError(t, err)
	payload := ImportBookmarksPayload{TaskID: uuid.New().String(), UserID: userID.String(), Items: itemsJSON}
	payloadBytes, err := json.Marshal(payload)
	require.NoError(t, err)

	task := asynq.NewTaskWithHeaders(TypeImportBookmarks, payloadBytes, map[string]string{
		common.RequestIDHeader: "req-import-1",
	})
	require.NoError(t, w.HandleImportBookmarks(ctx, task))
	require.NotEmpty(t, taskQueue.requestIDs)
	for _, requestID := range taskQueue.requestIDs {
		assert.Equal(t, "req-import-1", requestID)
	}
}

func TestWorkerHandleImportBookmarksDoesNotLogPayload(t *testing.T) {
	var logOutput bytes.Buffer
	oldWriter := log.Writer()
	oldFlags := log.Flags()
	log.SetOutput(&logOutput)
	t.Cleanup(func() {
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
	})

	userID := uuid.New()
	repo := newImportNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	importSvc := importer.NewService(repo, cache, nil, nil)
	w := NewWorker(nil, nil, nil, nil, cache, importSvc, nil, nil, 0, nil, false, "")

	items := []importer.Item{{Title: "secret-import-title", URL: "https://example.com/secret-import-url", Type: "asteroid"}}
	itemsJSON, err := json.Marshal(items)
	require.NoError(t, err)
	payload := ImportBookmarksPayload{TaskID: uuid.New().String(), UserID: userID.String(), Items: itemsJSON}
	payloadBytes, err := json.Marshal(payload)
	require.NoError(t, err)

	require.NoError(t, w.HandleImportBookmarks(context.Background(), asynq.NewTask(TypeImportBookmarks, payloadBytes)))
	assert.NotContains(t, logOutput.String(), "secret-import-title")
	assert.NotContains(t, logOutput.String(), "secret-import-url")
	assert.NotContains(t, logOutput.String(), string(payloadBytes))
}

func TestWorker_HandleImportBookmarks_Success(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newImportNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	importSvc := importer.NewService(repo, cache, nil, nil)
	w := NewWorker(nil, nil, nil, nil, cache, importSvc, nil, nil, 0, nil, false, "")

	items := []importer.Item{
		{Title: "One", URL: "https://example.com/one", Type: "asteroid"},
		{Title: "Two", URL: "https://example.com/two", Type: "planet"},
	}
	itemsJSON, err := json.Marshal(items)
	require.NoError(t, err)

	payload := ImportBookmarksPayload{
		TaskID: uuid.New().String(),
		UserID: userID.String(),
		Items:  itemsJSON,
	}
	payloadBytes, err := json.Marshal(payload)
	require.NoError(t, err)

	task := asynq.NewTask(TypeImportBookmarks, payloadBytes)
	err = w.HandleImportBookmarks(ctx, task)
	require.NoError(t, err)

	require.Len(t, repo.notes, 2)

	status, err := importSvc.GetTaskStatus(ctx, payload.TaskID)
	require.NoError(t, err)
	assert.Equal(t, payload.TaskID, status.TaskID)
	assert.Equal(t, "done", status.Status)
	assert.Equal(t, 2, status.Progress.Created)
}

func TestWorker_HandleImportBookmarks_ImportServiceNil(t *testing.T) {
	w := NewWorker(nil, nil, nil, nil, nil, nil, nil, nil, 0, nil, false, "")
	task := asynq.NewTask(TypeImportBookmarks, []byte("{}"))
	err := w.HandleImportBookmarks(context.Background(), task)
	assert.Error(t, err)
}

func TestWorker_HandleImportBookmarks_InvalidPayload(t *testing.T) {
	w := NewWorker(nil, nil, nil, nil, nil, nil, nil, nil, 0, nil, false, "")
	task := asynq.NewTask(TypeImportBookmarks, []byte("not json"))
	err := w.HandleImportBookmarks(context.Background(), task)
	assert.Error(t, err)
}
