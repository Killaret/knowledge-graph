package recommendation

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"knowledge-graph/internal/domain/link"

	"github.com/google/uuid"
)

// BatchLinkRepository extends the domain link repository with batch lookups.
type BatchLinkRepository interface {
	link.Repository
	link.SuppressionRepository
	FindBySourceIDs(ctx context.Context, sourceIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error)
	FindByTargetIDs(ctx context.Context, targetIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error)
}

// GammaLinkGenerator creates gamma (automatic, embedding-based) links for notes.
//
// Policy v1 (owner decisions 153/155/157, MODEL-2-CAL-2): the cap is a true
// ceiling of distinct gamma NEIGHBOURS counted over live gamma edges in both
// directions — not the number of pairs a note picks as a source. Any live
// manual link of any type closes its unordered pair for gamma without
// consuming cap slots. Full regeneration enumerates every candidate pair of
// the corpus above minScore and selects globally by score descending; the
// incremental path adds only edges that keep both endpoints under the cap.
// The transitive closure (migration 033, shortest paths bounded at depth 5)
// no longer motivates the cap — it remains as graph-density protection.
type GammaLinkGenerator struct {
	embeddingRepo EmbeddingRepository
	linkRepo      BatchLinkRepository
	maxNeighbors  int
	minScore      float64
}

// GammaGenerationStats is the technical decision metadata required by
// VERIFY-LOG-1 DP-041. Counts never contain note content.
type GammaGenerationStats struct {
	Candidates    int
	Created       int
	Suppressed    int
	SkippedManual int
	DegreeCapHit  bool
}

// GammaGenerationResult is GenerateForNote plus its decision metadata.
type GammaGenerationResult struct {
	Links []*link.Link
	Stats GammaGenerationStats
}

type gammaSelectionStats struct {
	candidates    int
	created       int
	suppressed    int
	skippedManual int
	degreeCapHit  bool
}

// candidatePoolMargin is how many extra similar notes the INCREMENTAL path
// fetches beyond maxNeighbors. The incremental path is best-effort by design
// (MODEL-2-CAL-2 §6): the canonical graph is rebuilt by full regeneration, so
// a bounded pool is acceptable here — candidates beyond the pool simply join
// at the next full regeneration. Full regeneration does NOT use a bounded
// pool: it enumerates the whole corpus (policy point 4).
const candidatePoolMargin = 18

// NewGammaLinkGenerator creates a generator enforcing the true-neighbour cap
// and the minimum cosine score. maxNeighbors <= 0 falls back to 6 (the config
// layer logs the guard, decision 153); minScore is clamped into [0, 1].
func NewGammaLinkGenerator(embeddingRepo EmbeddingRepository, linkRepo BatchLinkRepository, maxNeighbors int, minScore float64) *GammaLinkGenerator {
	if maxNeighbors <= 0 {
		maxNeighbors = 6
	}
	if minScore < 0 {
		minScore = 0
	}
	if minScore > 1 {
		minScore = 1
	}
	return &GammaLinkGenerator{
		embeddingRepo: embeddingRepo,
		linkRepo:      linkRepo,
		maxNeighbors:  maxNeighbors,
		minScore:      minScore,
	}
}

// pairKey is a normalized (direction-free) pair of note IDs.
type pairKey struct{ a, b uuid.UUID }

// ---------- shared filtering helpers ----------

// suppressedPairs loads rejections involving the given notes and returns the
// normalized pairs that block gamma ("related") proposals.
func (g *GammaLinkGenerator) suppressedPairs(ctx context.Context, noteIDs []uuid.UUID) (map[pairKey]bool, error) {
	suppressions, err := g.linkRepo.FindSuppressionsForNotes(ctx, noteIDs)
	if err != nil {
		return nil, err
	}
	set := make(map[pairKey]bool, len(suppressions))
	for _, s := range suppressions {
		// NULL-type rejections block any link; typed rejections block only
		// that type — the generator only ever proposes "related".
		if s.LinkType() == nil || *s.LinkType() == "related" {
			pa, pb := link.NormalizePair(s.NoteAID(), s.NoteBID())
			set[pairKey{pa, pb}] = true
		}
	}
	return set, nil
}

