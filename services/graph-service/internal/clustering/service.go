// Package clustering connects the pure P11-4 engine to PostgreSQL inputs and
// Redis-backed previous-state/result storage. The engine itself stays pure;
// all I/O, input fingerprinting and visibility-scope decisions live here.
package clustering

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"
)

// inputVersion is part of the cache key. Bump it when the meaning of the
// engine input changes even if notes, links, embedding rows and parameters do
// not; otherwise an old serialized partition could be reused as if it were
// produced by the new algorithm.
const inputVersion = "p11-4-clustering-input-v1"

// Service computes and stores one partition per graph visibility scope
// (user id, "public" or "skip-auth"). A single process-wide mutex serializes
// recomputation: the current deployment runs one graph-service instance, and
// serial execution is what makes the previous-state read/write chain ordered.
type Service struct {
	postgres  db.PostgresClient
	cache     *cache.RedisCache
	params    engine.ClusteringParams
	fullLimit int

	computeMu sync.Mutex
}

func NewService(postgres db.PostgresClient, cache *cache.RedisCache, params engine.ClusteringParams, fullLimit int) *Service {
	return &Service{postgres: postgres, cache: cache, params: params, fullLimit: fullLimit}
}

// ComputeForGraph returns the partition for the already visibility-filtered
// graph and the fingerprint of the inputs that produced it. persist must be
// true only for the canonical full scope; a narrower ?limit exploration may
// reuse previous IDs but must not overwrite the canonical previous partition.
func (s *Service) ComputeForGraph(ctx context.Context, scope string, notes []*db.Note, links []*db.Link, persist bool) (*engine.ClusteringResult, string, error) {
	return s.compute(ctx, scope, notes, links, persist, false)
}

func (s *Service) compute(ctx context.Context, scope string, notes []*db.Note, links []*db.Link, persist, force bool) (*engine.ClusteringResult, string, error) {
	if s == nil || s.postgres == nil || s.cache == nil {
		return nil, "", fmt.Errorf("clustering service is not configured")
	}
	if scope == "" {
		return nil, "", fmt.Errorf("clustering scope is required")
	}

	noteIDs := sortedNoteIDs(notes)
	states, err := s.postgres.GetEmbeddingStates(ctx, noteIDs)
	if err != nil {
		return nil, "", fmt.Errorf("load embedding states: %w", err)
	}
	inputHash := InputHash(notes, links, states, s.params)

	if !force {
		if cached, err := s.cache.LoadClusteringResult(ctx, scope, inputHash); err == nil && cached != nil {
			return cached, inputHash, nil
		} else if err != nil {
			// A result-cache failure is a performance problem, not a correctness
			// one: the partition can be recomputed from PostgreSQL plus the durable
			// state record below.
			log.Printf("[GraphService] clustering result cache read failed for %s: %v", scope, err)
		}
	}

	// Serialize the read-previous/compute/write-next chain per process. Cache
	// hits above stay concurrent; only actual recomputation is exclusive.
	s.computeMu.Lock()
	defer s.computeMu.Unlock()

	if !force {
		if cached, err := s.cache.LoadClusteringResult(ctx, scope, inputHash); err == nil && cached != nil {
			return cached, inputHash, nil
		}
	}

	stateRecord, err := s.cache.LoadClusteringState(ctx, scope)
	if err != nil {
		return nil, "", fmt.Errorf("load previous clustering state for %s: %w", scope, err)
	}
	var previous *engine.ClusteringState
	if stateRecord != nil {
		previous = &engine.ClusteringState{Clusters: stateRecord.Clusters, Subclusters: stateRecord.Subclusters}
	}

	embeddings, err := s.postgres.GetEmbeddings(ctx, noteIDs)
	if err != nil {
		return nil, "", fmt.Errorf("load embeddings: %w", err)
	}
	result := engine.ClusterGraph(notes, links, embeddings, s.params, previous)

	if err := s.cache.SaveClusteringResult(ctx, scope, inputHash, result); err != nil {
		log.Printf("[GraphService] clustering result cache write failed for %s: %v", scope, err)
	}
	if persist {
		record := &cache.ClusteringStateRecord{
			InputHash:   inputHash,
			Clusters:    result.Clusters,
			Subclusters: result.Subclusters,
		}
		if err := s.cache.SaveClusteringState(ctx, scope, record); err != nil {
			return nil, "", fmt.Errorf("save previous clustering state for %s: %w", scope, err)
		}
	}
	return result, inputHash, nil
}

// RecalculateScope reloads the canonical graph for a visibility scope and
// refreshes its persisted partition. It is the event-path counterpart of the
// request path: bursts are debounced by the subscriber, while this method
// itself remains synchronous and serialized inside ComputeForGraph.
func (s *Service) RecalculateScope(ctx context.Context, scope string) error {
	return s.recalculate(ctx, scope, false)
}

// ForceRecalculateScope is the manual-command counterpart: it recomputes even
// when the input fingerprint is unchanged, ignoring the memoized result — that
// memo is exactly what a repair run cannot trust. ID inheritance still reads
// the persisted previous partition, so a forced run repairs assignments
// without churning the stable cluster ids clients already display.
func (s *Service) ForceRecalculateScope(ctx context.Context, scope string) error {
	return s.recalculate(ctx, scope, true)
}

