package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"
	graphservice "knowledge-graph-graph-service/proto"
)

// graphService implements the GraphServiceServer interface
type graphService struct {
	graphservice.UnimplementedGraphServiceServer
	cache           *cache.RedisCache
	postgres        db.PostgresClient
	fullLimit       int
	defaultDepth    int
	streamChunkSize int
}

// NewGraphService creates a new graph service instance
func NewGraphService(postgres db.PostgresClient, cache *cache.RedisCache, fullLimit, defaultDepth, streamChunkSize int) graphservice.GraphServiceServer {
	return &graphService{
		cache:           cache,
		postgres:        postgres,
		fullLimit:       fullLimit,
		defaultDepth:    defaultDepth,
		streamChunkSize: streamChunkSize,
	}
}

func (s *graphService) grpcUserID(ctx context.Context, reqUserID string) string {
	if isSkipAuthRequest(ctx) {
		return "skip-auth"
	}
	if userID, ok := userIDFromContext(ctx); ok && userID != "" {
		return userID
	}
	if reqUserID != "" {
		return reqUserID
	}
	return "public"
}

func (s *graphService) grpcFilter(ctx context.Context, reqUserID string) db.NotesFilter {
	filter := db.NotesFilter{}
	if isSkipAuthRequest(ctx) {
		// SKIP_AUTH is a trusted test mode: do not restrict visibility.
		return filter
	}
	if userID, ok := userIDFromContext(ctx); ok && userID != "" {
		filter.UserID = userID
	} else if reqUserID != "" && reqUserID != "public" {
		filter.UserID = reqUserID
	} else {
		// No authenticated user -> public-only to avoid leaking private notes.
		filter.IsPublic = true
	}
	return filter
}

// GetNoteLayout returns the layout for a specific note and its neighbors
func (s *graphService) GetNoteLayout(ctx context.Context, req *graphservice.NoteLayoutRequest) (*graphservice.LayoutResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request cannot be empty")
	}

	noteID := req.NoteId
	if noteID == "" {
		return nil, status.Error(codes.InvalidArgument, "note_id is required")
	}
	depth := req.Depth
	if depth <= 0 {
		depth = int32(s.defaultDepth)
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)
	filter.RootID = noteID
	filter.Depth = int(depth)

	log.Printf("[GraphService] GetNoteLayout: noteID=%s, depth=%d, userID=%s", noteID, depth, cacheUserID)

	// Try cache first
	if cached, hash, err := s.cache.LoadNoteLayout(ctx, cacheUserID, noteID, int(depth)); err == nil && cached != nil {
		log.Printf("[GraphService] Cache hit for note layout: %s", noteID)
		return convertLayoutResponse(cached, hash), nil
	}

	// Load from database
	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load notes from DB: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to load graph: %v", err)
	}

	// Generate layout
	layout := engine.Layout2D(notes, links, noteID)
	hash := computeLayoutHash(layout)

	// Cache the result
	if err := s.cache.SaveNoteLayout(ctx, cacheUserID, noteID, int(depth), layout, hash); err != nil {
		log.Printf("[GraphService] Warning: failed to cache note layout: %v", err)
	}

	return convertLayoutResponse(layout, hash), nil
}

// GetFullLayout streams the full graph layout in chunks
func (s *graphService) GetFullLayout(req *graphservice.FullLayoutRequest, stream graphservice.GraphService_GetFullLayoutServer) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, "request cannot be empty")
	}

	ctx := stream.Context()

	// CONFIG-AUDIT-1: same rule as the HTTP handler — the configured cap is
	// canonical; a narrower explicit limit bypasses the shared cache (read and
	// write), a wider one is clamped.
	limit := req.Limit
	canonical := true
	if limit <= 0 {
		limit = int32(s.fullLimit)
	} else {
		if s.fullLimit > 0 && int(limit) > s.fullLimit {
			limit = int32(s.fullLimit)
		}
		canonical = s.fullLimit > 0 && int(limit) == s.fullLimit
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)

	log.Printf("[GraphService] GetFullLayout: userID=%s, limit=%d, canonical=%v", cacheUserID, limit, canonical)

	// Try cache first — only for the canonical size; a cached full layout would
	// silently ignore a narrower requested limit.
	if canonical {
		if cached, hash, err := s.cache.LoadFullLayoutGRPC(ctx, cacheUserID); err == nil && cached != nil {
			log.Printf("[GraphService] Cache hit for full layout: user=%s", cacheUserID)
			return s.streamLayout(cached, hash, stream)
		}
	}

	// Load from database
	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load full graph from DB: %v", err)
		return status.Errorf(codes.Internal, "failed to load full graph: %v", err)
	}

	// Apply the same canonical graph cap as HTTP — including link filtering.
	notes, links = engine.LimitGraph(notes, links, int(limit))

	// Generate layout
	layout := engine.Layout3D(notes, links)
	hash := computeServedDataHash(layout)

	// Cache the result — only the canonical layout; a truncated one would
	// poison the snapshot future deltas are computed against.
	if canonical {
		if err := s.cache.SaveFullLayoutGRPC(ctx, cacheUserID, layout, hash); err != nil {
			log.Printf("[GraphService] Warning: failed to cache full layout: %v", err)
		}
		if err := s.cache.SaveSnapshotGRPC(ctx, cacheUserID, hash, "3d", layout); err != nil {
			log.Printf("[GraphService] Warning: failed to save layout snapshot: %v", err)
		}
	}

	return s.streamLayout(layout, hash, stream)
}

