package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/clustering"
	"knowledge-graph-graph-service/internal/config"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"
	graphservice "knowledge-graph-graph-service/proto"

	"github.com/google/uuid"
)

// HTTPServer handles HTTP requests for the graph service
type HTTPServer struct {
	cache         *cache.RedisCache
	postgres      db.PostgresClient
	limit         int
	defaultDepth  int
	clusteringSvc *clustering.Service
}

// NewHTTPServer creates a new HTTP server. clusteringSvc is required on the
// production full/public/delta path; tests for unrelated handlers may pass nil.
func NewHTTPServer(postgres db.PostgresClient, cache *cache.RedisCache, limit, defaultDepth int, clusteringSvc *clustering.Service) *HTTPServer {
	return &HTTPServer{
		cache:         cache,
		postgres:      postgres,
		limit:         limit,
		defaultDepth:  defaultDepth,
		clusteringSvc: clusteringSvc,
	}
}

// GraphData represents the response structure
type GraphData struct {
	Nodes       []*engine.LayoutNode      `json:"nodes"`
	Links       []*engine.LayoutLink      `json:"links"`
	Clusters    []*engine.ClusterMetadata `json:"clusters"`
	Subclusters []*engine.ClusterMetadata `json:"subclusters"`
}

// GraphApiResponse wraps the graph data with metadata
type GraphApiResponse struct {
	Data GraphData `json:"data"`
	Meta *struct {
		TotalNodes int    `json:"total_nodes,omitempty"`
		TotalLinks int    `json:"total_links,omitempty"`
		Hash       string `json:"hash,omitempty"`
	} `json:"meta,omitempty"`
}

func (s *HTTPServer) cacheUserID(ctx context.Context) string {
	if isSkipAuthRequest(ctx) {
		return "skip-auth"
	}
	if userID, ok := userIDFromContext(ctx); ok && userID != "" {
		return userID
	}
	return "public"
}

func (s *HTTPServer) notesFilter(ctx context.Context) db.NotesFilter {
	filter := db.NotesFilter{}
	if isSkipAuthRequest(ctx) {
		// SKIP_AUTH is a trusted test mode: do not restrict visibility.
		return filter
	}
	if isPublicRequest(ctx) {
		filter.IsPublic = true
	} else if userID, ok := userIDFromContext(ctx); ok && userID != "" {
		filter.UserID = userID
	} else {
		// No user ID and not explicitly public -> treat as anonymous/public
		// to avoid leaking private notes when auth is disabled or bypassed.
		filter.IsPublic = true
	}
	return filter
}

// parseLayout returns the requested layout type (2d or 3d).
func parseLayout(r *http.Request) string {
	layoutType := r.URL.Query().Get("layout")
	if layoutType == "3d" {
		return "3d"
	}
	return "2d"
}

