//go:build integration

package postgres

import (
	"context"
	"testing"
	"time"

	apprec "knowledge-graph/internal/application/recommendation"
	"knowledge-graph/internal/domain/link"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

// LinkRepositoryIntegrationTestSuite - интеграционные тесты для LinkRepository
type LinkRepositoryIntegrationTestSuite struct {
	suite.Suite
	db       *gorm.DB
	repo     *LinkRepository
	noteRepo *NoteRepository
	cleanup  func()
	ctx      context.Context

	// Тестовые заметки
	sourceNote *note.Note
	targetNote *note.Note
}

type staticEmbeddingRepo struct {
	similar map[uuid.UUID][]apprec.SimilarNote
}

func (r staticEmbeddingRepo) FindSimilarNotes(ctx context.Context, noteID uuid.UUID, limit int) ([]apprec.SimilarNote, error) {
	return r.similar[noteID], nil
}

func (r staticEmbeddingRepo) FindSimilarNotesBatch(ctx context.Context, noteIDs []uuid.UUID, limit int) (map[uuid.UUID][]apprec.SimilarNote, error) {
	out := make(map[uuid.UUID][]apprec.SimilarNote, len(noteIDs))
	for _, id := range noteIDs {
		out[id] = r.similar[id]
	}
	return out, nil
}

// manualInjectingLinkRepository reproduces the AC2 interleaving deterministically:
// the generator has already planned and read its snapshot when the first gamma Save
// is preceded by a committed manual write on the same unordered pair.
type manualInjectingLinkRepository struct {
	*LinkRepository
	manual   *link.Link
	injected bool
}

func (r *manualInjectingLinkRepository) Save(ctx context.Context, l *link.Link) error {
	if !r.injected && l.SourceType().IsGamma() {
		r.injected = true
		if _, _, err := r.LinkRepository.SaveUserLink(ctx, r.manual); err != nil {
			return err
		}
	}
	return r.LinkRepository.Save(ctx, l)
}

// insertLegacyLinkRow bypasses the current write guard to construct the kind
// of duplicate reverse-direction gamma rows that existed before the unordered
// pair invariant. Cleanup behaviour for those rows still needs regression coverage.
func (s *LinkRepositoryIntegrationTestSuite) insertLegacyLinkRow(l *link.Link) {
	model, err := toGormLink(l)
	s.Require().NoError(err)
	s.Require().NoError(s.db.Create(&model).Error)
}

func (s *LinkRepositoryIntegrationTestSuite) SetupSuite() {
	s.db, s.cleanup = testutil.SetupTestDB(s.T())
	s.ctx = context.Background()

	// Миграция моделей
	models := []interface{}{
		&NoteModel{},
		&LinkModel{},
		&LinkSuppressionModel{},
		&NoteKeywordModel{},
		&UserModel{},
		&TagModel{},
		&NoteTagModel{},
	}
	err := s.db.AutoMigrate(models...)
	s.Require().NoError(err, "failed to migrate models")

	// Создаем репозитории
	s.repo = NewLinkRepository(s.db)
	s.noteRepo = NewNoteRepository(s.db, nil)
}

func (s *LinkRepositoryIntegrationTestSuite) TearDownSuite() {
	s.cleanup()
}

func (s *LinkRepositoryIntegrationTestSuite) SetupTest() {
	// Очищаем таблицы перед каждым тестом
	err := testutil.TruncateTables(s.db)
	s.Require().NoError(err, "failed to truncate tables")

	// Создаем тестовые заметки
	sourceTitle, _ := note.NewTitle("Source Note")
	sourceContent, _ := note.NewContent("Source content for testing")
	metadata, _ := note.NewMetadata(map[string]interface{}{})
	s.sourceNote = note.NewNote(sourceTitle, sourceContent, note.MustType("star"), metadata)

	targetTitle, _ := note.NewTitle("Target Note")
	targetContent, _ := note.NewContent("Target content for testing")
	s.targetNote = note.NewNote(targetTitle, targetContent, note.MustType("star"), metadata)

	// Сохраняем заметки
	err = s.noteRepo.Save(s.ctx, s.sourceNote)
	s.Require().NoError(err, "failed to save source note")
	err = s.noteRepo.Save(s.ctx, s.targetNote)
	s.Require().NoError(err, "failed to save target note")
}

// TestSave_Create - создание новой связи
func (s *LinkRepositoryIntegrationTestSuite) TestSave_Create() {
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.8)
	metadata, _ := link.NewMetadata(map[string]interface{}{"reason": "test"})

	l := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)

	err := s.repo.Save(s.ctx, l)
	s.NoError(err)

	// Проверяем что связь сохранена
	found, err := s.repo.FindByID(s.ctx, l.ID())
	s.NoError(err)
	s.NotNil(found)
	s.Equal(s.sourceNote.ID(), found.SourceNoteID())
	s.Equal(s.targetNote.ID(), found.TargetNoteID())
	s.Equal("reference", found.LinkType().String())
	s.Equal(0.8, found.Weight().Value())
}

// TestSave_Update - обновление существующей связи
func (s *LinkRepositoryIntegrationTestSuite) TestSave_Update() {
	// Создаем связь
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	err := s.repo.Save(s.ctx, l)
	s.NoError(err)

	id := l.ID()

	// Обновляем через прямое изменение в БД (имитация обновления)
	err = s.db.Model(&LinkModel{}).Where("id = ?", id).Update("weight", 0.9).Error
	s.NoError(err)

	// Проверяем обновление
	found, err := s.repo.FindByID(s.ctx, id)
	s.NoError(err)
	s.Equal(0.9, found.Weight().Value())
}

