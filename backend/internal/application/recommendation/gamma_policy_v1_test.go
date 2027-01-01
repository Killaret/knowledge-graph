package recommendation

import (
	"context"
	"sort"
	"testing"

	"knowledge-graph/internal/domain/link"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Политика gamma v1 — wiring-тесты на фейках (решения 153/155/157).
// Фейки вместо моков: алгоритм проверяется поведением, а не формой вызовов —
// иначе перестройка внутреннего пути ломала бы тесты без изменения семантики.

type fakeEmbeddingRepo struct {
	similar map[uuid.UUID][]SimilarNote
	// последний лимит batch-перечисления — доказательство полноты пула
	lastBatchLimit int
}

func (f *fakeEmbeddingRepo) FindSimilarNotes(ctx context.Context, noteID uuid.UUID, limit int) ([]SimilarNote, error) {
	all := f.similar[noteID]
	if len(all) > limit {
		return all[:limit], nil
	}
	return all, nil
}

func (f *fakeEmbeddingRepo) FindSimilarNotesBatch(ctx context.Context, noteIDs []uuid.UUID, limit int) (map[uuid.UUID][]SimilarNote, error) {
	f.lastBatchLimit = limit
	out := make(map[uuid.UUID][]SimilarNote, len(noteIDs))
	for _, id := range noteIDs {
		all := f.similar[id]
		if len(all) > limit {
			all = all[:limit]
		}
		out[id] = all
	}
	return out, nil
}

type fakeLinkRepo struct {
	links        []*link.Link
	suppressions []*link.Suppression
}

func (f *fakeLinkRepo) Save(ctx context.Context, l *link.Link) error {
	f.links = append(f.links, l)
	return nil
}
func (f *fakeLinkRepo) Update(ctx context.Context, l *link.Link) error { return nil }
func (f *fakeLinkRepo) Delete(ctx context.Context, id uuid.UUID) error { return nil }
func (f *fakeLinkRepo) DeleteBySource(ctx context.Context, sourceID uuid.UUID) error {
	return nil
}
func (f *fakeLinkRepo) FindByID(ctx context.Context, id uuid.UUID) (*link.Link, error) {
	for _, l := range f.links {
		if l.ID() == id {
			return l, nil
		}
	}
	return nil, link.ErrLinkNotFound
}
func (f *fakeLinkRepo) FindBySource(ctx context.Context, sourceID uuid.UUID) ([]*link.Link, error) {
	var out []*link.Link
	for _, l := range f.links {
		if l.SourceNoteID() == sourceID {
			out = append(out, l)
		}
	}
	return out, nil
}
func (f *fakeLinkRepo) FindByTarget(ctx context.Context, targetID uuid.UUID) ([]*link.Link, error) {
	var out []*link.Link
	for _, l := range f.links {
		if l.TargetNoteID() == targetID {
			out = append(out, l)
		}
	}
	return out, nil
}
func (f *fakeLinkRepo) FindBySourceIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	out := map[uuid.UUID][]*link.Link{}
	for _, id := range ids {
		rows, _ := f.FindBySource(ctx, id)
		out[id] = rows
	}
	return out, nil
}
func (f *fakeLinkRepo) FindByTargetIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	out := map[uuid.UUID][]*link.Link{}
	for _, id := range ids {
		rows, _ := f.FindByTarget(ctx, id)
		out[id] = rows
	}
	return out, nil
}
func (f *fakeLinkRepo) FindAll(ctx context.Context) ([]*link.Link, error) { return f.links, nil }
func (f *fakeLinkRepo) FindAllPaginated(ctx context.Context, limit, offset int) ([]*link.Link, int64, error) {
	return f.links, int64(len(f.links)), nil
}
func (f *fakeLinkRepo) FindSuppressionsForNotes(ctx context.Context, ids []uuid.UUID) ([]*link.Suppression, error) {
	return f.suppressions, nil
}