// computeServedDataHash is the graph version the client holds: it depends
// only on served data, never on computed positions, so a layout recalculation
// alone cannot roll the version forward. P11-4 cluster assignments and cluster
// metadata are served data: if recalculation moves a note, the hash must move
// with it or delta clients would never learn about the new area.
func computeServedDataHash(layout *engine.LayoutResponse) string {
	type nodeRec struct {
		ID, Title, Type         string
		ClusterID, SubclusterID string
	}
	type linkRec struct {
		ID, Source, Target, LinkType, SourceType string
		Weight                                   float64
		GammaOrigin                              bool
	}
	type clusterRec struct {
		ID, ParentID, Name, Color string
		Size                      int
	}

	ns := make([]nodeRec, 0, len(layout.Nodes))
	for _, n := range layout.Nodes {
		ns = append(ns, nodeRec{ID: n.ID, Title: n.Title, Type: n.Type, ClusterID: n.ClusterID, SubclusterID: n.SubclusterID})
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i].ID < ns[j].ID })

	ls := make([]linkRec, 0, len(layout.Links))
	for _, l := range layout.Links {
		ls = append(ls, linkRec{ID: l.ID, Source: l.Source, Target: l.Target, LinkType: l.LinkType, Weight: l.Weight, SourceType: l.SourceType, GammaOrigin: l.GammaOrigin})
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i].ID < ls[j].ID })

	clusterRecords := func(items []*engine.ClusterMetadata) []clusterRec {
		out := make([]clusterRec, 0, len(items))
		for _, item := range items {
			out = append(out, clusterRec{ID: item.ID, ParentID: item.ParentID, Name: item.Name, Color: item.Color, Size: item.Size})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return out
	}

	data, _ := json.Marshal(struct {
		Nodes       []nodeRec    `json:"n"`
		Links       []linkRec    `json:"l"`
		Clusters    []clusterRec `json:"c"`
		Subclusters []clusterRec `json:"s"`
	}{ns, ls, clusterRecords(layout.Clusters), clusterRecords(layout.Subclusters)})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// applyClustering annotates a full-scope layout. Rooted neighbourhood layouts
// intentionally stay unclustered: a partition computed on a depth-limited
// induced subgraph would not be the product cluster boundary.
func (s *HTTPServer) applyClustering(ctx context.Context, scope string, notes []*db.Note, links []*db.Link, layout *engine.LayoutResponse, persist bool) error {
	if s.clusteringSvc == nil {
		return nil
	}
	result, _, err := s.clusteringSvc.ComputeForGraph(ctx, scope, notes, links, persist)
	if err != nil {
		return err
	}
	engine.ApplyClustering(layout, result)
	return nil
}

// refreshCachedClusterNames refreshes the present-time cluster-name projection
// on a served-layout cache hit. Positions and membership stay cached; names do
// not, because NLP keyword extraction finishes after the layout was warmed.
// When the projection changes, the served-data hash and the cache/snapshot
// chain must move with it — otherwise delta clients would never receive the
// rename as updated cluster metadata.
func (s *HTTPServer) refreshCachedClusterNames(ctx context.Context, scope string, layout *engine.LayoutResponse, hash string) (string, error) {
	if s.clusteringSvc == nil {
		return hash, nil
	}
	if err := s.clusteringSvc.RefreshLayoutNames(ctx, scope, layout); err != nil {
		return "", err
	}
	refreshedHash := computeServedDataHash(layout)
	if refreshedHash == hash {
		return hash, nil
	}
	if err := s.cache.SaveFullLayout(ctx, scope, layout, refreshedHash); err != nil {
		log.Printf("[GraphService] Failed to refresh full layout cache after cluster-name projection change: %v", err)
	}
	if err := s.cache.SaveSnapshot(ctx, scope, refreshedHash, cachedLayoutKind(layout), layout); err != nil {
		log.Printf("[GraphService] Failed to save refreshed layout snapshot: %v", err)
	}
	return refreshedHash, nil
}

func cachedLayoutKind(layout *engine.LayoutResponse) string {
	if layout != nil {
		for _, node := range layout.Nodes {
			if node != nil && node.Z != 0 {
				return "3d"
			}
		}
	}
	return "2d"
}

// GetNoteGraphHandler handles GET /api/v1/graph/note/:id
func (s *HTTPServer) GetNoteGraphHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	noteID := extractNoteIDFromPath(r.URL.Path, "/api/v1/graph/note/")
	if noteID == "" {
		writeError(w, http.StatusBadRequest, "Note ID is required")
		return
	}
	if _, err := uuid.Parse(noteID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid note ID format (must be UUID)")
		return
	}

	depth := s.defaultDepth
	if depthStr := r.URL.Query().Get("depth"); depthStr != "" {
		if d, err := strconv.Atoi(depthStr); err == nil && d > 0 {
			depth = d
		}
	}
	layoutType := parseLayout(r)

	filter := s.notesFilter(ctx)
	filter.RootID = noteID
	filter.Depth = depth
	cacheUserID := s.cacheUserID(ctx)

	log.Printf("[GraphService] HTTP GetNoteGraph: noteID=%s, depth=%d, layout=%s, userID=%s, public=%v", noteID, depth, layoutType, filter.UserID, filter.IsPublic)

	if layoutType == "2d" {
		if cached, hash, err := s.cache.LoadNoteLayout(ctx, cacheUserID, noteID, depth); err == nil && cached != nil {
			log.Printf("[GraphService] Cache hit for note layout user=%s note=%s depth=%d (took %v)", cacheUserID, noteID, depth, time.Since(startTime))
			s.sendGraphData(w, cached, hash)
			return
		}
	}

	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load notes: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to load graph")
		return
	}

	var layout *engine.LayoutResponse
	if layoutType == "3d" {
		layout = engine.Layout3D(notes, links)
	} else {
		layout = engine.Layout2D(notes, links, noteID)
	}
	hash := computeLayoutHash(layout)

	if layoutType == "2d" {
		if err := s.cache.SaveNoteLayout(ctx, cacheUserID, noteID, depth, layout, hash); err != nil {
			log.Printf("[GraphService] Failed to cache layout: %v", err)
		}
	}

	log.Printf("[GraphService] GetNoteGraph completed in %v", time.Since(startTime))
	s.sendGraphData(w, layout, hash)
}