// TestFindByID_NotFound - поиск несуществующей связи
func (s *LinkRepositoryIntegrationTestSuite) TestFindByID_NotFound() {
	found, err := s.repo.FindByID(s.ctx, uuid.New())
	s.NoError(err)
	s.Nil(found)
}

// TestFindBySource - поиск по source_id
func (s *LinkRepositoryIntegrationTestSuite) TestFindBySource() {
	// Создаем несколько связей от одного source
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	// Создаем вторую target заметку
	targetTitle2, _ := note.NewTitle("Target Note 2")
	targetContent2, _ := note.NewContent("Content 2")
	noteMetadata, _ := note.NewMetadata(map[string]interface{}{})
	targetNote2 := note.NewNote(targetTitle2, targetContent2, note.MustType("star"), noteMetadata)
	err := s.noteRepo.Save(s.ctx, targetNote2)
	s.NoError(err)

	// Создаем две связи от sourceNote
	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	l2 := link.NewLink(s.sourceNote.ID(), targetNote2.ID(), linkType, weight, metadata)

	err = s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Ищем по source
	links, err := s.repo.FindBySource(s.ctx, s.sourceNote.ID())
	s.NoError(err)
	s.Len(links, 2)
}

// TestFindByTarget - поиск по target_id
func (s *LinkRepositoryIntegrationTestSuite) TestFindByTarget() {
	// Создаем связь
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	err := s.repo.Save(s.ctx, l)
	s.NoError(err)

	// Ищем по target
	links, err := s.repo.FindByTarget(s.ctx, s.targetNote.ID())
	s.NoError(err)
	s.Len(links, 1)
	s.Equal(s.sourceNote.ID(), links[0].SourceNoteID())
}

// TestFindBySourceIDs - batch поиск по нескольким source_id
func (s *LinkRepositoryIntegrationTestSuite) TestFindBySourceIDs() {
	// Создаем вторую source заметку
	sourceTitle2, _ := note.NewTitle("Source Note 2")
	sourceContent2, _ := note.NewContent("Content 2")
	noteMetadata, _ := note.NewMetadata(map[string]interface{}{})
	sourceNote2 := note.NewNote(sourceTitle2, sourceContent2, note.MustType("star"), noteMetadata)
	err := s.noteRepo.Save(s.ctx, sourceNote2)
	s.NoError(err)

	// Создаем связи
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	l2 := link.NewLink(sourceNote2.ID(), s.targetNote.ID(), linkType, weight, metadata)

	err = s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Batch поиск
	result, err := s.repo.FindBySourceIDs(s.ctx, []uuid.UUID{s.sourceNote.ID(), sourceNote2.ID()})
	s.NoError(err)
	s.Len(result, 2)
	s.Len(result[s.sourceNote.ID()], 1)
	s.Len(result[sourceNote2.ID()], 1)
}

// TestFindByTargetIDs - batch поиск по нескольким target_id
func (s *LinkRepositoryIntegrationTestSuite) TestFindByTargetIDs() {
	// Создаем вторую target заметку
	targetTitle2, _ := note.NewTitle("Target Note 2")
	targetContent2, _ := note.NewContent("Content 2")
	noteMetadata, _ := note.NewMetadata(map[string]interface{}{})
	targetNote2 := note.NewNote(targetTitle2, targetContent2, note.MustType("star"), noteMetadata)
	err := s.noteRepo.Save(s.ctx, targetNote2)
	s.NoError(err)

	// Создаем связи к разным target
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	l2 := link.NewLink(s.sourceNote.ID(), targetNote2.ID(), linkType, weight, metadata)

	err = s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Batch поиск по target
	result, err := s.repo.FindByTargetIDs(s.ctx, []uuid.UUID{s.targetNote.ID(), targetNote2.ID()})
	s.NoError(err)
	s.Len(result, 2)
}

// TestFindAll - поиск всех связей
func (s *LinkRepositoryIntegrationTestSuite) TestFindAll() {
	// Создаем несколько связей
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)

	// Создаем вторую target заметку и связь
	targetTitle2, _ := note.NewTitle("Target Note 2")
	targetContent2, _ := note.NewContent("Content 2")
	noteMetadata, _ := note.NewMetadata(map[string]interface{}{})
	targetNote2 := note.NewNote(targetTitle2, targetContent2, note.MustType("star"), noteMetadata)
	err := s.noteRepo.Save(s.ctx, targetNote2)
	s.NoError(err)

	l2 := link.NewLink(s.sourceNote.ID(), targetNote2.ID(), linkType, weight, metadata)

	err = s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Проверяем что обе связи сохранены
	allLinks, err := s.repo.FindAll(s.ctx)
	s.NoError(err)
	s.Len(allLinks, 2)
}

// TestDelete - удаление связи
func (s *LinkRepositoryIntegrationTestSuite) TestDelete() {
	// Создаем связь
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	err := s.repo.Save(s.ctx, l)
	s.NoError(err)
	id := l.ID()

	// Удаляем
	err = s.repo.Delete(s.ctx, id)
	s.NoError(err)

	// Проверяем что не найдена
	found, err := s.repo.FindByID(s.ctx, id)
	s.NoError(err)
	s.Nil(found)
}

