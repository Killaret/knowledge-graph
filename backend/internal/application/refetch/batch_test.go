package refetch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/domain/note"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mapNoteReader struct {
	notes map[uuid.UUID]*note.Note
	err   error
}

func (m *mapNoteReader) FindByID(_ context.Context, id uuid.UUID) (*note.Note, error) {
	if m.err != nil {
		return nil, m.err
	}
	n, ok := m.notes[id]
	if !ok {
		return nil, fmt.Errorf("note not found")
	}
	return n, nil
}

type sequenceExtractor struct {
	pages []*importer.ExtractedPage
	calls int
}

func (s *sequenceExtractor) Extract(context.Context, string) (*importer.ExtractedPage, error) {
	if len(s.pages) == 0 {
		return nil, errors.New("no page configured")
	}
	idx := s.calls
	if idx >= len(s.pages) {
		idx = len(s.pages) - 1
	}
	s.calls++
	return s.pages[idx], nil
}

type fakeValidator struct {
	err   error
	calls int
}

func (f *fakeValidator) Validate(context.Context, string, string) error {
	f.calls++
	return f.err
}

func longBody(seed string) string {
	return seed + " " + strings.Repeat("содержательный текст статьи. ", 12)
}

func batchNote(t *testing.T, id uuid.UUID, title, content, sourceURL string) *note.Note {
	t.Helper()
	titleVO, err := note.NewTitle(title)
	require.NoError(t, err)
	contentVO, err := note.NewContent(content)
	require.NoError(t, err)
	meta, err := note.NewMetadata(map[string]interface{}{"source_url": sourceURL})
	require.NoError(t, err)
	return note.NewNote(titleVO, contentVO, note.Default(), meta, note.WithID(id))
}

func TestParseInventorySectionIDsOnlyNamedSection(t *testing.T) {
	a := uuid.New()
	b := uuid.New()
	c := uuid.New()
	inventory := "# Inventory\n\n## Пропуски по группам\n| x | " + a.String() + " |\n\n## Кандидаты только на preview (2)\n| one | " + b.String() + " |\n| two | " + c.String() + " |\n\n## Next\n| no | " + uuid.NewString() + " |\n"
	ids, err := ParseInventorySectionIDs(inventory, "Кандидаты только на preview")
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{b, c}, ids)
}

func TestParsePlainIDsRejectsBadLine(t *testing.T) {
	_, err := ParsePlainIDs(uuid.NewString() + "\nnot-a-uuid\n")
	require.ErrorContains(t, err, "line 2")
}

func TestPreviewReadyRowBindsHashesAndRunsNLPValidation(t *testing.T) {
	id := uuid.New()
	n := batchNote(t, id, "Old", "old body", "https://example.com/a")
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "New", Text: longBody("new")}}}
	validator := &fakeValidator{}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), validator)

	item := runner.PreviewOne(context.Background(), id)
	require.Equal(t, StatusReady, item.Status, item.Error)
	assert.Equal(t, "Old", item.CurrentTitle)
	assert.Equal(t, "New", item.ProposedTitle)
	assert.Equal(t, VersionHash("Old", "old body"), item.CurrentHash)
	assert.Equal(t, VersionHash(item.ProposedTitle, item.ProposedContent), item.ProposedHash)
	assert.NotEmpty(t, item.ProposedContent)
	assert.Equal(t, 1, validator.calls)
	assert.NotContains(t, item.ProposedContent, "\x00")
}

func TestPreviewUnchangedDoesNotNeedNLPValidation(t *testing.T) {
	id := uuid.New()
	url := "https://example.com/a"
	body := longBody("same")
	content := importer.BuildContent("Same", url, body)
	n := batchNote(t, id, "Same", content, url)
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "Same", Text: body}}}
	validator := &fakeValidator{}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), validator)

	item := runner.PreviewOne(context.Background(), id)
	assert.Equal(t, StatusUnchanged, item.Status)
	assert.Equal(t, 0, validator.calls)
}

func TestPreviewExtractionGuards(t *testing.T) {
	tests := []struct {
		name string
		page *importer.ExtractedPage
		want BatchStatus
	}{
		{"empty", &importer.ExtractedPage{Title: "New", Text: ""}, StatusEmptyExtraction},
		{"stub", &importer.ExtractedPage{Title: "New", Text: "too short"}, StatusStubExtraction},
		{"authwall", &importer.ExtractedPage{Title: "Sign in", Text: "Sign in with your password to continue"}, StatusAuthwallSuspected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			n := batchNote(t, id, "Old", "old body", "https://example.com/a")
			runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(&sequenceExtractor{pages: []*importer.ExtractedPage{tt.page}}), nil)
			item := runner.PreviewOne(context.Background(), id)
			assert.Equal(t, tt.want, item.Status, item.Reason)
		})
	}
}

