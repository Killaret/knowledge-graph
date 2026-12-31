package postgres

import (
	"context"
	"fmt"
	"time"

	apprec "knowledge-graph/internal/application/recommendation"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/pgvector/pgvector-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EmbeddingRepository struct {
	db        *gorm.DB
	modelName string
}

// excludedContentStatusValues is the single SQL vocabulary of statuses whose
// content must not feed embeddings or gamma. COALESCE keeps NULL (normal
// notes) inside the candidate set while both unavailable and needs_review
// stay outside even when a stale embedding row exists.
const excludedContentStatusValues = "'unavailable', 'needs_review'"

func contentStatusExclusionSQL(alias string) string {
	return "COALESCE(" + alias + ".content_status, '') NOT IN (" + excludedContentStatusValues + ")"
}

// NewEmbeddingRepository creates an embedding repository for a specific model.
// All reads and writes use modelName to avoid mixing vectors from different
// embedding spaces.
func NewEmbeddingRepository(db *gorm.DB, modelName string) *EmbeddingRepository {
	if modelName == "" {
		modelName = "paraphrase-multilingual-MiniLM-L12-v2"
	}
	return &EmbeddingRepository{db: db, modelName: modelName}
}

// Upsert creates or updates an embedding for a note.
// The current model name is written explicitly because the column has no default.
func (r *EmbeddingRepository) Upsert(ctx context.Context, noteID uuid.UUID, embedding pgvector.Vector) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "note_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"embedding", "model_name", "updated_at"}),
	}).Create(&NoteEmbeddingModel{
		NoteID:    noteID,
		Embedding: embedding,
		ModelName: r.modelName,
		UpdatedAt: time.Now(),
	}).Error
}

// Delete removes an embedding for a note
func (r *EmbeddingRepository) Delete(ctx context.Context, noteID uuid.UUID) error {
	return r.db.WithContext(ctx).Where("note_id = ?", noteID).Delete(&NoteEmbeddingModel{}).Error
}

// FindSimilarNotes returns up to limit notes that are semantically similar to the given note.
// Only vectors produced by the same model are compared to avoid mixing incompatible spaces.
func (r *EmbeddingRepository) FindSimilarNotes(ctx context.Context, noteID uuid.UUID, limit int) ([]apprec.SimilarNote, error) {
	var results []apprec.SimilarNote

	query := fmt.Sprintf(`
        SELECT e2.note_id, GREATEST(0.0, LEAST(1.0, 1 - (e1.embedding <=> e2.embedding))) as score
        FROM note_embeddings e1
        JOIN notes n1 ON n1.id = e1.note_id
            AND %s
        JOIN note_embeddings e2 ON e1.note_id != e2.note_id AND e1.model_name = e2.model_name
        JOIN notes n2 ON n2.id = e2.note_id AND n2.deleted_at IS NULL
            AND n1.creator_id IS NOT DISTINCT FROM n2.creator_id
            AND %s
        WHERE e1.note_id = ? AND e1.model_name = ? AND e2.model_name = ?
        ORDER BY score DESC
        LIMIT ?
    `, contentStatusExclusionSQL("n1"), contentStatusExclusionSQL("n2"))
	err := r.db.WithContext(ctx).Raw(query, noteID, r.modelName, r.modelName, limit).Scan(&results).Error

	if err != nil {
		return nil, err
	}
	return results, nil
}

// BatchSimilarNote represents a similar note in a batch query
type BatchSimilarNote struct {
	SourceID uuid.UUID `gorm:"column:source_id"`
	NoteID   uuid.UUID `gorm:"column:note_id"`
	Score    float64   `gorm:"column:score"`
}

