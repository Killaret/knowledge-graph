package engine

import (
	"math"
	"testing"

	"knowledge-graph-graph-service/internal/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clusteringTestNotes(ids ...string) []*db.Note {
	notes := make([]*db.Note, 0, len(ids))
	for _, id := range ids {
		notes = append(notes, &db.Note{ID: id, Title: id})
	}
	return notes
}

func clusteringTestParams() ClusteringParams {
	return DefaultClusteringParams()
}

func findClusterEdge(edges []*ClusterEdge, source, target string) *ClusterEdge {
	for _, edge := range edges {
		if edge.Source == source && edge.Target == target {
			return edge
		}
	}
	return nil
}

func TestCosine32(t *testing.T) {
	tests := []struct {
		name string
		a    []float32
		b    []float32
		want float64
	}{
		{"identical vectors", []float32{1, 0, 0}, []float32{1, 0, 0}, 1},
		{"orthogonal vectors", []float32{1, 0}, []float32{0, 1}, 0},
		{"zero left vector", []float32{0, 0}, []float32{1, 0}, 0},
		{"zero right vector", []float32{1, 0}, []float32{0, 0}, 0},
		{"dimension mismatch", []float32{1, 0, 0}, []float32{1, 0}, 0},
		{"empty vectors", []float32{}, []float32{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, cosine32(tt.a, tt.b), 1e-9)
		})
	}
}

func TestBuildClusteringEdgesSemanticPair(t *testing.T) {
	params := clusteringTestParams()
	params.SemanticThreshold = 0.7
	notes := clusteringTestNotes("b", "a", "c")
	embeddings := map[string][]float32{
		"a": {1, 0},
		"b": {1, 0},
		"c": {0, 1},
	}

	edges := BuildClusteringEdges(notes, nil, embeddings, params)

	require.Len(t, edges, 1)
	edge := edges[0]
	assert.Equal(t, "a", edge.Source, "edges are canonical and independent of input note order")
	assert.Equal(t, "b", edge.Target)
	assert.InDelta(t, 1.0, edge.Semantic, 1e-9)
	assert.InDelta(t, 0.0, edge.Relation, 1e-9)
	assert.InDelta(t, params.Alpha, edge.Weight, 1e-9)
}

func TestBuildClusteringEdgesThresholdBoundaryIsInclusive(t *testing.T) {
	params := clusteringTestParams()
	params.SemanticThreshold = 1.0
	notes := clusteringTestNotes("a", "b")
	embeddings := map[string][]float32{
		"a": {1, 0},
		"b": {1, 0},
	}

	edges := BuildClusteringEdges(notes, nil, embeddings, params)

	require.Len(t, edges, 1, "cosine exactly at tau is accepted; the threshold is inclusive")
}

func TestBuildClusteringEdgesKNearestNeighborLimit(t *testing.T) {
	params := clusteringTestParams()
	params.SemanticThreshold = 0.7
	params.SemanticNeighbors = 1
	notes := clusteringTestNotes("a", "b", "c")
	embeddings := map[string][]float32{
		"a": {1, 0, 0},
		"b": {1, 0.1, 0},
		"c": {1, 0.2, 0},
	}

	edges := BuildClusteringEdges(notes, nil, embeddings, params)

	assert.NotNil(t, findClusterEdge(edges, "a", "b"), "the nearest neighbour of a must be selected")
	assert.Nil(t, findClusterEdge(edges, "a", "c"), "k=1 must not make every above-threshold pair an edge")
}

func TestBuildClusteringEdgesNonFiniteEmbeddingCreatesNoSemanticEdge(t *testing.T) {
	tests := []struct {
		name string
		vec  []float32
	}{
		{"NaN component", []float32{float32(math.NaN()), 0}},
		{"positive infinity component", []float32{float32(math.Inf(1)), 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notes := clusteringTestNotes("a", "b")
			embeddings := map[string][]float32{"a": tt.vec, "b": {1, 0}}

			edges := BuildClusteringEdges(notes, nil, embeddings, clusteringTestParams())

			assert.Empty(t, edges)
		})
	}
}

func TestBuildClusteringEdgesManualLinkCreatesEdgeWithoutSemantics(t *testing.T) {
	notes := clusteringTestNotes("a", "b")
	links := []*db.Link{
		{ID: "l1", Source: "a", Target: "b", LinkType: "related", SourceType: "user", Weight: 0.01},
	}

	edges := BuildClusteringEdges(notes, links, map[string][]float32{}, clusteringTestParams())

	require.Len(t, edges, 1)
	edge := edges[0]
	assert.InDelta(t, 0.5, edge.Relation, 1e-9)
	assert.InDelta(t, 0.1, edge.Weight, 1e-9)
}

func TestBuildClusteringEdgesLinkWeightIsIgnored(t *testing.T) {
	notes := clusteringTestNotes("a", "b")
	makeLink := func(weight float64) []*db.Link {
		return []*db.Link{{ID: "l1", Source: "a", Target: "b", LinkType: "related", SourceType: "user", Weight: weight}}
	}

	low := BuildClusteringEdges(notes, makeLink(0.01), nil, clusteringTestParams())
	high := BuildClusteringEdges(notes, makeLink(0.99), nil, clusteringTestParams())

	require.Len(t, low, 1)
	require.Len(t, high, 1)
	assert.Equal(t, low[0], high[0], "links.weight must not enter w(i,j); it is semantic similarity by another route")
}