// resolveLimit resolves the effective node cap for a full-graph request.
// The configured limit (GRAPH_FULL_LIMIT / graph_service.full_limit) is the
// canonical size. Returns (effective limit, canonical):
//   - absent or non-positive ?limit → the configured cap, canonical
//   - ?limit below the cap → the requested limit, not canonical (a narrower
//     answer must not read from or overwrite the shared layout cache)
//   - ?limit above the cap → clamped to the cap, canonical
func (s *HTTPServer) resolveLimit(raw string) (int, bool) {
	if l, err := strconv.Atoi(raw); err == nil && l > 0 {
		if s.limit > 0 && l > s.limit {
			l = s.limit
		}
		return l, s.limit > 0 && l == s.limit
	}
	return s.limit, true
}

// GetFullGraphHandler handles GET /api/v1/graph/full with chunked transfer
func (s *HTTPServer) GetFullGraphHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	// CONFIG-AUDIT-1: the configured cap is the canonical size — it is the only
	// request shape allowed to read or write the shared layout cache. An
	// explicit narrower limit gets a fresh, truncated answer without touching
	// the cache (a limited page must not overwrite the snapshot deltas are
	// computed against); a wider one is clamped to the cap.
	limit, canonical := s.resolveLimit(r.URL.Query().Get("limit"))
	nocache := r.URL.Query().Get("nocache") == "1" || r.URL.Query().Get("nocache") == "true"

	filter := s.notesFilter(ctx)
	cacheUserID := s.cacheUserID(ctx)

	log.Printf("[GraphService] HTTP GetFullGraph: userID=%s, public=%v, limit=%d, canonical=%v, nocache=%v", filter.UserID, filter.IsPublic, limit, canonical, nocache)

	if canonical && !nocache {
		if cached, hash, err := s.cache.LoadFullLayout(ctx, cacheUserID); err == nil && cached != nil {
			hash, err = s.refreshCachedClusterNames(ctx, cacheUserID, cached, hash)
			if err != nil {
				log.Printf("[GraphService] Failed to refresh cluster names on full-graph cache hit: %v", err)
				writeError(w, http.StatusInternalServerError, "Failed to refresh cluster names")
				return
			}
			log.Printf("[GraphService] Cache hit for full graph user=%s (took %v)", cacheUserID, time.Since(startTime))
			s.sendGraphData(w, cached, hash)
			return
		}
	}

	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load full graph: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to load full graph")
		return
	}

	notes, links = engine.LimitGraph(notes, links, limit)

	layout := engine.Layout3D(notes, links)
	if err := s.applyClustering(ctx, cacheUserID, notes, links, layout, canonical); err != nil {
		log.Printf("[GraphService] Failed to cluster full graph: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to cluster graph")
		return
	}
	hash := computeServedDataHash(layout)

	if canonical {
		if err := s.cache.SaveFullLayout(ctx, cacheUserID, layout, hash); err != nil {
			log.Printf("[GraphService] Failed to cache full layout: %v", err)
		}
		// The served layout becomes the snapshot future deltas are computed
		// against — keyed by the data hash the client will send as last_hash.
		if err := s.cache.SaveSnapshot(ctx, cacheUserID, hash, "3d", layout); err != nil {
			log.Printf("[GraphService] Failed to save layout snapshot: %v", err)
		}
	}

	log.Printf("[GraphService] GetFullGraph completed in %v", time.Since(startTime))
	s.sendGraphData(w, layout, hash)
}