// manualPairs indexes every unordered pair carrying a live manual (non-gamma)
// link of ANY type — owner decision 155: such a pair is closed for gamma in
// either direction, while consuming no cap slots.
func manualPairs(existing []*link.Link) map[pairKey]bool {
	out := make(map[pairKey]bool)
	for _, l := range existing {
		if l == nil || l.SourceType().IsGamma() {
			continue
		}
		pa, pb := link.NormalizePair(l.SourceNoteID(), l.TargetNoteID())
		out[pairKey{pa, pb}] = true
	}
	return out
}

// gammaNeighbors counts distinct gamma counterparties per note over the given
// incident rows — the true neighbour degree of decision 153. Only live gamma
// rows count; manual rows never do.
func gammaNeighbors(existing []*link.Link) map[uuid.UUID]map[uuid.UUID]bool {
	out := make(map[uuid.UUID]map[uuid.UUID]bool)
	for _, l := range existing {
		if l == nil || !l.SourceType().IsGamma() {
			continue
		}
		s, tID := l.SourceNoteID(), l.TargetNoteID()
		if out[s] == nil {
			out[s] = make(map[uuid.UUID]bool)
		}
		if out[tID] == nil {
			out[tID] = make(map[uuid.UUID]bool)
		}
		out[s][tID] = true
		out[tID][s] = true
	}
	return out
}

func gammaDegree(neighbors map[uuid.UUID]map[uuid.UUID]bool, id uuid.UUID) int {
	return len(neighbors[id])
}

// ---------- full regeneration: global deterministic selection ----------

// planGammaRegeneration enumerates ALL candidate pairs of the corpus above
// minScore and runs the global deterministic selection (policy points 3-5).
// Shared by PlanForNotes and GenerateForNotes so the dry-run and the real run
// cannot diverge — acceptance criterion 4 requires one pair set on one snapshot.
func (g *GammaLinkGenerator) planGammaRegeneration(ctx context.Context, noteIDs []uuid.UUID) ([]gammaCandidate, int, error) {
	// Policy point 4: no pre-cut pool. Every note is queried with a limit
	// covering the whole corpus — a pair outside a local top-k can still be
	// needed to fill a slot once stronger pairs are blocked.
	similarMap, err := g.embeddingRepo.FindSimilarNotesBatch(ctx, noteIDs, len(noteIDs))
	if err != nil {
		return nil, 0, fmt.Errorf("finding similar notes in batch: %w", err)
	}

	existingMap, err := g.incidentLinksByNote(ctx, noteIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("finding existing links in batch: %w", err)
	}
	suppressed, err := g.suppressedPairs(ctx, noteIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("finding suppressions in batch: %w", err)
	}

	var manualAll []*link.Link
	seenRow := make(map[uuid.UUID]bool)
	for _, rows := range existingMap {
		for _, l := range rows {
			if l != nil && !seenRow[l.ID()] {
				seenRow[l.ID()] = true
				manualAll = append(manualAll, l)
			}
		}
	}
	manual := manualPairs(manualAll)

	// Dedupe keeps the MAX score per unordered pair, not the first sighting:
	// cosine is symmetric, but a first-seen merge would inherit the input slice
	// order for any asymmetric rounding — and the input order must not matter.
	best := make(map[pairKey]float64)
	suppressedKeys := make(map[pairKey]bool)
	for _, noteID := range noteIDs {
		for _, s := range similarMap[noteID] {
			if s.NoteID == noteID {
				continue
			}
			pa, pb := link.NormalizePair(noteID, s.NoteID)
			key := pairKey{pa, pb}
			if s.Score > best[key] {
				best[key] = s.Score
			}
			if suppressed[key] {
				suppressedKeys[key] = true
			}
		}
	}
	var candidates []gammaCandidate
	suppressedCount := 0
	for key, score := range best {
		if score < g.minScore {
			continue
		}
		if manual[key] {
			continue
		}
		if suppressedKeys[key] {
			suppressedCount++
			continue
		}
		candidates = append(candidates, gammaCandidate{a: key.a, b: key.b, score: score})
	}
	return selectGlobalGammaPairs(candidates, g.maxNeighbors), suppressedCount, nil
}

