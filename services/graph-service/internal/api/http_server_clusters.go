package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"
)

// maxClusterNameRunes bounds user renames. The automatic TF-IDF form is a few
// words; 200 runes is generous for a human label and keeps the row small.
const maxClusterNameRunes = 200

// RenameClusterHandler handles PUT /api/v1/graph/clusters/{id}/name. The
// rename is written for the caller's own visibility scope — the scope whose
// partition the user actually sees; public scope is shared and not writable
// per user. After the write the scope's served layouts are invalidated so the
// next full/delta response carries the new name; inherited cluster ids are
// what make the rename survive recomputation.
func (s *HTTPServer) RenameClusterHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/graph/clusters/")
	if !strings.HasSuffix(rest, "/name") {
		http.Error(w, `{"error":"invalid cluster id"}`, http.StatusBadRequest)
		return
	}
	clusterID := strings.TrimSuffix(rest, "/name")
	if clusterID == "" || strings.Contains(clusterID, "/") {
		http.Error(w, `{"error":"invalid cluster id"}`, http.StatusBadRequest)
		return
	}

	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json body"}`, http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		http.Error(w, `{"error":"name must not be empty"}`, http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(name) > maxClusterNameRunes {
		http.Error(w, `{"error":"name too long"}`, http.StatusBadRequest)
		return
	}

	scope := s.cacheUserID(r.Context())
	if scope == "public" {
		// A caller reaching the authenticated endpoint without a user id must
		// not write shared state; treat it as a client error rather than guess.
		http.Error(w, `{"error":"cluster rename requires a user scope"}`, http.StatusForbidden)
		return
	}

	if err := s.postgres.SetClusterName(r.Context(), scope, clusterID, name); err != nil {
		http.Error(w, `{"error":"failed to save cluster name"}`, http.StatusInternalServerError)
		return
	}
	if err := s.cache.InvalidateScopeLayouts(r.Context(), scope); err != nil {
		http.Error(w, `{"error":"failed to invalidate graph cache"}`, http.StatusInternalServerError)
		return
	}

	s.sendJSON(w, http.StatusOK, map[string]string{"cluster_id": clusterID, "name": name})
}