// GetPublicGraphHandler handles GET /api/v1/graph/public without authentication.
func (s *HTTPServer) GetPublicGraphHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	limit, canonical := s.resolveLimit(r.URL.Query().Get("limit"))
	layoutType := parseLayout(r)

	nocache := r.URL.Query().Get("nocache") == "1" || r.URL.Query().Get("nocache") == "true"

	filter := db.NotesFilter{IsPublic: true}

	log.Printf("[GraphService] HTTP GetPublicGraph: limit=%d, canonical=%v, layout=%s", limit, canonical, layoutType)

	if canonical && !nocache {
		if cached, hash, err := s.cache.LoadFullLayout(ctx, "public"); err == nil && cached != nil {
			hash, err = s.refreshCachedClusterNames(ctx, "public", cached, hash)
			if err != nil {
				log.Printf("[GraphService] Failed to refresh cluster names on public-graph cache hit: %v", err)
				writeError(w, http.StatusInternalServerError, "Failed to refresh cluster names")
				return
			}
			log.Printf("[GraphService] Cache hit for public graph (took %v)", time.Since(startTime))
			s.sendGraphData(w, cached, hash)
			return
		}
	}

	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load public graph: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to load public graph")
		return
	}

	notes, links = engine.LimitGraph(notes, links, limit)

	var layout *engine.LayoutResponse
	if layoutType == "3d" {
		layout = engine.Layout3D(notes, links)
	} else {
		layout = engine.Layout2D(notes, links, "")
	}
	if err := s.applyClustering(ctx, "public", notes, links, layout, canonical); err != nil {
		log.Printf("[GraphService] Failed to cluster public graph: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to cluster graph")
		return
	}
	hash := computeServedDataHash(layout)

	if canonical {
		if err := s.cache.SaveFullLayout(ctx, "public", layout, hash); err != nil {
			log.Printf("[GraphService] Failed to cache public layout: %v", err)
		}
		if err := s.cache.SaveSnapshot(ctx, "public", hash, layoutType, layout); err != nil {
			log.Printf("[GraphService] Failed to save public layout snapshot: %v", err)
		}
	}

	log.Printf("[GraphService] GetPublicGraph completed in %v", time.Since(startTime))
	s.sendGraphData(w, layout, hash)
}

// GetDeltaHandler handles GET /api/v1/graph/delta
func (s *HTTPServer) GetDeltaHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	filter := s.notesFilter(ctx)
	cacheUserID := s.cacheUserID(ctx)

	lastHash := r.URL.Query().Get("last_hash")
	if lastHash == "" {
		writeError(w, http.StatusBadRequest, "last_hash is required")
		return
	}

	log.Printf("[GraphService] HTTP GetDelta: userID=%s, public=%v, lastHash=%s", filter.UserID, filter.IsPublic, lastHash)

	// The delta is always computed against the snapshot the client actually
	// holds (keyed by the data hash it sent) — never against whatever happens
	// to be cached as the current full layout. Events clear the "full" pointer
	// but must not clear snapshots.
	snap, err := s.cache.LoadSnapshot(ctx, cacheUserID, lastHash)
	if err != nil {
		log.Printf("[GraphService] Failed to load snapshot %s: %v", lastHash, err)
	}
	if snap == nil || snap.Layout == nil {
		// The client's version is unknown — resync instead of pretending
		// the whole graph was added.
		log.Printf("[GraphService] No snapshot for hash %s — answering resync", lastHash)
		s.sendDeltaData(w, &engine.DeltaResponse{Resync: true})
		return
	}

	// A memoized delta is valid only for the current served-data version. The
	// cluster-name projection can move that version without a graph event
	// (asynchronous keyword extraction finishes after the first layout was
	// served), so refresh the current full-layout projection before trusting
	// a delta memo. Otherwise an empty delta cached in the pre-keyword window
	// would hide the automatic names for the delta TTL.
	currentCacheHash := ""
	if cached, hash, err := s.cache.LoadFullLayout(ctx, cacheUserID); err == nil && cached != nil {
		currentCacheHash, err = s.refreshCachedClusterNames(ctx, cacheUserID, cached, hash)
		if err != nil {
			log.Printf("[GraphService] Failed to refresh cluster names before delta cache reuse: %v", err)
			writeError(w, http.StatusInternalServerError, "Failed to refresh cluster names")
			return
		}
	}

	if delta, err := s.cache.LoadDelta(ctx, cacheUserID, lastHash); err == nil && delta != nil {
		if currentCacheHash == "" || delta.CurrentHash == currentCacheHash {
			log.Printf("[GraphService] Cache hit for delta (took %v)", time.Since(startTime))
			s.sendDeltaData(w, delta)
			return
		}
		log.Printf("[GraphService] Ignoring stale delta memo for %s: targets %s, current served version %s", lastHash, delta.CurrentHash, currentCacheHash)
	}

	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load current layout: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to load current layout")
		return
	}
	notes, links = engine.LimitGraph(notes, links, s.limit)

	// Positions in the delta are meaningful only in the same layout kind the
	// client's snapshot was computed in.
	var current *engine.LayoutResponse
	if snap.LayoutKind == "2d" {
		current = engine.Layout2D(notes, links, "")
	} else {
		current = engine.Layout3D(notes, links)
	}
	if err := s.applyClustering(ctx, cacheUserID, notes, links, current, true); err != nil {
		log.Printf("[GraphService] Failed to cluster current graph: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to cluster graph")
		return
	}
	currentHash := computeServedDataHash(current)

	delta := engine.ComputeDelta(snap.Layout, current)
	delta.CurrentHash = currentHash

	if err := s.cache.SaveDelta(ctx, cacheUserID, lastHash, delta); err != nil {
		log.Printf("[GraphService] Warning: failed to cache delta: %v", err)
	}
	// Keep a snapshot under the new hash too: the client's next poll diffs
	// against this version.
	if err := s.cache.SaveSnapshot(ctx, cacheUserID, currentHash, snap.LayoutKind, current); err != nil {
		log.Printf("[GraphService] Warning: failed to save layout snapshot: %v", err)
	}
	if err := s.cache.SaveFullLayout(ctx, cacheUserID, current, currentHash); err != nil {
		log.Printf("[GraphService] Warning: failed to update full layout cache: %v", err)
	}

	log.Printf("[GraphService] GetDelta completed in %v", time.Since(startTime))
	s.sendDeltaData(w, delta)
}