func TestPreviewNLPFailureIsExplicitSkip(t *testing.T) {
	id := uuid.New()
	n := batchNote(t, id, "Old", "old body", "https://example.com/a")
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "New", Text: longBody("new")}}}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), &fakeValidator{err: errors.New("nlp service returned 422: {\"detail\":[{\"type\":\"string_too_long\",\"input\":\"private full body\"}]}")})
	item := runner.PreviewOne(context.Background(), id)
	assert.Equal(t, StatusNLPValidationFailed, item.Status)
	assert.Equal(t, "failed", item.NLPValidation)
	assert.Contains(t, item.Error, "422")
	assert.Contains(t, item.Error, "string_too_long")
	assert.NotContains(t, item.Error, "private full body")
}

func TestManifestHashChangesWithReviewedVersion(t *testing.T) {
	id := uuid.New()
	base := BatchItem{NoteID: id.String(), Status: StatusReady, CurrentHash: "a", ProposedHash: "b", SourceURL: "https://example.com"}
	changed := base
	changed.ProposedHash = "c"
	assert.NotEqual(t, ManifestHash([]BatchItem{base}), ManifestHash([]BatchItem{changed}))
}

func TestManifestHashBindsDangerousURLCharacters(t *testing.T) {
	id := uuid.New()
	base := BatchItem{NoteID: id.String(), Status: StatusReady, CurrentHash: "a", ProposedHash: "b", SourceURL: "https://example.com/legit"}
	changed := base
	changed.SourceURL = "https://example.com/legit\ninjected-row"
	assert.NotEqual(t, ManifestHash([]BatchItem{base}), ManifestHash([]BatchItem{changed}))
}

func TestApplyBaselineMismatchDoesNotFetchOrSave(t *testing.T) {
	id := uuid.New()
	n := batchNote(t, id, "Edited", "owner edit", "https://example.com/a")
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "New", Text: longBody("new")}}}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), nil)
	item := BatchItem{NoteID: id.String(), Status: StatusReady, CurrentHash: VersionHash("Old", "old body"), ProposedHash: "reviewed"}
	repo := &fakeRepo{}

	out := runner.ApplyOne(context.Background(), repo, item)
	assert.Equal(t, StatusBaselineMismatch, out.Status)
	assert.Equal(t, 0, extractor.calls)
	assert.Nil(t, repo.saved)
	assert.Equal(t, "owner edit", n.Content().String())
}

func TestApplyRefusesToOverwriteExistingRestorePoint(t *testing.T) {
	id := uuid.New()
	n := batchNote(t, id, "Old", "old body", "https://example.com/a")
	meta := n.Metadata().Value()
	meta["previous_content"] = map[string]interface{}{"title": "older", "content": "older body"}
	newMeta, err := note.NewMetadata(meta)
	require.NoError(t, err)
	require.NoError(t, n.UpdateMetadata(newMeta))
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "New", Text: longBody("new")}}}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), nil)
	item := BatchItem{NoteID: id.String(), Status: StatusReady, CurrentHash: VersionHash("Old", "old body"), ProposedHash: "reviewed"}

	out := runner.ApplyOne(context.Background(), &fakeRepo{}, item)
	assert.Equal(t, StatusPreviousContentExists, out.Status)
	assert.Equal(t, 0, extractor.calls)
}

func TestApplySourceChangedDoesNotSave(t *testing.T) {
	id := uuid.New()
	url := "https://example.com/a"
	n := batchNote(t, id, "Old", "old body", url)
	pages := []*importer.ExtractedPage{
		{Title: "New", Text: longBody("reviewed")},
		{Title: "New", Text: longBody("changed")},
	}
	extractor := &sequenceExtractor{pages: pages}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), nil)
	preview := runner.PreviewOne(context.Background(), id)
	require.Equal(t, StatusReady, preview.Status)
	repo := &fakeRepo{}

	out := runner.ApplyOne(context.Background(), repo, preview)
	assert.Equal(t, StatusSourceChanged, out.Status)
	assert.Nil(t, repo.saved)
	assert.Equal(t, "old body", n.Content().String())
	assert.NotContains(t, n.Metadata().Value(), "previous_content")
}

func TestApplySuccessWritesExactReviewedVersionAndRestorePoint(t *testing.T) {
	id := uuid.New()
	url := "https://example.com/a"
	n := batchNote(t, id, "Old", "old body", url)
	extractor := &sequenceExtractor{pages: []*importer.ExtractedPage{{Title: "New", Text: longBody("reviewed")}}}
	runner := NewBatchRunner(&mapNoteReader{notes: map[uuid.UUID]*note.Note{id: n}}, NewService(extractor), nil)
	preview := runner.PreviewOne(context.Background(), id)
	require.Equal(t, StatusReady, preview.Status)
	repo := &fakeRepo{}

	out := runner.ApplyOne(context.Background(), repo, preview)
	require.Equal(t, StatusApplied, out.Status, out.Error)
	require.NotNil(t, repo.saved)
	assert.Equal(t, preview.ProposedHash, VersionHash(n.Title().String(), n.Content().String()))
	previous, ok := n.Metadata().Value()["previous_content"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "Old", previous["title"])
	assert.Equal(t, "old body", previous["content"])
}
