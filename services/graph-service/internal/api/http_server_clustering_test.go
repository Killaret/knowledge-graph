package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/clustering"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// P11-4 slice 2 serving-path tests. Unlike the handler tests in
// http_server_test.go these install the real clustering service, because the
// contract under test is exactly the wiring: PostgreSQL rows in, clustered
// nodes/cluster metadata out, hashes and deltas consistent with both.

const (
	clusterNoteA = "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11"
	clusterNoteB = "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a12"
	clusterNoteC = "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a13"
)

func clusteredPair() ([]*db.Note, []*db.Link) {
	return []*db.Note{
			{ID: clusterNoteA, Title: "Alpha", Type: "star", Public: true},
			{ID: clusterNoteB, Title: "Beta", Type: "star", Public: true},
		}, []*db.Link{
			{
				ID:         "660e8400-e29b-41d4-a716-446655440002",
				Source:     clusterNoteA,
				Target:     clusterNoteB,
				LinkType:   "related",
				Weight:     0.9,
				SourceType: "user",
			},
		}
}

func newClusteredServer(t *testing.T) (*mockPostgresClient, *cache.RedisCache, *HTTPServer) {
	t.Helper()
	mockDB := &mockPostgresClient{}
	c, mr := newTestCache(t)
	t.Cleanup(mr.Close)
	svc := clustering.NewService(mockDB, c, engine.DefaultClusteringParams(), 1000, 0)
	server := NewHTTPServer(mockDB, c, 1000, 2, svc)
	return mockDB, c, server
}

func expectClusteringReads(mockDB *mockPostgresClient) {
	mockDB.On("GetEmbeddingStates", mock.Anything, mock.Anything).Return([]db.EmbeddingState{}, nil)
	mockDB.On("GetEmbeddings", mock.Anything, mock.Anything).Return(map[string][]float32{}, nil)
	mockDB.On("GetNoteKeywords", mock.Anything, mock.Anything).Return([]db.NoteKeyword{}, nil)
	mockDB.On("GetClusterNames", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
}

func clusterIDsByNode(nodes []*engine.LayoutNode) map[string]string {
	out := make(map[string]string, len(nodes))
	for _, n := range nodes {
		out[n.ID] = n.ClusterID
	}
	return out
}

// resultWithAssignments builds a consistent engine result fixture: membership
// lists are derived by grouping the assignments, the way the real engine
// output relates to them.
func resultWithAssignments(assignments ...*engine.ClusterAssignment) *engine.ClusteringResult {
	clusterNotes := map[string][]string{}
	subNotes := map[string][]string{}
	subParent := map[string]string{}
	for _, a := range assignments {
		clusterNotes[a.ClusterID] = append(clusterNotes[a.ClusterID], a.NoteID)
		subNotes[a.SubclusterID] = append(subNotes[a.SubclusterID], a.NoteID)
		subParent[a.SubclusterID] = a.ClusterID
	}
	result := &engine.ClusteringResult{Assignments: assignments}
	clusterIDs := make([]string, 0, len(clusterNotes))
	for id := range clusterNotes {
		clusterIDs = append(clusterIDs, id)
	}
	sort.Strings(clusterIDs)
	for _, id := range clusterIDs {
		noteIDs := clusterNotes[id]
		sort.Strings(noteIDs)
		result.Clusters = append(result.Clusters, &engine.ClusterMembership{ID: id, NoteIDs: noteIDs})
	}
	subIDs := make([]string, 0, len(subNotes))
	for id := range subNotes {
		subIDs = append(subIDs, id)
	}
	sort.Strings(subIDs)
	for _, id := range subIDs {
		noteIDs := subNotes[id]
		sort.Strings(noteIDs)
		result.Subclusters = append(result.Subclusters, &engine.ClusterMembership{ID: id, ParentID: subParent[id], NoteIDs: noteIDs})
	}
	return result
}

func pairAssignments(clusterA, clusterB string) *engine.ClusteringResult {
	return resultWithAssignments(
		&engine.ClusterAssignment{NoteID: clusterNoteA, ClusterID: clusterA, SubclusterID: "sub-" + clusterA},
		&engine.ClusterAssignment{NoteID: clusterNoteB, ClusterID: clusterB, SubclusterID: "sub-" + clusterB},
	)
}

func TestGetFullGraphHandler_ServesClusterAssignments(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	expectClusteringReads(mockDB)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil)
	rr := httptest.NewRecorder()
	server.GetFullGraphHandler(rr, req)

	require.Equal(t, http.StatusOK, rr.Code)
	var resp GraphApiResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))

	require.Len(t, resp.Data.Nodes, 2)
	for _, node := range resp.Data.Nodes {
		assert.NotEmpty(t, node.ClusterID, "every node of the canonical full graph carries a cluster id")
		assert.NotEmpty(t, node.SubclusterID, "every node of the canonical full graph carries a subcluster id")
	}
	// The manually linked pair must share one cluster even without embeddings:
	// a manual link alone creates an engine edge.
	assert.Equal(t, resp.Data.Nodes[0].ClusterID, resp.Data.Nodes[1].ClusterID)

	require.NotEmpty(t, resp.Data.Clusters, "cluster metadata list must ride the same response")
	require.NotEmpty(t, resp.Data.Subclusters)
	sizeSum := 0
	for _, cl := range resp.Data.Clusters {
		assert.NotEmpty(t, cl.ID)
		assert.NotEmpty(t, cl.Color, "color is deterministic from the stable id even before naming ships")
		sizeSum += cl.Size
	}
	assert.Equal(t, len(resp.Data.Nodes), sizeSum, "cluster sizes account for every node exactly once")
	assert.NotEmpty(t, resp.Meta.Hash)
	for _, sub := range resp.Data.Subclusters {
		assert.NotEmpty(t, sub.ParentID, "a subcluster names its parent cluster")
	}
}

