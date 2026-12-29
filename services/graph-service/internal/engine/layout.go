package engine

import "time"

// Layout type/node constants used by both 2D and 3D engines.
const (
	NodeTypeNote = "note"

	DefaultNodeSize = 1.0

	// Layout2DRadius is the circle radius for the 2D layout.
	Layout2DRadius = 100.0

	// Layout3DRadius is the helix radius for the 3D layout.
	Layout3DRadius = 120.0

	// Layout3DZStep is the vertical step between successive nodes in 3D.
	Layout3DZStep = 5.0
)

type LayoutNode struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Type  string  `json:"type"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Z     float64 `json:"z"`
	Size  float64 `json:"size"`
	// COMET-1 stage E: optional scheduling fields for the comet metaphor.
	DueAt  *time.Time `json:"due_at,omitempty"`
	DoneAt *time.Time `json:"done_at,omitempty"`
}

type LayoutLink struct {
	ID          string  `json:"id"`
	Source      string  `json:"source"`
	Target      string  `json:"target"`
	Weight      float64 `json:"weight"`
	LinkType    string  `json:"link_type"`
	SourceType  string  `json:"source_type"`
	GammaOrigin bool    `json:"gamma_origin"`
}

type LayoutResponse struct {
	Nodes []*LayoutNode `json:"nodes"`
	Links []*LayoutLink `json:"links"`
}

type DeltaResponse struct {
	AddedNodes   []*LayoutNode `json:"added_nodes,omitempty"`
	RemovedNodes []string      `json:"removed_nodes,omitempty"`
	UpdatedNodes []*LayoutNode `json:"updated_nodes,omitempty"`
	AddedLinks   []*LayoutLink `json:"added_links,omitempty"`
	RemovedLinks []*LayoutLink `json:"removed_links,omitempty"`
	CurrentHash  string        `json:"current_hash,omitempty"`
	// Resync tells the client its version is unknown to the server (snapshot
	// expired or never stored) and the graph must be reloaded wholesale.
	Resync bool `json:"resync,omitempty"`
}

func ComputeDelta(oldLayout, newLayout *LayoutResponse) *DeltaResponse {
	if oldLayout == nil {
		return &DeltaResponse{AddedNodes: newLayout.Nodes, AddedLinks: newLayout.Links}
	}

	oldNodeMap := make(map[string]*LayoutNode, len(oldLayout.Nodes))
	for _, node := range oldLayout.Nodes {
		oldNodeMap[node.ID] = node
	}

	newNodeMap := make(map[string]*LayoutNode, len(newLayout.Nodes))
	for _, node := range newLayout.Nodes {
		newNodeMap[node.ID] = node
	}

	addedNodes := make([]*LayoutNode, 0)
	updatedNodes := make([]*LayoutNode, 0)
	removedNodes := make([]string, 0)

	for id, newNode := range newNodeMap {
		if oldNode, exists := oldNodeMap[id]; !exists {
			addedNodes = append(addedNodes, newNode)
		} else if oldNode.Title != newNode.Title || oldNode.X != newNode.X || oldNode.Y != newNode.Y || oldNode.Z != newNode.Z {
			updatedNodes = append(updatedNodes, newNode)
		}
	}
	for id := range oldNodeMap {
		if _, exists := newNodeMap[id]; !exists {
			removedNodes = append(removedNodes, id)
		}
	}

	oldLinkMap := make(map[string]*LayoutLink, len(oldLayout.Links))
	for _, link := range oldLayout.Links {
		oldLinkMap[fmtLinkKey(link)] = link
	}
	newLinkMap := make(map[string]*LayoutLink, len(newLayout.Links))
	for _, link := range newLayout.Links {
		newLinkMap[fmtLinkKey(link)] = link
	}

	addedLinks := make([]*LayoutLink, 0)
	removedLinks := make([]*LayoutLink, 0)
	for key, link := range newLinkMap {
		old, exists := oldLinkMap[key]
		// Same key but different fields (weight recalculated, source_type
		// promoted) is reported as an add: clients apply added_links with
		// set-semantics, so the newer link object replaces the old one.
		// LINK-ID-DELTA-1: the id is a changing field too — gamma regeneration
		// re-creates the row with a fresh UUID, and the client edits/deletes
		// links by id, so a silent id swap strands it on the stale one.
		if !exists || old.ID != link.ID || old.Weight != link.Weight || old.SourceType != link.SourceType || old.GammaOrigin != link.GammaOrigin {
			addedLinks = append(addedLinks, link)
		}
	}
	for key := range oldLinkMap {
		if _, exists := newLinkMap[key]; !exists {
			removedLink := oldLinkMap[key]
			removedLinks = append(removedLinks, removedLink)
		}
	}

	return &DeltaResponse{
		AddedNodes:   addedNodes,
		RemovedNodes: removedNodes,
		UpdatedNodes: updatedNodes,
		AddedLinks:   addedLinks,
		RemovedLinks: removedLinks,
	}
}

func fmtLinkKey(link *LayoutLink) string {
	return link.Source + ":" + link.Target + ":" + link.LinkType
}