// sendGraphData sends the layout data as JSON response
func (s *HTTPServer) sendGraphData(w http.ResponseWriter, layout *engine.LayoutResponse, hash string) {
	response := GraphApiResponse{
		Data: GraphData{
			Nodes:       layout.Nodes,
			Links:       layout.Links,
			Clusters:    layout.Clusters,
			Subclusters: layout.Subclusters,
		},
		Meta: &struct {
			TotalNodes int    `json:"total_nodes,omitempty"`
			TotalLinks int    `json:"total_links,omitempty"`
			Hash       string `json:"hash,omitempty"`
		}{
			TotalNodes: len(layout.Nodes),
			TotalLinks: len(layout.Links),
			Hash:       hash,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Layout-Hash", hash)

	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("[GraphService] Failed to encode response: %v", err)
	}
}

// sendDeltaData sends the delta data as JSON response with the canonical
// added_nodes/removed_nodes/updated_nodes/added_links/removed_links shape.
func (s *HTTPServer) sendDeltaData(w http.ResponseWriter, delta *engine.DeltaResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Layout-Hash", delta.CurrentHash)

	if err := json.NewEncoder(w).Encode(delta); err != nil {
		log.Printf("[GraphService] Failed to encode delta response: %v", err)
	}
}

// NoteGraphRouter dispatches GET /api/v1/graph/note/:id/* requests to the
// appropriate note-centric handler.
func (s *HTTPServer) NoteGraphRouter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	path := strings.TrimPrefix(r.URL.Path, "/api/v1/graph/note/")
	if idx := strings.Index(path, "?"); idx != -1 {
		path = path[:idx]
	}
	path = strings.Trim(path, "/")
	segments := strings.Split(path, "/")
	if len(segments) == 0 || strings.TrimSpace(segments[0]) == "" {
		writeError(w, http.StatusBadRequest, "Note ID is required")
		return
	}
	noteID := strings.TrimSpace(segments[0])
	if _, err := uuid.Parse(noteID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid note ID format (must be UUID)")
		return
	}

	if len(segments) > 1 && segments[1] == "neighbors" {
		s.GetNoteNeighborsHandler(w, r.WithContext(ctx))
		return
	}

	s.GetNoteGraphHandler(w, r.WithContext(ctx))
}

// GetNoteNeighborsHandler handles GET /api/v1/graph/note/:id/neighbors?depth=
func (s *HTTPServer) GetNoteNeighborsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	noteID := extractNoteIDFromPath(r.URL.Path, "/api/v1/graph/note/")
	if noteID == "" {
		writeError(w, http.StatusBadRequest, "Note ID is required")
		return
	}

	depth := s.defaultDepth
	if d := r.URL.Query().Get("depth"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 {
			depth = parsed
		}
	}

	filter := s.notesFilter(ctx)

	log.Printf("[GraphService] HTTP GetNeighbors: noteID=%s, depth=%d, userID=%s, public=%v", noteID, depth, filter.UserID, filter.IsPublic)

	neighbors, err := engine.Neighbors(ctx, s.postgres, filter, noteID, depth)
	if err != nil {
		log.Printf("[GraphService] Failed to get neighbors: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to get neighbors")
		return
	}

	log.Printf("[GraphService] GetNeighbors completed in %v", time.Since(startTime))
	s.sendJSON(w, http.StatusOK, map[string]interface{}{"nodes": neighbors})
}

