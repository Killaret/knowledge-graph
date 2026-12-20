package recommendation

import (
	"context"
	"errors"
	"fmt"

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
// It limits the outgoing degree per note: the transitive closure materialized
// view (note_links_closure) is bounded by pairs x depth since migration 033,
// but every extra edge still multiplies the number of reachable pairs.
type GammaLinkGenerator struct {
	embeddingRepo EmbeddingRepository
	linkRepo      BatchLinkRepository
	maxOutDegree  int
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

// candidatePoolMargin is how many extra similar notes are fetched beyond
// maxOutDegree. Candidates are filtered after fetching (self-loop, existing
// manual or gamma links, human suppressions, min score); a candidate pool cut
// at exactly maxOutDegree means every discarded candidate kills its slot with
// no replacement, so notes systematically end up with fewer links than the cap
// allows. The margin makes the pool wide enough for the cap to be applied to
// the survivors. Fetching extra rows is cheap: pgvector returns top-k in one
// index scan either way.
const candidatePoolMargin = 18

// candidatePoolSize is the number of similar notes to fetch before filtering.
func (g *GammaLinkGenerator) candidatePoolSize() int {
	return g.maxOutDegree + candidatePoolMargin
}

// NewGammaLinkGenerator creates a generator with the given out-degree cap and
// minimum similarity score. maxOutDegree must be > 0; keep it small (2) —
// every gamma edge makes the graph denser and the closure refresh (migration
// 033, shortest-paths bounded at depth 5) grows with it. minScore must be in
// [0, 1]; without it every note would get links to its nearest neighbours no
// matter how distant they are.
func NewGammaLinkGenerator(embeddingRepo EmbeddingRepository, linkRepo BatchLinkRepository, maxOutDegree int, minScore float64) *GammaLinkGenerator {
	if maxOutDegree <= 0 {
		maxOutDegree = 2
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
		maxOutDegree:  maxOutDegree,
		minScore:      minScore,
	}
}

// GenerateForNote creates up to maxOutDegree gamma links from noteID and
// returns the created links so the caller can publish LinkCreated events.
func (g *GammaLinkGenerator) GenerateForNote(ctx context.Context, noteID uuid.UUID) ([]*link.Link, error) {
	result, err := g.GenerateForNoteDetailed(ctx, noteID)
	if err != nil {
		return nil, err
	}
	return result.Links, nil
}

// GenerateForNoteDetailed is GenerateForNote plus the counters emitted by
// worker.autosync.completed. The worker consumes this method; the public
// behaviour of GenerateForNote is unchanged.
func (g *GammaLinkGenerator) GenerateForNoteDetailed(ctx context.Context, noteID uuid.UUID) (*GammaGenerationResult, error) {
	similar, err := g.embeddingRepo.FindSimilarNotes(ctx, noteID, g.candidatePoolSize())
	if err != nil {
		return nil, fmt.Errorf("finding similar notes for %s: %w", noteID, err)
	}

	outgoing, err := g.linkRepo.FindBySource(ctx, noteID)
	if err != nil {
		return nil, fmt.Errorf("finding existing outgoing links for %s: %w", noteID, err)
	}
	incoming, err := g.linkRepo.FindByTarget(ctx, noteID)
	if err != nil {
		return nil, fmt.Errorf("finding existing incoming links for %s: %w", noteID, err)
	}
	existing := append(outgoing, incoming...)

	suppressed, err := g.suppressedPairs(ctx, []uuid.UUID{noteID})
	if err != nil {
		return nil, fmt.Errorf("finding suppressions for %s: %w", noteID, err)
	}

	created, stats, err := g.saveMissingGammaLinks(ctx, noteID, similar, existing, suppressed, nil, make(map[pairKey]bool))
	if err != nil {
		return nil, err
	}
	return &GammaGenerationResult{
		Links: created,
		Stats: GammaGenerationStats{
			Candidates:    stats.candidates,
			Created:       stats.created,
			Suppressed:    stats.suppressed,
			SkippedManual: stats.skippedManual,
			DegreeCapHit:  stats.degreeCapHit,
		},
	}, nil
}

// GenerateForNotes creates gamma links for multiple notes in a single batch
// query and returns the created links grouped by source note.
func (g *GammaLinkGenerator) GenerateForNotes(ctx context.Context, noteIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, error) {
	if len(noteIDs) == 0 {
		return nil, nil
	}

	similarMap, err := g.embeddingRepo.FindSimilarNotesBatch(ctx, noteIDs, g.candidatePoolSize())
	if err != nil {
		return nil, fmt.Errorf("finding similar notes in batch: %w", err)
	}

	existingMap, err := g.incidentLinksByNote(ctx, noteIDs)
	if err != nil {
		return nil, fmt.Errorf("finding existing links in batch: %w", err)
	}

	suppressed, err := g.suppressedPairs(ctx, noteIDs)
	if err != nil {
		return nil, fmt.Errorf("finding suppressions in batch: %w", err)
	}

	created := make(map[uuid.UUID][]*link.Link, len(noteIDs))
	reserved := make(map[pairKey]bool)
	for _, noteID := range noteIDs {
		links, _, err := g.saveMissingGammaLinks(ctx, noteID, similarMap[noteID], existingMap[noteID], suppressed, nil, reserved)
		if err != nil {
			return created, err
		}
		created[noteID] = links
	}
	return created, nil
}

// PlanForNotes computes which gamma links would be created for each note if
// all existing gamma links were deleted first. Nothing is saved — used by the
// regenerate command's --dry-run mode. Existing gamma links are ignored as
// blockers because regeneration removes them before generating. The second
// return value is how many candidates were discarded by pair rejections.
func (g *GammaLinkGenerator) PlanForNotes(ctx context.Context, noteIDs []uuid.UUID) (map[uuid.UUID][]*link.Link, int, error) {
	if len(noteIDs) == 0 {
		return nil, 0, nil
	}

	similarMap, err := g.embeddingRepo.FindSimilarNotesBatch(ctx, noteIDs, g.candidatePoolSize())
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

	planned := make(map[uuid.UUID][]*link.Link, len(noteIDs))
	reserved := make(map[pairKey]bool)
	suppressedCount := 0
	for _, noteID := range noteIDs {
		planned[noteID], _ = g.selectGammaLinks(noteID, similarMap[noteID], existingMap[noteID], suppressed, true, &suppressedCount, reserved)
	}
	return planned, suppressedCount, nil
}

// incidentLinksByNote loads outgoing and incoming rows in two indexed batch
// queries and presents them per endpoint. A reverse-direction row is the same
// unordered pair for gamma/related and must block a duplicate proposal.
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

// pairKey is a normalized (direction-free) pair of note IDs.
type pairKey struct{ a, b uuid.UUID }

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
			set[pairKey{s.NoteAID(), s.NoteBID()}] = true
		}
	}
	return set, nil
}