func (f *fakeLinkRepo) FindByPair(ctx context.Context, sourceID, targetID uuid.UUID) ([]*link.Link, error) {
	var out []*link.Link
	for _, l := range f.links {
		if l.SourceNoteID() == sourceID && l.TargetNoteID() == targetID {
			out = append(out, l)
		}
	}
	return out, nil
}
func (f *fakeLinkRepo) SaveUserLink(ctx context.Context, l *link.Link) (*link.Link, bool, error) {
	f.links = append(f.links, l)
	return l, true, nil
}
func (f *fakeLinkRepo) DeleteAndSuppress(ctx context.Context, l *link.Link, s *link.Suppression) error {
	return nil
}
func (f *fakeLinkRepo) SaveSuppression(ctx context.Context, s *link.Suppression) error {
	f.suppressions = append(f.suppressions, s)
	return nil
}

func gammaTestIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.MustParse("00000000-0000-0000-0000-" + pad12(i+1))
	}
	return ids
}

func mustLinkType(t *testing.T, v string) link.LinkType {
	t.Helper()
	lt, err := link.NewLinkType(v)
	require.NoError(t, err)
	return lt
}

func mustWeight(t *testing.T, v float64) link.Weight {
	t.Helper()
	w, err := link.NewWeight(v)
	require.NoError(t, err)
	return w
}

func mustMetadata(t *testing.T) link.Metadata {
	t.Helper()
	m, err := link.NewMetadata(map[string]interface{}{"source": "test"})
	require.NoError(t, err)
	return m
}

func manualLink(t *testing.T, a, b uuid.UUID, linkType string) *link.Link {
	t.Helper()
	return link.NewLink(a, b, mustLinkType(t, linkType), mustWeight(t, 1), mustMetadata(t))
}

func gammaRow(t *testing.T, a, b uuid.UUID, score float64) *link.Link {
	t.Helper()
	return link.NewGammaLink(a, b, mustLinkType(t, "related"), mustWeight(t, score), mustMetadata(t))
}

func pairSetOf(links []*link.Link) map[[2]uuid.UUID]bool {
	out := map[[2]uuid.UUID]bool{}
	for _, l := range links {
		a, b := link.NormalizePair(l.SourceNoteID(), l.TargetNoteID())
		out[[2]uuid.UUID{a, b}] = true
	}
	return out
}

// W1 (решение 155): ручная user/parent закрывает unordered-пару для gamma,
// хотя тип gamma-предложения — related. Старая логика блокировала только related.
func TestPolicyV1_ManualParentBlocksGamma(t *testing.T) {
	ids := gammaTestIDs(2)
	a, b := ids[0], ids[1]
	emb := &fakeEmbeddingRepo{similar: map[uuid.UUID][]SimilarNote{
		a: {{NoteID: b, Score: 0.9}},
		b: {{NoteID: a, Score: 0.9}},
	}}
	repo := &fakeLinkRepo{links: []*link.Link{manualLink(t, a, b, "parent")}}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)

	created, err := gen.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	total := 0
	for _, ls := range created {
		total += len(ls)
	}
	assert.Zero(t, total, "ручная parent-связь обязана закрыть пару для gamma")
}

// W2 (п.4 постановки): полная регенерация не вправе обрезать кандидатов пулом
// cap+margin — лимит перечисления обязан покрывать весь корпус.
func TestPolicyV1_RegenerationRequestsFullPool(t *testing.T) {
	ids := gammaTestIDs(30)
	emb := &fakeEmbeddingRepo{similar: map[uuid.UUID][]SimilarNote{}}
	repo := &fakeLinkRepo{}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	_, err := gen.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, emb.lastBatchLimit, len(ids),
		"пул обязан покрывать весь корпус: запрошено %d при %d заметках", emb.lastBatchLimit, len(ids))
}

