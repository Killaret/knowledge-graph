package engine

import "sort"

const (
	louvainMaxIterations = 100
	louvainMaxLevels     = 32
	louvainGainEpsilon   = 1e-12
)

type louvainEdge struct {
	source int
	target int
	weight float64
}

type louvainGraph struct {
	nodeCount   int
	adjacency   []map[int]float64
	degrees     []float64
	totalWeight float64
}

// deterministicLouvainLevels runs Louvain local moving and aggregation until
// no further aggregation is possible. The returned slice contains one
// original-node assignment per completed level, in construction order.
// Community labels are canonical integers, but only equality within one level
// is meaningful.
func deterministicLouvainLevels(nodeCount int, edges []louvainEdge, seed uint64) []map[int]int {
	if nodeCount == 0 {
		return nil
	}
	graph := newLouvainGraph(nodeCount, edges)
	members := make([][]int, nodeCount)
	for i := range members {
		members[i] = []int{i}
	}

	levels := make([]map[int]int, 0, 4)
	for level := 0; level < louvainMaxLevels; level++ {
		partition := oneLouvainLevel(graph, seed+uint64(level)*0x9e3779b97f4a7c15)
		partition = canonicalLouvainPartition(partition)

		originalAssignment := make(map[int]int, nodeCount)
		for currentNode, community := range partition {
			for _, originalNode := range members[currentNode] {
				originalAssignment[originalNode] = community
			}
		}
		levels = append(levels, originalAssignment)

		communityCount := countLouvainCommunities(partition)
		if communityCount == graph.nodeCount || communityCount <= 1 {
			break
		}
		graph = aggregateLouvainGraph(graph, partition)
		members = aggregateLouvainMembers(members, partition)
	}
	return levels
}

// selectTwoLouvainLevels maps Louvain's natural hierarchy onto the two 1.0
// product levels: the first partition is the subcluster level and the second
// partition is the cluster level. This is the «previous layer of the same
// calculation» relationship from P11-4. Using the final/penultimate pair would
// often select the terminal no-op iteration instead of the meaningful fine and
// coarse partitions. A graph that cannot aggregate has one degenerate level,
// which then serves both roles.
func selectTwoLouvainLevels(levels []map[int]int, nodeCount int) (map[int]int, map[int]int) {
	if len(levels) == 0 {
		empty := make(map[int]int, nodeCount)
		for i := 0; i < nodeCount; i++ {
			empty[i] = i
		}
		return empty, copyIntMap(empty)
	}
	if len(levels) == 1 {
		return copyIntMap(levels[0]), copyIntMap(levels[0])
	}
	return copyIntMap(levels[0]), copyIntMap(levels[1])
}

func copyIntMap(in map[int]int) map[int]int {
	out := make(map[int]int, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func newLouvainGraph(nodeCount int, edges []louvainEdge) *louvainGraph {
	type pair struct {
		source int
		target int
	}
	validEdges := make([]louvainEdge, 0, len(edges))
	for _, edge := range edges {
		if edge.weight <= 0 {
			continue
		}
		if edge.source < 0 || edge.target < 0 || edge.source >= nodeCount || edge.target >= nodeCount || edge.source == edge.target {
			continue
		}
		if edge.source > edge.target {
			edge.source, edge.target = edge.target, edge.source
		}
		validEdges = append(validEdges, edge)
	}
	// Float addition is order-sensitive, so even equal multisets of parallel
	// edges are summed in one canonical order rather than in caller order.
	sort.Slice(validEdges, func(i, j int) bool {
		if validEdges[i].source != validEdges[j].source {
			return validEdges[i].source < validEdges[j].source
		}
		if validEdges[i].target != validEdges[j].target {
			return validEdges[i].target < validEdges[j].target
		}
		return validEdges[i].weight < validEdges[j].weight
	})
	aggregated := make(map[pair]float64, len(validEdges))
	for _, edge := range validEdges {
		aggregated[pair{source: edge.source, target: edge.target}] += edge.weight
	}
	keys := make([]pair, 0, len(aggregated))
	for key := range aggregated {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].source != keys[j].source {
			return keys[i].source < keys[j].source
		}
		return keys[i].target < keys[j].target
	})

	graph := &louvainGraph{
		nodeCount: nodeCount,
		adjacency: make([]map[int]float64, nodeCount),
		degrees:   make([]float64, nodeCount),
	}
	for i := range graph.adjacency {
		graph.adjacency[i] = make(map[int]float64)
	}
	for _, key := range keys {
		graph.addEdge(key.source, key.target, aggregated[key])
	}
	return graph
}

func (g *louvainGraph) addEdge(source, target int, weight float64) {
	if weight <= 0 {
		return
	}
	if source == target {
		g.adjacency[source][source] += weight
		g.degrees[source] += 2 * weight
		g.totalWeight += weight
		return
	}
	g.adjacency[source][target] += weight
	g.adjacency[target][source] += weight
	g.degrees[source] += weight
	g.degrees[target] += weight
	g.totalWeight += weight
}

