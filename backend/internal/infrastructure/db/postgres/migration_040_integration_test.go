//go:build integration

package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

// Migration040TestSuite — LINK-PAIR-1: duplicate live gamma/related rows of
// one unordered pair collapse deterministically; manual data is untouched.
type Migration040TestSuite struct {
	suite.Suite
	db       *gorm.DB
	noteRepo *NoteRepository
	cleanup  func()
	ctx      context.Context
}

func (s *Migration040TestSuite) SetupSuite() {
	s.db, s.cleanup = testutil.SetupTestDB(s.T())
	s.ctx = context.Background()
	s.Require().NoError(s.db.AutoMigrate(&NoteModel{}, &LinkModel{}, &LinkSuppressionModel{}, &UserModel{}, &TagModel{}, &NoteTagModel{}, &NoteKeywordModel{}))
	s.noteRepo = NewNoteRepository(s.db, nil)
}

func (s *Migration040TestSuite) TearDownSuite() { s.cleanup() }
func (s *Migration040TestSuite) SetupTest()     { s.Require().NoError(testutil.TruncateTables(s.db)) }

func (s *Migration040TestSuite) makeNote(title string) uuid.UUID {
	t, _ := note.NewTitle(title)
	c, _ := note.NewContent("content")
	m, _ := note.NewMetadata(map[string]interface{}{})
	n := note.NewNote(t, c, note.MustType("star"), m)
	s.Require().NoError(s.noteRepo.Save(s.ctx, n))
	return n.ID()
}

func (s *Migration040TestSuite) insertLink040(id, src, dst uuid.UUID, linkType, sourceType string, weight float64, deleted bool) {
	var deletedAt *time.Time
	if deleted {
		now := time.Now()
		deletedAt = &now
	}
	s.Require().NoError(s.db.Exec(
		`INSERT INTO links (id, source_note_id, target_note_id, link_type, weight, source_type, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?, now(), now(), ?)`,
		id, src, dst, linkType, weight, sourceType, deletedAt,
	).Error)
}

func (s *Migration040TestSuite) runMigration040() {
	sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "040_gamma_pair_dedupe.up.sql"))
	s.Require().NoError(err)
	s.Require().NoError(s.db.Exec(string(sqlBytes)).Error)
}

func (s *Migration040TestSuite) link040(id uuid.UUID) (deleted bool, metadata string) {
	var deletedAt *time.Time
	s.Require().NoError(s.db.Raw(`SELECT deleted_at, COALESCE(metadata::text, '{}') FROM links WHERE id = ?`, id).Row().Scan(&deletedAt, &metadata))
	return deletedAt != nil, metadata
}

func (s *Migration040TestSuite) liveGammaPairCount(a, b uuid.UUID) int {
	var count int
	s.Require().NoError(s.db.Raw(
		`SELECT count(*) FROM links
		 WHERE deleted_at IS NULL AND link_type = 'related' AND source_type = 'gamma'
		   AND ((source_note_id = ? AND target_note_id = ?) OR (source_note_id = ? AND target_note_id = ?))`,
		a, b, b, a,
	).Scan(&count).Error)
	return count
}

func (s *Migration040TestSuite) TestHeaviestReverseGammaSurvives() {
	a, b := s.makeNote("040 A"), s.makeNote("040 B")
	low := uuid.New()
	high := uuid.New()
	s.insertLink040(low, a, b, "related", "gamma", 0.6, false)
	s.insertLink040(high, b, a, "related", "gamma", 0.8, false)

	s.runMigration040()

	s.Equal(1, s.liveGammaPairCount(a, b))
	deletedLow, metaLow := s.link040(low)
	deletedHigh, _ := s.link040(high)
	s.True(deletedLow)
	s.Contains(metaLow, "gamma_pair_dedupe")
	s.False(deletedHigh, "highest weight is the deterministic survivor")

	// Repeatable repair: a second run does not change the survivor or count.
	s.runMigration040()
	s.Equal(1, s.liveGammaPairCount(a, b))
	deletedHigh, _ = s.link040(high)
	s.False(deletedHigh)
}

func (s *Migration040TestSuite) TestEqualWeightsUseSmallestStableID() {
	a, b := s.makeNote("040 tie A"), s.makeNote("040 tie B")
	smallID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	largeID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	s.insertLink040(largeID, a, b, "related", "gamma", 0.7, false)
	s.insertLink040(smallID, b, a, "related", "gamma", 0.7, false)

	s.runMigration040()

	deletedSmall, _ := s.link040(smallID)
	deletedLarge, _ := s.link040(largeID)
	s.False(deletedSmall, "stable tie-breaker keeps the smallest UUID id")
	s.True(deletedLarge)
}

func (s *Migration040TestSuite) TestManualOtherTypesSuppressionsAndDeletedRowsUntouched() {
	a, b := s.makeNote("040 duplicate A"), s.makeNote("040 duplicate B")
	manualA, manualB := s.makeNote("040 manual A"), s.makeNote("040 manual B")
	deletedA, deletedB := s.makeNote("040 deleted A"), s.makeNote("040 deleted B")
	manualID := uuid.New()
	dependencyID := uuid.New()
	alreadyDeletedID := uuid.New()
	g1, g2 := uuid.New(), uuid.New()
	s.insertLink040(manualID, manualA, manualB, "related", "user", 0.4, false)
	s.insertLink040(dependencyID, b, a, "dependency", "gamma", 0.9, false)
	s.insertLink040(alreadyDeletedID, deletedA, deletedB, "related", "gamma", 0.1, true)
	s.insertLink040(g1, a, b, "related", "gamma", 0.6, false)
	s.insertLink040(g2, b, a, "related", "gamma", 0.8, false)

	s.runMigration040()

	for _, id := range []uuid.UUID{manualID, dependencyID} {
		deleted, _ := s.link040(id)
		s.False(deleted, "manual rows and non-related rows are outside the repair")
	}
	deleted, meta := s.link040(alreadyDeletedID)
	s.True(deleted)
	s.NotContains(meta, "gamma_pair_dedupe", "already deleted rows are not resurrected or restamped")
	var suppressions int64
	s.Require().NoError(s.db.Raw(`SELECT count(*) FROM link_suppressions`).Scan(&suppressions).Error)
	s.Zero(suppressions, "repairing generated duplicates must not look like human rejection")
}

func TestMigration040IntegrationSuite(t *testing.T) {
	suite.Run(t, new(Migration040TestSuite))
}
