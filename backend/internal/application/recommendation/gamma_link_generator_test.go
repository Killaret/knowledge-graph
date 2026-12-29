package recommendation

import (
	"bytes"
	"context"
	"testing"

	"knowledge-graph/internal/domain/link"
	"knowledge-graph/internal/domain/note"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockEmbeddingRepoForGamma struct{ mock.Mock }

func (m *mockEmbeddingRepoForGamma) FindSimilarNotes(ctx context.Context, noteID uuid.UUID, limit int) ([]SimilarNote, error) {
	args := m.Called(ctx, noteID, limit)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]SimilarNote), args.Error(1)
}

func (m *mockEmbeddingRepoForGamma) FindSimilarNotesBatch(ctx context.Context, noteIDs []uuid.UUID, limit int) (map[uuid.UUID][]SimilarNote, error) {
	args := m.Called(ctx, noteIDs, limit)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(map[uuid.UUID][]SimilarNote), args.Error(1)
}

type mockBatchLinkRepoForGamma struct{ mock.Mock }

func (m *mockBatchLinkRepoForGamma) Save(ctx context.Context, l *link.Link) error {
	return m.Called(ctx, l).Error(0)
}

func (m *mockBatchLinkRepoForGamma) Update(ctx context.Context, l *link.Link) error {
	return m.Called(ctx, l).Error(0)
}

func (m *mockBatchLinkRepoForGamma) FindByID(ctx context.Context, id uuid.UUID) (*link.Link, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) FindBySource(ctx context.Context, sourceID uuid.UUID) ([]*link.Link, error) {
	args := m.Called(ctx, sourceID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) FindByTarget(ctx context.Context, targetID uuid.UUID) ([]*link.Link, error) {
	args := m.Called(ctx, targetID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) Delete(ctx context.Context, id uuid.UUID) error {
	return m.Called(ctx, id).Error(0)
}

func (m *mockBatchLinkRepoForGamma) DeleteBySource(ctx context.Context, sourceID uuid.UUID) error {
	return m.Called(ctx, sourceID).Error(0)
}

func (m *mockBatchLinkRepoForGamma) FindAll(ctx context.Context) ([]*link.Link, error) {
	args := m.Called(ctx)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) FindAllPaginated(ctx context.Context, limit, offset int) ([]*link.Link, int64, error) {
	args := m.Called(ctx, limit, offset)
	if args.Get(0) == nil {
		return nil, args.Get(1).(int64), args.Error(2)
	}
	return args.Get(0).([]*link.Link), args.Get(1).(int64), args.Error(2)
}

func (m *mockBatchLinkRepoForGamma) FindBySourceIDs(ctx context.Context, sourceIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	args := m.Called(ctx, sourceIDs)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(map[uuid.UUID][]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) FindByTargetIDs(ctx context.Context, targetIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	args := m.Called(ctx, targetIDs)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(map[uuid.UUID][]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) FindByPair(ctx context.Context, sourceID, targetID uuid.UUID) ([]*link.Link, error) {
	args := m.Called(ctx, sourceID, targetID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*link.Link), args.Error(1)
}

func (m *mockBatchLinkRepoForGamma) SaveUserLink(ctx context.Context, l *link.Link) (*link.Link, bool, error) {
	args := m.Called(ctx, l)
	if args.Get(0) == nil {
		return nil, args.Bool(1), args.Error(2)
	}
	return args.Get(0).(*link.Link), args.Bool(1), args.Error(2)
}

func (m *mockBatchLinkRepoForGamma) DeleteAndSuppress(ctx context.Context, l *link.Link, s *link.Suppression) error {
	return m.Called(ctx, l, s).Error(0)
}

func (m *mockBatchLinkRepoForGamma) SaveSuppression(ctx context.Context, s *link.Suppression) error {
	return m.Called(ctx, s).Error(0)
}

func (m *mockBatchLinkRepoForGamma) FindSuppressionsForNotes(ctx context.Context, noteIDs []uuid.UUID) ([]*link.Suppression, error) {
	args := m.Called(ctx, noteIDs)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*link.Suppression), args.Error(1)
}

func newNote(t *testing.T, title string) *note.Note {
	titleV, err := note.NewTitle(title)
	assert.NoError(t, err)
	content, err := note.NewContent("content")
	assert.NoError(t, err)
	metadata, err := note.NewMetadata(nil)
	assert.NoError(t, err)
	return note.NewNote(titleV, content, note.MustType("star"), metadata)
}

// gammaPeer returns the opposite endpoint of a canonical gamma row. The
// persisted row direction is smaller UUID -> larger UUID; the candidate for
// whose embedding row the pair was selected can sit on either side.
func gammaPeer(l *link.Link, noteID uuid.UUID) uuid.UUID {
	if l.SourceNoteID() == noteID {
		return l.TargetNoteID()
	}
	return l.SourceNoteID()
}

func TestGammaLinkGenerator_RespectsMaxOutDegree(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	target1 := uuid.New()
	target2 := uuid.New()
	target3 := uuid.New()

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: target1, Score: 0.9},
		{NoteID: target2, Score: 0.8},
		{NoteID: target3, Score: 0.7},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		l := args.Get(1).(*link.Link)
		saved = append(saved, l)
	}).Return(nil)

	_, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)

	assert.Len(t, saved, 2)
	assert.Equal(t, target1, gammaPeer(saved[0], sourceID))
	assert.Equal(t, target2, gammaPeer(saved[1], sourceID))
	assert.Equal(t, "related", saved[0].LinkType().String())
	assert.Equal(t, "gamma", saved[0].SourceType().String())
	assert.InDelta(t, 0.9, saved[0].Weight().Value(), 0.0001)
	embRepo.AssertExpectations(t)
	linkRepo.AssertExpectations(t)
}