// TestDeleteBySource - удаление всех связей от source
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteBySource() {
	// Создаем вторую target заметку
	targetTitle2, _ := note.NewTitle("Target Note 2")
	targetContent2, _ := note.NewContent("Content 2")
	noteMetadata, _ := note.NewMetadata(map[string]interface{}{})
	targetNote2 := note.NewNote(targetTitle2, targetContent2, note.MustType("star"), noteMetadata)
	err := s.noteRepo.Save(s.ctx, targetNote2)
	s.NoError(err)

	// Создаем две связи от одного source
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	l2 := link.NewLink(s.sourceNote.ID(), targetNote2.ID(), linkType, weight, metadata)

	err = s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Удаляем все связи от source
	err = s.repo.DeleteBySource(s.ctx, s.sourceNote.ID())
	s.NoError(err)

	// Проверяем что связей больше нет
	links, err := s.repo.FindBySource(s.ctx, s.sourceNote.ID())
	s.NoError(err)
	s.Len(links, 0)
}

// TestConstraintProtection - удаление заметки каскадно удаляет связи (ON DELETE CASCADE, миграция 002)
func (s *LinkRepositoryIntegrationTestSuite) TestConstraintProtection() {
	// Создаем связь
	linkType, _ := link.NewLinkType("reference")
	weight, _ := link.NewWeight(0.5)
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	l := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	err := s.repo.Save(s.ctx, l)
	s.NoError(err)

	// Удаляем source заметку - каскад сносит связь, ошибки нет
	err = s.noteRepo.Delete(s.ctx, s.sourceNote.ID())
	s.NoError(err, "delete should cascade through ON DELETE CASCADE")

	links, err := s.repo.FindBySource(s.ctx, s.sourceNote.ID())
	s.NoError(err)
	s.Len(links, 0, "cascade must remove outgoing links")

	incoming, err := s.repo.FindByTarget(s.ctx, s.sourceNote.ID())
	s.NoError(err)
	s.Len(incoming, 0, "cascade must remove incoming links")
}

// TestDifferentLinkTypes - разные типы связей
func (s *LinkRepositoryIntegrationTestSuite) TestDifferentLinkTypes() {
	metadata, _ := link.NewMetadata(map[string]interface{}{})

	// Создаем связи разных типов
	referenceType, _ := link.NewLinkType("reference")
	dependencyType, _ := link.NewLinkType("dependency")
	weight, _ := link.NewWeight(0.5)

	l1 := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), referenceType, weight, metadata)
	l2 := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), dependencyType, weight, metadata)

	err := s.repo.Save(s.ctx, l1)
	s.NoError(err)
	err = s.repo.Save(s.ctx, l2)
	s.NoError(err)

	// Проверяем типы
	allLinks, err := s.repo.FindAll(s.ctx)
	s.NoError(err)
	s.Len(allLinks, 2)

	types := make(map[string]bool)
	for _, l := range allLinks {
		types[l.LinkType().String()] = true
	}
	s.True(types["reference"])
	s.True(types["dependency"])
}

// TestDeleteBySourceType — LINKS-1: регенерация удаляет только gamma-связи,
// ручные (source_type='user') сохраняются.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteBySourceType() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	metadata, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})

	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, metadata)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	// Ручная связь той же пары — другой link_type, чтобы не упираться в
	// uniqueIndex (source, target, type).
	depType, _ := link.NewLinkType("dependency")
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), depType, weight, metadata)
	s.Require().NoError(s.repo.Save(s.ctx, manual))

	deleted, err := s.repo.DeleteBySourceType(s.ctx, "gamma")
	s.Require().NoError(err)
	s.Equal(int64(1), deleted)

	remaining, err := s.repo.FindBySource(s.ctx, s.sourceNote.ID())
	s.Require().NoError(err)
	s.Require().Len(remaining, 1)
	s.Equal("user", remaining[0].SourceType().String(), "manual link must survive gamma regeneration")
}

// TestSaveGammaLink_ManualLinkAppearedAfterRead — MODEL-2-CAL-2 AC2 race:
// планировщик прочитал пустую пару, затем пользователь зафиксировал ручную
// parent-связь во встречном направлении, и только после этого пришла запись
// gamma/related. Ручное решение сильнее: gamma не должна появиться рядом.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveGammaLink_ManualLinkAppearedAfterRead() {
	before, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Empty(before, "the planning snapshot starts with an open pair")

	parentType, _ := link.NewLinkType("parent")
	manualWeight, _ := link.NewWeight(0.8)
	manualMD, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), parentType, manualWeight, manualMD)
	_, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.Require().True(created)

	relatedType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.9)
	gammaMD, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), relatedType, gammaWeight, gammaMD)
	err = s.repo.Save(s.ctx, gamma)
	s.ErrorIs(err, link.ErrDuplicateLink, "a live manual link of any type closes the unordered pair for gamma")

	forward, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Empty(forward, "gamma must not be inserted next to the reverse manual link")
	reverse, err := s.repo.FindByPair(s.ctx, s.targetNote.ID(), s.sourceNote.ID())
	s.Require().NoError(err)
	s.Require().Len(reverse, 1)
	s.Equal("user", reverse[0].SourceType().String())
	s.Equal("parent", reverse[0].LinkType().String())
}

// TestSaveGammaLink_GammaAppearedAfterRead — the unordered-pair invariant is
// not only about manual rows: two concurrent gamma writers must not leave
// opposite-direction rows for the same pair. The first committed gamma write
// closes the pair for the late writer even when the reverse direction avoids
// the database unique key.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveGammaLink_GammaAppearedAfterRead() {
	before, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Empty(before, "the planning snapshot starts with an open pair")

	relatedType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	first := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), relatedType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, first))

	late := link.NewGammaLink(s.targetNote.ID(), s.sourceNote.ID(), relatedType, weight, md)
	err = s.repo.Save(s.ctx, late)
	s.ErrorIs(err, link.ErrDuplicateLink, "one live gamma row closes the unordered pair for another gamma row")

	reverse, err := s.repo.FindByPair(s.ctx, s.targetNote.ID(), s.sourceNote.ID())
	s.Require().NoError(err)
	s.Empty(reverse, "the reverse-direction late gamma row must not be inserted")
	forward, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Len(forward, 1, "the first gamma row must survive")
}

