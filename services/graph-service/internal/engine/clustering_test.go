package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"

	"knowledge-graph-graph-service/internal/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type crossLingualEmbeddingFixture struct {
	Model     string               `json:"model"`
	Texts     map[string]string    `json:"texts"`
	Vectors   map[string][]float32 `json:"vectors"`
	RawCosine map[string]float64   `json:"raw_cosine"`
}

func loadCrossLingualEmbeddingFixture(t *testing.T) crossLingualEmbeddingFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/crosslingual_embeddings.json")
	require.NoError(t, err)
	var fixture crossLingualEmbeddingFixture
	require.NoError(t, json.Unmarshal(data, &fixture))
	require.Equal(t, "paraphrase-multilingual-MiniLM-L12-v2", fixture.Model)
	return fixture
}

func assignmentsByNote(result *ClusteringResult) map[string]*ClusterAssignment {
	out := make(map[string]*ClusterAssignment, len(result.Assignments))
	for _, assignment := range result.Assignments {
		out[assignment.NoteID] = assignment
	}
	return out
}

func membershipByNotes(groups []*ClusterMembership, noteIDs ...string) *ClusterMembership {
	want := append([]string(nil), noteIDs...)
	sort.Strings(want)
	for _, group := range groups {
		got := append([]string(nil), group.NoteIDs...)
		sort.Strings(got)
		if len(got) != len(want) {
			continue
		}
		same := true
		for i := range got {
			if got[i] != want[i] {
				same = false
				break
			}
		}
		if same {
			return group
		}
	}
	return nil
}

func copyClusteringState(result *ClusteringResult) *ClusteringState {
	return &ClusteringState{Clusters: result.Clusters, Subclusters: result.Subclusters}
}

func TestClusterGraphEmptyInput(t *testing.T) {
	result := ClusterGraph(nil, nil, nil, clusteringTestParams(), nil)

	require.NotNil(t, result)
	assert.Empty(t, result.Edges)
	assert.Empty(t, result.Clusters)
	assert.Empty(t, result.Subclusters)
	assert.Empty(t, result.Assignments)
}

func TestClusterGraphCrossLingualSameTopicFinalModelVectors(t *testing.T) {
	fixture := loadCrossLingualEmbeddingFixture(t)
	params := clusteringTestParams()
	params.SemanticThreshold = 0.7

	assert.Greater(t, fixture.RawCosine["ru_machine_learning/en_machine_learning"], params.SemanticThreshold)
	assert.Less(t, fixture.RawCosine["ru_machine_learning/ru_borscht"], params.SemanticThreshold)

	notes := clusteringTestNotes("ru_borscht", "en_machine_learning", "ru_machine_learning")
	result := ClusterGraph(notes, nil, fixture.Vectors, params, nil)
	byNote := assignmentsByNote(result)

	require.Contains(t, byNote, "ru_machine_learning")
	require.Contains(t, byNote, "en_machine_learning")
	require.Contains(t, byNote, "ru_borscht")
	assert.Equal(t,
		byNote["ru_machine_learning"].ClusterID,
		byNote["en_machine_learning"].ClusterID,
		"final-model vectors for the same meaning across Russian and English must cluster together",
	)
	assert.Equal(t,
		byNote["ru_machine_learning"].SubclusterID,
		byNote["en_machine_learning"].SubclusterID,
	)
	assert.NotEqual(t,
		byNote["ru_machine_learning"].ClusterID,
		byNote["ru_borscht"].ClusterID,
		"the unrelated Russian borscht vector is below tau and must not be pulled in by language",
	)
	assert.NotNil(t, findClusterEdge(result.Edges, "en_machine_learning", "ru_machine_learning"))
	assert.Nil(t, findClusterEdge(result.Edges, "ru_borscht", "ru_machine_learning"))
}