func TestGammaLinkGenerator_SkipsSelfLoopsAndExistingLinks(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 3, 0.6)

	sourceID := uuid.New()
	target1 := uuid.New()
	target2 := sourceID
	target3 := uuid.New()

	linkType, err := link.NewLinkType("related")
	assert.NoError(t, err)
	weight, err := link.NewWeight(0.6)
	assert.NoError(t, err)
	metadata, err := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	assert.NoError(t, err)
	existing := link.NewGammaLink(sourceID, target1, linkType, weight, metadata)

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 21).Return([]SimilarNote{
		{NoteID: target1, Score: 0.9},
		{NoteID: target2, Score: 0.85},
		{NoteID: target3, Score: 0.7},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{existing}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		l := args.Get(1).(*link.Link)
		saved = append(saved, l)
	}).Return(nil)

	_, err = gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)

	// target1 already exists, target2 is a self-loop, only target3 should be created.
	assert.Len(t, saved, 1)
	assert.Equal(t, target3, gammaPeer(saved[0], sourceID))
}

func TestGammaLinkGenerator_EnforcesMinScore(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 5, 0.6)

	sourceID := uuid.New()
	targetHigh := uuid.New()
	targetEdge := uuid.New()
	targetLow := uuid.New()

	// Candidates at 0.9 / 0.65 / 0.4 with threshold 0.6: the third must not
	// become a link even though it is a nearest neighbour.
	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 23).Return([]SimilarNote{
		{NoteID: targetHigh, Score: 0.9},
		{NoteID: targetEdge, Score: 0.65},
		{NoteID: targetLow, Score: 0.4},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		l := args.Get(1).(*link.Link)
		saved = append(saved, l)
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	assert.Len(t, created, 2)
	assert.Len(t, saved, 2)
	assert.NotEqual(t, targetLow, gammaPeer(saved[0], sourceID))
	assert.NotEqual(t, targetLow, gammaPeer(saved[1], sourceID))
}

func TestGammaLinkGenerator_IdempotentSecondRun(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	target := uuid.New()

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: target, Score: 0.9},
	}, nil)

	// First run: no existing links, one created.
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{}, nil).Once()
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{}, nil).Once()
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Return(nil).Once()

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	assert.Len(t, created, 1)

	// Second run: the link from the first run is found and nothing is saved.
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{created[0].SourceNoteID(): {created[0]}}, nil).Once()
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{}, nil).Once()

	created, err = gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	assert.Empty(t, created)
	linkRepo.AssertExpectations(t)
}

