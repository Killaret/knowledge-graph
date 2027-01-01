package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
	"strings"

	"knowledge-graph-graph-service/internal/db"
)

// ClusteringParams contains every tunable input of the hybrid clustering
// weight model. Values are loaded from graph_service.clustering; the engine
// itself keeps no hidden knobs.
type ClusteringParams struct {
	Alpha                   float64
	Beta                    float64
	SemanticThreshold       float64
	SemanticNeighbors       int
	Seed                    uint64
	LinkTypeBase            map[string]float64
	SourceTypeOrigin        map[string]float64
	DefaultLinkTypeBase     float64
	DefaultSourceTypeOrigin float64
}

// DefaultClusteringParams returns the initial, explicitly documented values.
// They are starting points for MODEL-2 calibration, not semantic constants of
// the algorithm; deployments tune them through graph_service.clustering.
func DefaultClusteringParams() ClusteringParams {
	return ClusteringParams{
		Alpha:             0.8,
		Beta:              0.2,
		SemanticThreshold: 0.7,
		SemanticNeighbors: 12,
		Seed:              42,
		LinkTypeBase: map[string]float64{
			"related":    0.5,
			"dependency": 0.7,
			"parent":     0.9,
			"child":      0.9,
		},
		SourceTypeOrigin: map[string]float64{
			"user":  1.0,
			"gamma": 0.2,
			"auto":  0.2,
		},
		DefaultLinkTypeBase:     0.5,
		DefaultSourceTypeOrigin: 0.2,
	}
}

func (p ClusteringParams) normalized() ClusteringParams {
	p.Alpha = finiteNonNegative(p.Alpha)
	p.Beta = finiteNonNegative(p.Beta)
	p.DefaultLinkTypeBase = finiteNonNegative(p.DefaultLinkTypeBase)
	p.DefaultSourceTypeOrigin = finiteNonNegative(p.DefaultSourceTypeOrigin)
	if p.SemanticNeighbors < 0 {
		p.SemanticNeighbors = 0
	}
	p.LinkTypeBase = normalizeWeightMap(p.LinkTypeBase)
	p.SourceTypeOrigin = normalizeWeightMap(p.SourceTypeOrigin)
	return p
}

func finiteNonNegative(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

func normalizeWeightMap(in map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(in))
	keys := make([]string, 0, len(in))
	for key := range in {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if normalized == "" {
			continue
		}
		out[normalized] = finiteNonNegative(in[key])
	}
	return out
}

// ClusterEdge is one undirected weighted edge of the semantic/relational
// hybrid graph. Source is lexicographically smaller than Target.
type ClusterEdge struct {
	Source   string  `json:"source"`
	Target   string  `json:"target"`
	Weight   float64 `json:"weight"`
	Semantic float64 `json:"semantic"`
	Relation float64 `json:"relation"`
}

// ClusterMembership is one cluster or subcluster. ParentID is set only for
// subclusters and points at the containing cluster.
type ClusterMembership struct {
	ID       string   `json:"id"`
	ParentID string   `json:"parent_id,omitempty"`
	NoteIDs  []string `json:"note_ids"`
}

// ClusterAssignment is the effective per-note result used by future API
// slices. ClusterID is the coarse level; SubclusterID is the finer level.
type ClusterAssignment struct {
	NoteID       string `json:"note_id"`
	ClusterID    string `json:"cluster_id"`
	SubclusterID string `json:"subcluster_id"`
}

// ClusteringState is the previous partition snapshot used for stable ID
// inheritance. ParentID is irrelevant for matching and may be empty.
type ClusteringState struct {
	Clusters    []*ClusterMembership `json:"clusters"`
	Subclusters []*ClusterMembership `json:"subclusters"`
}

// ClusteringResult is the complete deterministic output of one engine run.
type ClusteringResult struct {
	Edges       []*ClusterEdge       `json:"edges"`
	Clusters    []*ClusterMembership `json:"clusters"`
	Subclusters []*ClusterMembership `json:"subclusters"`
	Assignments []*ClusterAssignment `json:"assignments"`
	// Names maps cluster/subcluster id to its display name. It is a
	// present-time projection, not a partition fact: the service recomputes it
	// on every call — memo hit or not — so keyword and rename changes are
	// served without waiting for the partition input fingerprint to move.
	// The field is stripped before the result is memoized.
	Names map[string]string `json:"names,omitempty"`
}