func (s *LinkRepositoryIntegrationTestSuite) TestSaveGammaLink_UpdateExistingRowDoesNotCloseItself() {
	relatedType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), relatedType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	newWeight, _ := link.NewWeight(0.8)
	updated := link.ReconstructLink(gamma.ID(), gamma.SourceNoteID(), gamma.TargetNoteID(),
		gamma.LinkType(), newWeight, gamma.Metadata(), gamma.SourceType(),
		gamma.CreatedAt(), time.Now(), gamma.LastWeightUpdate())
	s.Require().NoError(s.repo.Save(s.ctx, updated), "updating the same gamma row must not close the pair against itself")

	found, err := s.repo.FindByID(s.ctx, gamma.ID())
	s.Require().NoError(err)
	s.Require().NotNil(found)
	s.Equal(0.8, found.Weight().Value())
}

// TestSaveGammaLink_SuppressionAppearedAfterRead — the same pair-close race
// through an explicit rejection: the planner saw an open pair, then the user
// rejected it, and a late gamma write must not resurrect the proposal.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveGammaLink_SuppressionAppearedAfterRead() {
	before, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Require().Empty(before, "the planning snapshot starts with an open pair")

	supType := "related"
	s.Require().NoError(s.repo.SaveSuppression(s.ctx,
		link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)))

	relatedType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.9)
	gammaMD, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), relatedType, gammaWeight, gammaMD)
	err = s.repo.Save(s.ctx, gamma)
	s.ErrorIs(err, link.ErrDuplicateLink, "a live rejection closes the unordered pair for gamma")

	gone, err := s.repo.FindByID(s.ctx, gamma.ID())
	s.Require().NoError(err)
	s.Nil(gone, "gamma must not be inserted after the pair was rejected")
	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Len(sups, 1, "the rejection itself must survive the skipped gamma write")
}

func (s *LinkRepositoryIntegrationTestSuite) assertGeneratorManualLinkRace(fullRegeneration bool) {
	parentType, _ := link.NewLinkType("parent")
	manualWeight, _ := link.NewWeight(0.8)
	manualMD, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), parentType, manualWeight, manualMD)

	score := 0.9
	embeddingRepo := staticEmbeddingRepo{similar: map[uuid.UUID][]apprec.SimilarNote{
		s.sourceNote.ID(): {{NoteID: s.targetNote.ID(), Score: score}},
		s.targetNote.ID(): {{NoteID: s.sourceNote.ID(), Score: score}},
	}}
	linkRepo := &manualInjectingLinkRepository{LinkRepository: s.repo, manual: manual}
	gen := apprec.NewGammaLinkGenerator(embeddingRepo, linkRepo, 2, 0.42)

	createdCount := 0
	var err error
	if fullRegeneration {
		var created map[uuid.UUID][]*link.Link
		created, err = gen.GenerateForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID(), s.targetNote.ID()})
		for _, links := range created {
			createdCount += len(links)
		}
	} else {
		var created []*link.Link
		created, err = gen.GenerateForNote(s.ctx, s.sourceNote.ID())
		createdCount = len(created)
	}
	s.Require().NoError(err)
	s.True(linkRepo.injected, "the deterministic interleaving must actually happen")
	s.Zero(createdCount, "the manual write that appeared after planning must win the race")

	forward, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Empty(forward, "gamma must not be inserted next to the reverse manual link")
	reverse, err := s.repo.FindByPair(s.ctx, s.targetNote.ID(), s.sourceNote.ID())
	s.Require().NoError(err)
	s.Require().Len(reverse, 1)
	s.Equal("user", reverse[0].SourceType().String())
	s.Equal("parent", reverse[0].LinkType().String())
}

func (s *LinkRepositoryIntegrationTestSuite) TestGenerateForNotes_ManualLinkAppearedAfterRead() {
	s.assertGeneratorManualLinkRace(true)
}

func (s *LinkRepositoryIntegrationTestSuite) TestGenerateForNote_ManualLinkAppearedAfterRead() {
	s.assertGeneratorManualLinkRace(false)
}

// requireWriteWaitsForPairLock holds the unordered pair lock in a control
// transaction and proves the write participates in the same serialization:
// it must stay queued in pg_locks until the control transaction commits.
func (s *LinkRepositoryIntegrationTestSuite) requireWriteWaitsForPairLock(write func() error) {
	control := s.db.Begin()
	s.Require().NoError(control.Error)
	s.Require().NoError(lockLinkPair(control, s.sourceNote.ID(), s.targetNote.ID()))

	done := make(chan error, 1)
	go func() {
		done <- write()
	}()

	waiting := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		s.Require().NoError(s.db.Raw("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted").Scan(&count).Error)
		if count > 0 {
			waiting = true
			break
		}
		select {
		case err := <-done:
			s.Require().NoError(control.Rollback().Error)
			s.T().Fatalf("write completed without waiting for the pair lock: %v", err)
		default:
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		s.Require().NoError(control.Rollback().Error)
		s.T().Fatal("write did not appear as a waiting advisory-lock holder")
	}

	s.Require().NoError(control.Commit().Error)
	select {
	case err := <-done:
		s.Require().NoError(err)
	case <-time.After(2 * time.Second):
		s.T().Fatal("write did not finish after the pair lock was released")
	}
}

func (s *LinkRepositoryIntegrationTestSuite) TestSaveGammaLink_WaitsForPairLock() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)

	s.requireWriteWaitsForPairLock(func() error {
		return s.repo.Save(s.ctx, gamma)
	})
}

