package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"knowledge-graph/internal/domain/note"
)

func TestNoteProvenance_GormRoundTrip(t *testing.T) {
	title, err := note.NewTitle("Imported")
	require.NoError(t, err)
	content, err := note.NewContent("short")
	require.NoError(t, err)
	metadata, err := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com"})
	require.NoError(t, err)

	n := note.NewNote(title, content, note.MustType("asteroid"), metadata,
		note.WithIsImported(true), note.WithContentStatus(note.ContentStatusNeedsReview))
	model, err := toGormNote(n)
	require.NoError(t, err)
	require.True(t, model.IsImported)
	require.NotNil(t, model.ContentStatus)
	require.Equal(t, "needs_review", *model.ContentStatus)

	back, err := toDomainNote(&model)
	require.NoError(t, err)
	require.True(t, back.IsImported())
	require.Equal(t, note.ContentStatusNeedsReview, back.ContentStatus())
}

func TestNoteProvenance_ManualDefaultRoundTrip(t *testing.T) {
	title, err := note.NewTitle("Manual")
	require.NoError(t, err)
	content, err := note.NewContent("short")
	require.NoError(t, err)
	metadata, err := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com"})
	require.NoError(t, err)

	n := note.NewNote(title, content, note.MustType("star"), metadata)
	model, err := toGormNote(n)
	require.NoError(t, err)
	require.False(t, model.IsImported)
	require.Nil(t, model.ContentStatus)

	back, err := toDomainNote(&model)
	require.NoError(t, err)
	require.False(t, back.IsImported())
	require.Equal(t, note.ContentStatusNone, back.ContentStatus())
}
