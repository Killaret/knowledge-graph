package api

import (
	"encoding/json"
	"net/http"
)

// writeError keeps graph-service error responses machine-readable. Handlers
// historically mixed plain text with JSON-shaped text/plain bodies; the HTTP
// contract exposes one shape instead.
func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
