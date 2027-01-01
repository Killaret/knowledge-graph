package engine

import (
	"regexp"
	"testing"

	"knowledge-graph-graph-service/internal/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyClusteringAssignsNodesAndMetadata(t *testing.T) {
	notes := []*db.Note{{ID: "n1", Title: "One"}, {ID: "n2", Title: "Two"}}
	layout := Layout3D(notes, nil)
	result := &ClusteringResult{
		Clusters: []*ClusterMembership{{ID: "cluster-1", NoteIDs: []string{"n1", "n2"}}},
		Subclusters: []*ClusterMembership{
			{ID: "sub-1", ParentID: "cluster-1", NoteIDs: []string{"n1"}},
			{ID: "sub-2", ParentID: "cluster-1", NoteIDs: []string{"n2"}},
		},
		Assignments: []*ClusterAssignment{
			{NoteID: "n1", ClusterID: "cluster-1", SubclusterID: "sub-1"},
			{NoteID: "n2", ClusterID: "cluster-1", SubclusterID: "sub-2"},
		},
	}

	ApplyClustering(layout, result)

	require.Len(t, layout.Nodes, 2)
	assert.Equal(t, "cluster-1", layout.Nodes[0].ClusterID)
	assert.Equal(t, "sub-1", layout.Nodes[0].SubclusterID)
	assert.Equal(t, "cluster-1", layout.Nodes[1].ClusterID)
	assert.Equal(t, "sub-2", layout.Nodes[1].SubclusterID)
	require.Len(t, layout.Clusters, 1)
	assert.Equal(t, 2, layout.Clusters[0].Size)
	assert.Regexp(t, regexp.MustCompile(`^#[0-9a-f]{6}$`), layout.Clusters[0].Color)
	require.Len(t, layout.Subclusters, 2)
	assert.Equal(t, "cluster-1", layout.Subclusters[0].ParentID)
	assert.Equal(t, 1, layout.Subclusters[0].Size)
}

func TestClusterMembershipColorIsDeterministicAndSubclusterKeepsParentHue(t *testing.T) {
	parent := &ClusterMembership{ID: "cluster-fixed"}
	childA := &ClusterMembership{ID: "sub-a", ParentID: parent.ID}
	childB := &ClusterMembership{ID: "sub-b", ParentID: parent.ID}

	assert.Equal(t, ClusterMembershipColor(parent), ClusterMembershipColor(parent))
	assert.Equal(t, ClusterMembershipColor(childA), ClusterMembershipColor(childA))
	assert.NotEqual(t, ClusterMembershipColor(parent), ClusterMembershipColor(childA))
	assert.NotEqual(t, ClusterMembershipColor(childA), ClusterMembershipColor(childB))

	parentH, _, _ := clusterHSL(parent.ID)
	childH, _, _ := subclusterHSL(parent.ID, childA.ID)
	assert.Equal(t, parentH, childH, "subcluster color must keep the parent hue")
}

func TestComputeDeltaClusterAssignmentMarksNodeUpdated(t *testing.T) {
	oldLayout := &LayoutResponse{Nodes: []*LayoutNode{{ID: "n1", Title: "One", X: 1, ClusterID: "c-old", SubclusterID: "s-old"}}}
	newLayout := &LayoutResponse{Nodes: []*LayoutNode{{ID: "n1", Title: "One", X: 1, ClusterID: "c-new", SubclusterID: "s-old"}}}

	delta := ComputeDelta(oldLayout, newLayout)

	require.Len(t, delta.UpdatedNodes, 1)
	assert.Equal(t, "c-new", delta.UpdatedNodes[0].ClusterID)
	assert.Empty(t, delta.AddedNodes)
	assert.Empty(t, delta.RemovedNodes)
}

func TestComputeDeltaClusterMetadataSetSemantics(t *testing.T) {
	oldLayout := &LayoutResponse{
		Clusters: []*ClusterMetadata{
			{ID: "c-remove", Color: "#111111", Size: 2},
			{ID: "c-update", Color: "#222222", Size: 2},
		},
		Subclusters: []*ClusterMetadata{{ID: "s-remove", ParentID: "c-remove", Color: "#333333", Size: 1}},
	}
	newLayout := &LayoutResponse{
		Clusters: []*ClusterMetadata{
			{ID: "c-update", Color: "#222222", Size: 3},
			{ID: "c-add", Color: "#444444", Size: 1},
		},
		Subclusters: []*ClusterMetadata{{ID: "s-add", ParentID: "c-add", Color: "#555555", Size: 1}},
	}

	delta := ComputeDelta(oldLayout, newLayout)

	require.Len(t, delta.AddedClusters, 1)
	assert.Equal(t, "c-add", delta.AddedClusters[0].ID)
	assert.Equal(t, []string{"c-remove"}, delta.RemovedClusters)
	require.Len(t, delta.UpdatedClusters, 1)
	assert.Equal(t, 3, delta.UpdatedClusters[0].Size)
	require.Len(t, delta.AddedSubclusters, 1)
	assert.Equal(t, []string{"s-remove"}, delta.RemovedSubclusters)
}

func TestLimitGraphDropsLinksOutsideTheNodeCap(t *testing.T) {
	notes := []*db.Note{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	links := []*db.Link{
		{Source: "a", Target: "b"},
		{Source: "b", Target: "c"},
	}

	limitedNotes, limitedLinks := LimitGraph(notes, links, 2)

	require.Len(t, limitedNotes, 2)
	require.Len(t, limitedLinks, 1)
	assert.Equal(t, "a", limitedLinks[0].Source)
	assert.Equal(t, "b", limitedLinks[0].Target)
}