func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_WaitsForPairLock() {
	linkType, _ := link.NewLinkType("parent")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, weight, md)

	s.requireWriteWaitsForPairLock(func() error {
		_, _, err := s.repo.SaveUserLink(s.ctx, manual)
		return err
	})
}

func (s *LinkRepositoryIntegrationTestSuite) TestDeleteBySourceType_WaitsForPairLock() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	s.requireWriteWaitsForPairLock(func() error {
		_, err := s.repo.DeleteBySourceType(s.ctx, "gamma")
		return err
	})
}

const linkUpdatePauseAdvisoryKey int64 = 8182838485868788

// installLinkUpdatePauseTrigger pauses every UPDATE statement on links before
// row locking by waiting for a test-owned advisory xact lock. Unlike pg_sleep,
// the pause is deterministic: the test observes the waiter in pg_locks and
// releases it only after arranging the concurrent writer.
func (s *LinkRepositoryIntegrationTestSuite) installLinkUpdatePauseTrigger() {
	s.dropLinkUpdatePauseTrigger()
	s.Require().NoError(s.db.Exec(`
		CREATE OR REPLACE FUNCTION kg_test_pause_links_update() RETURNS trigger AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(8182838485868788);
			RETURN NULL;
		END;
		$$ LANGUAGE plpgsql
	`).Error)
	s.Require().NoError(s.db.Exec(`
		CREATE TRIGGER kg_test_pause_links_update_trigger
		BEFORE UPDATE ON links
		FOR EACH STATEMENT EXECUTE FUNCTION kg_test_pause_links_update()
	`).Error)
	s.T().Cleanup(s.dropLinkUpdatePauseTrigger)
}

func (s *LinkRepositoryIntegrationTestSuite) dropLinkUpdatePauseTrigger() {
	_ = s.db.Exec(`DROP TRIGGER IF EXISTS kg_test_pause_links_update_trigger ON links`).Error
	_ = s.db.Exec(`DROP FUNCTION IF EXISTS kg_test_pause_links_update()`).Error
}

func (s *LinkRepositoryIntegrationTestSuite) beginAdvisoryLock(key int64) *gorm.DB {
	tx := s.db.Begin()
	s.Require().NoError(tx.Error)
	s.Require().NoError(tx.Exec("SELECT pg_advisory_xact_lock(?)", key).Error)
	return tx
}

func (s *LinkRepositoryIntegrationTestSuite) waitForAdvisoryWaiters(minimum int64) {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		s.Require().NoError(s.db.Raw("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted").Scan(&count).Error)
		if count >= minimum {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.T().Fatalf("expected at least %d waiting advisory locks", minimum)
}

func (s *LinkRepositoryIntegrationTestSuite) makeAdditionalNote(title string) *note.Note {
	titleVO, _ := note.NewTitle(title)
	contentVO, _ := note.NewContent(title + " content")
	metadata, _ := note.NewMetadata(map[string]interface{}{})
	n := note.NewNote(titleVO, contentVO, note.MustType("star"), metadata)
	s.Require().NoError(s.noteRepo.Save(s.ctx, n))
	return n
}

// TestDeleteBySourceType_DoesNotDeleteGammaInsertedAfterCandidateSnapshotDuringPromotion
// reproduces review-99 exactly: the bulk delete snapshots Q and waits on Q's
// pair lock; new gamma P is committed outside that snapshot; a promotion of P
// is already inside SaveUserLink but paused before its UPDATE; only then does
// the bulk DELETE run. Rows outside the locked candidate set must survive.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteBySourceType_DoesNotDeleteGammaInsertedAfterCandidateSnapshotDuringPromotion() {
	third := s.makeAdditionalNote("Bulk Candidate Note")
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})

	candidate := link.NewGammaLink(s.sourceNote.ID(), third.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, candidate))

	candidateLock := s.db.Begin()
	s.Require().NoError(candidateLock.Error)
	s.Require().NoError(lockLinkPair(candidateLock, s.sourceNote.ID(), third.ID()))
	candidateLockOpen := true
	defer func() {
		if candidateLockOpen {
			_ = candidateLock.Rollback().Error
		}
	}()

	type bulkResult struct {
		count int64
		err   error
	}
	bulkDone := make(chan bulkResult, 1)
	go func() {
		count, err := s.repo.DeleteBySourceType(s.ctx, "gamma")
		bulkDone <- bulkResult{count: count, err: err}
	}()
	s.waitForAdvisoryWaiters(1)

	insertedLate := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, insertedLate))

	s.installLinkUpdatePauseTrigger()
	pauseLock := s.beginAdvisoryLock(linkUpdatePauseAdvisoryKey)
	pauseLockOpen := true
	defer func() {
		if pauseLockOpen {
			_ = pauseLock.Rollback().Error
		}
	}()

	type promotionResult struct {
		saved   *link.Link
		created bool
		err     error
	}
	promotionDone := make(chan promotionResult, 1)
	manualMD, _ := link.NewMetadata(map[string]interface{}{"note": "confirmed"})
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, manualMD)
	go func() {
		saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
		promotionDone <- promotionResult{saved: saved, created: created, err: err}
	}()
	s.waitForAdvisoryWaiters(2)

	s.Require().NoError(candidateLock.Commit().Error)
	candidateLockOpen = false
	var bulk bulkResult
	select {
	case bulk = <-bulkDone:
	case <-time.After(3 * time.Second):
		s.T().Fatal("bulk delete did not finish after releasing the candidate pair lock")
	}
	s.Require().NoError(bulk.err)
	s.Equal(int64(1), bulk.count, "only the candidate present in the locked snapshot may be deleted")

	s.Require().NoError(pauseLock.Commit().Error)
	pauseLockOpen = false
	var promotion promotionResult
	select {
	case promotion = <-promotionDone:
	case <-time.After(3 * time.Second):
		s.T().Fatal("promotion did not finish after releasing the update pause")
	}
	s.Require().NoError(promotion.err)
	s.False(promotion.created)
	s.Require().NotNil(promotion.saved)
	s.Equal(insertedLate.ID(), promotion.saved.ID())

	forward, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Len(forward, 1, "manual promotion of the late gamma must survive bulk regeneration")
	s.Equal("user", forward[0].SourceType().String())
}

