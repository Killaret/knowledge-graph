package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/domain/cache"
	"knowledge-graph/internal/domain/cache/cachetest"
	"knowledge-graph/internal/domain/note"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeNoteRepo is a minimal in-memory note.Repository for unit tests.
type fakeNoteRepo struct {
	mu    sync.RWMutex
	notes map[uuid.UUID]*note.Note
}

func newFakeNoteRepo() *fakeNoteRepo {
	return &fakeNoteRepo{notes: make(map[uuid.UUID]*note.Note)}
}

func (r *fakeNoteRepo) Save(ctx context.Context, n *note.Note) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes[n.ID()] = n
	return nil
}

func (r *fakeNoteRepo) FindByID(ctx context.Context, id uuid.UUID) (*note.Note, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.notes[id], nil
}

func (r *fakeNoteRepo) Delete(ctx context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.notes, id)
	return nil
}

func (r *fakeNoteRepo) DeleteBatch(ctx context.Context, ids []uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.notes, id)
	}
	return nil
}

func (r *fakeNoteRepo) Restore(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (r *fakeNoteRepo) List(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*note.Note, int64, error) {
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

func (r *fakeNoteRepo) Search(ctx context.Context, userID uuid.UUID, query string, limit, offset int) ([]*note.Note, int64, error) {
	return r.List(ctx, userID, limit, offset)
}

func (r *fakeNoteRepo) FindAll(ctx context.Context) ([]*note.Note, error) {
	notes, _, err := r.List(ctx, uuid.Nil, 0, 0)
	return notes, err
}

func (r *fakeNoteRepo) FindAllPaginated(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*note.Note, int64, error) {
	return r.List(ctx, userID, limit, offset)
}

// fakeTaskQueue records EnqueueImportBookmarks calls.
type fakeTaskQueue struct {
	called         bool
	userID         uuid.UUID
	taskID         string
	items          []byte
	normalizeCalls []string
	computeCalls   []string
}

func (q *fakeTaskQueue) EnqueueBackupToCloud(ctx context.Context, localPath, remoteKey, backupDate string) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueRefreshRecommendations(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueExtractKeywords(ctx context.Context, noteID string, topN int) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueComputeEmbedding(ctx context.Context, noteID string) error {
	q.computeCalls = append(q.computeCalls, noteID)
	return nil
}

func (q *fakeTaskQueue) EnqueueExtractKeywordsDelayed(ctx context.Context, noteID string, topN int, delay time.Duration) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueComputeEmbeddingDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueRecalculateLinkWeights(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueNotification(ctx context.Context, payload []byte) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueBackupOnNoteChange(ctx context.Context) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueImportBookmarks(ctx context.Context, userID uuid.UUID, taskID string, items []byte) error {
	q.called = true
	q.userID = userID
	q.taskID = taskID
	q.items = items
	return nil
}

// Compile-time interface checks.
var (
	_ note.Repository  = (*fakeNoteRepo)(nil)
	_ common.TaskQueue = (*fakeTaskQueue)(nil)
)

func TestBuildContent(t *testing.T) {
	tests := []struct {
		name     string
		title    string
		url      string
		text     string
		expected string
	}{
		{
			name:     "simple",
			title:    "Example",
			url:      "https://example.com",
			text:     "some text",
			expected: "## [Example](https://example.com)\n\nsome text",
		},
		{
			name:     "truncates text",
			title:    "T",
			url:      "https://example.com",
			text:     strings.Repeat("a", maxContentLen),
			expected: "## [T](https://example.com)\n\n" + strings.Repeat("a", maxContentLen-len("## [T](https://example.com)\n\n")),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildContent(tt.title, tt.url, tt.text)
			require.Equal(t, tt.expected, got)
		})
	}
}

func TestBuildContent_MultiByteDoesNotSplitRune(t *testing.T) {
	// 6000 two-byte Cyrillic runes, plus a short prefix, exceed the 10000-byte
	// content limit. The old byte-truncation implementation split a rune.
	title := "Example"
	url := "https://example.com"
	text := strings.Repeat("ы", 6000)

	got := BuildContent(title, url, text)

	require.True(t, utf8.ValidString(got), "result must be valid UTF-8")
	require.LessOrEqual(t, len(got), maxContentLen)
	require.True(t, strings.HasPrefix(got, "## [Example](https://example.com)\n\n"))
}

func TestIsAllowedURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		allowed bool
	}{
		{"public https", "https://example.com/path", true},
		{"public http", "http://example.com", true},
		{"uppercase scheme", "HTTPS://Example.COM", true},
		{"localhost", "http://localhost:3000", false},
		{"127.0.0.1", "http://127.0.0.1", false},
		{"10.0.0.0/8", "http://10.0.0.1", false},
		{"172.16.0.0/12", "http://172.16.0.1", false},
		{"192.168.0.0/16", "http://192.168.1.1", false},
		{"file scheme", "file:///etc/passwd", false},
		{"no scheme", "example.com", false},
		{"empty", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.allowed, IsAllowedURL(tt.url))
		})
	}
}

func TestNormalizeURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{"lower cases", "HTTPS://Example.COM/Path", "https://example.com/Path", false},
		{"strips http default port", "http://example.com:80/", "http://example.com/", false},
		{"strips https default port", "https://example.com:443/", "https://example.com/", false},
		{"keeps non-default port", "https://example.com:8080/", "https://example.com:8080/", false},
		{"removes fragment", "https://example.com/page#section", "https://example.com/page", false},
		{"rejects private", "http://192.168.1.1", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeURL(tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.expected, got)
		})
	}
}

func TestParsePlainList(t *testing.T) {
	input := `https://example.com
https://go.dev/doc Title for Go
# comment
not-a-url

https://site.org/page Another title here`

	items, err := ParsePlainList(input)
	require.NoError(t, err)
	require.Len(t, items, 3)

	require.Equal(t, "https://example.com", items[0].URL)
	require.Equal(t, "https://example.com", items[0].Title)

	require.Equal(t, "https://go.dev/doc", items[1].URL)
	require.Equal(t, "Title for Go", items[1].Title)

	require.Equal(t, "https://site.org/page", items[2].URL)
	require.Equal(t, "Another title here", items[2].Title)
}

func TestParseBookmarksHTML(t *testing.T) {
	html := `<!DOCTYPE netscape-bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><A HREF="https://go.dev/" ADD_DATE="123456">Go</A>
    <DD>The Go programming language
    <DT><A HREF="https://pkg.go.dev/">Go Packages</A>
    <DT><A HREF="http://localhost:8080/">private</A>
</DL><p>`

	items, err := ParseBookmarksHTML(bytes.NewReader([]byte(html)))
	require.NoError(t, err)
	require.Len(t, items, 2)

	require.Equal(t, "https://go.dev/", items[0].URL)
	require.Equal(t, "Go", items[0].Title)

	require.Equal(t, "https://pkg.go.dev/", items[1].URL)
	require.Equal(t, "Go Packages", items[1].Title)
}

