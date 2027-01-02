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
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/graph/clusters/")
	if !strings.HasSuffix(rest, "/name") {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	clusterID := strings.TrimSuffix(rest, "/name")
	if clusterID == "" || strings.Contains(clusterID, "/") {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}

	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name must not be empty")
		return
	}
	if utf8.RuneCountInString(name) > maxClusterNameRunes {
		writeError(w, http.StatusBadRequest, "name too long")
		return
	}

	scope := s.cacheUserID(r.Context())
	if scope == "public" {
		// A caller reaching the authenticated endpoint without a user id must
		// not write shared state; treat it as a client error rather than guess.
		writeError(w, http.StatusForbidden, "cluster rename requires a user scope")
		return
	}

	state, err := s.cache.LoadClusteringState(r.Context(), scope)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load clustering state")
		return
	}
	known := false
	if state != nil {
		for _, cluster := range state.Clusters {
			if cluster != nil && cluster.ID == clusterID {
				known = true
				break
			}
		}
		if !known {
			for _, subcluster := range state.Subclusters {
				if subcluster != nil && subcluster.ID == clusterID {
					known = true
					break
				}
			}
		}
	}
	if !known {
		writeError(w, http.StatusNotFound, "cluster id not found in this scope")
		return
	}

	if err := s.postgres.SetClusterName(r.Context(), scope, clusterID, name); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save cluster name")
		return
	}
	if err := s.cache.InvalidateScopeLayouts(r.Context(), scope); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to invalidate graph cache")
		return
	}

	s.sendJSON(w, http.StatusOK, map[string]string{"cluster_id": clusterID, "name": name})
}