func TestGetFullGraphHandler_ClusteredCacheHitStable(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	expectClusteringReads(mockDB)

	first := httptest.NewRecorder()
	server.GetFullGraphHandler(first, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	require.Equal(t, http.StatusOK, first.Code)

	second := httptest.NewRecorder()
	server.GetFullGraphHandler(second, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	require.Equal(t, http.StatusOK, second.Code)

	var a, b GraphApiResponse
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &a))
	require.NoError(t, json.Unmarshal(second.Body.Bytes(), &b))
	assert.Equal(t, a.Meta.Hash, b.Meta.Hash, "a cache hit serves the same version")
	assert.Equal(t, clusterIDsByNode(a.Data.Nodes), clusterIDsByNode(b.Data.Nodes))

	callsByMethod := map[string]int{}
	for _, call := range mockDB.Calls {
		callsByMethod[call.Method]++
	}
	assert.Equal(t, 1, callsByMethod["GetNotes"], "the second request is a cache hit and must not reload the graph")
	assert.Equal(t, 1, callsByMethod["GetEmbeddingStates"], "clustering fingerprinted once, on the miss")
	assert.Equal(t, 1, callsByMethod["GetEmbeddings"], "vectors load once, on the miss")
}

func TestGetPublicGraphHandler_CacheHitRefreshesAutomaticClusterNames(t *testing.T) {
	mockDB, c, server := newClusteredServer(t)

	layout := &engine.LayoutResponse{
		Nodes: []*engine.LayoutNode{
			{ID: clusterNoteA, Title: "Alpha", Type: "star", ClusterID: "c1"},
			{ID: clusterNoteB, Title: "Beta", Type: "star", ClusterID: "c2"},
		},
		Clusters: []*engine.ClusterMetadata{
			{ID: "c1", Name: "stale", Color: "#111111", Size: 1},
			{ID: "c2", Name: "stale", Color: "#222222", Size: 1},
		},
		Subclusters: []*engine.ClusterMetadata{},
	}
	require.NoError(t, c.SaveFullLayout(context.Background(), "public", layout, "stale-hash"))
	mockDB.On("GetNoteKeywords", mock.Anything, mock.Anything).Return([]db.NoteKeyword{
		{NoteID: clusterNoteA, Lemma: "semantic", Surface: "Semantic"},
		{NoteID: clusterNoteB, Lemma: "storage", Surface: "Storage"},
	}, nil)
	mockDB.On("GetClusterNames", mock.Anything, "public").Return(map[string]string{}, nil)

	rr := httptest.NewRecorder()
	server.GetPublicGraphHandler(rr, httptest.NewRequest(http.MethodGet, "/api/v1/graph/public", nil))
	require.Equal(t, http.StatusOK, rr.Code)

	var resp GraphApiResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	names := map[string]string{}
	for _, cluster := range resp.Data.Clusters {
		names[cluster.ID] = cluster.Name
	}
	assert.Equal(t, "Semantic", names["c1"], "a cache hit must not freeze automatic TF-IDF names for the layout-cache TTL")
	assert.Equal(t, "Storage", names["c2"])
	assert.NotEqual(t, "stale-hash", resp.Meta.Hash, "served cluster metadata is part of the version")
	for _, call := range mockDB.Calls {
		assert.NotEqual(t, "GetNotes", call.Method, "fresh names must not turn the layout cache hit into a full graph reload")
	}
}

