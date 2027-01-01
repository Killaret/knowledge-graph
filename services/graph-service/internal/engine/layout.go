package engine

import (
	"sort"
	"time"

	"knowledge-graph-graph-service/internal/db"
)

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
	// P11-4: stable cluster assignment for the graph visibility scope this
	// layout was computed in. Empty only when clustering is unavailable on a
	// non-serving path (note neighbourhoods and the legacy gRPC fallback).
	ClusterID    string `json:"cluster_id,omitempty"`
	SubclusterID string `json:"subcluster_id,omitempty"`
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

// ClusterMetadata is the API-facing description of one cluster or
// subcluster. Name is intentionally empty in the integration slice: automatic
// lemma names and user renames are a later P11-4 slice. Color is deterministic
// from the stable id, so it survives recalculation together with the id.
type ClusterMetadata struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id,omitempty"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Size     int    `json:"size"`
}

type LayoutResponse struct {
	Nodes       []*LayoutNode      `json:"nodes"`
	Links       []*LayoutLink      `json:"links"`
	Clusters    []*ClusterMetadata `json:"clusters"`
	Subclusters []*ClusterMetadata `json:"subclusters"`
}

type DeltaResponse struct {
	AddedNodes   []*LayoutNode `json:"added_nodes,omitempty"`
	RemovedNodes []string      `json:"removed_nodes,omitempty"`
	UpdatedNodes []*LayoutNode `json:"updated_nodes,omitempty"`
	AddedLinks   []*LayoutLink `json:"added_links,omitempty"`
	RemovedLinks []*LayoutLink `json:"removed_links,omitempty"`
	// Cluster metadata deltas ride the same snapshot/version mechanism as
	// nodes and links. Membership itself is delivered through the cluster_id
	// fields of updated nodes; these lists carry identity, parent, name,
	// color and size changes.
	AddedClusters      []*ClusterMetadata `json:"added_clusters,omitempty"`
	RemovedClusters    []string           `json:"removed_clusters,omitempty"`
	UpdatedClusters    []*ClusterMetadata `json:"updated_clusters,omitempty"`
	AddedSubclusters   []*ClusterMetadata `json:"added_subclusters,omitempty"`
	RemovedSubclusters []string           `json:"removed_subclusters,omitempty"`
	UpdatedSubclusters []*ClusterMetadata `json:"updated_subclusters,omitempty"`
	CurrentHash        string             `json:"current_hash,omitempty"`
	// Resync tells the client its version is unknown to the server (snapshot
	// expired or never stored) and the graph must be reloaded wholesale.
	Resync bool `json:"resync,omitempty"`
}

func ComputeDelta(oldLayout, newLayout *LayoutResponse) *DeltaResponse {
	if oldLayout == nil {
		return &DeltaResponse{
			AddedNodes:       newLayout.Nodes,
			AddedLinks:       newLayout.Links,
			AddedClusters:    newLayout.Clusters,
			AddedSubclusters: newLayout.Subclusters,
		}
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
		} else if oldNode.Title != newNode.Title || oldNode.X != newNode.X || oldNode.Y != newNode.Y || oldNode.Z != newNode.Z || oldNode.ClusterID != newNode.ClusterID || oldNode.SubclusterID != newNode.SubclusterID {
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

	addedClusters, removedClusters, updatedClusters := diffClusterMetadata(oldLayout.Clusters, newLayout.Clusters)
	addedSubclusters, removedSubclusters, updatedSubclusters := diffClusterMetadata(oldLayout.Subclusters, newLayout.Subclusters)

	return &DeltaResponse{
		AddedNodes:         addedNodes,
		RemovedNodes:       removedNodes,
		UpdatedNodes:       updatedNodes,
		AddedLinks:         addedLinks,
		RemovedLinks:       removedLinks,
		AddedClusters:      addedClusters,
		RemovedClusters:    removedClusters,
		UpdatedClusters:    updatedClusters,
		AddedSubclusters:   addedSubclusters,
		RemovedSubclusters: removedSubclusters,
		UpdatedSubclusters: updatedSubclusters,
	}
}

func diffClusterMetadata(oldList, newList []*ClusterMetadata) (added []*ClusterMetadata, removed []string, updated []*ClusterMetadata) {
	oldByID := make(map[string]*ClusterMetadata, len(oldList))
	for _, item := range oldList {
		if item != nil {
			oldByID[item.ID] = item
		}
	}
	newByID := make(map[string]*ClusterMetadata, len(newList))
	for _, item := range newList {
		if item != nil {
			newByID[item.ID] = item
		}
	}

	newIDs := make([]string, 0, len(newByID))
	for id := range newByID {
		newIDs = append(newIDs, id)
	}
	sort.Strings(newIDs)
	for _, id := range newIDs {
		newItem := newByID[id]
		oldItem, exists := oldByID[id]
		if !exists {
			added = append(added, newItem)
			continue
		}
		if oldItem.ParentID != newItem.ParentID || oldItem.Name != newItem.Name || oldItem.Color != newItem.Color || oldItem.Size != newItem.Size {
			updated = append(updated, newItem)
		}
	}

	oldIDs := make([]string, 0, len(oldByID))
	for id := range oldByID {
		oldIDs = append(oldIDs, id)
	}
	sort.Strings(oldIDs)
	for _, id := range oldIDs {
		if _, exists := newByID[id]; !exists {
			removed = append(removed, id)
		}
	}
	return added, removed, updated
}

// LimitGraph applies the canonical full-graph node cap and drops links whose
// endpoints fell outside it. The database query is deliberately unchanged —
// the cap is a serving concern shared by full, delta and cluster recalculation.
func LimitGraph(notes []*db.Note, links []*db.Link, limit int) ([]*db.Note, []*db.Link) {
	if limit <= 0 || len(notes) <= limit {
		return notes, links
	}
	limitedNotes := notes[:limit]
	visible := make(map[string]bool, len(limitedNotes))
	for _, note := range limitedNotes {
		visible[note.ID] = true
	}
	limitedLinks := make([]*db.Link, 0, len(links))
	for _, link := range links {
		if visible[link.Source] && visible[link.Target] {
			limitedLinks = append(limitedLinks, link)
		}
	}
	return limitedNotes, limitedLinks
}

func fmtLinkKey(link *LayoutLink) string {
	return link.Source + ":" + link.Target + ":" + link.LinkType
}