func oneLouvainLevel(graph *louvainGraph, seed uint64) []int {
	partition := make([]int, graph.nodeCount)
	communityDegree := make([]float64, graph.nodeCount)
	for i := 0; i < graph.nodeCount; i++ {
		partition[i] = i
		communityDegree[i] = graph.degrees[i]
	}
	if graph.totalWeight <= 0 {
		return partition
	}
	m2 := 2 * graph.totalWeight
	for iteration := 0; iteration < louvainMaxIterations; iteration++ {
		moved := false
		order := deterministicShuffle(graph.nodeCount, seed+uint64(iteration)*0x517cc1b727220a95)
		for _, node := range order {
			currentCommunity := partition[node]
			nodeDegree := graph.degrees[node]
			if nodeDegree == 0 {
				continue
			}

			neighbors := make([]int, 0, len(graph.adjacency[node]))
			for neighbor := range graph.adjacency[node] {
				if neighbor != node {
					neighbors = append(neighbors, neighbor)
				}
			}
			sort.Ints(neighbors)
			weightsToCommunity := make(map[int]float64)
			for _, neighbor := range neighbors {
				weightsToCommunity[partition[neighbor]] += graph.adjacency[node][neighbor]
			}

			communityDegree[currentCommunity] -= nodeDegree
			// After the subtraction above, communityDegree[currentCommunity]
			// is the degree of the old community without this node. Plugging the
			// old community back into the gain formula therefore yields exactly
			// zero; only a strictly positive alternative is a real improvement.
			removeCost := -weightsToCommunity[currentCommunity] + communityDegree[currentCommunity]*nodeDegree/m2

			communities := make([]int, 0, len(weightsToCommunity))
			for community := range weightsToCommunity {
				communities = append(communities, community)
			}
			sort.Ints(communities)

			bestCommunity := currentCommunity
			bestGain := 0.0
			for _, community := range communities {
				gain := removeCost + weightsToCommunity[community] - communityDegree[community]*nodeDegree/m2
				if gain > bestGain+louvainGainEpsilon {
					bestGain = gain
					bestCommunity = community
				}
			}

			partition[node] = bestCommunity
			communityDegree[bestCommunity] += nodeDegree
			if bestCommunity != currentCommunity {
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	return partition
}

func canonicalLouvainPartition(partition []int) []int {
	communitySet := make(map[int]bool, len(partition))
	communities := make([]int, 0, len(partition))
	for _, community := range partition {
		if !communitySet[community] {
			communitySet[community] = true
			communities = append(communities, community)
		}
	}
	sort.Ints(communities)
	canonical := make(map[int]int, len(communities))
	for idx, community := range communities {
		canonical[community] = idx
	}
	out := make([]int, len(partition))
	for idx, community := range partition {
		out[idx] = canonical[community]
	}
	return out
}

func countLouvainCommunities(partition []int) int {
	seen := make(map[int]bool, len(partition))
	for _, community := range partition {
		seen[community] = true
	}
	return len(seen)
}

func aggregateLouvainGraph(graph *louvainGraph, partition []int) *louvainGraph {
	communityCount := countLouvainCommunities(partition)
	aggregated := &louvainGraph{
		nodeCount: communityCount,
		adjacency: make([]map[int]float64, communityCount),
		degrees:   make([]float64, communityCount),
	}
	for i := range aggregated.adjacency {
		aggregated.adjacency[i] = make(map[int]float64)
	}
	for _, edge := range graph.uniqueEdges() {
		aggregated.addEdge(partition[edge.source], partition[edge.target], edge.weight)
	}
	return aggregated
}

func aggregateLouvainMembers(members [][]int, partition []int) [][]int {
	communityCount := countLouvainCommunities(partition)
	out := make([][]int, communityCount)
	for node, community := range partition {
		out[community] = append(out[community], members[node]...)
	}
	for community := range out {
		sort.Ints(out[community])
	}
	return out
}

func (g *louvainGraph) uniqueEdges() []louvainEdge {
	edges := make([]louvainEdge, 0)
	for source, row := range g.adjacency {
		for target, weight := range row {
			if target < source {
				continue
			}
			edges = append(edges, louvainEdge{source: source, target: target, weight: weight})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].source != edges[j].source {
			return edges[i].source < edges[j].source
		}
		return edges[i].target < edges[j].target
	})
	return edges
}

// deterministicShuffle is a Fisher-Yates shuffle driven by a local xorshift
// generator, not by global math/rand state. A fixed seed therefore fixes the
// traversal order without depending on Go runtime implementation details.
func deterministicShuffle(count int, seed uint64) []int {
	out := make([]int, count)
	for i := range out {
		out[i] = i
	}
	if count <= 1 {
		return out
	}
	state := seed
	if state == 0 {
		state = 0x9e3779b97f4a7c15
	}
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	for i := count - 1; i > 0; i-- {
		j := int(next() % uint64(i+1))
		out[i], out[j] = out[j], out[i]
	}
	return out
}