// linksFromSelection materializes canonical gamma rows for the selected pairs
// grouped by the canonical source (smaller UUID).
func linksFromSelection(selected []gammaCandidate) (map[uuid.UUID][]*link.Link, error) {
	relatedType, err := link.NewLinkType("related")
	if err != nil {
		return nil, err
	}
	metadata, err := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]*link.Link)
	for _, c := range selected {
		weight, err := link.NewWeight(c.score)
		if err != nil {
			return nil, err
		}
		l := link.NewGammaLink(c.a, c.b, relatedType, weight, metadata)
		out[c.a] = append(out[c.a], l)
	}
	return out, nil
}

// PlanForNotes computes which gamma links full regeneration would create.
// Nothing is saved — used by the regenerate command's --dry-run mode. The
// second return value is how many candidate pairs were discarded by recorded
// rejections.
func (g *GammaLinkGenerator) PlanForNotes(ctx context.Context, noteIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, int, error) {
	if len(noteIDs) == 0 {
		return nil, 0, nil
	}
	selected, suppressedCount, err := g.planGammaRegeneration(ctx, noteIDs)
	if err != nil {
		return nil, 0, err
	}
	planned, err := linksFromSelection(selected)
	if err != nil {
		return nil, 0, err
	}
	return planned, suppressedCount, nil
}

// GenerateForNotes regenerates gamma links for the given notes with the global
// deterministic selection and returns the created links grouped by canonical
// source. Callers delete existing gamma rows before invoking it (full
// regeneration), so existing gamma edges do not participate in blocking.
func (g *GammaLinkGenerator) GenerateForNotes(ctx context.Context, noteIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	if len(noteIDs) == 0 {
		return nil, nil
	}
	selected, _, err := g.planGammaRegeneration(ctx, noteIDs)
	if err != nil {
		return nil, err
	}
	planned, err := linksFromSelection(selected)
	if err != nil {
		return nil, err
	}
	created := make(map[uuid.UUID][]*link.Link, len(planned))
	// sorted iteration: the selection set is deterministic, so the write order
	// must be too — Go map iteration would otherwise reorder saves run to run.
	sources := make([]uuid.UUID, 0, len(planned))
	for sourceID := range planned {
		sources = append(sources, sourceID)
	}
	sort.Slice(sources, func(i, j int) bool { return lessUUID(sources[i], sources[j]) })
	for _, sourceID := range sources {
		links := planned[sourceID]
		for _, l := range links {
			if err := g.linkRepo.Save(ctx, l); err != nil {
				// A manual link created concurrently on the same pair wins the
				// race — the human's decision is stronger than the proposal.
				if errors.Is(err, link.ErrDuplicateLink) {
					continue
				}
				return created, fmt.Errorf("saving gamma link %s -> %s: %w", l.SourceNoteID(), l.TargetNoteID(), err)
			}
			created[sourceID] = append(created[sourceID], l)
		}
	}
	return created, nil
}

// incidentLinksByNote loads outgoing and incoming rows in two indexed batch
// queries and presents them per endpoint.
func (g *GammaLinkGenerator) incidentLinksByNote(ctx context.Context, noteIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	outgoing, err := g.linkRepo.FindBySourceIDs(ctx, noteIDs)
	if err != nil {
		return nil, err
	}
	incoming, err := g.linkRepo.FindByTargetIDs(ctx, noteIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID][]*link.Link, len(noteIDs))
	for _, noteID := range noteIDs {
		result[noteID] = append(result[noteID], outgoing[noteID]...)
		result[noteID] = append(result[noteID], incoming[noteID]...)
	}
	return result, nil
}

// ---------- incremental path ----------

// GenerateForNote creates gamma links incident to noteID without exceeding
// the true neighbour cap at either endpoint and returns the created links so
// the caller can publish LinkCreated events.
func (g *GammaLinkGenerator) GenerateForNote(ctx context.Context, noteID uuid.UUID) ([]*link.Link, error) {
	result, err := g.GenerateForNoteDetailed(ctx, noteID)
	if err != nil {
		return nil, err
	}
	return result.Links, nil
}