func TestGetDeltaHandler_DoesNotServeStaleEmptyDeltaAfterKeywordsArrive(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes := []*db.Note{
		{ID: clusterNoteA, Title: "Alpha", Type: "star", Public: true},
		{ID: clusterNoteB, Title: "Beta", Type: "star", Public: true},
	}
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, []*db.Link{}, nil)
	mockDB.On("GetEmbeddingStates", mock.Anything, mock.Anything).Return([]db.EmbeddingState{}, nil)
	mockDB.On("GetEmbeddings", mock.Anything, mock.Anything).Return(map[string][]float32{}, nil)
	mockDB.On("GetClusterNames", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
	// The first full response and the first empty delta are computed before
	// the asynchronous keyword extractor lands (three reads: full miss, delta
	// cache validation and delta computation). Later calls must see the new
	// rows even when an empty delta was already memoized for the same hash.
	mockDB.On("GetNoteKeywords", mock.Anything, mock.Anything).Return([]db.NoteKeyword{}, nil).Times(3)
	mockDB.On("GetNoteKeywords", mock.Anything, mock.Anything).Return([]db.NoteKeyword{
		{NoteID: clusterNoteA, Lemma: "semantic", Surface: "Semantic"},
		{NoteID: clusterNoteB, Lemma: "storage", Surface: "Storage"},
	}, nil)

	fullReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil)
	full := httptest.NewRecorder()
	server.GetFullGraphHandler(full, fullReq)
	require.Equal(t, http.StatusOK, full.Code)
	var initial GraphApiResponse
	require.NoError(t, json.Unmarshal(full.Body.Bytes(), &initial))
	require.NotEmpty(t, initial.Meta.Hash)

	deltaPath := "/api/v1/graph/delta?last_hash=" + initial.Meta.Hash
	firstDelta := httptest.NewRecorder()
	server.GetDeltaHandler(firstDelta, httptest.NewRequest(http.MethodGet, deltaPath, nil))
	require.Equal(t, http.StatusOK, firstDelta.Code)
	var emptyDelta engine.DeltaResponse
	require.NoError(t, json.Unmarshal(firstDelta.Body.Bytes(), &emptyDelta))
	require.Empty(t, emptyDelta.UpdatedClusters)

	secondDelta := httptest.NewRecorder()
	server.GetDeltaHandler(secondDelta, httptest.NewRequest(http.MethodGet, deltaPath, nil))
	require.Equal(t, http.StatusOK, secondDelta.Code)
	var delta engine.DeltaResponse
	require.NoError(t, json.Unmarshal(secondDelta.Body.Bytes(), &delta))
	assert.False(t, delta.Resync)
	assert.NotEmpty(t, delta.UpdatedClusters, "an empty delta memoized before keyword extraction must not hide the automatic names")
	assert.NotEqual(t, initial.Meta.Hash, delta.CurrentHash, "the name projection is served metadata and rolls the target version")
}