// ClusterGraph builds the hybrid weighted graph, runs deterministic Louvain,
// derives the two 1.0 levels and inherits stable IDs from previous, when given.
// It is pure: input order, Go map iteration order and wall-clock time do not
// affect the result.
func ClusterGraph(notes []*db.Note, links []*db.Link, embeddings map[string][]float32, params ClusteringParams, previous *ClusteringState) *ClusteringResult {
	params = params.normalized()
	noteIDs := sortedNoteIDs(notes)
	edges := BuildClusteringEdges(notes, links, embeddings, params)
	if len(noteIDs) == 0 {
		return &ClusteringResult{
			Edges:       edges,
			Clusters:    []*ClusterMembership{},
			Subclusters: []*ClusterMembership{},
			Assignments: []*ClusterAssignment{},
		}
	}

	indexByID := make(map[string]int, len(noteIDs))
	for i, id := range noteIDs {
		indexByID[id] = i
	}
	louvainEdges := make([]louvainEdge, 0, len(edges))
	for _, edge := range edges {
		source, sourceOK := indexByID[edge.Source]
		target, targetOK := indexByID[edge.Target]
		if !sourceOK || !targetOK {
			continue
		}
		louvainEdges = append(louvainEdges, louvainEdge{source: source, target: target, weight: edge.Weight})
	}

	levels := deterministicLouvainLevels(len(noteIDs), louvainEdges, params.Seed)
	subAssignment, clusterAssignment := selectTwoLouvainLevels(levels, len(noteIDs))

	subGroups := nestedMembershipGroups(noteIDs, subAssignment, clusterAssignment)
	clusterGroups := membershipGroups(noteIDs, clusterAssignment)

	var previousSubclusters, previousClusters []*ClusterMembership
	if previous != nil {
		previousSubclusters = previous.Subclusters
		previousClusters = previous.Clusters
	}
	subclusters := InheritClusterIDs(subGroups, previousSubclusters, "subcluster")
	clusters := InheritClusterIDs(clusterGroups, previousClusters, "cluster")

	subIDByNote := make(map[string]string, len(noteIDs))
	for _, subcluster := range subclusters {
		for _, noteID := range subcluster.NoteIDs {
			subIDByNote[noteID] = subcluster.ID
		}
	}
	clusterIDByNote := make(map[string]string, len(noteIDs))
	for _, cluster := range clusters {
		for _, noteID := range cluster.NoteIDs {
			clusterIDByNote[noteID] = cluster.ID
		}
	}
	for _, subcluster := range subclusters {
		if len(subcluster.NoteIDs) > 0 {
			subcluster.ParentID = clusterIDByNote[subcluster.NoteIDs[0]]
		}
	}

	assignments := make([]*ClusterAssignment, 0, len(noteIDs))
	for _, noteID := range noteIDs {
		assignments = append(assignments, &ClusterAssignment{
			NoteID:       noteID,
			ClusterID:    clusterIDByNote[noteID],
			SubclusterID: subIDByNote[noteID],
		})
	}

	return &ClusteringResult{
		Edges:       edges,
		Clusters:    clusters,
		Subclusters: subclusters,
		Assignments: assignments,
	}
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

func membershipGroups(noteIDs []string, assignment map[int]int) []*ClusterMembership {
	byCommunity := make(map[int][]string)
	for idx, noteID := range noteIDs {
		community := assignment[idx]
		byCommunity[community] = append(byCommunity[community], noteID)
	}
	groups := make([]*ClusterMembership, 0, len(byCommunity))
	for _, members := range byCommunity {
		groups = append(groups, &ClusterMembership{NoteIDs: members})
	}
	sortMembershipGroups(groups)
	return groups
}

// nestedMembershipGroups groups by the pair (subcommunity, cluster). For a
// correct Louvain hierarchy this is identical to grouping by subcommunity;
// the pair additionally makes the containment invariant explicit even when a
// future code change breaks nesting upstream.
func nestedMembershipGroups(noteIDs []string, subAssignment, clusterAssignment map[int]int) []*ClusterMembership {
	type nestedKey struct {
		sub     int
		cluster int
	}
	byCommunity := make(map[nestedKey][]string)
	for idx, noteID := range noteIDs {
		key := nestedKey{sub: subAssignment[idx], cluster: clusterAssignment[idx]}
		byCommunity[key] = append(byCommunity[key], noteID)
	}
	groups := make([]*ClusterMembership, 0, len(byCommunity))
	for _, members := range byCommunity {
		groups = append(groups, &ClusterMembership{NoteIDs: members})
	}
	sortMembershipGroups(groups)
	return groups
}

func sortMembershipGroups(groups []*ClusterMembership) {
	for _, group := range groups {
		group.NoteIDs = sortedUniqueStrings(group.NoteIDs)
	}
	sort.Slice(groups, func(i, j int) bool {
		return membershipGroupKey(groups[i].NoteIDs) < membershipGroupKey(groups[j].NoteIDs)
	})
}

func sortedUniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func membershipGroupKey(noteIDs []string) string {
	return strings.Join(noteIDs, "\x1f")
}

// InheritClusterIDs assigns stable IDs to a new partition. Matching is
// one-to-one and greedy by the largest note-set overlap; ties are resolved by
// deterministic lexical keys. Unmatched groups receive a deterministic UUID
// derived from their level namespace and note set.
func InheritClusterIDs(newGroups, previous []*ClusterMembership, namespace string) []*ClusterMembership {
	normalizedNew := normalizeMembershipSlice(newGroups)
	normalizedPrevious := normalizeMembershipSlice(previous)

	type candidate struct {
		overlap int
		newIdx  int
		oldIdx  int
		newKey  string
		oldID   string
	}
	candidates := make([]candidate, 0)
	for newIdx, newGroup := range normalizedNew {
		newSet := stringSet(newGroup.NoteIDs)
		for oldIdx, oldGroup := range normalizedPrevious {
			overlap := 0
			for _, noteID := range oldGroup.NoteIDs {
				if newSet[noteID] {
					overlap++
				}
			}
			if overlap == 0 {
				continue
			}
			candidates = append(candidates, candidate{
				overlap: overlap,
				newIdx:  newIdx,
				oldIdx:  oldIdx,
				newKey:  membershipGroupKey(newGroup.NoteIDs),
				oldID:   oldGroup.ID,
			})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.overlap != b.overlap {
			return a.overlap > b.overlap
		}
		if a.newKey != b.newKey {
			return a.newKey < b.newKey
		}
		if a.oldID != b.oldID {
			return a.oldID < b.oldID
		}
		if a.newIdx != b.newIdx {
			return a.newIdx < b.newIdx
		}
		return a.oldIdx < b.oldIdx
	})

	usedNew := make(map[int]bool)
	usedOld := make(map[int]bool)
	usedIDs := make(map[string]bool)
	assigned := make(map[int]string)
	for _, match := range candidates {
		previousID := normalizedPrevious[match.oldIdx].ID
		if usedNew[match.newIdx] || usedOld[match.oldIdx] || usedIDs[previousID] || previousID == "" {
			continue
		}
		assigned[match.newIdx] = previousID
		usedNew[match.newIdx] = true
		usedOld[match.oldIdx] = true
		usedIDs[previousID] = true
	}

	for idx, group := range normalizedNew {
		if id, ok := assigned[idx]; ok {
			group.ID = id
		} else {
			group.ID = deterministicClusterID(namespace, group.NoteIDs)
		}
	}
	return normalizedNew
}

func normalizeMembershipSlice(groups []*ClusterMembership) []*ClusterMembership {
	out := make([]*ClusterMembership, 0, len(groups))
	for _, group := range groups {
		if group == nil {
			continue
		}
		noteIDs := sortedUniqueStrings(group.NoteIDs)
		if len(noteIDs) == 0 {
			continue
		}
		copied := &ClusterMembership{
			ID:       group.ID,
			ParentID: group.ParentID,
			NoteIDs:  noteIDs,
		}
		out = append(out, copied)
	}
	sortMembershipGroups(out)
	return out
}

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

// deterministicClusterID returns a UUID-shaped ID derived from SHA-256. The
// version/variant bits are set so the value can later be stored in a UUID
// column without a conversion step.
func deterministicClusterID(namespace string, noteIDs []string) string {
	sorted := sortedUniqueStrings(noteIDs)
	h := sha256.Sum256([]byte(namespace + "\x00" + strings.Join(sorted, "\x00")))
	bytes := make([]byte, 16)
	copy(bytes, h[:16])
	bytes[6] = (bytes[6] & 0x0f) | 0x50
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(bytes)
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}