// TestDeleteBySourceType_DoesNotDeleteRowPromotedWhileWaiting proves the
// second DELETE predicate: once the bulk writer has snapshotted a gamma
// candidate, a concurrent promotion can win the pair lock first. The row id is
// still in the candidate list, but source_type='user' must exclude it from the
// DELETE when the bulk writer finally proceeds.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteBySourceType_DoesNotDeleteRowPromotedWhileWaiting() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	s.installLinkUpdatePauseTrigger()
	pauseLock := s.beginAdvisoryLock(linkUpdatePauseAdvisoryKey)
	pauseLockOpen := true
	defer func() {
		if pauseLockOpen {
			_ = pauseLock.Rollback().Error
		}
	}()

	type promotionResult struct {
		saved   *link.Link
		created bool
		err     error
	}
	promotionDone := make(chan promotionResult, 1)
	manualMD, _ := link.NewMetadata(map[string]interface{}{"note": "confirmed"})
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, manualMD)
	go func() {
		saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
		promotionDone <- promotionResult{saved: saved, created: created, err: err}
	}()
	s.waitForAdvisoryWaiters(1)

	type bulkResult struct {
		count int64
		err   error
	}
	bulkDone := make(chan bulkResult, 1)
	go func() {
		count, err := s.repo.DeleteBySourceType(s.ctx, "gamma")
		bulkDone <- bulkResult{count: count, err: err}
	}()
	s.waitForAdvisoryWaiters(2)

	s.Require().NoError(pauseLock.Commit().Error)
	pauseLockOpen = false

	var promotion promotionResult
	select {
	case promotion = <-promotionDone:
	case <-time.After(3 * time.Second):
		s.T().Fatal("promotion did not finish after releasing the update pause")
	}
	s.Require().NoError(promotion.err)
	s.False(promotion.created)

	var bulk bulkResult
	select {
	case bulk = <-bulkDone:
	case <-time.After(3 * time.Second):
		s.T().Fatal("bulk delete did not finish after promotion released the pair lock")
	}
	s.Require().NoError(bulk.err)
	s.Zero(bulk.count, "a row promoted before the bulk writer acquired the pair lock is no longer a gamma candidate")

	pair, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Len(pair, 1, "the human-promoted row must survive regeneration")
	s.Equal("user", pair[0].SourceType().String())
}

// TestSaveUserLink_PromotionRowDisappearedReturnsError isolates the second
// half of the invariant: if the row selected for promotion is deleted before
// the UPDATE, RowsAffected=0 is an error — never a successful no-op.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_PromotionRowDisappearedReturnsError() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	s.installLinkUpdatePauseTrigger()
	pauseLock := s.beginAdvisoryLock(linkUpdatePauseAdvisoryKey)
	pauseLockOpen := true
	defer func() {
		if pauseLockOpen {
			_ = pauseLock.Rollback().Error
		}
	}()

	type promotionResult struct {
		saved   *link.Link
		created bool
		err     error
	}
	promotionDone := make(chan promotionResult, 1)
	manualMD, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, manualMD)
	go func() {
		saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
		promotionDone <- promotionResult{saved: saved, created: created, err: err}
	}()
	s.waitForAdvisoryWaiters(1)

	// The statement trigger pauses before row locking, so this independent
	// delete can remove the row selected by the promotion scan.
	s.Require().NoError(s.db.Exec("DELETE FROM links WHERE id = ?", gamma.ID()).Error)
	s.Require().NoError(pauseLock.Commit().Error)
	pauseLockOpen = false

	var promotion promotionResult
	select {
	case promotion = <-promotionDone:
	case <-time.After(3 * time.Second):
		s.T().Fatal("promotion did not finish after releasing the update pause")
	}
	s.ErrorIs(promotion.err, link.ErrLinkNotFound, "0 rows affected by promotion must not be reported as success")
	s.Nil(promotion.saved)
}

// --- LINKS-2: promotion and rejections on a real database ---

// TestSaveUserLink_PromotesGamma — POST семантика повышения: одна строка,
// source_type='user', metadata.gamma с происхождением, created_at сохранён.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_PromotesGamma() {
	linkType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.6)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, gammaWeight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	userWeight, _ := link.NewWeight(0.9)
	reqMD, _ := link.NewMetadata(map[string]interface{}{"note": "confirmed"})
	creator := uuid.New()
	s.Require().NoError(s.db.Create(&UserModel{ID: creator, Login: "promoter", PasswordHash: "x"}).Error)
	manual := link.NewLinkWithCreator(s.sourceNote.ID(), s.targetNote.ID(), creator, linkType, userWeight, reqMD)

	saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.False(created, "promotion must not insert a new row")
	s.Equal(gamma.ID(), saved.ID())
	s.Equal("user", saved.SourceType().String())
	s.Equal(0.9, saved.Weight().Value())
	s.Equal(creator, *saved.CreatorID())
	s.WithinDuration(gamma.CreatedAt(), saved.CreatedAt(), time.Microsecond, "created_at must be preserved (postgres stores µs precision)")

	prov, ok := saved.Metadata().Value()["gamma"].(map[string]interface{})
	s.Require().True(ok, "metadata.gamma must record the origin")
	s.InDelta(0.6, prov["score"], 0.0001)
	s.NotEmpty(prov["generated_at"])

	// Проверяем, что в базе ровно одна строка на паре.
	pair, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Len(pair, 1)
	s.Equal("user", pair[0].SourceType().String())
}