// FindSimilarNotesBatch returns similar notes for multiple note IDs (batch query).
// Only vectors produced by the same model are compared.
func (r *EmbeddingRepository) FindSimilarNotesBatch(ctx context.Context, noteIDs []uuid.UUID, limit int) (map[uuid.UUID][]apprec.SimilarNote, error) {
	if len(noteIDs) == 0 {
		return make(map[uuid.UUID][]apprec.SimilarNote), nil
	}

	var results []BatchSimilarNote

	// pq.Array lets pgx bind a PostgreSQL array to the ANY(?) operator.
	// A raw []uuid.UUID slice is expanded by GORM into multiple placeholders,
	// which produces a syntax error inside ANY(...).
	idStrings := make([]string, len(noteIDs))
	for i, id := range noteIDs {
		idStrings[i] = id.String()
	}

	// row_number() picks the `limit` nearest neighbours per source in SQL;
	// e2.note_id is only a tiebreaker for determinism. The previous form
	// ordered by (e1.note_id, e2.note_id) — i.e. smallest UUIDs, not
	// nearest neighbours — and let Go discard the rest of the N² rows.
	query := fmt.Sprintf(`
        SELECT source_id, note_id, score FROM (
            SELECT e1.note_id AS source_id,
                   e2.note_id,
                   GREATEST(0.0, LEAST(1.0, 1 - (e1.embedding <=> e2.embedding))) AS score,
                   row_number() OVER (PARTITION BY e1.note_id
                                      ORDER BY e1.embedding <=> e2.embedding, e2.note_id) AS rn
            FROM note_embeddings e1
            JOIN notes n1 ON n1.id = e1.note_id
                AND %s
            JOIN note_embeddings e2 ON e1.note_id != e2.note_id AND e1.model_name = e2.model_name
            JOIN notes n2 ON n2.id = e2.note_id AND n2.deleted_at IS NULL
                AND n1.creator_id IS NOT DISTINCT FROM n2.creator_id
                AND %s
            WHERE e1.note_id = ANY(?) AND e1.model_name = ? AND e2.model_name = ?
        ) t
        WHERE rn <= ?
        ORDER BY source_id, rn
    `, contentStatusExclusionSQL("n1"), contentStatusExclusionSQL("n2"))
	err := r.db.WithContext(ctx).Raw(query, pq.Array(idStrings), r.modelName, r.modelName, limit).Scan(&results).Error

	if err != nil {
		return nil, err
	}

	// Group results by source_id; SQL already returns at most `limit` rows per source
	grouped := make(map[uuid.UUID][]apprec.SimilarNote)
	for _, res := range results {
		grouped[res.SourceID] = append(grouped[res.SourceID], apprec.SimilarNote{
			NoteID: res.NoteID,
			Score:  res.Score,
		})
	}

	return grouped, nil
}

// AUTHWALL-2: every query in this repository excludes both direct-unavailable
// and needs-review notes through the same status list. Uniformity is deliberate:
// the gamma invariant «a flagged note has no new automatic links» must hold even
// while a stale embedding row still exists (legacy data, a purge task not yet
// processed), and the neighbour side of pair formation is not constrained to the
// regeneration corpus. In steady state the predicate changes nothing because
// flagged notes carry no embedding rows at all — the worker neither computes nor
// keeps them — so semantic fallback and graph neighbour loading see exactly the
// gamma-consistent picture.

// FindNoteIDsMissingModel returns note IDs that do not have an embedding for the
// current model. A note with an embedding from a different model is included,
// because the PK is `note_id` and a single note only stores one vector at a time.
// FindNoteIDsWithModel returns IDs of non-deleted notes that already have an
// embedding for the current model — the candidate set for gamma-link
// (re)generation.
func (r *EmbeddingRepository) FindNoteIDsWithModel(ctx context.Context) ([]uuid.UUID, error) {
	var noteIDs []string

	query := fmt.Sprintf(`
        SELECT n.id
        FROM notes n
        JOIN note_embeddings e ON n.id = e.note_id AND e.model_name = ?
        WHERE n.deleted_at IS NULL
          AND %s
    `, contentStatusExclusionSQL("n"))
	err := r.db.WithContext(ctx).Raw(query, r.modelName).Scan(&noteIDs).Error

	if err != nil {
		return nil, err
	}

	parsed := make([]uuid.UUID, 0, len(noteIDs))
	for _, id := range noteIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		parsed = append(parsed, uid)
	}
	return parsed, nil
}

func (r *EmbeddingRepository) FindNoteIDsMissingModel(ctx context.Context) ([]uuid.UUID, error) {
	var noteIDs []string

	query := fmt.Sprintf(`
        SELECT n.id
        FROM notes n
        LEFT JOIN note_embeddings e ON n.id = e.note_id AND e.model_name = ?
        WHERE e.note_id IS NULL
          AND n.deleted_at IS NULL
          AND %s
    `, contentStatusExclusionSQL("n"))
	err := r.db.WithContext(ctx).Raw(query, r.modelName).Scan(&noteIDs).Error

	if err != nil {
		return nil, err
	}

	parsed := make([]uuid.UUID, 0, len(noteIDs))
	for _, id := range noteIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, uid)
	}

	return parsed, nil
}