// GetPathHandler handles GET /api/v1/graph/path?from=&to=
func (s *HTTPServer) GetPathHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	fromID := strings.TrimSpace(r.URL.Query().Get("from"))
	toID := strings.TrimSpace(r.URL.Query().Get("to"))
	if fromID == "" || toID == "" {
		writeError(w, http.StatusBadRequest, "from and to are required")
		return
	}
	if _, err := uuid.Parse(fromID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid from note ID")
		return
	}
	if _, err := uuid.Parse(toID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid to note ID")
		return
	}

	filter := s.notesFilter(ctx)

	log.Printf("[GraphService] HTTP GetPath: from=%s, to=%s, userID=%s, public=%v", fromID, toID, filter.UserID, filter.IsPublic)

	path, err := engine.GetPath(ctx, s.postgres, filter, fromID, toID)
	if err != nil {
		log.Printf("[GraphService] Failed to get path: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to get path")
		return
	}

	log.Printf("[GraphService] GetPath completed in %v", time.Since(startTime))
	s.sendJSON(w, http.StatusOK, path)
}

// GetRecommendationsHandler handles GET /api/v1/graph/recommendations?note_id=&limit=
func (s *HTTPServer) GetRecommendationsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	startTime := time.Now()

	noteID := strings.TrimSpace(r.URL.Query().Get("note_id"))
	if noteID == "" {
		writeError(w, http.StatusBadRequest, "note_id is required")
		return
	}
	if _, err := uuid.Parse(noteID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid note ID")
		return
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	depth := s.defaultDepth
	if d := r.URL.Query().Get("depth"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 {
			depth = parsed
		}
	}

	filter := s.notesFilter(ctx)

	log.Printf("[GraphService] HTTP GetRecommendations: noteID=%s, depth=%d, limit=%d, userID=%s, public=%v", noteID, depth, limit, filter.UserID, filter.IsPublic)

	recommendations, err := engine.Recommendations(ctx, s.postgres, filter, noteID, depth, limit, 0, 0)
	if err != nil {
		log.Printf("[GraphService] Failed to get recommendations: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to get recommendations")
		return
	}

	log.Printf("[GraphService] GetRecommendations completed in %v", time.Since(startTime))
	s.sendJSON(w, http.StatusOK, map[string]interface{}{"recommendations": recommendations})
}

// RegisterHTTPHandlers registers all HTTP handlers
func RegisterHTTPHandlers(mux *http.ServeMux, srv graphservice.GraphServiceServer, cfg *config.Config, clusteringSvc *clustering.Service) {
	if gs, ok := srv.(*graphService); ok {
		httpServer := NewHTTPServer(gs.postgres, gs.cache, gs.fullLimit, gs.defaultDepth, clusteringSvc)

		// Health check (no auth)
		mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status":"ok","service":"graph-service"}`))
		})

		// Public graph endpoint (no auth)
		mux.HandleFunc("/api/v1/graph/public", AuthMiddleware(cfg, true, httpServer.GetPublicGraphHandler))

		// Private graph endpoints (require authentication)
		mux.HandleFunc("/api/v1/graph/note/", AuthMiddleware(cfg, false, httpServer.NoteGraphRouter))
		mux.HandleFunc("/api/v1/graph/full", AuthMiddleware(cfg, false, httpServer.GetFullGraphHandler))
		mux.HandleFunc("/api/v1/graph/delta", AuthMiddleware(cfg, false, httpServer.GetDeltaHandler))
		mux.HandleFunc("/api/v1/graph/path", AuthMiddleware(cfg, false, httpServer.GetPathHandler))
		mux.HandleFunc("/api/v1/graph/recommendations", AuthMiddleware(cfg, false, httpServer.GetRecommendationsHandler))
		mux.HandleFunc("/api/v1/graph/clusters/", AuthMiddleware(cfg, false, httpServer.RenameClusterHandler))
	}
}

// sendJSON writes v as JSON with the given status code.
func (s *HTTPServer) sendJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[GraphService] Failed to encode JSON response: %v", err)
	}
}

// extractNoteIDFromPath returns the first path segment after prefix.
func extractNoteIDFromPath(path, prefix string) string {
	p := strings.TrimPrefix(path, prefix)
	if idx := strings.Index(p, "?"); idx != -1 {
		p = p[:idx]
	}
	p = strings.Trim(p, "/")
	if idx := strings.Index(p, "/"); idx != -1 {
		p = p[:idx]
	}
	return strings.TrimSpace(p)
}
