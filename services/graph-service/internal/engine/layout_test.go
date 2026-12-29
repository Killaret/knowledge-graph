package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LINK-ID-DELTA-1: gamma regeneration recreates link rows, so the same logical
// link (source:target:link_type, unchanged fields) can carry a fresh UUID.
// The delta must report that as a change of the link — otherwise the client
// keeps the stale id and the next edit/delete by id misses the row.

func deltaLinkFixture(id string) *LayoutLink {
	return &LayoutLink{
		ID:          id,
		Source:      "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11",
		Target:      "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a12",
		Weight:      0.9,
		LinkType:    "related",
		SourceType:  "gamma",
		GammaOrigin: true,
	}
}

func TestComputeDelta_LinkIDChangeIsAChange(t *testing.T) {
	oldLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{deltaLinkFixture("660e8400-e29b-41d4-a716-446655440002")},
	}
	newLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{deltaLinkFixture("770e8400-e29b-41d4-a716-446655440099")},
	}

	delta := ComputeDelta(oldLayout, newLayout)

	require.Len(t, delta.AddedLinks, 1, "same key with a fresh UUID must reach the client as a changed link")
	assert.Equal(t, "770e8400-e29b-41d4-a716-446655440099", delta.AddedLinks[0].ID)
	assert.Empty(t, delta.RemovedLinks, "set semantics: the change arrives as added_links only")
}

func TestComputeDelta_UnchangedLinkStaysEmpty(t *testing.T) {
	oldLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{deltaLinkFixture("660e8400-e29b-41d4-a716-446655440002")},
	}
	newLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{deltaLinkFixture("660e8400-e29b-41d4-a716-446655440002")},
	}

	delta := ComputeDelta(oldLayout, newLayout)

	assert.Empty(t, delta.AddedLinks, "identical id and fields — no false update")
	assert.Empty(t, delta.RemovedLinks)
	assert.Empty(t, delta.AddedNodes)
	assert.Empty(t, delta.RemovedNodes)
	assert.Empty(t, delta.UpdatedNodes)
}

func TestComputeDelta_WeightChangeStillReported(t *testing.T) {
	oldLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{deltaLinkFixture("660e8400-e29b-41d4-a716-446655440002")},
	}
	changed := deltaLinkFixture("660e8400-e29b-41d4-a716-446655440002")
	changed.Weight = 0.4
	newLayout := &LayoutResponse{
		Nodes: []*LayoutNode{},
		Links: []*LayoutLink{changed},
	}

	delta := ComputeDelta(oldLayout, newLayout)

	require.Len(t, delta.AddedLinks, 1, "weight recalculation must keep arriving as an update")
	assert.InDelta(t, 0.4, delta.AddedLinks[0].Weight, 1e-9)
}
