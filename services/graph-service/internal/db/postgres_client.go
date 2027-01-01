package db

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Note struct {
	ID      string
	Title   string
	Type    string
	Creator string
	Public  bool
	// COMET-1 stage E: comet scheduling fields ride the node payload so the
	// 2D canvas can draw the "approaching" metaphor. Nil for non-dated notes.
	DueAt  *time.Time
	DoneAt *time.Time
}

type Link struct {
	ID          string
	Source      string
	Target      string
	LinkType    string
	Weight      float64
	SourceType  string
	GammaOrigin bool
	Creator     string
}

type Embedding struct {
	NoteID    string
	Vector    []float32
	UpdatedAt time.Time
}

// EmbeddingState is the cheap fingerprint of one embedding row. Version is
// the row's PostgreSQL xmin transaction id: it changes even when two writes
// land inside the same updated_at timestamp tick, so clustering does not have
// to parse the vector on every delta poll just to learn whether it changed.
type EmbeddingState struct {
	NoteID    string
	UpdatedAt time.Time
	Version   string
}

// NoteKeyword is one extracted keyword row: the canonical lemma plus the
// surface form as written in the note text. Cluster naming reads lemmas for
// TF-IDF and renders surfaces for display.
type NoteKeyword struct {
	NoteID  string
	Lemma   string
	Surface string
}

// NotesFilter defines the visibility and traversal scope for graph queries.
type NotesFilter struct {
	UserID   string // authenticated user id; empty means unscoped/internal/SKIP_AUTH
	IsPublic bool   // if true, only public notes
	RootID   string // empty means full graph
	Depth    int    // used only when RootID is set
}

type Neighbor struct {
	ID       string
	Title    string
	Type     string
	Weight   float64
	Distance int
}

type RecommendationCandidate struct {
	ID       string
	Title    string
	Type     string
	Weight   float64
	Distance int
}

type PostgresClient interface {
	GetNotes(ctx context.Context, filter NotesFilter) ([]*Note, []*Link, error)
	GetEmbeddings(ctx context.Context, noteIDs []string) (map[string][]float32, error)
	GetEmbeddingStates(ctx context.Context, noteIDs []string) ([]EmbeddingState, error)
	GetNoteNeighbors(ctx context.Context, filter NotesFilter, noteID string, depth int) ([]*Neighbor, error)
	GetShortestPath(ctx context.Context, filter NotesFilter, fromID, toID string) ([]string, int, float64, error)
	GetRecommendationCandidates(ctx context.Context, filter NotesFilter, noteID string, depth, limit int) ([]*RecommendationCandidate, error)
	RefreshClosureView(ctx context.Context) error
	// GetNoteOwnerIDs lists the distinct note owners — the user visibility
	// scopes a full-graph recalculation command must cover.
	GetNoteOwnerIDs(ctx context.Context) ([]string, error)
	// GetNoteKeywords loads keyword rows (lemma + surface) for cluster naming.
	GetNoteKeywords(ctx context.Context, noteIDs []string) ([]NoteKeyword, error)
	// GetClusterNames loads user renames of one visibility scope keyed by
	// cluster or subcluster id.
	GetClusterNames(ctx context.Context, scope string) (map[string]string, error)
	// SetClusterName upserts one user rename. Renames are user data and live
	// in PostgreSQL, not in the cache layer.
	SetClusterName(ctx context.Context, scope, clusterID, name string) error
}

type postgresClient struct {
	pool      *pgxpool.Pool
	modelName string
}

// NewPostgresClient creates a PostgreSQL client for the graph service.
// modelName is the embedding model used to filter vectors, avoiding mixed
// incompatible vector spaces.
func NewPostgresClient(pool *pgxpool.Pool, modelName string) PostgresClient {
	if modelName == "" {
		modelName = "paraphrase-multilingual-MiniLM-L12-v2"
	}
	return &postgresClient{pool: pool, modelName: modelName}
}

func (c *postgresClient) GetNotes(ctx context.Context, filter NotesFilter) ([]*Note, []*Link, error) {
	if filter.RootID == "" || filter.Depth <= 0 {
		return c.loadAll(ctx, filter)
	}
	return c.loadRooted(ctx, filter)
}