func (g *GammaLinkGenerator) saveMissingGammaLinks(ctx context.Context, sourceID uuid.UUID, similar []SimilarNote, existing []*link.Link, suppressed map[pairKey]bool, suppressedCount *int, reserved map[pairKey]bool) ([]*link.Link, gammaSelectionStats, error) {
	planned, stats := g.selectGammaLinks(sourceID, similar, existing, suppressed, false, suppressedCount, reserved)

	for _, l := range planned {
		if err := g.linkRepo.Save(ctx, l); err != nil {
			// A manual link created concurrently on the same pair wins the
			// race (UNIQUE on source+target+type) — the human's decision is
			// stronger than the proposal, so the duplicate is skipped instead
			// of aborting the whole regeneration run.
			if errors.Is(err, link.ErrDuplicateLink) {
				continue
			}
			return nil, stats, fmt.Errorf("saving gamma link %s -> %s: %w", l.SourceNoteID(), l.TargetNoteID(), err)
		}
		stats.created++
	}
	// Keep the historical return contract: planned proposals are returned even
	// when a concurrent manual row made one of them a duplicate. The accurate
	// persistence count is exposed separately in stats.created for DP-041.
	return planned, stats, nil
}

// selectGammaLinks picks up to maxOutDegree candidates from similar, skipping
// the source itself, scores below minScore, pairs that already have a live
// "related" link in either direction and pairs rejected by a human (with this
// type or NULL). When ignoreGammaExisting is true, existing gamma links do
// not block a candidate (they are about to be regenerated). reserved carries
// pairs already selected earlier in the same batch run. suppressedCount, when
// non-nil, is incremented for every candidate discarded by a rejection.
//
// For `related` the direction is presentation, not meaning. New gamma rows
// therefore use one deterministic canonical direction — smaller UUID as
// source, larger UUID as target — independent of database or batch ordering.
func (g *GammaLinkGenerator) selectGammaLinks(sourceID uuid.UUID, similar []SimilarNote, existing []*link.Link, suppressed map[pairKey]bool, ignoreGammaExisting bool, suppressedCount *int, reserved map[pairKey]bool) ([]*link.Link, gammaSelectionStats) {
	stats := gammaSelectionStats{candidates: len(similar)}
	relatedType, err := link.NewLinkType("related")
	if err != nil {
		return nil, stats
	}

	existingPairs := make(map[pairKey]bool)
	manualPairs := make(map[pairKey]bool)
	for _, l := range existing {
		if l == nil || l.LinkType().String() != relatedType.String() {
			continue
		}
		if ignoreGammaExisting && l.SourceType().IsGamma() {
			continue
		}
		pa, pb := link.NormalizePair(l.SourceNoteID(), l.TargetNoteID())
		key := pairKey{pa, pb}
		existingPairs[key] = true
		if !l.SourceType().IsGamma() {
			manualPairs[key] = true
		}
	}

	metadata, err := link.NewMetadata(map[string]interface{}{"source": "gamma"})
	if err != nil {
		return nil, stats
	}

	var selected []*link.Link
	for index, s := range similar {
		if len(selected) >= g.maxOutDegree {
			if index < len(similar) {
				stats.degreeCapHit = true
			}
			break
		}
		if s.NoteID == sourceID {
			continue
		}
		pa, pb := link.NormalizePair(sourceID, s.NoteID)
		pair := pairKey{pa, pb}
		if existingPairs[pair] || reserved[pair] {
			if manualPairs[pair] {
				stats.skippedManual++
			}
			continue
		}
		if suppressed[pair] {
			stats.suppressed++
			if suppressedCount != nil {
				*suppressedCount++
			}
			continue
		}
		if s.Score < g.minScore {
			continue
		}

		weight, err := link.NewWeight(s.Score)
		if err != nil {
			continue
		}

		l := link.NewGammaLink(pa, pb, relatedType, weight, metadata)
		reserved[pair] = true
		selected = append(selected, l)
	}

	return selected, stats
}
