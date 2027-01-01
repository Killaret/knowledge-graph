package engine

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
)

// ApplyClustering projects one engine result onto a full-graph layout. The
// engine result belongs to a visibility scope, not to a rooted neighbourhood;
// callers must therefore use it only for full/public/delta serving paths.
func ApplyClustering(layout *LayoutResponse, result *ClusteringResult) {
	if layout == nil {
		return
	}
	for _, node := range layout.Nodes {
		node.ClusterID = ""
		node.SubclusterID = ""
	}
	layout.Clusters = []*ClusterMetadata{}
	layout.Subclusters = []*ClusterMetadata{}
	if result == nil {
		return
	}

	assignmentByNote := make(map[string]*ClusterAssignment, len(result.Assignments))
	for _, assignment := range result.Assignments {
		if assignment != nil {
			assignmentByNote[assignment.NoteID] = assignment
		}
	}
	for _, node := range layout.Nodes {
		assignment, ok := assignmentByNote[node.ID]
		if !ok {
			continue
		}
		node.ClusterID = assignment.ClusterID
		node.SubclusterID = assignment.SubclusterID
	}

	layout.Clusters = metadataFromMemberships(result.Clusters, result.Names)
	layout.Subclusters = metadataFromMemberships(result.Subclusters, result.Names)
}

func metadataFromMemberships(memberships []*ClusterMembership, names map[string]string) []*ClusterMetadata {
	out := make([]*ClusterMetadata, 0, len(memberships))
	for _, membership := range memberships {
		if membership == nil {
			continue
		}
		out = append(out, &ClusterMetadata{
			ID:       membership.ID,
			ParentID: membership.ParentID,
			Name:     names[membership.ID],
			Color:    ClusterMembershipColor(membership),
			Size:     len(membership.NoteIDs),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ClusterMembershipColor returns the deterministic API color of a membership.
// Subclusters keep the hue of their parent and vary only lightness/saturation,
// which encodes the hierarchy before the frontend applies translucency.
func ClusterMembershipColor(membership *ClusterMembership) string {
	if membership == nil {
		return "#777777"
	}
	if membership.ParentID == "" {
		return hslToHex(clusterHSL(membership.ID))
	}
	return hslToHex(subclusterHSL(membership.ParentID, membership.ID))
}

func subclusterHSL(parentID, id string) (h, s, l float64) {
	h, s, l = clusterHSL(parentID)
	sum := sha256.Sum256([]byte("p11-4-subcluster-color:" + id))
	if sum[0]%2 == 0 {
		l += 8 + float64(sum[1]%9)
	} else {
		l -= 8 + float64(sum[1]%9)
	}
	if sum[2]%2 == 0 {
		s += float64(sum[3] % 7)
	} else {
		s -= float64(sum[3] % 7)
	}
	return h, clamp(s, 45, 82), clamp(l, 32, 68)
}

func clusterHSL(id string) (h, s, l float64) {
	sum := sha256.Sum256([]byte("p11-4-cluster-color:" + id))
	h = float64((int(sum[0])<<8 | int(sum[1])) % 360)
	s = 58 + float64(sum[2]%18) // 58..75: visible on the dark canvas
	l = 46 + float64(sum[3]%10) // 46..55: mid-tone parent areas
	return h, s, l
}

func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// hslToHex converts CSS-style HSL values (h: 0..360, s/l: 0..100) to #rrggbb.
func hslToHex(h, s, l float64) string {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 360
	s = clamp(s/100, 0, 1)
	l = clamp(l/100, 0, 1)

	var r, g, b float64
	if s == 0 {
		r, g, b = l, l, l
	} else {
		var q float64
		if l < 0.5 {
			q = l * (1 + s)
		} else {
			q = l + s - l*s
		}
		p := 2*l - q
		r = hueToRGB(p, q, h+1.0/3.0)
		g = hueToRGB(p, q, h)
		b = hueToRGB(p, q, h-1.0/3.0)
	}
	return fmt.Sprintf("#%02x%02x%02x", channelHex(r), channelHex(g), channelHex(b))
}

func hueToRGB(p, q, t float64) float64 {
	if t < 0 {
		t++
	}
	if t > 1 {
		t--
	}
	switch {
	case t < 1.0/6.0:
		return p + (q-p)*6*t
	case t < 1.0/2.0:
		return q
	case t < 2.0/3.0:
		return p + (q-p)*(2.0/3.0-t)*6
	default:
		return p
	}
}

func channelHex(v float64) int {
	return int(math.Round(clamp(v, 0, 1) * 255))
}