func TestClusterGraphDeterministicRepeatedAndPermuted(t *testing.T) {
	fixture := loadCrossLingualEmbeddingFixture(t)
	params := clusteringTestParams()
	notes := clusteringTestNotes("ru_borscht", "en_machine_learning", "ru_machine_learning")
	permutedNotes := clusteringTestNotes("ru_machine_learning", "ru_borscht", "en_machine_learning")
	links := []*db.Link{
		{ID: "l2", Source: "ru_borscht", Target: "en_machine_learning", LinkType: "related", SourceType: "gamma"},
		{ID: "l1", Source: "ru_machine_learning", Target: "en_machine_learning", LinkType: "related", SourceType: "user"},
	}
	permutedLinks := []*db.Link{links[1], links[0]}

	first := ClusterGraph(notes, links, fixture.Vectors, params, nil)
	second := ClusterGraph(notes, links, fixture.Vectors, params, nil)
	permuted := ClusterGraph(permutedNotes, permutedLinks, fixture.Vectors, params, nil)

	assert.Equal(t, first, second, "two recomputations on the same data must be byte-identical")
	assert.Equal(t, first, permuted, "note/link input order must not change partition or inherited IDs")
}

func TestClusterGraphAddingNotePreservesUnrelatedClusterIDs(t *testing.T) {
	vectors := map[string][]float32{
		"x1": {1, 0},
		"x2": {1, 0},
		"x3": {1, 0},
		"y1": {0, 1},
		"y2": {0, 1},
	}
	baselineNotes := clusteringTestNotes("x1", "x2", "y1", "y2")
	baseline := ClusterGraph(baselineNotes, nil, vectors, clusteringTestParams(), nil)

	previous := copyClusteringState(baseline)
	for _, cluster := range previous.Clusters {
		if membershipByNotes([]*ClusterMembership{cluster}, "y1", "y2") != nil {
			cluster.ID = "cluster-y-stable"
		}
	}
	for _, subcluster := range previous.Subclusters {
		if membershipByNotes([]*ClusterMembership{subcluster}, "y1", "y2") != nil {
			subcluster.ID = "subcluster-y-stable"
		}
	}

	extendedNotes := clusteringTestNotes("x3", "x1", "x2", "y1", "y2")
	extended := ClusterGraph(extendedNotes, nil, vectors, clusteringTestParams(), previous)
	byNote := assignmentsByNote(extended)

	assert.Equal(t, "cluster-y-stable", byNote["y1"].ClusterID, "an unrelated added note must not renumber existing clusters")
	assert.Equal(t, "cluster-y-stable", byNote["y2"].ClusterID)
	assert.Equal(t, "subcluster-y-stable", byNote["y1"].SubclusterID)
	assert.Equal(t, "subcluster-y-stable", byNote["y2"].SubclusterID)
	assert.Equal(t, byNote["x1"].ClusterID, byNote["x3"].ClusterID, "the new x note belongs to the x group")
	assert.NotEqual(t, byNote["x1"].ClusterID, byNote["y1"].ClusterID)
}

func TestInheritClusterIDsSplitLargerFragmentKeepsID(t *testing.T) {
	previous := []*ClusterMembership{
		{ID: "cluster-old", NoteIDs: []string{"a", "b", "c", "d", "e"}},
	}
	newGroups := []*ClusterMembership{
		{NoteIDs: []string{"d", "e"}},
		{NoteIDs: []string{"c", "a", "b"}},
	}

	inherited := InheritClusterIDs(newGroups, previous, "cluster")
	larger := membershipByNotes(inherited, "a", "b", "c")
	smaller := membershipByNotes(inherited, "d", "e")

	require.NotNil(t, larger)
	require.NotNil(t, smaller)
	assert.Equal(t, "cluster-old", larger.ID, "the larger overlapping fragment keeps the previous id")
	assert.NotEqual(t, "cluster-old", smaller.ID)
	assert.NotEmpty(t, smaller.ID)
}

func TestInheritClusterIDsEqualSplitIsOneToOneAndDeterministic(t *testing.T) {
	previous := []*ClusterMembership{
		{ID: "cluster-old", NoteIDs: []string{"a", "b", "c", "d"}},
	}
	newGroups := []*ClusterMembership{
		{NoteIDs: []string{"c", "d"}},
		{NoteIDs: []string{"a", "b"}},
	}

	first := InheritClusterIDs(newGroups, previous, "cluster")
	second := InheritClusterIDs(newGroups, previous, "cluster")

	assert.Equal(t, first, second)
	inheritedCount := 0
	for _, group := range first {
		if group.ID == "cluster-old" {
			inheritedCount++
		}
	}
	assert.Equal(t, 1, inheritedCount, "one previous id can be inherited by at most one fragment")
	assert.Equal(t, "cluster-old", membershipByNotes(first, "a", "b").ID, "ties resolve by deterministic lexical group keys")
}