func (c *postgresClient) loadRooted(ctx context.Context, filter NotesFilter) ([]*Note, []*Link, error) {
	noteVis, noteArgs := noteVisibilitySQLWithAlias(filter, 2, "n")
	query := fmt.Sprintf(`WITH RECURSIVE nodes AS (
    SELECT n.id, n.title, n.type, n.due_at, n.done_at, 0 AS level
    FROM notes n
    WHERE n.id = $1 AND n.deleted_at IS NULL AND %s
  UNION ALL
    SELECT n.id, n.title, n.type, n.due_at, n.done_at, nodes.level + 1
    FROM nodes
    JOIN links l ON (l.source_note_id = nodes.id OR l.target_note_id = nodes.id)
    JOIN notes n ON n.id = CASE
        WHEN l.source_note_id = nodes.id THEN l.target_note_id
        ELSE l.source_note_id
      END
      AND n.deleted_at IS NULL AND %s
    WHERE nodes.level < $2 AND l.deleted_at IS NULL
  )
  SELECT DISTINCT id, title, type, due_at, done_at FROM nodes ORDER BY id;`, noteVis, noteVis)

	args := []interface{}{filter.RootID, filter.Depth}
	args = append(args, noteArgs...)

	rows, err := c.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	notes := make([]*Note, 0)
	for rows.Next() {
		var note Note
		if err := rows.Scan(&note.ID, &note.Title, &note.Type, &note.DueAt, &note.DoneAt); err != nil {
			return nil, nil, err
		}
		notes = append(notes, &note)
	}
	if rows.Err() != nil {
		return nil, nil, rows.Err()
	}

	ids := make([]string, 0, len(notes))
	for _, note := range notes {
		ids = append(ids, note.ID)
	}
	if len(ids) == 0 {
		return notes, nil, nil
	}

	links, err := c.loadLinksByNoteIDs(ctx, ids, filter)
	return notes, links, err
}

func (c *postgresClient) loadAll(ctx context.Context, filter NotesFilter) ([]*Note, []*Link, error) {
	noteVis, noteArgs := noteVisibilitySQL(filter, 0)
	notesQuery := fmt.Sprintf(`SELECT id, title, type, due_at, done_at FROM notes WHERE deleted_at IS NULL AND %s ORDER BY id`, noteVis)

	noteArgSlice := make([]interface{}, 0, len(noteArgs))
	noteArgSlice = append(noteArgSlice, noteArgs...)

	notesRows, err := c.pool.Query(ctx, notesQuery, noteArgSlice...)
	if err != nil {
		return nil, nil, err
	}
	defer notesRows.Close()

	notes := make([]*Note, 0)
	for notesRows.Next() {
		var note Note
		if err := notesRows.Scan(&note.ID, &note.Title, &note.Type, &note.DueAt, &note.DoneAt); err != nil {
			return nil, nil, err
		}
		notes = append(notes, &note)
	}
	if notesRows.Err() != nil {
		return nil, nil, notesRows.Err()
	}

	linkVis, linkArgs := linkVisibilitySQL(filter, 0)
	linksQuery := fmt.Sprintf(`SELECT id::text, source_note_id, target_note_id, link_type, weight, COALESCE(source_type, 'user'), (COALESCE(source_type, 'user') = 'gamma' OR COALESCE(metadata ? 'gamma', false)) FROM links WHERE deleted_at IS NULL AND %s ORDER BY id`, linkVis)

	linkArgSlice := make([]interface{}, 0, len(linkArgs))
	linkArgSlice = append(linkArgSlice, linkArgs...)

	linksRows, err := c.pool.Query(ctx, linksQuery, linkArgSlice...)
	if err != nil {
		return nil, nil, err
	}
	defer linksRows.Close()

	links := make([]*Link, 0)
	for linksRows.Next() {
		var link Link
		if err := linksRows.Scan(&link.ID, &link.Source, &link.Target, &link.LinkType, &link.Weight, &link.SourceType, &link.GammaOrigin); err != nil {
			return nil, nil, err
		}
		links = append(links, &link)
	}
	if linksRows.Err() != nil {
		return nil, nil, linksRows.Err()
	}

	return notes, links, nil
}