// streamLayout sends the layout in chunks
func (s *graphService) streamLayout(layout *engine.LayoutResponse, hash string, stream graphservice.GraphService_GetFullLayoutServer) error {
	chunkSize := s.streamChunkSize
	if chunkSize <= 0 {
		chunkSize = 100
	}
	totalNodes := len(layout.Nodes)

	for i := 0; i < totalNodes; i += chunkSize {
		end := i + chunkSize
		if end > totalNodes {
			end = totalNodes
		}

		chunk := &graphservice.LayoutChunk{
			Nodes:   convertLayoutNodes(layout.Nodes[i:end]),
			ChunkId: fmt.Sprintf("nodes-%d-%d", i, end),
		}

		if err := stream.Send(chunk); err != nil {
			log.Printf("[GraphService] Failed to send node chunk: %v", err)
			return err
		}
	}

	// Send links in a separate chunk
	linksChunk := &graphservice.LayoutChunk{
		Links:   convertLayoutLinks(layout.Links),
		ChunkId: "links",
	}

	if err := stream.Send(linksChunk); err != nil {
		log.Printf("[GraphService] Failed to send links chunk: %v", err)
		return err
	}

	// Send final chunk with hash
	finalChunk := &graphservice.LayoutChunk{
		ChunkId: fmt.Sprintf("hash:%s", hash),
	}

	if err := stream.Send(finalChunk); err != nil {
		log.Printf("[GraphService] Failed to send hash chunk: %v", err)
		return err
	}

	return nil
}

// GetDelta returns the delta between two layout versions
func (s *graphService) GetDelta(ctx context.Context, req *graphservice.DeltaRequest) (*graphservice.DeltaResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request cannot be empty")
	}

	lastHash := req.LastHash
	if lastHash == "" {
		return nil, status.Error(codes.InvalidArgument, "last_hash is required")
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)

	log.Printf("[GraphService] GetDelta: userID=%s, lastHash=%s", cacheUserID, lastHash)

	// Delta is computed against the client's own snapshot — see the HTTP
	// handler for the contract. No snapshot means the version is unknown:
	// NotFound tells the caller to resync wholesale.
	snap, err := s.cache.LoadSnapshotGRPC(ctx, cacheUserID, lastHash)
	if err != nil {
		log.Printf("[GraphService] Failed to load snapshot %s: %v", lastHash, err)
	}
	if snap == nil || snap.Layout == nil {
		return nil, status.Error(codes.NotFound, "snapshot not found: resync required")
	}

	// Try to load delta from cache first
	if delta, err := s.cache.LoadDeltaGRPC(ctx, cacheUserID, lastHash); err == nil && delta != nil {
		log.Printf("[GraphService] Cache hit for delta: %s", lastHash)
		return convertDeltaResponse(delta), nil
	}

	// Load current layout
	notes, links, err := s.postgres.GetNotes(ctx, filter)
	if err != nil {
		log.Printf("[GraphService] Failed to load current layout: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to load current layout: %v", err)
	}

	var current *engine.LayoutResponse
	if snap.LayoutKind == "2d" {
		current = engine.Layout2D(notes, links, "")
	} else {
		current = engine.Layout3D(notes, links)
	}

	currentHash := computeServedDataHash(current)

	// Compute delta
	delta := engine.ComputeDelta(snap.Layout, current)
	delta.CurrentHash = currentHash

	// Cache the delta
	if err := s.cache.SaveDeltaGRPC(ctx, cacheUserID, lastHash, delta); err != nil {
		log.Printf("[GraphService] Warning: failed to cache delta: %v", err)
	}
	if err := s.cache.SaveSnapshotGRPC(ctx, cacheUserID, currentHash, snap.LayoutKind, current); err != nil {
		log.Printf("[GraphService] Warning: failed to save layout snapshot: %v", err)
	}

	// Update cached full layout
	if err := s.cache.SaveFullLayoutGRPC(ctx, cacheUserID, current, currentHash); err != nil {
		log.Printf("[GraphService] Warning: failed to update full layout cache: %v", err)
	}

	return convertDeltaResponse(delta), nil
}

// Conversion functions

func convertLayoutResponse(layout *engine.LayoutResponse, hash string) *graphservice.LayoutResponse {
	return &graphservice.LayoutResponse{
		Nodes: convertLayoutNodes(layout.Nodes),
		Links: convertLayoutLinks(layout.Links),
		Hash:  hash,
	}
}

func convertLayoutNodes(nodes []*engine.LayoutNode) []*graphservice.LayoutNode {
	result := make([]*graphservice.LayoutNode, len(nodes))
	for i, node := range nodes {
		result[i] = &graphservice.LayoutNode{
			Id:    node.ID,
			Title: node.Title,
			Type:  node.Type,
			X:     node.X,
			Y:     node.Y,
			Z:     node.Z,
			Size:  node.Size,
		}
	}
	return result
}