func TestPreview_DedupAndValidation(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	svc := NewService(repo, cache, nil, nil)

	// Seed an existing note with source_url.
	title, _ := note.NewTitle("Existing")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com/existing"})
	existing := note.NewNoteWithCreator(title, content, note.MustType("asteroid"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	items := []Item{
		{Title: "Existing", URL: "https://example.com/existing", Type: "asteroid"},
		{Title: "New", URL: "https://example.com/new", Type: "asteroid"},
		{Title: "Bad", URL: "http://localhost", Type: "asteroid"},
		{Title: strings.Repeat("a", 201), URL: "https://example.com/long-title", Type: "asteroid"},
	}

	preview, err := svc.Preview(ctx, userID, items)
	require.NoError(t, err)
	require.Len(t, preview, 4)

	// Existing.
	require.False(t, preview[0].IsNew)
	require.Equal(t, existing.ID().String(), preview[0].ExistingNoteID)

	// New.
	require.True(t, preview[1].IsNew)
	require.Empty(t, preview[1].ExistingNoteID)
	require.Equal(t, "https://example.com/new", preview[1].URL)

	// Disallowed URL.
	require.True(t, preview[2].IsNew)
	require.NotEmpty(t, preview[2].Error)

	// Invalid title.
	require.NotEmpty(t, preview[3].Error)
}

func TestStartImport(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	queue := &fakeTaskQueue{}
	svc := NewService(repo, cache, queue, nil)

	items := []Item{
		{Title: "One", URL: "https://example.com/one", Type: "asteroid"},
		{Title: "Two", URL: "https://example.com/two", Type: "asteroid"},
	}

	taskID, err := svc.StartImport(ctx, userID, items)
	require.NoError(t, err)
	require.NotEmpty(t, taskID)

	// Status stored as pending.
	status, err := svc.GetTaskStatus(ctx, taskID)
	require.NoError(t, err)
	require.Equal(t, taskID, status.TaskID)
	require.Equal(t, "pending", status.Status)
	require.Equal(t, 2, status.Progress.Total)

	// Task enqueued.
	require.True(t, queue.called)
	require.Equal(t, userID, queue.userID)
	require.Equal(t, taskID, queue.taskID)
	var enqueuedItems []Item
	require.NoError(t, json.Unmarshal(queue.items, &enqueuedItems))
	require.Len(t, enqueuedItems, 2)
}

func TestStartImport_ExceedsBatchSize(t *testing.T) {
	svc := NewService(nil, cachetest.NewFakeCacheClient(), nil, nil)
	items := make([]Item, MaxBatchSize+1)
	_, err := svc.StartImport(context.Background(), uuid.New(), items)
	require.Error(t, err)
}

func TestProcessImportTask(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	queue := &fakeTaskQueue{}
	svc := NewService(repo, cache, queue, nil)

	items := []Item{
		{Title: "First", URL: "https://example.com/first", Type: "asteroid"},
		{Title: "Second", URL: "https://example.com/second", Type: "planet"},
		{Title: "Duplicate", URL: "https://example.com/first", Type: "asteroid"},
		{Title: "Invalid URL", URL: "http://127.0.0.1", Type: "asteroid"},
	}

	taskID := uuid.New().String()
	err := svc.ProcessImportTask(ctx, userID, taskID, items)
	require.NoError(t, err)

	// Check final status.
	status, err := svc.GetTaskStatus(ctx, taskID)
	require.NoError(t, err)
	require.Equal(t, taskID, status.TaskID)
	require.Equal(t, "done", status.Status)
	require.Equal(t, 4, status.Progress.Total)
	require.Equal(t, 4, status.Progress.Processed)
	require.Equal(t, 2, status.Progress.Created)
	require.Equal(t, 1, status.Progress.Skipped)
	require.Equal(t, 1, status.Progress.Failed)

	// Notes saved.
	require.Len(t, repo.notes, 2)

	// NLP-4: every created note is enqueued for normalization — the queue
	// client gates on nlp.pipeline.enabled, the service always calls.
	require.Len(t, queue.normalizeCalls, 2)
}

// SYNC-1 hole #4 → A2: the import writes notes through repo.Save, and the
// outbox decorator on the repository records a NoteCreated row in the same
// transaction (asserted by the outbox integration tests). What remains at
// this seam: every created note goes through the repository, never a
// side-channel insert.
func TestProcessImportTask_WritesViaRepository(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	svc := NewService(repo, cache, nil, nil)

	items := []Item{
		{Title: "First", URL: "https://example.com/first", Type: "asteroid"},
		{Title: "Second", URL: "https://example.com/second", Type: "planet"},
	}

	require.NoError(t, svc.ProcessImportTask(ctx, userID, uuid.New().String(), items))
	require.Len(t, repo.notes, 2)
}

func TestProcessImportTask_AllFail(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	svc := NewService(repo, cache, nil, nil)

	items := []Item{
		{Title: "Bad", URL: "http://localhost", Type: "asteroid"},
	}

	taskID := uuid.New().String()
	err := svc.ProcessImportTask(ctx, userID, taskID, items)
	require.NoError(t, err)

	status, err := svc.GetTaskStatus(ctx, taskID)
	require.NoError(t, err)
	require.Equal(t, "failed", status.Status)
}

func TestGetTaskStatus_Missing(t *testing.T) {
	svc := NewService(nil, cachetest.NewFakeCacheClient(), nil, nil)
	_, err := svc.GetTaskStatus(context.Background(), uuid.New().String())
	require.ErrorIs(t, err, cache.ErrCacheMiss)
}

func TestPreview_ExceedsBatchSize(t *testing.T) {
	svc := NewService(newFakeNoteRepo(), cachetest.NewFakeCacheClient(), nil, nil)
	items := make([]Item, MaxBatchSize+1)
	_, err := svc.Preview(context.Background(), uuid.New(), items)
	require.Error(t, err)
}

func (q *fakeTaskQueue) EnqueueNormalizeNote(ctx context.Context, noteID string) error {
	q.normalizeCalls = append(q.normalizeCalls, noteID)
	return nil
}

func (q *fakeTaskQueue) EnqueueNormalizeNoteDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	q.normalizeCalls = append(q.normalizeCalls, noteID)
	return nil
}

func (q *fakeTaskQueue) EnqueueNlpArtifactsCleanup(ctx context.Context, noteID string) error {
	return nil
}

func (q *fakeTaskQueue) EnqueueCometRemind(ctx context.Context, noteID uuid.UUID, remindAt time.Time) error {
	return nil
}

// fakeExtractor returns a fixed extraction result (URL-HEADING-1 stage A).
type fakeExtractor struct {
	page *ExtractedPage
	err  error
}

func (f *fakeExtractor) Extract(ctx context.Context, rawURL string) (*ExtractedPage, error) {
	return f.page, f.err
}

func TestProcessImportTask_ExtractionMetadata(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	queue := &fakeTaskQueue{}
	extractor := &fakeExtractor{page: &ExtractedPage{
		Title:           "Page Title",
		Text:            "extracted body",
		TitleCandidates: []string{"Page Title", "Page Title - Site"},
		TitleSource:     "rule",
		Outline:         []OutlineEntry{{Level: 2, Text: "Page Title"}},
		RelatedLinks:    []RelatedLink{{Text: "Docs", URL: "https://docs.example.com"}},
		NoiseDropped:    4,
		SectionsDropped: 3,
	}}
	svc := NewService(repo, cache, queue, extractor)

	items := []Item{{URL: "https://example.com/page", Type: "asteroid", ExtractContent: true}}
	err := svc.ProcessImportTask(ctx, userID, uuid.New().String(), items)
	require.NoError(t, err)
	require.Len(t, repo.notes, 1)

	var saved *note.Note
	for _, n := range repo.notes {
		saved = n
	}
	meta := saved.Metadata().Value()
	require.Equal(t, "rule", meta["title_source"])
	require.Equal(t, []string{"Page Title", "Page Title - Site"}, meta["title_candidates"])

	links, ok := meta["related_links"].([]map[string]string)
	require.True(t, ok)
	require.Len(t, links, 1)
	require.Equal(t, "https://docs.example.com", links[0]["url"])

	trunc, ok := meta["import_truncated"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, 3, trunc["sections_dropped"])

	require.Equal(t, "Page Title", saved.Title().String())
	require.Contains(t, saved.Content().String(), "## [Page Title](https://example.com/page)")
	require.Contains(t, saved.Content().String(), "extracted body")
}

func TestPreview_ExtractionErrorKeepsDeduplicationState(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	extractor := &fakeExtractor{err: errors.New("HTTP 404")}
	svc := NewService(repo, cachetest.NewFakeCacheClient(), nil, extractor)

	title, _ := note.NewTitle("Existing")
	content, _ := note.NewContent("content")
	meta, _ := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com/duplicate"})
	existing := note.NewNoteWithCreator(title, content, note.MustType("asteroid"), meta, userID)
	require.NoError(t, repo.Save(ctx, existing))

	preview, err := svc.Preview(ctx, userID, []Item{
		{Title: "New", URL: "https://example.com/new", Type: "asteroid", ExtractContent: true},
		{Title: "Duplicate", URL: "https://example.com/duplicate", Type: "asteroid", ExtractContent: true},
	})
	require.NoError(t, err)
	require.Len(t, preview, 2)

	require.Equal(t, "HTTP 404", preview[0].Error)
	require.True(t, preview[0].IsNew)
	require.Empty(t, preview[0].ExistingNoteID)

	require.Equal(t, "HTTP 404", preview[1].Error)
	require.False(t, preview[1].IsNew)
	require.Equal(t, existing.ID().String(), preview[1].ExistingNoteID)
}

func TestPreview_ExtractionFields(t *testing.T) {
	ctx := context.Background()
	repo := newFakeNoteRepo()
	extractor := &fakeExtractor{page: &ExtractedPage{
		Title:           "P",
		Text:            "body",
		TitleCandidates: []string{"P", "Q"},
		TitleSource:     "rule",
		Outline:         []OutlineEntry{{Level: 2, Text: "P"}},
		NoiseDropped:    2,
	}}
	svc := NewService(repo, cachetest.NewFakeCacheClient(), nil, extractor)

	preview, err := svc.Preview(ctx, uuid.New(), []Item{
		{URL: "https://example.com/a", Type: "asteroid", ExtractContent: true},
	})
	require.NoError(t, err)
	require.Len(t, preview, 1)
	pi := preview[0]
	require.Equal(t, "P", pi.Title)
	require.Equal(t, []string{"P", "Q"}, pi.TitleCandidates)
	require.Equal(t, "rule", pi.TitleSource)
	require.Equal(t, []OutlineEntry{{Level: 2, Text: "P"}}, pi.Outline)
	require.Equal(t, 2, pi.NoiseDropped)
	require.Empty(t, pi.Error)
}

func TestProcessImportTask_AUTHWALL2_ShortImportsNeedReviewAndSkipEmbedding(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeNoteRepo()
	cache := cachetest.NewFakeCacheClient()
	queue := &fakeTaskQueue{}
	svc := NewService(repo, cache, queue, nil)

	items := []Item{
		{Title: "Short", URL: "https://example.com/short", Text: "short captured body", Type: "asteroid"},
		{Title: "Substantial", URL: "https://example.com/full", Text: strings.Repeat("content ", 40), Type: "asteroid"},
	}
	taskID := uuid.New().String()
	require.NoError(t, svc.ProcessImportTask(ctx, userID, taskID, items))

	status, err := svc.GetTaskStatus(ctx, taskID)
	require.NoError(t, err)
	require.Equal(t, 1, status.Progress.NeedsReview)
	require.Len(t, status.Notes, 2)

	byTitle := make(map[string]*note.Note)
	for _, n := range repo.notes {
		byTitle[n.Title().String()] = n
	}
	short := byTitle["Short"]
	require.NotNil(t, short)
	require.True(t, short.IsImported())
	require.Equal(t, note.ContentStatusNeedsReview, short.ContentStatus())
	require.Equal(t, note.ContentStatusNone, byTitle["Substantial"].ContentStatus())

	var shortRef, fullRef *TaskStatusNote
	for i := range status.Notes {
		if status.Notes[i].ID == short.ID().String() {
			shortRef = &status.Notes[i]
		}
		if status.Notes[i].ID == byTitle["Substantial"].ID().String() {
			fullRef = &status.Notes[i]
		}
	}
	require.NotNil(t, shortRef)
	require.Equal(t, "needs_review", shortRef.ContentStatus)
	require.Equal(t, "thin-body", shortRef.Reason)
	require.NotNil(t, fullRef)
	require.Empty(t, fullRef.ContentStatus)

	require.Len(t, queue.computeCalls, 1, "only the substantial import may enter embedding")
	require.Equal(t, byTitle["Substantial"].ID().String(), queue.computeCalls[0])
}
