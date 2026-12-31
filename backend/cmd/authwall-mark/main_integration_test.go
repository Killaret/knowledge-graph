//go:build integration

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"

	"knowledge-graph/internal/infrastructure/db/postgres"
	"knowledge-graph/internal/testutil"
)

func TestAuthwallMarkIntegration_ReclassifiesThinAndPurgesEmbeddings(t *testing.T) {
	db, cleanup := testutil.SetupTestVectorDB(t)
	defer cleanup()
	require.NoError(t, db.AutoMigrate(&postgres.NoteModel{}, &postgres.NoteEmbeddingModel{}, &postgres.LinkModel{}))

	insertNote := func(title, content, sourceURL string, imported bool, status *string) uuid.UUID {
		id := uuid.New()
		metadata := []byte(`{}`)
		if sourceURL != "" {
			metadata = []byte(fmt.Sprintf(`{"source_url":%q}`, sourceURL))
		}
		require.NoError(t, db.Create(&postgres.NoteModel{
			ID:            id,
			Title:         title,
			Content:       content,
			Type:          "asteroid",
			Metadata:      datatypes.JSON(metadata),
			IsImported:    imported,
			ContentStatus: status,
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
		}).Error)
		return id
	}
	embedding := func(noteID uuid.UUID) {
		require.NoError(t, db.Create(&postgres.NoteEmbeddingModel{
			NoteID:    noteID,
			Embedding: pgvector.NewVector(make([]float32, 384)),
			ModelName: "test-model",
			UpdatedAt: time.Now(),
		}).Error)
	}
	statusPtr := func(s string) *string { return &s }
	unavailable := statusPtr("unavailable")

	thinIDs := make([]uuid.UUID, 0, 32)
	for i := 0; i < 32; i++ {
		id := insertNote(
			fmt.Sprintf("thin-%02d", i),
			fmt.Sprintf("## [thin-%02d](https://example.com/%02d)\n\nshort useful capture", i, i),
			fmt.Sprintf("https://example.com/%02d", i), true, unavailable)
		thinIDs = append(thinIDs, id)
		embedding(id)
	}
	emptyIDs := make([]uuid.UUID, 0, 11)
	for i := 0; i < 11; i++ {
		id := insertNote(fmt.Sprintf("empty-%02d", i), fmt.Sprintf("## [empty-%02d](https://example.com/e%02d)", i, i), fmt.Sprintf("https://example.com/e%02d", i), true, unavailable)
		emptyIDs = append(emptyIDs, id)
		embedding(id)
	}
	annotationIDs := make([]uuid.UUID, 0, 8)
	for i := 0; i < 8; i++ {
		id := insertNote(fmt.Sprintf("annotated-%02d", i), fmt.Sprintf("## [annotated-%02d](https://example.com/a%02d)\n\nСтраница за авторизацией.", i, i), fmt.Sprintf("https://example.com/a%02d", i), true, unavailable)
		annotationIDs = append(annotationIDs, id)
		embedding(id)
	}
	manualShort := insertNote("manual-short", "short manual note", "https://example.com/manual", false, nil)
	substantial := insertNote("substantial-import", "## [full](https://example.com/full)\n\n"+string(make([]byte, 0)), "https://example.com/full", true, nil)
	// Replace the zero-length fixture body with substantial text without string-format cleverness.
	require.NoError(t, db.Exec("UPDATE notes SET content = ? WHERE id = ?", "## [full](https://example.com/full)\n\n"+repeatASCII('x', 250), substantial).Error)
	embedding(manualShort)
	embedding(substantial)

	// A manual link touching a reclassified note must survive unchanged.
	require.NoError(t, db.Create(&postgres.LinkModel{
		ID:           uuid.New(),
		SourceNoteID: thinIDs[0],
		TargetNoteID: manualShort,
		LinkType:     "related",
		Weight:       0.75,
		Metadata:     datatypes.JSON([]byte(`{"keep":true}`)),
		SourceType:   "user",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}).Error)

	raw, err := loadMarkNotes(context.Background(), db)
	require.NoError(t, err)
	plan := buildMarkPlan(raw)
	require.Len(t, plan.needsReviewIDs, 32, "legacy thin rows move from unavailable to needs_review")
	require.Len(t, plan.unavailableIDs, 19, "11 empty + 8 annotated stay unavailable")
	require.Equal(t, int64(32+19+2), int64(plan.report.TotalNotes))

	statusRows, embeddingRows, err := applyMarkPlan(context.Background(), db, plan)
	require.NoError(t, err)
	require.Equal(t, int64(51), statusRows)
	require.Equal(t, int64(51), embeddingRows, "embeddings of both excluded states are purged")

	countWhere := func(query string, args ...interface{}) int64 {
		var count int64
		require.NoError(t, db.Raw(query, args...).Scan(&count).Error)
		return count
	}
	require.Equal(t, int64(32), countWhere("SELECT count(*) FROM notes WHERE content_status = 'needs_review'"))
	require.Equal(t, int64(19), countWhere("SELECT count(*) FROM notes WHERE content_status = 'unavailable'"))
	require.Equal(t, int64(0), countWhere("SELECT count(*) FROM note_embeddings WHERE note_id IN (SELECT id FROM notes WHERE content_status IS NOT NULL)"))
	require.Equal(t, int64(2), countWhere("SELECT count(*) FROM note_embeddings"), "manual/substantial embeddings remain")
	require.Equal(t, int64(1), countWhere("SELECT count(*) FROM links WHERE source_type = 'user' AND weight = 0.75 AND metadata->>'keep' = 'true'"))

	var content, metadata string
	require.NoError(t, db.Raw("SELECT content, metadata::text FROM notes WHERE id = ?", thinIDs[0]).Row().Scan(&content, &metadata))
	require.Contains(t, content, "short useful capture")
	require.Contains(t, metadata, "source_url")
}

func repeatASCII(b byte, n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return string(out)
}