func TestGammaLinkGenerator_BatchCreatesAtMostMaxOutDegreePerNote(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 1, 0.6)

	noteA := uuid.New()
	noteB := uuid.New()
	targetA := uuid.New()
	targetB := uuid.New()
	extraA := uuid.New()

	embRepo.On("FindSimilarNotesBatch", context.Background(), []uuid.UUID{noteA, noteB}, mock.Anything).Return(map[uuid.UUID][]SimilarNote{
		noteA: {{NoteID: targetA, Score: 0.9}, {NoteID: extraA, Score: 0.8}},
		noteB: {{NoteID: targetB, Score: 0.85}},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), []uuid.UUID{noteA, noteB}).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), []uuid.UUID{noteA, noteB}).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{noteA, noteB}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		l := args.Get(1).(*link.Link)
		saved = append(saved, l)
	}).Return(nil)

	_, err := gen.GenerateForNotes(context.Background(), []uuid.UUID{noteA, noteB})
	assert.NoError(t, err)

	assert.Len(t, saved, 2)
	// MODEL-2-CAL-2: каноническое направление и порядок не гарантированы —
	// сравнение по множеству пар, не по позициям.
	pairs := map[[2]uuid.UUID]bool{}
	for _, l := range saved {
		pairs[[2]uuid.UUID{gammaPeer(l, noteA), noteA}] = true
		pairs[[2]uuid.UUID{gammaPeer(l, noteB), noteB}] = true
	}
	seen := map[uuid.UUID]uuid.UUID{}
	for _, l := range saved {
		for _, anchor := range []uuid.UUID{noteA, noteB} {
			if l.SourceNoteID() == anchor || l.TargetNoteID() == anchor {
				seen[anchor] = gammaPeer(l, anchor)
			}
		}
	}
	assert.Equal(t, targetA, seen[noteA])
	assert.Equal(t, targetB, seen[noteB])
}

// A manual (user-created) link to a target blocks a gamma link to the same
// target — automatic links must never duplicate manual ones.
func TestGammaLinkGenerator_ManualLinkBlocksTarget(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	manualTarget := uuid.New()
	freeTarget := uuid.New()

	lt, _ := link.NewLinkType("related")
	w, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(nil)
	manual := link.NewLink(sourceID, manualTarget, lt, w, md) // source_type = user

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: manualTarget, Score: 0.95},
		{NoteID: freeTarget, Score: 0.9},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{manual}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	require.Len(t, created, 1)
	assert.Equal(t, freeTarget, gammaPeer(created[0], sourceID))
	assert.Equal(t, "gamma", created[0].SourceType().String())
}

// Regression for the candidate-pool truncation defect: the generator used to
// request exactly maxOutDegree similar notes, so a candidate discarded by
// filtering (manual link, suppression, self-loop) left its slot empty — no
// replacement was ever fetched. The generator must request a pool wider than
// maxOutDegree and fill freed slots with the next best candidates.
func TestGammaLinkGenerator_BlockedCandidateSlotIsFilled(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	manualTarget := uuid.New()
	freeA := uuid.New()
	freeB := uuid.New()

	lt, _ := link.NewLinkType("related")
	w, _ := link.NewWeight(0.9)
	md, _ := link.NewMetadata(nil)
	manual := link.NewLink(sourceID, manualTarget, lt, w, md) // source_type = user

	var requestedLimit int
	embRepo.On("FindSimilarNotes", context.Background(), sourceID, mock.AnythingOfType("int")).
		Run(func(args mock.Arguments) { requestedLimit = args.Get(2).(int) }).
		Return([]SimilarNote{
			{NoteID: manualTarget, Score: 0.95}, // blocked by the manual link
			{NoteID: freeA, Score: 0.9},
			{NoteID: freeB, Score: 0.85},
		}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{manual}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	// the pool request must be wider than maxOutDegree — otherwise the third
	// candidate is never even fetched from the database
	assert.Greater(t, requestedLimit, 2, "pool must be wider than maxOutDegree")
	// the blocked candidate's slot is filled by the next best candidate;
	// links are stored in canonical pair order (LINK-PAIR-1), so membership
	// is asserted direction-free
	require.Len(t, created, 2)
	hasPair := func(x, y uuid.UUID) bool {
		for _, l := range created {
			a, b := l.SourceNoteID(), l.TargetNoteID()
			if (a == x && b == y) || (a == y && b == x) {
				return true
			}
		}
		return false
	}
	assert.True(t, hasPair(sourceID, freeA), "freeA must fill the blocked slot")
	assert.True(t, hasPair(sourceID, freeB), "freeB must be the second link")
}

// A duplicate of the source embedding produces cosine score 1.0 — at the top
// of the [0,1] range — and must still create a link.
func TestGammaLinkGenerator_DuplicateEmbeddingCreatesLink(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	dup := uuid.New()

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: dup, Score: 1.0},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	require.Len(t, created, 1)
	assert.Equal(t, dup, gammaPeer(created[0], sourceID))
	assert.InDelta(t, 1.0, created[0].Weight().Value(), 0.0001)
}

