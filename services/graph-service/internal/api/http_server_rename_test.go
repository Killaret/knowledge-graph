package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// P11-4 slice 3 rename-endpoint tests. The criterion under test: a user
// rename is written to PostgreSQL, the scope's served layouts roll, and the
// new name reaches full/delta responses while inherited ids carry it across
// recomputation.

func renameRequest(t *testing.T, clusterID, name string) *http.Request {
	t.Helper()
	body := strings.NewReader(`{"name":` + `"` + name + `"` + `}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/graph/clusters/"+clusterID+"/name", body)
	return req.WithContext(withUserID(req.Context(), "user-1"))
}

func TestRenameClusterHandler_AppearsInFullGraphAndDelta(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	renames := map[string]string{}
	mockDB.On("GetEmbeddingStates", mock.Anything, mock.Anything).Return([]db.EmbeddingState{}, nil)
	mockDB.On("GetEmbeddings", mock.Anything, mock.Anything).Return(map[string][]float32{}, nil)
	mockDB.On("GetNoteKeywords", mock.Anything, mock.Anything).Return([]db.NoteKeyword{}, nil)
	// One shared map instance: the PUT mutates what later reads observe,
	// which is exactly the PostgreSQL behaviour being modeled.
	mockDB.On("GetClusterNames", mock.Anything, mock.Anything).Return(renames, nil)
	mockDB.On("SetClusterName", mock.Anything, "user-1", mock.Anything, mock.Anything).Return(nil)

	fullReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil)
	fullReq = fullReq.WithContext(withUserID(fullReq.Context(), "user-1"))
	first := httptest.NewRecorder()
	server.GetFullGraphHandler(first, fullReq)
	require.Equal(t, http.StatusOK, first.Code)
	var initial GraphApiResponse
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &initial))
	require.NotEmpty(t, initial.Data.Clusters)
	clusterID := initial.Data.Clusters[0].ID
	initialName := initial.Data.Clusters[0].Name

	recorder := httptest.NewRecorder()
	server.RenameClusterHandler(recorder, renameRequest(t, clusterID, "моё имя"))
	require.Equal(t, http.StatusOK, recorder.Code)
	mockDB.AssertCalled(t, "SetClusterName", mock.Anything, "user-1", clusterID, "моё имя")

	// After the write the rename store returns it; the scope cache was
	// invalidated, so the very next full response must carry the new name.
	renames[clusterID] = "моё имя"

	secondReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/full", nil)
	secondReq = secondReq.WithContext(withUserID(secondReq.Context(), "user-1"))
	second := httptest.NewRecorder()
	server.GetFullGraphHandler(second, secondReq)
	require.Equal(t, http.StatusOK, second.Code)
	var renamed GraphApiResponse
	require.NoError(t, json.Unmarshal(second.Body.Bytes(), &renamed))
	require.NotEmpty(t, renamed.Data.Clusters)
	assert.Equal(t, "моё имя", renamed.Data.Clusters[0].Name)
	assert.NotEqual(t, initial.Meta.Hash, renamed.Meta.Hash, "a rename is served data: the version must roll")

	// A delta client holding the pre-rename version learns the new name
	// through updated_clusters rather than a resync.
	deltaReq := httptest.NewRequest(http.MethodGet, "/api/v1/graph/delta?last_hash="+initial.Meta.Hash, nil)
	deltaReq = deltaReq.WithContext(withUserID(deltaReq.Context(), "user-1"))
	deltaRec := httptest.NewRecorder()
	server.GetDeltaHandler(deltaRec, deltaReq)
	require.Equal(t, http.StatusOK, deltaRec.Code)
	var delta engine.DeltaResponse
	require.NoError(t, json.Unmarshal(deltaRec.Body.Bytes(), &delta))
	assert.False(t, delta.Resync)
	found := false
	for _, cl := range delta.UpdatedClusters {
		if cl.ID == clusterID && cl.Name == "моё имя" {
			found = true
		}
	}
	assert.True(t, found, "the rename must travel in updated_clusters, got %+v", delta.UpdatedClusters)
	_ = initialName
}

func TestRenameClusterHandler_UnknownClusterRejected(t *testing.T) {
	_, c, server := newClusteredServer(t)
	require.NoError(t, c.SaveClusteringState(renameRequest(t, "unused", "x").Context(), "user-1", &cache.ClusteringStateRecord{
		InputHash: "h",
		Clusters: []*engine.ClusterMembership{
			{ID: "cl-1", NoteIDs: []string{clusterNoteA}},
		},
	}))

	rec := httptest.NewRecorder()
	server.RenameClusterHandler(rec, renameRequest(t, "missing-cluster", "новое имя"))
	assert.Equal(t, http.StatusNotFound, rec.Code, "an id outside the caller's current partition must not create an orphan rename")
}

func TestRenameClusterHandler_Validation(t *testing.T) {
	mockDB, _, server := newClusteredServer(t)
	expectClusteringReads(mockDB)

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"empty name rejected", http.MethodPut, "/api/v1/graph/clusters/cl-1/name", `{"name":"  "}`, http.StatusBadRequest},
		{"too long rejected", http.MethodPut, "/api/v1/graph/clusters/cl-1/name", `{"name":"` + strings.Repeat("й", 201) + `"}`, http.StatusBadRequest},
		{"get rejected", http.MethodGet, "/api/v1/graph/clusters/cl-1/name", ``, http.StatusMethodNotAllowed},
		{"missing id rejected", http.MethodPut, "/api/v1/graph/clusters//name", `{"name":"x"}`, http.StatusBadRequest},
		{"broken json rejected", http.MethodPut, "/api/v1/graph/clusters/cl-1/name", `{"name":`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body *strings.Reader
			if tc.body == "" {
				body = strings.NewReader("")
			} else {
				body = strings.NewReader(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, body)
			req = req.WithContext(withUserID(req.Context(), "user-1"))
			rec := httptest.NewRecorder()
			server.RenameClusterHandler(rec, req)
			assert.Equal(t, tc.want, rec.Code)
		})
	}
	mockDB.AssertNotCalled(t, "SetClusterName", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestRenameClusterHandler_MaxLengthAccepted(t *testing.T) {
	mockDB, c, server := newClusteredServer(t)
	expectClusteringReads(mockDB)
	mockDB.On("SetClusterName", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	require.NoError(t, c.SaveClusteringState(renameRequest(t, "unused", "x").Context(), "user-1", &cache.ClusteringStateRecord{
		InputHash: "h",
		Clusters: []*engine.ClusterMembership{
			{ID: "cl-1", NoteIDs: []string{clusterNoteA}},
		},
	}))

	name := strings.Repeat("й", 200)
	rec := httptest.NewRecorder()
	server.RenameClusterHandler(rec, renameRequest(t, "cl-1", name))
	assert.Equal(t, http.StatusOK, rec.Code, "exactly 200 runes is the documented ceiling")
}