// TestSaveUserLink_PromotesGammaReverseDirection — ручная связь Y→X поверх
// gamma X→Y повышает существующую строку, принимая направление запроса:
// одно ребро на пару (решение 53), id и created_at сохранены.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_PromotesGammaReverseDirection() {
	linkType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.6)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, gammaWeight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	userWeight, _ := link.NewWeight(0.9)
	reqMD, _ := link.NewMetadata(nil)
	// Ручная связь в обратную сторону.
	manual := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, userWeight, reqMD)

	saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.False(created, "reverse-direction manual link must promote the gamma row")
	s.Equal(gamma.ID(), saved.ID())
	s.Equal("user", saved.SourceType().String())
	s.Equal(s.targetNote.ID(), saved.SourceNoteID(), "promoted row must adopt the requested direction")
	s.Equal(s.sourceNote.ID(), saved.TargetNoteID())
	s.True(saved.HasGammaProvenance(), "promotion keeps gamma origin")

	pairForward, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Empty(pairForward, "no X→Y row must remain")
	pairBack, err := s.repo.FindByPair(s.ctx, s.targetNote.ID(), s.sourceNote.ID())
	s.Require().NoError(err)
	s.Require().Len(pairBack, 1)
}

// TestSaveUserLink_PromotesGammaBidirectional — gamma создала строки на паре
// в обе стороны (X→Y и Y→X). Ручная X→Y повышает свою направленную строку без
// столкновения unique constraint; встречная gamma не переживает подтверждение.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_PromotesGammaBidirectional() {
	linkType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.6)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	forward := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, gammaWeight, md)
	s.Require().NoError(s.repo.Save(s.ctx, forward))
	md2, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	s.insertLegacyLinkRow(link.NewGammaLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, gammaWeight, md2))

	userWeight, _ := link.NewWeight(0.9)
	reqMD, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, userWeight, reqMD)

	saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.False(created, "promotion must not insert a new row")
	s.Equal(forward.ID(), saved.ID(), "the same-direction row must be promoted")
	s.Equal("user", saved.SourceType().String())
	s.Equal(s.sourceNote.ID(), saved.SourceNoteID())
	s.Equal(s.targetNote.ID(), saved.TargetNoteID())

	pairF, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Len(pairF, 1)
	pairB, err := s.repo.FindByPair(s.ctx, s.targetNote.ID(), s.sourceNote.ID())
	s.Require().NoError(err)
	s.Empty(pairB, "the reverse-direction gamma row must not survive")
}

// TestSaveUserLink_ManualConflictReverse — ручная поверх ручной во встречном
// направлении тоже конфликт: одно ребро на пару.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_ManualConflictReverse() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.8)
	md, _ := link.NewMetadata(nil)
	s.Require().NoError(s.repo.Save(s.ctx, link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)))

	back := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, weight, md)
	_, _, err := s.repo.SaveUserLink(s.ctx, back)
	s.ErrorIs(err, link.ErrDuplicateLink)
}

// TestSaveUserLink_ManualConflict — ручная поверх ручной остаётся конфликтом.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_ManualConflict() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.8)
	md, _ := link.NewMetadata(nil)
	s.Require().NoError(s.repo.Save(s.ctx, link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)))

	again := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	_, _, err := s.repo.SaveUserLink(s.ctx, again)
	s.ErrorIs(err, link.ErrDuplicateLink)
}

// TestSaveUserLink_DifferentTypeGamma — gamma другого типа удаляется,
// происхождение переезжает в новую строку.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_DifferentTypeGamma() {
	relType, _ := link.NewLinkType("related")
	gammaWeight, _ := link.NewWeight(0.55)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	s.Require().NoError(s.repo.Save(s.ctx,
		link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), relType, gammaWeight, md)))

	depType, _ := link.NewLinkType("dependency")
	userWeight, _ := link.NewWeight(0.8)
	reqMD, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), depType, userWeight, reqMD)

	saved, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.True(created, "a different-type manual link is a new row")
	s.Equal("dependency", saved.LinkType().String())

	pair, err := s.repo.FindByPair(s.ctx, s.sourceNote.ID(), s.targetNote.ID())
	s.Require().NoError(err)
	s.Require().Len(pair, 1, "the gamma row must not remain next to the manual one")
	prov, ok := pair[0].Metadata().Value()["gamma"].(map[string]interface{})
	s.Require().True(ok)
	s.InDelta(0.55, prov["score"], 0.0001)
}

// TestDeleteAndSuppress_Persists — удаление gamma-связи пишет отказ,
// который виден через FindSuppressionsForNotes в обе стороны.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteAndSuppress_Persists() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.6)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	supType := "related"
	sup := link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)
	s.Require().NoError(s.repo.DeleteAndSuppress(s.ctx, gamma, sup))

	gone, err := s.repo.FindByID(s.ctx, gamma.ID())
	s.Require().NoError(err)
	s.Nil(gone)

	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.targetNote.ID()})
	s.Require().NoError(err)
	s.Require().Len(sups, 1, "the rejection must be visible from the other note too (symmetric pair)")
	s.True(sups[0].Blocks(s.targetNote.ID(), s.sourceNote.ID(), "related"),
		"rejection A→B must block the B→A proposal")
	s.False(sups[0].Blocks(s.targetNote.ID(), s.sourceNote.ID(), "dependency"),
		"a typed rejection must not block other types")
}