func TestBuildClusteringEdgesPromotedGammaIsManualBySourceType(t *testing.T) {
	notes := clusteringTestNotes("a", "b")
	links := []*db.Link{
		// A gamma-origin link confirmed by the user is promoted to source_type=user
		// but retains GammaOrigin metadata. Clustering must classify by source_type:
		// the confirmation is manual evidence, not a reduced automatic signal.
		{ID: "l1", Source: "a", Target: "b", LinkType: "related", SourceType: "user", GammaOrigin: true},
	}

	edges := BuildClusteringEdges(notes, links, nil, clusteringTestParams())

	require.Len(t, edges, 1)
	assert.InDelta(t, 0.5, edges[0].Relation, 1e-9)
	assert.InDelta(t, 0.1, edges[0].Weight, 1e-9)
}

func TestBuildClusteringEdgesAutomaticLinkAloneCreatesNoEdge(t *testing.T) {
	tests := []struct {
		name       string
		sourceType string
	}{
		{"gamma auto link", "gamma"},
		{"generic auto link", "auto"},
		{"unknown non-user origin", "system"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notes := clusteringTestNotes("a", "b")
			links := []*db.Link{
				{ID: "l1", Source: "a", Target: "b", LinkType: "dependency", SourceType: tt.sourceType, Weight: 0.99},
			}

			edges := BuildClusteringEdges(notes, links, nil, clusteringTestParams())

			assert.Empty(t, edges, "an automatic/unknown-origin link cannot create a clustering edge by itself")
		})
	}
}

func TestBuildClusteringEdgesAutomaticLinkStrengthensSemanticEdge(t *testing.T) {
	notes := clusteringTestNotes("a", "b")
	embeddings := map[string][]float32{
		"a": {1, 0},
		"b": {1, 0},
	}
	links := []*db.Link{
		{ID: "l1", Source: "a", Target: "b", LinkType: "related", SourceType: "gamma", Weight: 0.99},
	}

	edges := BuildClusteringEdges(notes, links, embeddings, clusteringTestParams())

	require.Len(t, edges, 1)
	assert.InDelta(t, 0.1, edges[0].Relation, 1e-9)
	assert.InDelta(t, 0.82, edges[0].Weight, 1e-9)
}

func TestBuildClusteringEdgesRelationUsesMaximumNotSumAndIgnoresDirection(t *testing.T) {
	notes := clusteringTestNotes("a", "b")
	links := []*db.Link{
		{ID: "l2", Source: "b", Target: "a", LinkType: "related", SourceType: "user"},
		{ID: "l1", Source: "a", Target: "b", LinkType: "dependency", SourceType: "user"},
		{ID: "l3", Source: "a", Target: "b", LinkType: "dependency", SourceType: "user"},
	}

	edges := BuildClusteringEdges(notes, links, nil, clusteringTestParams())

	require.Len(t, edges, 1, "duplicate and reverse-direction rows are one unordered pair")
	assert.Equal(t, "a", edges[0].Source)
	assert.Equal(t, "b", edges[0].Target)
	assert.InDelta(t, 0.7, edges[0].Relation, 1e-9, "dependency is the strongest contribution and must not be added twice")
	assert.InDelta(t, 0.14, edges[0].Weight, 1e-9)
}

func TestBuildClusteringEdgesUnknownAndLegacyTypeFallbacks(t *testing.T) {
	tests := []struct {
		name         string
		linkType     string
		wantRelation float64
	}{
		{"legacy reference normalized to related", "reference", 0.5},
		{"legacy custom normalized to related", "custom", 0.5},
		{"unknown type uses explicit default", "unknown", 0.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notes := clusteringTestNotes("a", "b")
			links := []*db.Link{{ID: "l1", Source: "a", Target: "b", LinkType: tt.linkType, SourceType: "user"}}

			edges := BuildClusteringEdges(notes, links, nil, clusteringTestParams())

			require.Len(t, edges, 1)
			assert.InDelta(t, tt.wantRelation, edges[0].Relation, 1e-9)
		})
	}
}

func TestBuildClusteringEdgesIgnoresSelfOrOrphanLinks(t *testing.T) {
	tests := []struct {
		name string
		link *db.Link
	}{
		{"self link", &db.Link{ID: "l1", Source: "a", Target: "a", LinkType: "related", SourceType: "user"}},
		{"missing source endpoint", &db.Link{ID: "l2", Source: "missing", Target: "a", LinkType: "related", SourceType: "user"}},
		{"missing target endpoint", &db.Link{ID: "l3", Source: "a", Target: "missing", LinkType: "related", SourceType: "user"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edges := BuildClusteringEdges(clusteringTestNotes("a", "b"), []*db.Link{tt.link}, nil, clusteringTestParams())
			assert.Empty(t, edges)
		})
	}
}

func TestBuildClusteringEdgesInputPermutationIsDeterministic(t *testing.T) {
	notesA := clusteringTestNotes("c", "a", "b")
	notesB := clusteringTestNotes("b", "c", "a")
	linksA := []*db.Link{
		{ID: "l2", Source: "b", Target: "c", LinkType: "dependency", SourceType: "user"},
		{ID: "l1", Source: "a", Target: "b", LinkType: "related", SourceType: "user"},
	}
	linksB := []*db.Link{linksA[1], linksA[0]}
	embeddings := map[string][]float32{
		"a": {1, 0},
		"b": {1, 0},
		"c": {0, 1},
	}

	first := BuildClusteringEdges(notesA, linksA, embeddings, clusteringTestParams())
	second := BuildClusteringEdges(notesB, linksB, embeddings, clusteringTestParams())

	assert.Equal(t, first, second)
}
