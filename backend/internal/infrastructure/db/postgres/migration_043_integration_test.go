//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Migration043 — AUTHWALL-2 provenance. The test starts from the real 042
// state rather than trusting AutoMigrate: runtime GORM models already know
// the new columns, so simply applying the migration over them would test
// nothing. We explicitly roll the schema back to the pre-043 shape, execute
// 042 and then 043 from disk, and verify backfill, vocabulary and rollback.
func TestMigration043_ImportProvenanceBackfillAndVocabulary(t *testing.T) {
	db, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	require.NoError(t, db.AutoMigrate(&UserModel{}, &NoteModel{}))
	resetNotesSchemaToPre043(t, db)
	execMigrationFile(t, db, "042_notes_content_status.up.sql")

	manualURL := insert043Note(t, db, "manual with url", "short but user-written", `{"source_url":"https://example.com/manual"}`, nil)
	manualPlain := insert043Note(t, db, "manual plain", "short", `{}`, nil)
	legacyImport := insert043Note(t, db, "legacy import", "## [Example](https://example.com/import)\n\nshort", `{}`, nil)
	legacyUnavailable := insert043Note(t, db, "legacy unavailable", "## [Login](https://example.com/login)\n\n", `{}`, strptr043("unavailable"))
	lookalike := insert043Note(t, db, "lookalike", "## not a canonical import link", `{}`, nil)

	execMigrationFile(t, db, "043_notes_import_provenance.up.sql")

	assertImported043(t, db, manualURL, true, "metadata.source_url is the one-time legacy provenance signal")
	assertImported043(t, db, manualPlain, false, "a genuinely manual note must not become imported by shape alone")
	assertImported043(t, db, legacyImport, true, "canonical import heading is the one-time legacy provenance signal")
	assertImported043(t, db, legacyUnavailable, true)
	assertImported043(t, db, lookalike, false)

	status := insert043Note(t, db, "reviewable import", "## [Review](https://example.com/review)\n\nshort", `{}`, strptr043("needs_review"))
	assertImported043(t, db, status, false, "post-migration inserts keep the manual default unless an import path sets provenance explicitly")

	var constraintError error
	constraintError = db.Exec(
		"INSERT INTO notes (id, title, content, metadata, content_status, created_at, updated_at) VALUES (?, ?, ?, '{}'::jsonb, ?, now(), now())",
		uuid.New(), "bad status", "content", "invented-status",
	).Error
	require.Error(t, constraintError, "the migrated CHECK must reject values outside the vocabulary")
	require.Contains(t, constraintError.Error(), "notes_content_status_check")
}

func TestMigration043_RepositoryRoundTripAndDownMigration(t *testing.T) {
	db, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	require.NoError(t, db.AutoMigrate(&UserModel{}, &NoteModel{}))
	resetNotesSchemaToPre043(t, db)
	execMigrationFile(t, db, "042_notes_content_status.up.sql")
	execMigrationFile(t, db, "043_notes_import_provenance.up.sql")

	repo := NewNoteRepository(db, nil)
	ctx := context.Background()
	title, _ := note.NewTitle("roundtrip import")
	content, _ := note.NewContent("## [Roundtrip](https://example.com)\n\nshort")
	metadata, _ := note.NewMetadata(map[string]interface{}{"source_url": "https://example.com"})
	n := note.NewNote(title, content, note.MustType("star"), metadata,
		note.WithIsImported(true), note.WithContentStatus(note.ContentStatusNeedsReview))
	require.NoError(t, repo.Save(ctx, n))

	loaded, err := repo.FindByID(ctx, n.ID())
	require.NoError(t, err)
	require.NotNil(t, loaded)
	require.True(t, loaded.IsImported())
	require.Equal(t, note.ContentStatusNeedsReview, loaded.ContentStatus())

	execMigrationFile(t, db, "043_notes_import_provenance.down.sql")

	var hasColumn bool
	require.NoError(t, db.Raw(
		"SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='notes' AND column_name='is_imported')",
	).Scan(&hasColumn).Error)
	require.False(t, hasColumn, "down migration must remove the provenance column")

	var contentStatus sql.NullString
	require.NoError(t, db.Raw("SELECT content_status FROM notes WHERE id = ?", n.ID()).Scan(&contentStatus).Error)
	require.False(t, contentStatus.Valid, "down migration must clear needs_review before restoring the 042 vocabulary")
}

func resetNotesSchemaToPre043(t *testing.T, db *gorm.DB) {
	t.Helper()
	// AutoMigrate reflects the post-043 model. Dropping these columns makes the
	// fixture start from the schema migration 042 really saw; ADD COLUMN in the
	// migration files is then on the execution path.
	require.NoError(t, db.Exec("ALTER TABLE notes DROP COLUMN IF EXISTS is_imported").Error)
	require.NoError(t, db.Exec("ALTER TABLE notes DROP CONSTRAINT IF EXISTS notes_content_status_check").Error)
	require.NoError(t, db.Exec("ALTER TABLE notes DROP COLUMN IF EXISTS content_status").Error)
}

func execMigrationFile(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", name))
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(sqlBytes)).Error)
}

func insert043Note(t *testing.T, db *gorm.DB, title, content, metadata string, status *string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, db.Exec(
		"INSERT INTO notes (id, title, content, metadata, content_status, created_at, updated_at) VALUES (?, ?, ?, ?::jsonb, ?, now(), now())",
		id, title, content, metadata, status,
	).Error)
	return id
}

func assertImported043(t *testing.T, db *gorm.DB, id uuid.UUID, want bool, msgAndArgs ...interface{}) {
	t.Helper()
	var got bool
	require.NoError(t, db.Raw("SELECT is_imported FROM notes WHERE id = ?", id).Scan(&got).Error)
	require.Equal(t, want, got, msgAndArgs...)
}

func strptr043(s string) *string { return &s }