func convertLayoutLinks(links []*engine.LayoutLink) []*graphservice.LayoutLink {
	result := make([]*graphservice.LayoutLink, len(links))
	for i, link := range links {
		result[i] = &graphservice.LayoutLink{
			Source:     link.Source,
			Target:     link.Target,
			Weight:     link.Weight,
			LinkType:   link.LinkType,
			SourceType: link.SourceType,
		}
	}
	return result
}

func convertDeltaResponse(delta *engine.DeltaResponse) *graphservice.DeltaResponse {
	return &graphservice.DeltaResponse{
		AddedNodes:   convertLayoutNodes(delta.AddedNodes),
		RemovedNodes: delta.RemovedNodes,
		UpdatedNodes: convertLayoutNodes(delta.UpdatedNodes),
		AddedLinks:   convertLayoutLinks(delta.AddedLinks),
		RemovedLinks: convertLayoutLinks(delta.RemovedLinks),
		CurrentHash:  delta.CurrentHash,
	}
}

// computeLayoutHash computes a hash of the layout for cache validation
func computeLayoutHash(layout *engine.LayoutResponse) string {
	data, _ := json.Marshal(layout)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// GetNeighbors returns the neighbors of a note within a given depth.
func (s *graphService) GetNeighbors(ctx context.Context, req *graphservice.NeighborRequest) (*graphservice.NeighborResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request cannot be empty")
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)
	depth := req.Depth
	if depth <= 0 {
		depth = int32(s.defaultDepth)
	}

	log.Printf("[GraphService] GetNeighbors: noteID=%s, depth=%d, userID=%s", req.NoteId, depth, cacheUserID)

	nodes, err := engine.Neighbors(ctx, s.postgres, filter, req.NoteId, int(depth))
	if err != nil {
		log.Printf("[GraphService] Failed to get neighbors: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to get neighbors: %v", err)
	}

	return &graphservice.NeighborResponse{Nodes: convertAnalyticsNodes(nodes)}, nil
}

// GetPath returns the shortest path between two notes.
func (s *graphService) GetPath(ctx context.Context, req *graphservice.PathRequest) (*graphservice.PathResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request cannot be empty")
	}
	if req.FromId == "" || req.ToId == "" {
		return nil, status.Error(codes.InvalidArgument, "from_id and to_id are required")
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)

	log.Printf("[GraphService] GetPath: from=%s, to=%s, userID=%s", req.FromId, req.ToId, cacheUserID)

	path, err := engine.GetPath(ctx, s.postgres, filter, req.FromId, req.ToId)
	if err != nil {
		log.Printf("[GraphService] Failed to get path: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to get path: %v", err)
	}

	return &graphservice.PathResponse{
		NoteIds:  path.NoteIDs,
		Distance: int32(path.Distance),
		Weight:   path.Weight,
	}, nil
}

// GetRecommendations returns ranked note recommendations.
func (s *graphService) GetRecommendations(ctx context.Context, req *graphservice.RecommendationsRequest) (*graphservice.RecommendationsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request cannot be empty")
	}
	if req.NoteId == "" {
		return nil, status.Error(codes.InvalidArgument, "note_id is required")
	}

	cacheUserID := s.grpcUserID(ctx, req.UserId)
	filter := s.grpcFilter(ctx, req.UserId)
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}

	log.Printf("[GraphService] GetRecommendations: noteID=%s, limit=%d, userID=%s", req.NoteId, limit, cacheUserID)

	recommendations, err := engine.Recommendations(ctx, s.postgres, filter, req.NoteId, s.defaultDepth, int(limit), 0, 0)
	if err != nil {
		log.Printf("[GraphService] Failed to get recommendations: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to get recommendations: %v", err)
	}

	return &graphservice.RecommendationsResponse{Recommendations: convertAnalyticsRecommendations(recommendations)}, nil
}

func convertAnalyticsNodes(nodes []*engine.AnalyticsNode) []*graphservice.NeighborNode {
	result := make([]*graphservice.NeighborNode, len(nodes))
	for i, n := range nodes {
		result[i] = &graphservice.NeighborNode{
			Id:       n.ID,
			Title:    n.Title,
			Type:     n.Type,
			Weight:   n.Weight,
			Distance: int32(n.Distance),
		}
	}
	return result
}

func convertAnalyticsRecommendations(recs []*engine.AnalyticsRecommendation) []*graphservice.Recommendation {
	result := make([]*graphservice.Recommendation, len(recs))
	for i, r := range recs {
		result[i] = &graphservice.Recommendation{
			NoteId:        r.NoteID,
			Title:         r.Title,
			Score:         r.Score,
			GraphScore:    r.GraphScore,
			SemanticScore: r.SemanticScore,
		}
	}
	return result
}

// RegisterGraphServiceServer is a wrapper for the generated registration function
func RegisterGraphServiceServer(s interface{}, srv graphservice.GraphServiceServer) {
	// This is handled by the generated code
}