func (s *Service) recalculate(ctx context.Context, scope string, force bool) error {
	notes, links, err := s.postgres.GetNotes(ctx, FilterForScope(scope))
	if err != nil {
		return fmt.Errorf("load graph for clustering scope %s: %w", scope, err)
	}
	notes, links = engine.LimitGraph(notes, links, s.fullLimit)
	_, _, err = s.compute(ctx, scope, notes, links, true, force)
	return err
}

// FilterForScope mirrors the serving visibility rules. A user scope contains
// only that user's notes; public contains only public notes; skip-auth is the
// trusted unscoped test mode.
func FilterForScope(scope string) db.NotesFilter {
	switch scope {
	case "public":
		return db.NotesFilter{IsPublic: true}
	case "skip-auth":
		return db.NotesFilter{}
	default:
		return db.NotesFilter{UserID: scope}
	}
}

type inputLink struct {
	Source     string `json:"s"`
	Target     string `json:"t"`
	LinkType   string `json:"lt"`
	SourceType string `json:"st"`
}

type inputEmbedding struct {
	NoteID    string `json:"id"`
	UpdatedAt string `json:"ua"`
	Version   string `json:"v"`
}

// InputHash fingerprints exactly the inputs the engine is allowed to read,
// plus the algorithm/version parameters. It deliberately excludes link ids,
// links.weight, note titles and positions: changing them must produce a new
// served-data hash, but must not waste an O(n²) clustering recomputation when
// the partition cannot change.
func InputHash(notes []*db.Note, links []*db.Link, states []db.EmbeddingState, params engine.ClusteringParams) string {
	noteIDs := sortedNoteIDs(notes)

	linkSet := make(map[inputLink]struct{}, len(links))
	for _, link := range links {
		if link == nil || link.Source == "" || link.Target == "" || link.Source == link.Target {
			continue
		}
		source, target := link.Source, link.Target
		if target < source {
			source, target = target, source
		}
		sourceType := strings.ToLower(strings.TrimSpace(link.SourceType))
		if sourceType == "" {
			sourceType = "user"
		}
		linkSet[inputLink{
			Source:     source,
			Target:     target,
			LinkType:   engine.NormalizeClusterLinkType(link.LinkType),
			SourceType: sourceType,
		}] = struct{}{}
	}
	linkInputs := make([]inputLink, 0, len(linkSet))
	for item := range linkSet {
		linkInputs = append(linkInputs, item)
	}
	sort.Slice(linkInputs, func(i, j int) bool {
		if linkInputs[i].Source != linkInputs[j].Source {
			return linkInputs[i].Source < linkInputs[j].Source
		}
		if linkInputs[i].Target != linkInputs[j].Target {
			return linkInputs[i].Target < linkInputs[j].Target
		}
		if linkInputs[i].LinkType != linkInputs[j].LinkType {
			return linkInputs[i].LinkType < linkInputs[j].LinkType
		}
		return linkInputs[i].SourceType < linkInputs[j].SourceType
	})

	embeddingInputs := make([]inputEmbedding, 0, len(states))
	for _, state := range states {
		embeddingInputs = append(embeddingInputs, inputEmbedding{
			NoteID:    state.NoteID,
			UpdatedAt: state.UpdatedAt.UTC().Format(time.RFC3339Nano),
			Version:   state.Version,
		})
	}
	sort.Slice(embeddingInputs, func(i, j int) bool { return embeddingInputs[i].NoteID < embeddingInputs[j].NoteID })

	payload := struct {
		Version    string                  `json:"v"`
		Notes      []string                `json:"n"`
		Links      []inputLink             `json:"l"`
		Embeddings []inputEmbedding        `json:"e"`
		Params     engine.ClusteringParams `json:"p"`
	}{
		Version:    inputVersion,
		Notes:      noteIDs,
		Links:      linkInputs,
		Embeddings: embeddingInputs,
		Params:     sanitizedParams(params),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		// sanitizedParams removes non-finite values, so marshal failure should
		// be impossible. Keep the function total rather than panicking in a
		// serving path if a future field breaks that assumption.
		data = []byte(fmt.Sprintf("%v", payload))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sanitizedParams(params engine.ClusteringParams) engine.ClusteringParams {
	params.Alpha = finite(params.Alpha)
	params.Beta = finite(params.Beta)
	params.SemanticThreshold = finite(params.SemanticThreshold)
	params.DefaultLinkTypeBase = finite(params.DefaultLinkTypeBase)
	params.DefaultSourceTypeOrigin = finite(params.DefaultSourceTypeOrigin)
	params.LinkTypeBase = sanitizeWeightMap(params.LinkTypeBase)
	params.SourceTypeOrigin = sanitizeWeightMap(params.SourceTypeOrigin)
	return params
}

func sanitizeWeightMap(in map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(in))
	for key, value := range in {
		out[key] = finite(value)
	}
	return out
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func sortedNoteIDs(notes []*db.Note) []string {
	seen := make(map[string]bool, len(notes))
	ids := make([]string, 0, len(notes))
	for _, note := range notes {
		if note == nil || note.ID == "" || seen[note.ID] {
			continue
		}
		seen[note.ID] = true
		ids = append(ids, note.ID)
	}
	sort.Strings(ids)
	return ids
}