func TestInheritClusterIDsDuplicatePreviousIDCannotBeUsedTwice(t *testing.T) {
	previous := []*ClusterMembership{
		{ID: "duplicate-old", NoteIDs: []string{"a", "b"}},
		{ID: "duplicate-old", NoteIDs: []string{"c", "d"}},
	}
	newGroups := []*ClusterMembership{
		{NoteIDs: []string{"a", "b"}},
		{NoteIDs: []string{"c", "d"}},
	}

	inherited := InheritClusterIDs(newGroups, previous, "cluster")

	uses := 0
	for _, group := range inherited {
		if group.ID == "duplicate-old" {
			uses++
		}
	}
	assert.Equal(t, 1, uses, "even corrupt previous state must not duplicate a cluster id in one partition")
}

func TestInheritClusterIDsNewIDsAreDeterministicAndNamespaced(t *testing.T) {
	groups := []*ClusterMembership{{NoteIDs: []string{"b", "a"}}}

	clusterA := InheritClusterIDs(groups, nil, "cluster")[0].ID
	clusterB := InheritClusterIDs(groups, nil, "cluster")[0].ID
	subcluster := InheritClusterIDs(groups, nil, "subcluster")[0].ID

	assert.Equal(t, clusterA, clusterB)
	assert.NotEqual(t, clusterA, subcluster)
	assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, clusterA)
}

func ringClusteringFixture() ([]*db.Note, []*db.Link) {
	notes := make([]*db.Note, 0, 16)
	for i := 15; i >= 0; i-- {
		id := fmt.Sprintf("n%02d", i)
		notes = append(notes, &db.Note{ID: id, Title: id})
	}
	links := make([]*db.Link, 0, 16)
	const pairs = 8
	for pair := 0; pair < pairs; pair++ {
		base := pair * 2
		id := func(idx int) string {
			return fmt.Sprintf("n%02d", idx)
		}
		links = append(links, &db.Link{
			ID:         "internal-" + id(base),
			Source:     id(base),
			Target:     id(base + 1),
			LinkType:   "dependency",
			SourceType: "user",
		})
		nextBase := ((pair + 1) % pairs) * 2
		links = append(links, &db.Link{
			ID:         "bridge-" + id(base),
			Source:     id(base + 1),
			Target:     id(nextBase),
			LinkType:   "related",
			SourceType: "user",
		})
	}
	return notes, links
}

func TestClusterGraphTwoLevelsAreNestedAndNonDegenerate(t *testing.T) {
	notes, links := ringClusteringFixture()
	result := ClusterGraph(notes, links, nil, clusteringTestParams(), nil)
	byNote := assignmentsByNote(result)

	require.NotEmpty(t, result.Clusters)
	require.NotEmpty(t, result.Subclusters)
	assert.Equal(t, byNote["n00"].ClusterID, byNote["n03"].ClusterID, "second Louvain layer merges neighbouring pairs")
	assert.Equal(t, byNote["n00"].SubclusterID, byNote["n01"].SubclusterID, "first Louvain layer keeps strong pairs together")
	assert.NotEqual(t, byNote["n00"].SubclusterID, byNote["n02"].SubclusterID, "subclusters are finer than clusters")

	clusterByID := make(map[string]*ClusterMembership, len(result.Clusters))
	for _, cluster := range result.Clusters {
		clusterByID[cluster.ID] = cluster
	}
	subclusterCountInSplitCluster := 0
	for _, subcluster := range result.Subclusters {
		require.NotEmpty(t, subcluster.ParentID)
		parent := clusterByID[subcluster.ParentID]
		require.NotNil(t, parent, "every subcluster parent id must reference a cluster")
		parentMembers := stringSet(parent.NoteIDs)
		for _, noteID := range subcluster.NoteIDs {
			assert.True(t, parentMembers[noteID], "subcluster %s contains %s outside parent %s", subcluster.ID, noteID, parent.ID)
		}
		if len(subcluster.NoteIDs) < len(parent.NoteIDs) {
			subclusterCountInSplitCluster++
		}
	}
	assert.Positive(t, subclusterCountInSplitCluster, "fixture must prove a non-degenerate two-level hierarchy")
}
