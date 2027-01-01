package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pairRingLouvainEdges(bridge float64) []louvainEdge {
	edges := []louvainEdge{}
	const pairs = 8
	for pair := 0; pair < pairs; pair++ {
		base := pair * 2
		edges = append(edges, louvainEdge{source: base, target: base + 1, weight: 5})
		nextBase := ((pair + 1) % pairs) * 2
		edges = append(edges, louvainEdge{source: base + 1, target: nextBase, weight: bridge})
	}
	return edges
}

func sameLouvainCommunity(partition map[int]int, a, b int) bool {
	return partition[a] == partition[b]
}

func TestDeterministicLouvainInputOrderAndDuplicateEdges(t *testing.T) {
	edges := pairRingLouvainEdges(2)
	permuted := make([]louvainEdge, 0, len(edges))
	for i := len(edges) - 1; i >= 0; i-- {
		edge := edges[i]
		permuted = append(permuted, louvainEdge{source: edge.target, target: edge.source, weight: edge.weight})
	}

	first := deterministicLouvainLevels(16, edges, 42)
	second := deterministicLouvainLevels(16, permuted, 42)

	assert.Equal(t, first, second, "Louvain must not depend on input edge order or endpoint direction")
}

func TestLouvainFirstTwoLayersAreFineThenCoarse(t *testing.T) {
	levels := deterministicLouvainLevels(16, pairRingLouvainEdges(2), 42)
	require.GreaterOrEqual(t, len(levels), 2, "the pair-ring fixture must aggregate beyond its first layer")

	first := levels[0]
	second := levels[1]
	assert.True(t, sameLouvainCommunity(first, 0, 1))
	assert.False(t, sameLouvainCommunity(first, 1, 2), "first layer separates the strong pairs")
	assert.True(t, sameLouvainCommunity(second, 0, 3), "second layer merges neighbouring pairs into a coarser community")
	assert.False(t, sameLouvainCommunity(second, 0, 7), "the ring still has more than one coarse community")
}

func TestSelectTwoLouvainLevelsUsesFirstTwoLayers(t *testing.T) {
	layer0 := map[int]int{0: 0, 1: 0, 2: 1, 3: 1}
	layer1 := map[int]int{0: 0, 1: 0, 2: 0, 3: 0}
	layer2 := map[int]int{0: 0, 1: 0, 2: 0, 3: 0}

	sub, cluster := selectTwoLouvainLevels([]map[int]int{layer0, layer1, layer2}, 4)

	assert.Equal(t, layer0, sub)
	assert.Equal(t, layer1, cluster)
}

func TestSelectTwoLouvainLevelsDegenerateSingleLayer(t *testing.T) {
	only := map[int]int{0: 0, 1: 1}

	sub, cluster := selectTwoLouvainLevels([]map[int]int{only}, 2)

	assert.Equal(t, only, sub)
	assert.Equal(t, only, cluster)
}

func TestLouvainHierarchyIsNested(t *testing.T) {
	levels := deterministicLouvainLevels(16, pairRingLouvainEdges(2), 42)
	require.GreaterOrEqual(t, len(levels), 2)
	sub, cluster := levels[0], levels[1]

	for a := 0; a < 16; a++ {
		for b := a + 1; b < 16; b++ {
			if sameLouvainCommunity(sub, a, b) {
				assert.True(t, sameLouvainCommunity(cluster, a, b), "nodes %d and %d share a subcluster but not its cluster", a, b)
			}
		}
	}
}

func TestLouvainIsolatedNodesRemainSingleton(t *testing.T) {
	levels := deterministicLouvainLevels(3, nil, 42)

	require.Len(t, levels, 1)
	assert.Equal(t, map[int]int{0: 0, 1: 1, 2: 2}, levels[0])
}

func TestLouvainDuplicateParallelEdgesEqualOneCombinedEdge(t *testing.T) {
	combined := []louvainEdge{
		{source: 0, target: 1, weight: 1},
		{source: 2, target: 3, weight: 1},
	}
	parallelVariants := [][]louvainEdge{
		{
			{source: 0, target: 1, weight: 0.3},
			{source: 1, target: 0, weight: 0.2},
			{source: 0, target: 1, weight: 0.5},
			{source: 2, target: 3, weight: 1},
		},
		{
			{source: 2, target: 3, weight: 1},
			{source: 1, target: 0, weight: 0.5},
			{source: 0, target: 1, weight: 0.2},
			{source: 0, target: 1, weight: 0.3},
		},
	}

	want := deterministicLouvainLevels(4, combined, 42)
	for _, parallel := range parallelVariants {
		assert.Equal(t, want, deterministicLouvainLevels(4, parallel, 42),
			"parallel rows are one undirected weighted edge before traversal, independent of row order")
	}
}