func TestComputeServedDataHashSensitivity(t *testing.T) {
	notes, links := clusteredPair()

	clusteredLayout := func(result *engine.ClusteringResult) *engine.LayoutResponse {
		layout := engine.Layout3D(notes, links)
		engine.ApplyClustering(layout, result)
		return layout
	}
	base := clusteredLayout(pairAssignments("cl-1", "cl-1"))
	baseHash := computeServedDataHash(base)

	t.Run("position recalculation alone does not roll the version", func(t *testing.T) {
		moved := clusteredLayout(pairAssignments("cl-1", "cl-1"))
		for _, n := range moved.Nodes {
			n.X += 100
			n.Z += 50
		}
		assert.Equal(t, baseHash, computeServedDataHash(moved))
	})

	t.Run("cluster movement rolls the version", func(t *testing.T) {
		other := clusteredLayout(pairAssignments("cl-2", "cl-1"))
		assert.NotEqual(t, baseHash, computeServedDataHash(other),
			"if the hash did not move, delta clients would never learn about the new area")
	})

	t.Run("membership swap with identical metadata still rolls the version", func(t *testing.T) {
		// Two equal-size clusters exchanging members keep identical metadata —
		// same ids, same sizes, same colors — so the node-level cluster_id is
		// the only place the change is visible. Metadata-independent
		// sensitivity is what the hash owes the client here.
		fixedMetadata := func(layout *engine.LayoutResponse) {
			layout.Clusters = []*engine.ClusterMetadata{
				{ID: "cl-1", Name: "", Color: "#111111", Size: 1},
				{ID: "cl-2", Name: "", Color: "#222222", Size: 1},
			}
			layout.Subclusters = []*engine.ClusterMetadata{}
		}
		first := engine.Layout3D(notes, links)
		first.Nodes[0].ClusterID = "cl-1"
		first.Nodes[1].ClusterID = "cl-2"
		fixedMetadata(first)

		swapped := engine.Layout3D(notes, links)
		swapped.Nodes[0].ClusterID = "cl-2"
		swapped.Nodes[1].ClusterID = "cl-1"
		fixedMetadata(swapped)

		assert.NotEqual(t, computeServedDataHash(first), computeServedDataHash(swapped),
			"a membership swap invisible in metadata must still reach delta clients")
	})

	t.Run("cluster metadata change rolls the version", func(t *testing.T) {
		resized := clusteredLayout(pairAssignments("cl-1", "cl-1"))
		require.NotEmpty(t, resized.Clusters)
		resized.Clusters[0].Size++
		assert.NotEqual(t, baseHash, computeServedDataHash(resized))
	})

	t.Run("title change still rolls the version", func(t *testing.T) {
		renamed := clusteredLayout(pairAssignments("cl-1", "cl-1"))
		renamed.Nodes[0].Title = "Alpha Prime"
		assert.NotEqual(t, baseHash, computeServedDataHash(renamed))
	})

	t.Run("weight change rolls the served hash", func(t *testing.T) {
		reweighted := clusteredLayout(pairAssignments("cl-1", "cl-1"))
		reweighted.Links[0].Weight = 0.1
		assert.NotEqual(t, baseHash, computeServedDataHash(reweighted), "weight is served data")
	})
}

// The delta chain: initial full load → graph grows → delta against the old
// hash must carry the new node already clustered, plus the new cluster in the
// metadata delta, and the chain must converge on a second poll.
func TestGetDeltaHandler_CarriesClusterChanges(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil).Once()
	expectClusteringReads(mockDB)

	first := httptest.NewRecorder()
	server.GetFullGraphHandler(first, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	require.Equal(t, http.StatusOK, first.Code)
	var initial GraphApiResponse
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &initial))
	lastHash := initial.Meta.Hash
	require.NotEmpty(t, lastHash)

	// The graph grows by one isolated note.
	grownNotes := append([]*db.Note{}, notes...)
	grownNotes = append(grownNotes, &db.Note{ID: clusterNoteC, Title: "Gamma", Type: "star", Public: true})
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(grownNotes, links, nil)

	deltaReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/delta?last_hash="+lastHash, nil)
	deltaRec := httptest.NewRecorder()
	server.GetDeltaHandler(deltaRec, deltaReq)
	require.Equal(t, http.StatusOK, deltaRec.Code)

	var delta engine.DeltaResponse
	require.NoError(t, json.Unmarshal(deltaRec.Body.Bytes(), &delta))
	assert.False(t, delta.Resync)
	assert.NotEqual(t, lastHash, delta.CurrentHash, "the version must move when the graph grows")

	require.Len(t, delta.AddedNodes, 1)
	assert.Equal(t, clusterNoteC, delta.AddedNodes[0].ID)
	require.NotEmpty(t, delta.AddedNodes[0].ClusterID, "the added node arrives already clustered")

	found := false
	for _, cl := range delta.AddedClusters {
		if cl.ID == delta.AddedNodes[0].ClusterID {
			found = true
		}
	}
	assert.True(t, found, "the cluster owning the added node must appear in added_clusters")

	// The pre-existing pair keeps its inherited cluster id: unchanged clusters
	// must not reappear as added.
	initialCluster := clusterIDsByNode(initial.Data.Nodes)[clusterNoteA]
	for _, cl := range delta.AddedClusters {
		assert.NotEqual(t, initialCluster, cl.ID, "inherited ids keep the unchanged cluster out of the delta")
	}

	// Second poll against the new version converges: nothing added or removed.
	secondReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/delta?last_hash="+delta.CurrentHash, nil)
	secondRec := httptest.NewRecorder()
	server.GetDeltaHandler(secondRec, secondReq)
	require.Equal(t, http.StatusOK, secondRec.Code)
	var second engine.DeltaResponse
	require.NoError(t, json.Unmarshal(secondRec.Body.Bytes(), &second))
	assert.Empty(t, second.AddedNodes)
	assert.Empty(t, second.RemovedNodes)
	assert.Empty(t, second.AddedClusters)
	assert.Equal(t, delta.CurrentHash, second.CurrentHash, "an unchanged graph keeps its version")
}

