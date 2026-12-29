package recommendation

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Тесты чистой функции глобального отбора gamma-пар — решения 153/157:
// настоящий потолок 6 различных gamma-соседей с ОБЕИХ сторон, глобальный
// детерминированный отбор по убыванию косинуса с ключом пары как tiebreak.
// Написаны до реализации — красное состояние доказано компиляцией.

func uuidFromInt(t *testing.T, n int) uuid.UUID {
	t.Helper()
	u, err := uuid.Parse("00000000-0000-0000-0000-" + pad12(n))
	require.NoError(t, err)
	return u
}

func pad12(n int) string {
	s := "000000000000" + itoa(n)
	return s[len(s)-12:]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func pairOf(a, b uuid.UUID, score float64) gammaCandidate {
	if lessUUID(a, b) {
		return gammaCandidate{a: a, b: b, score: score}
	}
	return gammaCandidate{a: b, b: a, score: score}
}

// AC1: хаб с 8 кандидатами выше порога получает ровно 6 gamma-соседей.
// UUID хаба БОЛЬШЕ всех соседей — по канону меньший UUID источник, значит
// все рёбра входящие для хаба: мутация «считать только исходящие» дала бы 8.
func TestSelectGlobalGammaPairsTrueNeighborCap(t *testing.T) {
	hub := uuidFromInt(t, 100) // больше всех соседей 1..8
	var candidates []gammaCandidate
	for i := 1; i <= 8; i++ {
		candidates = append(candidates, pairOf(hub, uuidFromInt(t, i), 0.9-float64(i)*0.01))
	}
	selected := selectGlobalGammaPairs(candidates, 6)
	degree := map[uuid.UUID]int{}
	for _, c := range selected {
		degree[c.a]++
		degree[c.b]++
	}
	assert.LessOrEqual(t, degree[hub], 6, "хаб обязан иметь не больше 6 gamma-соседей, получено %d", degree[hub])
	assert.Equal(t, 6, degree[hub], "лимит заполняется полностью — 6 strongest")
	// шесть сильнейших: соседи 1..6, соседи 7 и 8 вне графа
	for i := 1; i <= 6; i++ {
		assert.Equal(t, 1, degree[uuidFromInt(t, i)], "сосед %d обязан войти", i)
	}
	assert.Zero(t, degree[uuidFromInt(t, 7)])
	assert.Zero(t, degree[uuidFromInt(t, 8)])
}

// AC1: потолок действует на ОБА конца — не только на хаб.
// Звезда из двух хабов: как только второй хаб заполнен, его пары отбрасываются.
func TestSelectGlobalGammaPairsCapOnBothEnds(t *testing.T) {
	h1 := uuidFromInt(t, 100)
	h2 := uuidFromInt(t, 101)
	var candidates []gammaCandidate
	// h1-h2 сильнейшая пара — занимает по слоту у обоих
	candidates = append(candidates, pairOf(h1, h2, 0.99))
	for i := 1; i <= 7; i++ {
		candidates = append(candidates, pairOf(h1, uuidFromInt(t, i), 0.9-float64(i)*0.001))
		candidates = append(candidates, pairOf(h2, uuidFromInt(t, i+20), 0.8-float64(i)*0.001))
	}
	selected := selectGlobalGammaPairs(candidates, 6)
	degree := map[uuid.UUID]int{}
	for _, c := range selected {
		degree[c.a]++
		degree[c.b]++
	}
	assert.Equal(t, 6, degree[h1], "h1: слот занят h2 + пять соседей")
	assert.Equal(t, 6, degree[h2], "h2: слот занят h1 + пять соседей")
	total := len(selected)
	assert.Equal(t, 11, total, "1 + 5 + 5 рёбер, overlap-пара h1h2 посчитана один раз")
}

// AC4: порядок входного слайса кандидатов не влияет на отобранное множество.
func TestSelectGlobalGammaPairsOrderIndependent(t *testing.T) {
	var candidates []gammaCandidate
	for i := 1; i <= 9; i++ {
		for j := i + 1; j <= 9; j++ {
			candidates = append(candidates, pairOf(uuidFromInt(t, i), uuidFromInt(t, j), 0.5+float64((i*j)%13)*0.01))
		}
	}
	first := selectGlobalGammaPairs(candidates, 6)
	// перестановка в обратном порядке
	var reversed []gammaCandidate
	for i := len(candidates) - 1; i >= 0; i-- {
		reversed = append(reversed, candidates[i])
	}
	second := selectGlobalGammaPairs(reversed, 6)
	require.Equal(t, len(first), len(second), "число отобранных пар обязано совпасть")
	setA := map[gammaCandidate]bool{}
	for _, c := range first {
		setA[c] = true
	}
	for _, c := range second {
		assert.True(t, setA[c], "пара %v есть во втором прогоне, но нет в первом", c)
	}
}

// AC4: равные score — детерминированный tiebreak по ключу пары, а не порядок.
func TestSelectGlobalGammaPairsDeterministicTiebreak(t *testing.T) {
	hub := uuidFromInt(t, 100)
	var candidates []gammaCandidate
	for i := 1; i <= 8; i++ {
		candidates = append(candidates, pairOf(hub, uuidFromInt(t, i), 0.77)) // все равны
	}
	first := selectGlobalGammaPairs(candidates, 6)
	var reversed []gammaCandidate
	for i := len(candidates) - 1; i >= 0; i-- {
		reversed = append(reversed, candidates[i])
	}
	second := selectGlobalGammaPairs(reversed, 6)
	require.Equal(t, len(first), len(second))
	for i := range first {
		assert.Equal(t, first[i], second[i], "позиция %d обязана совпасть при перестановке входа", i)
	}
	// при равных score выигрывают меньшие ключи пары: соседи 1..6, не 3..8
	degree := map[uuid.UUID]int{}
	for _, c := range first {
		degree[c.a]++
		degree[c.b]++
	}
	assert.Equal(t, 1, degree[uuidFromInt(t, 1)])
	assert.Zero(t, degree[uuidFromInt(t, 8)])
}

// AC1: глобальный отбор — не независимый top-k источника. Контрольный случай:
// A-B .9, A-C .85, B-C .8 при лимите 1 — после AB оба конца заполнены,
// BC отбрасывается несмотря на свободу C... нет: C свободен, но B занят.
func TestSelectGlobalGammaPairsGlobalNotPerSource(t *testing.T) {
	a := uuidFromInt(t, 1)
	b := uuidFromInt(t, 2)
	c := uuidFromInt(t, 3)
	selected := selectGlobalGammaPairs([]gammaCandidate{
		pairOf(a, b, 0.9),
		pairOf(a, c, 0.85),
		pairOf(b, c, 0.8),
	}, 1)
	require.Len(t, selected, 1, "лимит 1: AB занимает оба конца, AC и BC отброшены")
	assert.Equal(t, pairOf(a, b, 0.9), selected[0])
}

// AC1: ноль и отрицательный лимит — пустой отбор (сторож на уровне конфига,
// но функция обязана быть безопасной).
func TestSelectGlobalGammaPairsZeroCap(t *testing.T) {
	selected := selectGlobalGammaPairs([]gammaCandidate{
		pairOf(uuidFromInt(t, 1), uuidFromInt(t, 2), 0.9),
	}, 0)
	assert.Empty(t, selected)
}