// TestDeleteAndSuppress_RemovesReverseGammaRows — отказ от одной стороны
// двусторонней gamma-пары убирает обе живые gamma-строки: пользователь только
// что пометил всю unordered-пару как несвязанную.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteAndSuppress_RemovesReverseGammaRows() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.6)
	mdForward, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	forward := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, mdForward)
	s.Require().NoError(s.repo.Save(s.ctx, forward))
	mdReverse, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	reverse := link.NewGammaLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, weight, mdReverse)
	s.insertLegacyLinkRow(reverse)

	supType := "related"
	sup := link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)
	s.Require().NoError(s.repo.DeleteAndSuppress(s.ctx, forward, sup))

	for _, id := range []uuid.UUID{forward.ID(), reverse.ID()} {
		gone, err := s.repo.FindByID(s.ctx, id)
		s.Require().NoError(err)
		s.Nil(gone, "both live gamma directions of the pair must be removed")
	}
	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Len(sups, 1, "exactly one normalized pair rejection must be written")
}

// TestDeleteAndSuppress_KeepsManualReverseLink — побочная очистка gamma не
// удаляет ручную связь той же пары даже когда она живёт во встречном
// направлении.
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteAndSuppress_KeepsManualReverseLink() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.6)
	mdGamma, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, mdGamma)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))
	mdManual, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.targetNote.ID(), s.sourceNote.ID(), linkType, weight, mdManual)
	s.Require().NoError(s.repo.Save(s.ctx, manual))

	supType := "related"
	sup := link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)
	s.Require().NoError(s.repo.DeleteAndSuppress(s.ctx, gamma, sup))

	remaining, err := s.repo.FindByID(s.ctx, manual.ID())
	s.Require().NoError(err)
	s.Require().NotNil(remaining, "manual reverse-direction link must survive gamma cleanup")
	s.Equal("user", remaining.SourceType().String())
}

// TestSaveUserLink_LiftsSuppression — ручное создание на отвергнутой паре
// снимает отказ в той же транзакции.
func (s *LinkRepositoryIntegrationTestSuite) TestSaveUserLink_LiftsSuppression() {
	supType := "related"
	s.Require().NoError(s.repo.SaveSuppression(s.ctx,
		link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)))

	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.8)
	md, _ := link.NewMetadata(nil)
	manual := link.NewLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)

	_, created, err := s.repo.SaveUserLink(s.ctx, manual)
	s.Require().NoError(err)
	s.True(created)

	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Empty(sups, "the rejection must be lifted by manual creation")
}

// TestSuppressionCascadeOnNoteDelete — удаление заметки уносит её отказы.
func (s *LinkRepositoryIntegrationTestSuite) TestSuppressionCascadeOnNoteDelete() {
	supType := "related"
	s.Require().NoError(s.repo.SaveSuppression(s.ctx,
		link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)))

	// Каскад живёт в FK notes→link_suppressions, который создаёт миграция 034.
	// В тесте AutoMigrate создаёт тот же FK через теги модели.
	s.Require().NoError(s.db.Exec("DELETE FROM notes WHERE id = ?", s.sourceNote.ID()).Error)

	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.targetNote.ID()})
	s.Require().NoError(err)
	s.Empty(sups, "note deletion must cascade to its rejections")
}

// TestDeleteAndSuppress_AlreadyDeleted — повторный delete/suppress той же
// строки идемпотентен: отказ записывается, ошибки нет (гонка DELETE-запросов).
func (s *LinkRepositoryIntegrationTestSuite) TestDeleteAndSuppress_AlreadyDeleted() {
	linkType, _ := link.NewLinkType("related")
	weight, _ := link.NewWeight(0.6)
	md, _ := link.NewMetadata(nil)
	gamma := link.NewGammaLink(s.sourceNote.ID(), s.targetNote.ID(), linkType, weight, md)
	s.Require().NoError(s.repo.Save(s.ctx, gamma))

	supType := "related"
	sup := link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), &supType, nil)
	s.Require().NoError(s.repo.DeleteAndSuppress(s.ctx, gamma, sup))
	// The row is already gone — a second request must still succeed.
	s.Require().NoError(s.repo.DeleteAndSuppress(s.ctx, gamma, sup))

	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Len(sups, 1, "duplicate delete must not duplicate the rejection")
}

// TestSuppression_NullTypeBlocksEverything — link_type NULL переживает
// round-trip через БД и блокирует любой тип предложения на паре.
func (s *LinkRepositoryIntegrationTestSuite) TestSuppression_NullTypeBlocksEverything() {
	s.Require().NoError(s.repo.SaveSuppression(s.ctx,
		link.NewSuppression(s.sourceNote.ID(), s.targetNote.ID(), nil, nil)))

	sups, err := s.repo.FindSuppressionsForNotes(s.ctx, []uuid.UUID{s.sourceNote.ID()})
	s.Require().NoError(err)
	s.Require().Len(sups, 1)
	s.Nil(sups[0].LinkType(), "NULL link_type must round-trip as nil")
	s.True(sups[0].Blocks(s.sourceNote.ID(), s.targetNote.ID(), "related"))
	s.True(sups[0].Blocks(s.targetNote.ID(), s.sourceNote.ID(), "dependency"),
		"untyped rejection must block every type in either direction")
}

// Запускаем тесты
func TestLinkRepositoryIntegrationSuite(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	suite.Run(t, new(LinkRepositoryIntegrationTestSuite))
}