// No embedding (or no neighbours at all) means no links and no error.
func TestGammaLinkGenerator_NoCandidatesNoError(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	assert.Empty(t, created)
	linkRepo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
}

// PlanForNotes (regenerate --dry-run) must ignore existing gamma links as
// blockers — they are deleted first — while manual links still block.
func TestGammaLinkGenerator_PlanForNotesIgnoresGammaOnly(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	gammaTarget := uuid.New()
	manualTarget := uuid.New()
	freeTarget := uuid.New()

	lt, _ := link.NewLinkType("related")
	w, _ := link.NewWeight(0.8)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	oldGamma := link.NewGammaLink(sourceID, gammaTarget, lt, w, md)
	manual := link.NewLink(sourceID, manualTarget, lt, w, md)

	embRepo.On("FindSimilarNotesBatch", context.Background(), []uuid.UUID{sourceID}, mock.Anything).Return(map[uuid.UUID][]SimilarNote{
		sourceID: {
			{NoteID: gammaTarget, Score: 0.95},
			{NoteID: manualTarget, Score: 0.9},
			{NoteID: freeTarget, Score: 0.85},
		},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), []uuid.UUID{sourceID}).Return(map[uuid.UUID][]*link.Link{
		sourceID: {oldGamma, manual},
	}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), []uuid.UUID{sourceID}).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)

	planned, _, err := gen.PlanForNotes(context.Background(), []uuid.UUID{sourceID})
	assert.NoError(t, err)
	// MODEL-2-CAL-2: план группируется по каноническому источнику (меньший UUID),
	// а не по входной заметке — считаем пары по всему плану.
	var flat []*link.Link
	for _, ls := range planned {
		flat = append(flat, ls...)
	}
	require.Len(t, flat, 2)
	targets := map[uuid.UUID]bool{gammaPeer(flat[0], sourceID): true, gammaPeer(flat[1], sourceID): true}
	assert.True(t, targets[gammaTarget], "gamma-blocked target must be replanned")
	assert.True(t, targets[freeTarget])
	assert.False(t, targets[manualTarget], "manual link must still block")
}

// A recorded rejection blocks the candidate — "these notes are not related".
func TestGammaLinkGenerator_SuppressionBlocksCandidate(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	rejected := uuid.New()
	freeTarget := uuid.New()

	rejectedType := "related"
	suppression := link.NewSuppression(sourceID, rejected, &rejectedType, nil)

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: rejected, Score: 0.95},
		{NoteID: freeTarget, Score: 0.9},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return([]*link.Suppression{suppression}, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	require.Len(t, created, 1)
	assert.Equal(t, freeTarget, gammaPeer(created[0], sourceID), "rejected pair must not be proposed again")
}