// A narrower ?limit exploration is clustered for display, but must not become
// the canonical inheritance baseline — otherwise the next full recalculation
// would inherit ids from a truncated graph.
func TestGetFullGraphHandler_NarrowerLimitDoesNotPersistCanonicalState(t *testing.T) {
	mockDB, c, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	expectClusteringReads(mockDB)

	narrow := httptest.NewRecorder()
	server.GetFullGraphHandler(narrow, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full?limit=1", nil))
	require.Equal(t, http.StatusOK, narrow.Code)
	var narrowResp GraphApiResponse
	require.NoError(t, json.Unmarshal(narrow.Body.Bytes(), &narrowResp))
	require.Len(t, narrowResp.Data.Nodes, 1)
	assert.NotEmpty(t, narrowResp.Data.Nodes[0].ClusterID, "even the narrowed view is clustered for display")

	state, err := c.LoadClusteringState(context.Background(), "public")
	require.NoError(t, err)
	assert.Nil(t, state, "a narrower exploration must not persist the canonical previous partition")

	canonical := httptest.NewRecorder()
	server.GetFullGraphHandler(canonical, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	require.Equal(t, http.StatusOK, canonical.Code)
	state, err = c.LoadClusteringState(context.Background(), "public")
	require.NoError(t, err)
	assert.NotNil(t, state, "the canonical request is the one that seeds inheritance")
}

// The empty graph is a valid product state (a fresh account): it must serve
// empty cluster lists — JSON arrays, not nulls — instead of erroring.
func TestGetFullGraphHandler_EmptyGraph(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return([]*db.Note{}, []*db.Link{}, nil)
	expectClusteringReads(mockDB)

	rr := httptest.NewRecorder()
	server.GetFullGraphHandler(rr, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	require.Equal(t, http.StatusOK, rr.Code)

	var raw map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &raw))
	data := raw["data"].(map[string]interface{})
	assert.NotNil(t, data["clusters"], "clusters must be an empty array, never null")
	assert.Len(t, data["clusters"], 0)
	assert.Len(t, data["subclusters"], 0)
	assert.Len(t, data["nodes"], 0)
}

// A fingerprint-read failure must fail the request, not degrade into serving
// a silently unclustered (or differently clustered) graph: a transient 500 is
// retryable, while a wrong partition would roll the client version forward
// onto corrupted state.
func TestGetFullGraphHandler_EmbeddingStateFailureIsAnError(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	mockDB.On("GetEmbeddingStates", mock.Anything, mock.Anything).Return([]db.EmbeddingState{}, assert.AnError)
	mockDB.On("GetEmbeddings", mock.Anything, mock.Anything).Return(map[string][]float32{}, nil)

	rr := httptest.NewRecorder()
	server.GetFullGraphHandler(rr, httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil))
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

// Rooted note neighbourhoods are induced subgraphs: partitioning them would
// invent boundaries the full-scope partition does not have, so they stay
// unclustered even with the service installed.
func TestGetNoteGraphHandler_NotClustered(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	mockDB.On("GetEmbeddings", mock.Anything, mock.Anything).Return(map[string][]float32{}, nil)
	mockDB.On("GetEmbeddingStates", mock.Anything, mock.Anything).Return([]db.EmbeddingState{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/graph/note/"+clusterNoteA+"?depth=2", nil)
	rr := httptest.NewRecorder()
	server.GetNoteGraphHandler(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)

	var resp GraphApiResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.NotEmpty(t, resp.Data.Nodes)
	for _, node := range resp.Data.Nodes {
		assert.Empty(t, node.ClusterID, "neighbourhood layouts never carry the full-scope partition")
	}
	mockDB.AssertNotCalled(t, "GetEmbeddingStates", mock.Anything, mock.Anything)
}
