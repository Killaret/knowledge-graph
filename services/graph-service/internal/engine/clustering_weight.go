package engine

import (
	"math"
	"sort"
	"strings"

	"knowledge-graph-graph-service/internal/db"
)

type clusterPair struct {
	source int
	target int
}

type pairSignals struct {
	semantic  float64
	relation  float64
	hasManual bool
}

// BuildClusteringEdges constructs w(i,j) = alpha·sem(i,j) + beta·rel(i,j).
//
// sem exists only on the positive-cosine kNN frontier at or above the
// configured threshold. rel is base(link_type)·origin(source_type), aggregated
// per unordered pair by its maximum contribution. links.weight is deliberately
// not read: in this system it is the same semantic signal through another
// pipeline, not independent evidence. Manual links may create an edge on their
// own; automatic links (gamma/auto/unknown non-user origins) can only strengthen
// an edge already justified by semantics or a manual link.
func BuildClusteringEdges(notes []*db.Note, links []*db.Link, embeddings map[string][]float32, params ClusteringParams) []*ClusterEdge {
	params = params.normalized()
	noteIDs := sortedNoteIDs(notes)
	indexByID := make(map[string]int, len(noteIDs))
	for i, id := range noteIDs {
		indexByID[id] = i
	}

	signals := make(map[clusterPair]*pairSignals)
	addSemanticSignals(noteIDs, embeddings, params, signals)
	addRelationSignals(indexByID, links, params, signals)

	edges := make([]*ClusterEdge, 0, len(signals))
	for pair, signal := range signals {
		hasSemantic := signal.semantic > 0
		if !hasSemantic && !signal.hasManual {
			continue
		}
		weight := params.Alpha*signal.semantic + params.Beta*signal.relation
		if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
			continue
		}
		edges = append(edges, &ClusterEdge{
			Source:   noteIDs[pair.source],
			Target:   noteIDs[pair.target],
			Weight:   weight,
			Semantic: signal.semantic,
			Relation: signal.relation,
		})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Source != edges[j].Source {
			return edges[i].Source < edges[j].Source
		}
		return edges[i].Target < edges[j].Target
	})
	return edges
}

func addSemanticSignals(noteIDs []string, embeddings map[string][]float32, params ClusteringParams, signals map[clusterPair]*pairSignals) {
	if params.SemanticNeighbors <= 0 || len(noteIDs) < 2 {
		return
	}
	type candidate struct {
		index int
		sim   float64
	}
	candidates := make([][]candidate, len(noteIDs))
	for i := 0; i < len(noteIDs); i++ {
		left, ok := embeddings[noteIDs[i]]
		if !ok || len(left) == 0 {
			continue
		}
		for j := i + 1; j < len(noteIDs); j++ {
			right, ok := embeddings[noteIDs[j]]
			if !ok || len(right) == 0 {
				continue
			}
			sim := cosine32(left, right)
			if sim <= 0 || math.IsNaN(sim) || math.IsInf(sim, 0) || sim < params.SemanticThreshold {
				continue
			}
			candidates[i] = append(candidates[i], candidate{index: j, sim: sim})
			candidates[j] = append(candidates[j], candidate{index: i, sim: sim})
		}
	}

	for i, list := range candidates {
		if len(list) == 0 {
			continue
		}
		sort.Slice(list, func(a, b int) bool {
			if list[a].sim != list[b].sim {
				return list[a].sim > list[b].sim
			}
			return noteIDs[list[a].index] < noteIDs[list[b].index]
		})
		limit := params.SemanticNeighbors
		if len(list) < limit {
			limit = len(list)
		}
		for _, selected := range list[:limit] {
			pair := canonicalClusterPair(i, selected.index)
			signal := signals[pair]
			if signal == nil {
				signal = &pairSignals{}
				signals[pair] = signal
			}
			if selected.sim > signal.semantic {
				signal.semantic = selected.sim
			}
		}
	}
}

func cosine32(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for i := 0; i < len(a); i++ {
		left := float64(a[i])
		right := float64(b[i])
		dot += left * right
		leftNorm += left * left
		rightNorm += right * right
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	cosine := dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
	if math.IsNaN(cosine) || math.IsInf(cosine, 0) {
		return 0
	}
	if cosine > 1 {
		return 1
	}
	if cosine < -1 {
		return -1
	}
	return cosine
}

func addRelationSignals(indexByID map[string]int, links []*db.Link, params ClusteringParams, signals map[clusterPair]*pairSignals) {
	sortedLinks := make([]*db.Link, 0, len(links))
	for _, link := range links {
		if link != nil {
			sortedLinks = append(sortedLinks, link)
		}
	}
	sort.SliceStable(sortedLinks, func(i, j int) bool {
		if sortedLinks[i].ID != sortedLinks[j].ID {
			return sortedLinks[i].ID < sortedLinks[j].ID
		}
		if sortedLinks[i].Source != sortedLinks[j].Source {
			return sortedLinks[i].Source < sortedLinks[j].Source
		}
		if sortedLinks[i].Target != sortedLinks[j].Target {
			return sortedLinks[i].Target < sortedLinks[j].Target
		}
		return sortedLinks[i].LinkType < sortedLinks[j].LinkType
	})

	for _, link := range sortedLinks {
		sourceIdx, sourceOK := indexByID[link.Source]
		targetIdx, targetOK := indexByID[link.Target]
		if !sourceOK || !targetOK || sourceIdx == targetIdx {
			continue
		}
		contribution := relationalContribution(link, params)
		if contribution <= 0 {
			continue
		}
		pair := canonicalClusterPair(sourceIdx, targetIdx)
		signal := signals[pair]
		if signal == nil {
			signal = &pairSignals{}
			signals[pair] = signal
		}
		if contribution > signal.relation {
			signal.relation = contribution
		}
		if isManualClusterSource(link.SourceType) {
			signal.hasManual = true
		}
	}
}

func relationalContribution(link *db.Link, params ClusteringParams) float64 {
	linkType := NormalizeClusterLinkType(link.LinkType)
	base, ok := params.LinkTypeBase[linkType]
	if !ok {
		base = params.DefaultLinkTypeBase
	}
	sourceType := strings.ToLower(strings.TrimSpace(link.SourceType))
	origin, ok := params.SourceTypeOrigin[sourceType]
	if !ok {
		if sourceType == "" {
			origin = params.SourceTypeOrigin["user"]
		} else {
			origin = params.DefaultSourceTypeOrigin
		}
	}
	return finiteNonNegative(base) * finiteNonNegative(origin)
}

// NormalizeClusterLinkType is the canonical form the engine reads: reference
// and custom links are relationally equivalent to related. It is exported
// because the input fingerprint must hash exactly what the engine reads — a
// retype between these spellings must not waste a recomputation.
func NormalizeClusterLinkType(linkType string) string {
	normalized := strings.ToLower(strings.TrimSpace(linkType))
	if normalized == "reference" || normalized == "custom" {
		return "related"
	}
	return normalized
}

func isManualClusterSource(sourceType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(sourceType))
	return normalized == "" || normalized == "user"
}

func canonicalClusterPair(a, b int) clusterPair {
	if a < b {
		return clusterPair{source: a, target: b}
	}
	return clusterPair{source: b, target: a}
}