// Rejections are symmetric: a rejection recorded for A→B also blocks the
// B→A proposal.
func TestGammaLinkGenerator_SuppressionIsSymmetric(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	noteA := uuid.New()
	noteB := uuid.New()
	// Suppressions store the normalized pair (smaller uuid first). Force
	// noteA to be the larger uuid so the proposal direction is the reverse
	// of the stored order — a direction-only Blocks check would miss it.
	if bytes.Compare(noteA[:], noteB[:]) < 0 {
		noteA, noteB = noteB, noteA
	}

	// Rejection was recorded when the user deleted the B→A link; the model
	// now proposes A→B — still blocked.
	rejectedType := "related"
	suppression := link.NewSuppression(noteB, noteA, &rejectedType, nil)

	embRepo.On("FindSimilarNotes", context.Background(), noteA, 20).Return([]SimilarNote{
		{NoteID: noteB, Score: 0.95},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{noteA: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{noteA: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{noteA}).Return([]*link.Suppression{suppression}, nil)

	created, err := gen.GenerateForNote(context.Background(), noteA)
	assert.NoError(t, err)
	assert.Empty(t, created)
	linkRepo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
}

// A NULL-type rejection blocks any proposal; a typed rejection for another
// type does not block "related".
func TestGammaLinkGenerator_NullVsTypedSuppression(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 3, 0.6)

	sourceID := uuid.New()
	nullRejected := uuid.New()
	otherTypeRejected := uuid.New()
	freeTarget := uuid.New()

	suppressNull := link.NewSuppression(sourceID, nullRejected, nil, nil)
	customType := "custom"
	suppressCustom := link.NewSuppression(sourceID, otherTypeRejected, &customType, nil)

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 21).Return([]SimilarNote{
		{NoteID: nullRejected, Score: 0.95},
		{NoteID: otherTypeRejected, Score: 0.9},
		{NoteID: freeTarget, Score: 0.85},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(
		[]*link.Suppression{suppressNull, suppressCustom}, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	require.Len(t, created, 2)
	assert.Equal(t, otherTypeRejected, gammaPeer(created[0], sourceID),
		"a 'custom' rejection must not block a 'related' proposal")
	assert.Equal(t, freeTarget, gammaPeer(created[1], sourceID))
}

// PlanForNotes reports how many candidates were discarded by rejections —
// the regenerate --dry-run output names this count.
func TestGammaLinkGenerator_PlanForNotesCountsSuppressed(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 3, 0.6)

	sourceID := uuid.New()
	rejected := uuid.New()
	freeTarget := uuid.New()

	rejectedType := "related"
	suppression := link.NewSuppression(sourceID, rejected, &rejectedType, nil)

	embRepo.On("FindSimilarNotesBatch", context.Background(), []uuid.UUID{sourceID}, mock.Anything).Return(map[uuid.UUID][]SimilarNote{
		sourceID: {
			{NoteID: rejected, Score: 0.95},
			{NoteID: freeTarget, Score: 0.9},
		},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), []uuid.UUID{sourceID}).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), []uuid.UUID{sourceID}).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return([]*link.Suppression{suppression}, nil)

	planned, suppressedCount, err := gen.PlanForNotes(context.Background(), []uuid.UUID{sourceID})
	assert.NoError(t, err)
	assert.Equal(t, 1, suppressedCount, "dry-run must name the number of rejected candidates")
	var flat []*link.Link
	for _, ls := range planned {
		flat = append(flat, ls...)
	}
	require.Len(t, flat, 1)
	assert.Equal(t, freeTarget, gammaPeer(flat[0], sourceID))
}

// A live gamma row in the reverse direction is the same unordered pair:
// generating for the opposite endpoint must not create a second edge.
func TestGammaLinkGenerator_ReverseGammaBlocksCandidate(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.MustParse("00000000-0000-0000-0000-000000000101")
	reverseSource := uuid.MustParse("00000000-0000-0000-0000-000000000102")

	lt, _ := link.NewLinkType("related")
	w, _ := link.NewWeight(0.8)
	md, _ := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	reverse := link.NewGammaLink(reverseSource, sourceID, lt, w, md)

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: reverseSource, Score: 0.95},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{reverse}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)
	linkRepo.On("Save", mock.Anything, mock.Anything).Return(nil)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err)
	assert.Empty(t, created, "reverse-direction gamma row already is the pair's edge")
	linkRepo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
}