func (c *postgresClient) loadLinksByNoteIDs(ctx context.Context, ids []string, filter NotesFilter) ([]*Link, error) {
	linkVis, linkArgs := linkVisibilitySQL(filter, 1)
	query := fmt.Sprintf(`SELECT id::text, source_note_id, target_note_id, link_type, weight, COALESCE(source_type, 'user'), (COALESCE(source_type, 'user') = 'gamma' OR COALESCE(metadata ? 'gamma', false)) FROM links WHERE deleted_at IS NULL AND (source_note_id = ANY($1) OR target_note_id = ANY($1)) AND %s ORDER BY id`, linkVis)

	args := []interface{}{ids}
	args = append(args, linkArgs...)

	rows, err := c.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links := make([]*Link, 0)
	for rows.Next() {
		var link Link
		if err := rows.Scan(&link.ID, &link.Source, &link.Target, &link.LinkType, &link.Weight, &link.SourceType, &link.GammaOrigin); err != nil {
			return nil, err
		}
		links = append(links, &link)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return links, nil
}

func noteVisibilitySQL(filter NotesFilter, paramOffset int) (string, []interface{}) {
	if filter.IsPublic {
		return "is_public = true", nil
	}
	if filter.UserID != "" {
		return fmt.Sprintf("creator_id = $%d", paramOffset+1), []interface{}{filter.UserID}
	}
	return "TRUE", nil
}

func linkVisibilitySQL(filter NotesFilter, paramOffset int) (string, []interface{}) {
	if filter.IsPublic {
		// Only links between public notes. The sub-query is safe: ids are UUIDs,
		// visibility is a controlled boolean and the outer query already filters
		// by source/target from the rooted traversal.
		vis := "source_note_id IN (SELECT id FROM notes WHERE deleted_at IS NULL AND is_public = true) AND target_note_id IN (SELECT id FROM notes WHERE deleted_at IS NULL AND is_public = true)"
		return vis, nil
	}
	if filter.UserID != "" {
		// User-made links are visible to their creator. System-generated
		// (gamma) links carry creator_id NULL, so they are visible only when
		// both endpoint notes belong to the viewer — same isolation, no leak
		// of other users' auto-links.
		vis := fmt.Sprintf(
			`(creator_id = $%[1]d OR (creator_id IS NULL AND source_note_id IN (SELECT id FROM notes WHERE deleted_at IS NULL AND creator_id = $%[1]d) AND target_note_id IN (SELECT id FROM notes WHERE deleted_at IS NULL AND creator_id = $%[1]d)))`,
			paramOffset+1,
		)
		return vis, []interface{}{filter.UserID}
	}
	return "TRUE", nil
}

func (c *postgresClient) GetEmbeddings(ctx context.Context, noteIDs []string) (map[string][]float32, error) {
	if len(noteIDs) == 0 {
		return make(map[string][]float32), nil
	}

	query := `SELECT note_id, embedding::text, updated_at FROM note_embeddings WHERE note_id = ANY($1) AND model_name = $2`
	rows, err := c.pool.Query(ctx, query, noteIDs, c.modelName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	embeddings := make(map[string][]float32)
	for rows.Next() {
		var noteID string
		var vectorText string
		var updatedAt time.Time
		if err := rows.Scan(&noteID, &vectorText, &updatedAt); err != nil {
			return nil, err
		}
		vector, err := parseVectorText(vectorText)
		if err != nil {
			return nil, err
		}
		embeddings[noteID] = vector
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	return embeddings, nil
}

// GetEmbeddingStates returns cheap row fingerprints for the current embedding
// model. It deliberately does not decode vectors; the expensive vector load
// happens only after the fingerprinted cluster input hash actually changes.
func (c *postgresClient) GetEmbeddingStates(ctx context.Context, noteIDs []string) ([]EmbeddingState, error) {
	if len(noteIDs) == 0 {
		return []EmbeddingState{}, nil
	}

	query := `SELECT note_id, updated_at, xmin::text FROM note_embeddings WHERE note_id = ANY($1) AND model_name = $2 ORDER BY note_id`
	rows, err := c.pool.Query(ctx, query, noteIDs, c.modelName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	states := make([]EmbeddingState, 0, len(noteIDs))
	for rows.Next() {
		var state EmbeddingState
		if err := rows.Scan(&state.NoteID, &state.UpdatedAt, &state.Version); err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return states, nil
}

// GetNoteKeywords loads keyword rows for the given notes ordered
// deterministically. The weight column is deliberately not read: cluster
// naming scores lemmas by document frequency, not by extractor confidence.
func (c *postgresClient) GetNoteKeywords(ctx context.Context, noteIDs []string) ([]NoteKeyword, error) {
	if len(noteIDs) == 0 {
		return []NoteKeyword{}, nil
	}

	query := `SELECT note_id, keyword, surface FROM note_keywords WHERE note_id = ANY($1) ORDER BY note_id, keyword`
	rows, err := c.pool.Query(ctx, query, noteIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]NoteKeyword, 0)
	for rows.Next() {
		var row NoteKeyword
		if err := rows.Scan(&row.NoteID, &row.Lemma, &row.Surface); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return out, nil
}

// GetClusterNames returns the user renames of one scope keyed by cluster or
// subcluster id. Missing table rows are simply absent from the map.
func (c *postgresClient) GetClusterNames(ctx context.Context, scope string) (map[string]string, error) {
	rows, err := c.pool.Query(ctx, `SELECT cluster_id, name FROM cluster_names WHERE scope = $1 ORDER BY cluster_id`, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return out, nil
}

// SetClusterName upserts one user rename for a scope.
func (c *postgresClient) SetClusterName(ctx context.Context, scope, clusterID, name string) error {
	_, err := c.pool.Exec(ctx, `
		INSERT INTO cluster_names (scope, cluster_id, name, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (scope, cluster_id)
		DO UPDATE SET name = EXCLUDED.name, updated_at = now()`, scope, clusterID, name)
	return err
}

func parseVectorText(s string) ([]float32, error) {

	s = strings.TrimSpace(s)
	if s == "" || s == "NULL" {
		return nil, nil
	}
	s = strings.Trim(s, "[]")
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	vector := make([]float32, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseFloat(p, 32)
		if err != nil {
			return nil, fmt.Errorf("failed to parse vector element %q: %w", p, err)
		}
		vector = append(vector, float32(v))
	}
	return vector, nil
}

func (c *postgresClient) GetNoteNeighbors(ctx context.Context, filter NotesFilter, noteID string, depth int) ([]*Neighbor, error) {
	if depth <= 0 {
		depth = 2
	}

	vis, visArgs := noteVisibilitySQLWithAlias(filter, 2, "n")
	query := fmt.Sprintf(`SELECT id, title, type, distance, weight FROM (
	  SELECT c.descendant_id AS id, n.title, n.type, c.distance, c.weight
	  FROM note_links_closure c
	  JOIN notes n ON n.id = c.descendant_id
	  WHERE c.ancestor_id = $1 AND c.distance <= $2 AND n.deleted_at IS NULL AND %s
	  UNION
	  SELECT c.ancestor_id AS id, n.title, n.type, c.distance, c.weight
	  FROM note_links_closure c
	  JOIN notes n ON n.id = c.ancestor_id
	  WHERE c.descendant_id = $1 AND c.distance <= $2 AND n.deleted_at IS NULL AND %s
	) AS neighbors
	ORDER BY distance ASC, weight DESC`, vis, vis)

	args := []interface{}{noteID, depth}
	args = append(args, visArgs...)

	rows, err := c.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	neighbors := make([]*Neighbor, 0)
	for rows.Next() {
		var n Neighbor
		if err := rows.Scan(&n.ID, &n.Title, &n.Type, &n.Distance, &n.Weight); err != nil {
			return nil, err
		}
		if n.ID == noteID {
			continue
		}
		neighbors = append(neighbors, &n)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	return neighbors, nil
}

func (c *postgresClient) GetShortestPath(ctx context.Context, filter NotesFilter, fromID, toID string) ([]string, int, float64, error) {
	if fromID == "" || toID == "" {
		return nil, 0, 0, fmt.Errorf("from_id and to_id are required")
	}

	// The closure view no longer stores paths (migration 033): enumerating
	// every simple walk is what made REFRESH take minutes on dense graphs.
	// The path between two notes is computed here on demand — a
	// single-source BFS over live links, bounded by the consumers' max
	// depth (5). weight is the product along the returned path.
	vis, visArgs := noteVisibilitySQLForEndpoints(filter, 2)
	query := fmt.Sprintf(`WITH RECURSIVE walk AS (
	  SELECT l.target_note_id AS node, 1 AS distance, l.weight AS weight,
	         ARRAY[l.source_note_id, l.target_note_id]::uuid[] AS path
	  FROM links l
	  WHERE l.deleted_at IS NULL AND l.source_note_id = $1
	  UNION ALL
	  SELECT l.target_note_id, w.distance + 1, w.weight * l.weight, w.path || l.target_note_id
	  FROM walk w
	  JOIN links l ON l.source_note_id = w.node
	  WHERE l.deleted_at IS NULL
	    AND w.distance < 5
	    AND NOT l.target_note_id = ANY(w.path)
	)
	SELECT array_to_string(w.path, ','), w.distance, w.weight
	FROM walk w
	JOIN notes nf ON nf.id = $1
	JOIN notes nt ON nt.id = w.node
	WHERE w.node = $2
	  AND nf.deleted_at IS NULL AND nt.deleted_at IS NULL AND %s
	ORDER BY w.distance ASC, w.weight DESC
	LIMIT 1`, vis)

	args := []interface{}{fromID, toID}
	args = append(args, visArgs...)

	var pathStr string
	var distance int
	var weight float64
	err := c.pool.QueryRow(ctx, query, args...).Scan(&pathStr, &distance, &weight)
	if err == nil && pathStr != "" {
		return strings.Split(pathStr, ","), distance, weight, nil
	}

	// Try reverse direction and reverse the returned path.
	vis2, visArgs2 := noteVisibilitySQLForEndpoints(filter, 2)
	query2 := fmt.Sprintf(`WITH RECURSIVE walk AS (
	  SELECT l.target_note_id AS node, 1 AS distance, l.weight AS weight,
	         ARRAY[l.source_note_id, l.target_note_id]::uuid[] AS path
	  FROM links l
	  WHERE l.deleted_at IS NULL AND l.source_note_id = $2
	  UNION ALL
	  SELECT l.target_note_id, w.distance + 1, w.weight * l.weight, w.path || l.target_note_id
	  FROM walk w
	  JOIN links l ON l.source_note_id = w.node
	  WHERE l.deleted_at IS NULL
	    AND w.distance < 5
	    AND NOT l.target_note_id = ANY(w.path)
	)
	SELECT array_to_string(w.path, ','), w.distance, w.weight
	FROM walk w
	JOIN notes nf ON nf.id = $2
	JOIN notes nt ON nt.id = w.node
	WHERE w.node = $1
	  AND nf.deleted_at IS NULL AND nt.deleted_at IS NULL AND %s
	ORDER BY w.distance ASC, w.weight DESC
	LIMIT 1`, vis2)

	args2 := []interface{}{fromID, toID}
	args2 = append(args2, visArgs2...)

	err = c.pool.QueryRow(ctx, query2, args2...).Scan(&pathStr, &distance, &weight)
	if err != nil {
		return nil, 0, 0, err
	}
	parts := strings.Split(pathStr, ",")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return parts, distance, weight, nil
}

func (c *postgresClient) GetRecommendationCandidates(ctx context.Context, filter NotesFilter, noteID string, depth, limit int) ([]*RecommendationCandidate, error) {
	if depth <= 0 {
		depth = 2
	}
	if limit <= 0 {
		limit = 10
	}

	vis, visArgs := noteVisibilitySQLWithAlias(filter, 3, "n")
	query := fmt.Sprintf(`SELECT n.id, n.title, n.type, c.distance, c.weight
	FROM note_links_closure c
	JOIN notes n ON n.id = c.descendant_id
	WHERE c.ancestor_id = $1 AND c.distance <= $2 AND c.descendant_id <> $1
	  AND n.deleted_at IS NULL AND %s
	ORDER BY c.distance ASC, c.weight DESC
	LIMIT $3`, vis)

	args := []interface{}{noteID, depth, limit}
	args = append(args, visArgs...)

	rows, err := c.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := make([]*RecommendationCandidate, 0)
	for rows.Next() {
		var r RecommendationCandidate
		if err := rows.Scan(&r.ID, &r.Title, &r.Type, &r.Distance, &r.Weight); err != nil {
			return nil, err
		}
		candidates = append(candidates, &r)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	return candidates, nil
}

func (c *postgresClient) RefreshClosureView(ctx context.Context) error {
	_, err := c.pool.Exec(ctx, "REFRESH MATERIALIZED VIEW CONCURRENTLY note_links_closure")
	return err
}

// GetNoteOwnerIDs lists distinct owners of live notes. Automatic (gamma)
// links carry creator_id NULL, but notes always have an owner — every user
// scope with at least one note is covered.
func (c *postgresClient) GetNoteOwnerIDs(ctx context.Context) ([]string, error) {
	rows, err := c.pool.Query(ctx, `SELECT DISTINCT creator_id::text FROM notes WHERE deleted_at IS NULL AND creator_id IS NOT NULL ORDER BY creator_id::text`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return ids, nil
}

func noteVisibilitySQLWithAlias(filter NotesFilter, paramOffset int, alias string) (string, []interface{}) {
	if filter.IsPublic {
		return fmt.Sprintf("%s.is_public = true", alias), nil
	}
	if filter.UserID != "" {
		return fmt.Sprintf("%s.creator_id = $%d", alias, paramOffset+1), []interface{}{filter.UserID}
	}
	return "TRUE", nil
}

func noteVisibilitySQLForEndpoints(filter NotesFilter, paramOffset int) (string, []interface{}) {
	if filter.IsPublic {
		return "nf.is_public = true AND nt.is_public = true", nil
	}
	if filter.UserID != "" {
		return fmt.Sprintf("nf.creator_id = $%d AND nt.creator_id = $%d", paramOffset+1, paramOffset+1), []interface{}{filter.UserID}
	}
	return "TRUE", nil
}