// GenerateForNoteDetailed is GenerateForNote plus the counters emitted by
// worker.autosync.completed.
func (g *GammaLinkGenerator) GenerateForNoteDetailed(ctx context.Context, noteID uuid.UUID) (*GammaGenerationResult, error) {
	similar, err := g.embeddingRepo.FindSimilarNotes(ctx, noteID, g.maxNeighbors+candidatePoolMargin)
	if err != nil {
		return nil, fmt.Errorf("finding similar notes for %s: %w", noteID, err)
	}

	// Degrees must count both endpoints. One batch pair of queries covers the
	// note and every candidate instead of N+1 per-candidate lookups.
	candidateIDs := make([]uuid.UUID, 0, len(similar)+1)
	candidateIDs = append(candidateIDs, noteID)
	for _, s := range similar {
		if s.NoteID != noteID {
			candidateIDs = append(candidateIDs, s.NoteID)
		}
	}
	existingMap, err := g.incidentLinksByNote(ctx, candidateIDs)
	if err != nil {
		return nil, fmt.Errorf("finding existing links for %s: %w", noteID, err)
	}
	suppressed, err := g.suppressedPairs(ctx, []uuid.UUID{noteID})
	if err != nil {
		return nil, fmt.Errorf("finding suppressions for %s: %w", noteID, err)
	}

	var allRows []*link.Link
	seenRow := make(map[uuid.UUID]bool)
	for _, rows := range existingMap {
		for _, l := range rows {
			if l != nil && !seenRow[l.ID()] {
				seenRow[l.ID()] = true
				allRows = append(allRows, l)
			}
		}
	}
	manual := manualPairs(allRows)
	neighbors := gammaNeighbors(allRows)

	relatedType, err := link.NewLinkType("related")
	if err != nil {
		return nil, err
	}
	metadata, err := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	if err != nil {
		return nil, err
	}

	stats := gammaSelectionStats{candidates: len(similar)}
	// deterministic iteration: score desc, pair key asc — the same ordering
	// rule as the global selection, so the incremental path cannot diverge.
	ordered := make([]SimilarNote, len(similar))
	copy(ordered, similar)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Score != ordered[j].Score {
			return ordered[i].Score > ordered[j].Score
		}
		return lessUUID(ordered[i].NoteID, ordered[j].NoteID)
	})

	var createdLinks []*link.Link
	for _, s := range ordered {
		if s.NoteID == noteID || s.Score < g.minScore {
			continue
		}
		pa, pb := link.NormalizePair(noteID, s.NoteID)
		key := pairKey{pa, pb}
		if manual[key] {
			stats.skippedManual++
			continue
		}
		if suppressed[key] {
			stats.suppressed++
			continue
		}
		// decision 153 for the incremental path: both endpoints must stay
		// under the cap counting live gamma edges in either direction. A pair
		// already carrying a live gamma row is skipped explicitly below, so
		// the degree check cannot re-add a duplicate either.
		if gammaDegree(neighbors, noteID) >= g.maxNeighbors || gammaDegree(neighbors, s.NoteID) >= g.maxNeighbors {
			stats.degreeCapHit = true
			continue
		}
		if neighbors[noteID][s.NoteID] {
			continue
		}

		weight, err := link.NewWeight(s.Score)
		if err != nil {
			continue
		}
		l := link.NewGammaLink(pa, pb, relatedType, weight, metadata)
		if err := g.linkRepo.Save(ctx, l); err != nil {
			if errors.Is(err, link.ErrDuplicateLink) {
				continue
			}
			return nil, fmt.Errorf("saving gamma link %s -> %s: %w", pa, pb, err)
		}
		stats.created++
		createdLinks = append(createdLinks, l)
		if neighbors[noteID] == nil {
			neighbors[noteID] = make(map[uuid.UUID]bool)
		}
		if neighbors[s.NoteID] == nil {
			neighbors[s.NoteID] = make(map[uuid.UUID]bool)
		}
		neighbors[noteID][s.NoteID] = true
		neighbors[s.NoteID][noteID] = true
	}
	return &GammaGenerationResult{
		Links: createdLinks,
		Stats: GammaGenerationStats{
			Candidates:    stats.candidates,
			Created:       stats.created,
			Suppressed:    stats.suppressed,
			SkippedManual: stats.skippedManual,
			DegreeCapHit:  stats.degreeCapHit,
		},
	}, nil
}