// In one batch run both endpoints can nominate each other. The run still
// writes one edge, in the deterministic canonical direction (smaller UUID
// source, larger UUID target).
func TestGammaLinkGenerator_BatchCreatesOneEdgePerUnorderedPair(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 1, 0.6)

	smaller := uuid.MustParse("00000000-0000-0000-0000-000000000201")
	larger := uuid.MustParse("00000000-0000-0000-0000-000000000202")
	noteIDs := []uuid.UUID{larger, smaller}

	embRepo.On("FindSimilarNotesBatch", context.Background(), noteIDs, mock.Anything).Return(map[uuid.UUID][]SimilarNote{
		larger:  {{NoteID: smaller, Score: 0.95}},
		smaller: {{NoteID: larger, Score: 0.95}},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), noteIDs).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), noteIDs).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), noteIDs).Return(nil, nil)

	var saved []*link.Link
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Run(func(args mock.Arguments) {
		saved = append(saved, args.Get(1).(*link.Link))
	}).Return(nil)

	created, err := gen.GenerateForNotes(context.Background(), noteIDs)
	assert.NoError(t, err)
	require.Len(t, saved, 1, "two nominations of one unordered pair must produce one row")
	assert.Equal(t, smaller, saved[0].SourceNoteID(), "canonical direction is smaller UUID -> larger UUID")
	assert.Equal(t, larger, saved[0].TargetNoteID())

	total := 0
	for _, links := range created {
		total += len(links)
	}
	assert.Equal(t, 1, total)
}

// A manual link that won the race during regeneration produces a
// duplicate-key error on Save — the proposal is skipped, not fatal.
func TestGammaLinkGenerator_ConcurrentManualLinkSkipsDuplicate(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.6)

	sourceID := uuid.New()
	target := uuid.New()

	embRepo.On("FindSimilarNotes", context.Background(), sourceID, 20).Return([]SimilarNote{
		{NoteID: target, Score: 0.9},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), mock.Anything).Return(map[uuid.UUID][]*link.Link{sourceID: []*link.Link{}}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), []uuid.UUID{sourceID}).Return(nil, nil)
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Return(link.ErrDuplicateLink)

	created, err := gen.GenerateForNote(context.Background(), sourceID)
	assert.NoError(t, err, "a duplicate from a concurrent manual link must not fail the run")
	// MODEL-2-CAL-2: контракт честный — возвращаются только реально сохранённые
	// строки; старый компромисс «planned even when duplicate» врал бы счётчикам
	// DP-041 и планировал бы refresh для несуществующего ребра.
	assert.Empty(t, created, "не сохранённая дубль-строка не возвращается")
}

// Full regeneration shares the same race contract as the incremental worker
// path: a duplicate reported by the atomic pair guard is skipped, not fatal.
func TestGammaLinkGenerator_FullRegenerationConcurrentDuplicateSkips(t *testing.T) {
	embRepo := new(mockEmbeddingRepoForGamma)
	linkRepo := new(mockBatchLinkRepoForGamma)
	gen := NewGammaLinkGenerator(embRepo, linkRepo, 2, 0.42)

	sourceID := uuid.New()
	target := uuid.New()
	noteIDs := []uuid.UUID{sourceID, target}

	embRepo.On("FindSimilarNotesBatch", context.Background(), noteIDs, len(noteIDs)).Return(map[uuid.UUID][]SimilarNote{
		sourceID: {{NoteID: target, Score: 0.9}},
		target:   {{NoteID: sourceID, Score: 0.9}},
	}, nil)
	linkRepo.On("FindBySourceIDs", context.Background(), noteIDs).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindByTargetIDs", context.Background(), noteIDs).Return(map[uuid.UUID][]*link.Link{}, nil)
	linkRepo.On("FindSuppressionsForNotes", context.Background(), noteIDs).Return(nil, nil)
	linkRepo.On("Save", context.Background(), mock.AnythingOfType("*link.Link")).Return(link.ErrDuplicateLink)

	created, err := gen.GenerateForNotes(context.Background(), noteIDs)
	assert.NoError(t, err, "a duplicate from a concurrent manual link must not fail full regeneration")
	total := 0
	for _, links := range created {
		total += len(links)
	}
	assert.Zero(t, total, "a skipped duplicate is not reported as created")
}
