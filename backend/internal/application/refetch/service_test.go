package refetch

import (
	"context"
	"errors"
	"strings"
	"testing"

	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/domain/note"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeExtractor struct {
	page *importer.ExtractedPage
	err  error
}

func (f *fakeExtractor) Extract(context.Context, string) (*importer.ExtractedPage, error) {
	return f.page, f.err
}

type fakeRepo struct {
	saved *note.Note
	err   error
}

func (f *fakeRepo) Save(_ context.Context, n *note.Note) error {
	if f.err != nil {
		return f.err
	}
	f.saved = n
	return nil
}

func newSourceNote(t *testing.T, title, content, sourceURL string) *note.Note {
	t.Helper()
	titleVO, err := note.NewTitle(title)
	require.NoError(t, err)
	contentVO, err := note.NewContent(content)
	require.NoError(t, err)
	meta, err := note.NewMetadata(map[string]interface{}{"source_url": sourceURL})
	require.NoError(t, err)
	return note.NewNote(titleVO, contentVO, note.Default(), meta)
}

func TestPreviewUsesFirstTitleCandidateAndDoesNotMutate(t *testing.T) {
	n := newSourceNote(t, "Old", "old body", "https://example.com/a")
	svc := NewService(&fakeExtractor{page: &importer.ExtractedPage{
		Title:           "Fallback",
		Text:            "new body",
		TitleCandidates: []string{"Candidate", "Other"},
		TitleSource:     "rule",
		NoiseDropped:    3,
	}})

	preview, err := svc.Preview(context.Background(), n)
	require.NoError(t, err)
	assert.Equal(t, "Candidate", preview.SuggestedTitle)
	assert.True(t, strings.HasPrefix(preview.Content, "## [Candidate](https://example.com/a)\n\n"))
	assert.Contains(t, preview.Content, "new body")
	assert.Equal(t, len([]rune("new body")), preview.ExtractedRunes)
	assert.Equal(t, "Old", n.Title().String())
	assert.Equal(t, "old body", n.Content().String())
}

func TestPreviewNoSourceURL(t *testing.T) {
	n := newSourceNote(t, "Old", "old body", "")
	svc := NewService(&fakeExtractor{})
	_, err := svc.Preview(context.Background(), n)
	require.ErrorIs(t, err, ErrNoSourceURL)
}

func TestPreviewInvalidExtraction(t *testing.T) {
	n := newSourceNote(t, "Old", "old body", "https://example.com/a")
	svc := NewService(&fakeExtractor{page: &importer.ExtractedPage{Title: "", Text: "body"}})
	_, err := svc.Preview(context.Background(), n)
	require.ErrorIs(t, err, ErrInvalidResult)
}

func TestApplyStoresExactPreviousVersionBeforeSave(t *testing.T) {
	n := newSourceNote(t, "Old", "old body", "https://example.com/a")
	svc := NewService(&fakeExtractor{page: &importer.ExtractedPage{
		Title:           "New",
		Text:            "new body",
		TitleCandidates: []string{"New"},
	}})
	repo := &fakeRepo{}

	result, err := svc.Apply(context.Background(), repo, n, "")
	require.NoError(t, err)
	require.NotNil(t, repo.saved)
	assert.True(t, result.Restorable)
	assert.Equal(t, "New", n.Title().String())
	assert.Contains(t, n.Content().String(), "new body")
	previous, ok := n.Metadata().Value()["previous_content"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "Old", previous["title"])
	assert.Equal(t, "old body", previous["content"])
	assert.NotEmpty(t, previous["saved_at"])
}

func TestApplyPropagatesFetchAndSaveErrors(t *testing.T) {
	n := newSourceNote(t, "Old", "old body", "https://example.com/a")
	svc := NewService(&fakeExtractor{err: errors.New("boom")})
	_, err := svc.Apply(context.Background(), &fakeRepo{}, n, "")
	require.ErrorIs(t, err, ErrFetchFailed)

	svc = NewService(&fakeExtractor{page: &importer.ExtractedPage{Title: "New", Text: "new body"}})
	_, err = svc.Apply(context.Background(), &fakeRepo{err: errors.New("db down")}, n, "")
	require.ErrorContains(t, err, "db down")
}
