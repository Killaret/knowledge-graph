package recommendation

import (
	"bytes"
	"sort"

	"github.com/google/uuid"
)

// gammaCandidate is an unordered candidate pair with its cosine score.
// a and b are normalized: a is the smaller UUID (same ordering as
// link.NormalizePair), so a candidate is comparable and usable as a map key.
type gammaCandidate struct {
	a, b  uuid.UUID
	score float64
}

func lessUUID(a, b uuid.UUID) bool {
	return bytes.Compare(a[:], b[:]) < 0
}

// selectGlobalGammaPairs implements owner decisions 153 and 157: the global
// deterministic selection. Candidates are sorted by score descending with the
// pair key as the deterministic tiebreak; a pair enters only when BOTH
// endpoints currently have fewer than maxNeighbors gamma neighbours, counting
// every live gamma edge incident to the note in either direction. This is a
// global confidence-bounded greedy fill, not an independent per-source top-k:
// the outcome does not depend on the input slice order.
func selectGlobalGammaPairs(candidates []gammaCandidate, maxNeighbors int) []gammaCandidate {
	if maxNeighbors <= 0 {
		return nil
	}
	sorted := make([]gammaCandidate, len(candidates))
	copy(sorted, candidates)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].score != sorted[j].score {
			return sorted[i].score > sorted[j].score
		}
		if c := bytes.Compare(sorted[i].a[:], sorted[j].a[:]); c != 0 {
			return c < 0
		}
		return bytes.Compare(sorted[i].b[:], sorted[j].b[:]) < 0
	})

	degree := make(map[uuid.UUID]int)
	var selected []gammaCandidate
	for _, c := range sorted {
		if degree[c.a] >= maxNeighbors || degree[c.b] >= maxNeighbors {
			continue
		}
		selected = append(selected, c)
		degree[c.a]++
		degree[c.b]++
	}
	return selected
}