// W3 (решение 157): порядок входного слайса заметок не влияет на отобранное
// множество — глобальный детерминированный отбор, не гонка reserved.
func TestPolicyV1_GenerationOrderIndependent(t *testing.T) {
	ids := gammaTestIDs(9)
	sim := map[uuid.UUID][]SimilarNote{}
	for i, x := range ids {
		for j, y := range ids {
			if i == j {
				continue
			}
			sim[x] = append(sim[x], SimilarNote{NoteID: y, Score: 0.5 + float64((i*j+j)%13)*0.01})
		}
	}
	build := func() (*fakeLinkRepo, *GammaLinkGenerator) {
		emb := &fakeEmbeddingRepo{similar: sim}
		repo := &fakeLinkRepo{}
		return repo, NewGammaLinkGenerator(emb, repo, 6, 0.42)
	}
	repoA, genA := build()
	_, err := genA.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	reversed := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		reversed[len(ids)-1-i] = id
	}
	repoB, genB := build()
	_, err = genB.GenerateForNotes(context.Background(), reversed)
	require.NoError(t, err)
	setA := pairSetOf(repoA.links)
	setB := pairSetOf(repoB.links)
	require.Equal(t, len(setA), len(setB), "число рёбер обязано совпасть при перестановке входа")
	for p := range setA {
		assert.True(t, setB[p], "пара %v отсутствует при перестановке входа", p)
	}
}

// W4 (п.2/153): инкрементальный путь — цель с 6 gamma-соседями закрыта.
func TestPolicyV1_IncrementalTargetDegreeCap(t *testing.T) {
	ids := gammaTestIDs(9)
	target := ids[0]
	source := ids[8]
	var rows []*link.Link
	for i := 1; i <= 6; i++ {
		if i%2 == 0 {
			rows = append(rows, gammaRow(t, ids[i], target, 0.7))
		} else {
			rows = append(rows, gammaRow(t, target, ids[i], 0.7))
		}
	}
	repo := &fakeLinkRepo{links: rows}
	emb := &fakeEmbeddingRepo{similar: map[uuid.UUID][]SimilarNote{
		source: {{NoteID: target, Score: 0.95}},
	}}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	created, err := gen.GenerateForNote(context.Background(), source)
	require.NoError(t, err)
	assert.Empty(t, created, "у цели 6 gamma-соседей — седьмое ребро создаваться не должно")
}

// W5: инкрементальный путь — источник с 6 ВХОДЯЩИМИ gamma закрыт.
// Мутация «считать только исходящие» здесь обязана краснеть.
func TestPolicyV1_IncrementalSourceDegreeCapIncoming(t *testing.T) {
	ids := gammaTestIDs(9)
	source := ids[0]
	var rows []*link.Link
	for i := 1; i <= 6; i++ {
		rows = append(rows, gammaRow(t, ids[i], source, 0.7)) // все ВХОДЯЩИЕ для source
	}
	repo := &fakeLinkRepo{links: rows}
	emb := &fakeEmbeddingRepo{similar: map[uuid.UUID][]SimilarNote{
		source: {{NoteID: ids[7], Score: 0.95}, {NoteID: ids[8], Score: 0.9}},
	}}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	created, err := gen.GenerateForNote(context.Background(), source)
	require.NoError(t, err)
	assert.Empty(t, created, "у источника 6 входящих gamma — потолок достигнут")
}

// W6 (155): ручная связь слоты НЕ занимает.
func TestPolicyV1_ManualLinksDoNotConsumeSlots(t *testing.T) {
	ids := gammaTestIDs(14)
	hub := ids[0]
	var rows []*link.Link
	for i := 1; i <= 6; i++ {
		rows = append(rows, manualLink(t, hub, ids[i], "parent"))
	}
	sim := map[uuid.UUID][]SimilarNote{}
	for i := 7; i <= 13; i++ {
		sim[hub] = append(sim[hub], SimilarNote{NoteID: ids[i], Score: 0.9 - float64(i)*0.01})
		sim[ids[i]] = append(sim[ids[i]], SimilarNote{NoteID: hub, Score: 0.9 - float64(i)*0.01})
	}
	repo := &fakeLinkRepo{links: rows}
	emb := &fakeEmbeddingRepo{similar: sim}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	_, err := gen.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	degree := 0
	for _, l := range repo.links {
		if !l.SourceType().IsGamma() {
			continue
		}
		if l.SourceNoteID() == hub || l.TargetNoteID() == hub {
			degree++
		}
	}
	assert.Equal(t, 6, degree, "6 ручных не занимают слоты — gamma-соседей обязано быть ровно 6")
}

// W7: PlanForNotes и GenerateForNotes на одном снимке — одно множество пар.
func TestPolicyV1_PlanEqualsGenerate(t *testing.T) {
	ids := gammaTestIDs(8)
	sim := map[uuid.UUID][]SimilarNote{}
	for i, x := range ids {
		for j, y := range ids {
			if i != j {
				sim[x] = append(sim[x], SimilarNote{NoteID: y, Score: 0.6 + float64((i*3+j)%7)*0.02})
			}
		}
	}
	emb := &fakeEmbeddingRepo{similar: sim}
	repo := &fakeLinkRepo{}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	planned, _, err := gen.PlanForNotes(context.Background(), ids)
	require.NoError(t, err)
	_, err = gen.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	var plannedFlat []*link.Link
	keys := make([]uuid.UUID, 0, len(planned))
	for k := range planned {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return lessUUID(keys[i], keys[j]) })
	for _, k := range keys {
		plannedFlat = append(plannedFlat, planned[k]...)
	}
	assert.Equal(t, pairSetOf(plannedFlat), pairSetOf(repo.links))
}

// W8 (MODEL-2-REGEN-1): пара с score в [0.42, 0.6) и свободными слотами степени
// обязана войти в граф — канонический порог 0.42 (решение 157), а не исторический 0.6.
// Контрольная регенерация 2026-12-31 молча шла с эффективным 0.6 и потеряла 68
// содержательных пар 0.4203…0.5999 — этому тесту такой прогон красен.
// Мутационная проверка: порог конструктора 0.42 → 0.6 делает тест красным.
func TestPolicyV1_ThresholdAdmitsSub06Pair(t *testing.T) {
	ids := gammaTestIDs(4)
	a, b := ids[0], ids[1]
	c, d := ids[2], ids[3]
	emb := &fakeEmbeddingRepo{similar: map[uuid.UUID][]SimilarNote{
		a: {{NoteID: b, Score: 0.45}},
		b: {{NoteID: a, Score: 0.45}},
		c: {{NoteID: d, Score: 0.419}},
		d: {{NoteID: c, Score: 0.419}},
	}}
	repo := &fakeLinkRepo{}
	gen := NewGammaLinkGenerator(emb, repo, 6, 0.42)
	created, err := gen.GenerateForNotes(context.Background(), ids)
	require.NoError(t, err)
	pairs := map[[2]uuid.UUID]bool{}
	total := 0
	for _, ls := range created {
		for _, l := range ls {
			pa, pb := link.NormalizePair(l.SourceNoteID(), l.TargetNoteID())
			pairs[[2]uuid.UUID{pa, pb}] = true
			total++
		}
	}
	pa, pb := link.NormalizePair(a, b)
	assert.True(t, pairs[[2]uuid.UUID{pa, pb}],
		"пара 0.45 со свободными слотами степени обязана войти в граф при каноническом пороге 0.42")
	pc, pd := link.NormalizePair(c, d)
	assert.False(t, pairs[[2]uuid.UUID{pc, pd}],
		"пара 0.419 ниже порога 0.42 входить не должна — граница проверяется с двух сторон")
	assert.Equal(t, 1, total, "ровно одна пара из двух кандидатских проходит порог")
}
