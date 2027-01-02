package clustering

import (
	"context"
	"testing"
	"time"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePostgres struct {
	notes      []*db.Note
	links      []*db.Link
	states     []db.EmbeddingState
	embeddings map[string][]float32
	keywords   []db.NoteKeyword
	renames    map[string]string

	keywordsErr error
	renamesErr  error

	lastFilter    db.NotesFilter
	stateCalls    int
	vectorCalls   int
	getNotesCalls int
	keywordCalls  int
}

func (f *fakePostgres) GetNotes(ctx context.Context, filter db.NotesFilter) ([]*db.Note, []*db.Link, error) {
	f.getNotesCalls++
	f.lastFilter = filter
	return f.notes, f.links, nil
}

func (f *fakePostgres) GetEmbeddings(ctx context.Context, noteIDs []string) (map[string][]float32, error) {
	f.vectorCalls++
	return f.embeddings, nil
}

func (f *fakePostgres) GetEmbeddingStates(ctx context.Context, noteIDs []string) ([]db.EmbeddingState, error) {
	f.stateCalls++
	return f.states, nil
}

func (f *fakePostgres) GetNoteNeighbors(ctx context.Context, filter db.NotesFilter, noteID string, depth int) ([]*db.Neighbor, error) {
	return nil, nil
}

func (f *fakePostgres) GetShortestPath(ctx context.Context, filter db.NotesFilter, fromID, toID string) ([]string, int, float64, error) {
	return nil, 0, 0, nil
}

func (f *fakePostgres) GetRecommendationCandidates(ctx context.Context, filter db.NotesFilter, noteID string, depth, limit int) ([]*db.RecommendationCandidate, error) {
	return nil, nil
}

func (f *fakePostgres) RefreshClosureView(ctx context.Context) error { return nil }

func (f *fakePostgres) GetNoteOwnerIDs(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (f *fakePostgres) GetNoteKeywords(ctx context.Context, noteIDs []string) ([]db.NoteKeyword, error) {
	f.keywordCalls++
	return f.keywords, f.keywordsErr
}

func (f *fakePostgres) GetClusterNames(ctx context.Context, scope string) (map[string]string, error) {
	out := map[string]string{}
	for key, value := range f.renames {
		out[key] = value
	}
	return out, f.renamesErr
}

func (f *fakePostgres) SetClusterName(ctx context.Context, scope, clusterID, name string) error {
	if f.renames == nil {
		f.renames = map[string]string{}
	}
	f.renames[clusterID] = name
	return nil
}

func newServiceFixture(t *testing.T) (*Service, *fakePostgres, *cache.RedisCache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	c := cache.NewRedisCache(redisClient)
	fp := &fakePostgres{embeddings: map[string][]float32{}}
	return NewService(fp, c, engine.DefaultClusteringParams(), 100, 0), fp, c, mr
}

func serviceInput() ([]*db.Note, []*db.Link) {
	return []*db.Note{
			{ID: "note-a", Title: "A"},
			{ID: "note-b", Title: "B"},
		}, []*db.Link{
			{ID: "link-1", Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "user", Weight: 0.1},
		}
}

func TestComputeForGraphCachesByInputHashAndPersistsPreviousState(t *testing.T) {
	svc, fp, c, _ := newServiceFixture(t)
	notes, links := serviceInput()
	fp.states = []db.EmbeddingState{{NoteID: "note-a", UpdatedAt: time.Unix(10, 0), Version: "10"}}

	result, inputHash, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Assignments, 2)
	assert.Equal(t, 1, fp.vectorCalls)
	require.NotEmpty(t, inputHash)

	state, err := c.LoadClusteringState(context.Background(), "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	assert.Equal(t, inputHash, state.InputHash)
	require.NotEmpty(t, state.Clusters)

	again, againHash, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	assert.Equal(t, inputHash, againHash)
	assert.Equal(t, result, again)
	assert.Equal(t, 1, fp.vectorCalls, "same fingerprint must hit the result cache instead of decoding vectors")
	assert.Equal(t, 2, fp.stateCalls, "state fingerprints are cheap and may be read on every call")
}

func TestCanonicalMemoHitBackfillsMissingState(t *testing.T) {
	svc, fp, c, _ := newServiceFixture(t)
	notes, links := serviceInput()
	ctx := context.Background()

	// A narrow exploration can produce exactly the same engine inputs while
	// persist=false. It may use the result memo, but it must not become the
	// canonical inheritance state by side effect.
	_, exploratoryHash, err := svc.ComputeForGraph(ctx, "user-1", notes, links, false)
	require.NoError(t, err)
	state, err := c.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	require.Nil(t, state)
	require.Equal(t, 1, fp.vectorCalls)

	// The canonical request hits that same memo. The hit is legitimate — the
	// partition is identical — but the durable previous-partition state must be
	// repaired on this canonical path, or inheritance disappears when the memo
	// TTL expires.
	result, canonicalHash, err := svc.ComputeForGraph(ctx, "user-1", notes, links, true)
	require.NoError(t, err)
	require.Equal(t, exploratoryHash, canonicalHash)
	require.Equal(t, 1, fp.vectorCalls, "the canonical request is expected to hit the memo in this scenario")
	state, err = c.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	assert.Equal(t, canonicalHash, state.InputHash)
	assert.Equal(t, result.Clusters, state.Clusters)
}

func TestCanonicalMemoHitRepairsStateLostAfterWriteFailure(t *testing.T) {
	svc, _, c, mr := newServiceFixture(t)
	notes, links := serviceInput()
	ctx := context.Background()

	_, inputHash, err := svc.ComputeForGraph(ctx, "user-1", notes, links, true)
	require.NoError(t, err)
	require.True(t, mr.Del("graph-service:clustering:state:user-1"))

	// This reproduces the partial-write window (result memo written, durable
	// state write failed) without making the test depend on Redis failure
	// timing: the state key is exactly as absent as it is after that failure.
	_, againHash, err := svc.ComputeForGraph(ctx, "user-1", notes, links, true)
	require.NoError(t, err)
	require.Equal(t, inputHash, againHash)
	state, err := c.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	assert.Equal(t, inputHash, state.InputHash)
}

func TestInputHashIsCanonicalAndFollowsEngineInputsOnly(t *testing.T) {
	notes, links := serviceInput()
	params := engine.DefaultClusteringParams()
	states := []db.EmbeddingState{{NoteID: "note-a", UpdatedAt: time.Unix(10, 0), Version: "10"}}
	base := InputHash(notes, links, states, params)

	reversedNotes := []*db.Note{notes[1], notes[0]}
	assert.Equal(t, base, InputHash(reversedNotes, links, states, params))

	renamed := []*db.Note{{ID: "note-a", Title: "changed"}, {ID: "note-b", Title: "B"}}
	assert.Equal(t, base, InputHash(renamed, links, states, params), "titles are not an engine input in this slice")

	weightChanged := []*db.Link{{ID: "link-new", Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "user", Weight: 1}}
	assert.Equal(t, base, InputHash(notes, weightChanged, states, params), "link id/weight must not trigger clustering recomputation")

	reversedPair := []*db.Link{{Source: "note-b", Target: "note-a", LinkType: "related", SourceType: "user"}}
	assert.Equal(t, base, InputHash(notes, reversedPair, states, params), "pair semantics are undirected")

	gamma := []*db.Link{{Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "gamma"}}
	assert.NotEqual(t, base, InputHash(notes, gamma, states, params))

	newState := []db.EmbeddingState{{NoteID: "note-a", UpdatedAt: time.Unix(10, 0), Version: "11"}}
	assert.NotEqual(t, base, InputHash(notes, links, newState, params), "xmin catches same-timestamp vector replacement")

	changedParams := params
	changedParams.Alpha = 0.7
	assert.NotEqual(t, base, InputHash(notes, links, states, changedParams))
}

func TestComputeForGraphInheritsStoredIDsWhenGraphGrows(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := serviceInput()
	fp.notes, fp.links = notes, links
	ctx := context.Background()

	first, _, err := svc.ComputeForGraph(ctx, "user-1", notes, links, true)
	require.NoError(t, err)
	firstCluster := clusterOf(first, "note-a")
	require.NotEmpty(t, firstCluster)
	assert.Equal(t, firstCluster, clusterOf(first, "note-b"))

	fp.notes = append(fp.notes, &db.Note{ID: "note-c", Title: "C"})
	fp.states = append(fp.states, db.EmbeddingState{NoteID: "note-c", UpdatedAt: time.Unix(20, 0), Version: "20"})
	second, secondHash, err := svc.ComputeForGraph(ctx, "user-1", fp.notes, fp.links, true)
	require.NoError(t, err)
	require.NotEmpty(t, secondHash)
	assert.Equal(t, firstCluster, clusterOf(second, "note-a"), "unaffected existing community must inherit its id through Redis state")
	assert.Equal(t, firstCluster, clusterOf(second, "note-b"))
	require.NotEmpty(t, clusterOf(second, "note-c"))
	assert.NotEqual(t, firstCluster, clusterOf(second, "note-c"))
}

func TestNonCanonicalComputationDoesNotOverwritePreviousState(t *testing.T) {
	svc, fp, c, _ := newServiceFixture(t)
	notes, links := serviceInput()
	ctx := context.Background()

	_, canonicalHash, err := svc.ComputeForGraph(ctx, "user-1", notes, links, true)
	require.NoError(t, err)

	fp.notes = append(fp.notes, &db.Note{ID: "note-c"})
	fp.states = append(fp.states, db.EmbeddingState{NoteID: "note-c", Version: "new"})
	_, exploratoryHash, err := svc.ComputeForGraph(ctx, "user-1", fp.notes, fp.links, false)
	require.NoError(t, err)
	require.NotEqual(t, canonicalHash, exploratoryHash)

	state, err := c.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	assert.Equal(t, canonicalHash, state.InputHash, "a narrower exploratory graph must not become the inheritance baseline")
}

func TestRecalculateScopeUsesVisibilityFilterAndCanonicalLimit(t *testing.T) {
	svc, fp, c, _ := newServiceFixture(t)
	svc.fullLimit = 1
	fp.notes, fp.links = serviceInput()

	require.NoError(t, svc.RecalculateScope(context.Background(), "user-1"))
	assert.Equal(t, "user-1", fp.lastFilter.UserID)
	assert.False(t, fp.lastFilter.IsPublic)
	assert.Equal(t, 1, fp.getNotesCalls)

	state, err := c.LoadClusteringState(context.Background(), "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	for _, cluster := range state.Clusters {
		assert.LessOrEqual(t, len(cluster.NoteIDs), 1, "background recalculation must match the served canonical cap")
	}
}

// Adversarial consistency: the fingerprint must hash exactly what the engine
// reads. Two directions matter differently — a same-hash pair must produce
// the same partition always (staleness is a correctness defect), and the
// documented equivalences must hash equal at all (waste is the price of
// conservative over-inclusion everywhere else).
func TestInputHashMatchesEngineReading(t *testing.T) {
	params := engine.DefaultClusteringParams()
	notes, links := serviceInput()

	t.Run("reference and custom are relationally equivalent to related", func(t *testing.T) {
		base := InputHash(notes, links, nil, params)
		for _, spelling := range []string{"reference", "custom", "Related", " related "} {
			retyped := []*db.Link{{Source: "note-a", Target: "note-b", LinkType: spelling, SourceType: "user"}}
			assert.Equal(t, base, InputHash(notes, retyped, nil, params),
				"engine collapses %q onto related; a retype must not waste a recomputation", spelling)
		}
	})

	t.Run("empty source type is the manual origin", func(t *testing.T) {
		base := InputHash(notes, links, nil, params)
		empty := []*db.Link{{Source: "note-a", Target: "note-b", LinkType: "related", SourceType: ""}}
		assert.Equal(t, base, InputHash(notes, empty, nil, params),
			"the engine treats empty source_type as manual/user exactly like the hash does")
	})

	t.Run("duplicate links aggregate away", func(t *testing.T) {
		base := InputHash(notes, links, nil, params)
		duplicated := append(append([]*db.Link{}, links...), links[0])
		assert.Equal(t, base, InputHash(notes, duplicated, nil, params),
			"max-per-pair aggregation cannot change when a duplicate row appears")
	})

	t.Run("self loops are unread by both sides", func(t *testing.T) {
		base := InputHash(notes, links, nil, params)
		withLoop := append(append([]*db.Link{}, links...), &db.Link{Source: "note-a", Target: "note-a", LinkType: "related", SourceType: "user"})
		assert.Equal(t, base, InputHash(notes, withLoop, nil, params))
	})

	t.Run("a second type on the same pair is real input", func(t *testing.T) {
		base := InputHash(notes, links, nil, params)
		twoTypes := append(append([]*db.Link{}, links...), &db.Link{Source: "note-a", Target: "note-b", LinkType: "dependency", SourceType: "user"})
		assert.NotEqual(t, base, InputHash(notes, twoTypes, nil, params),
			"max aggregation reads every type on the pair, so the fingerprint must too")
	})

	t.Run("unknown types stay distinct — deliberate over-inclusion", func(t *testing.T) {
		gammaish := []*db.Link{{Source: "note-a", Target: "note-b", LinkType: "mystery-one", SourceType: "user"}}
		other := []*db.Link{{Source: "note-a", Target: "note-b", LinkType: "mystery-two", SourceType: "user"}}
		assert.NotEqual(t, InputHash(notes, gammaish, nil, params), InputHash(notes, other, nil, params),
			"both fall onto the default base, but distinguishing them is the safe direction")
	})
}

// The staleness invariant end to end: for every mutation that leaves the
// fingerprint unchanged, the engine must produce the identical partition. A
// violation means the memo can serve a stale partition as if it were fresh.
func TestSameInputHashMeansSamePartition(t *testing.T) {
	params := engine.DefaultClusteringParams()
	baseNotes, baseLinks := serviceInput()

	mutations := []struct {
		name  string
		notes []*db.Note
		links []*db.Link
	}{
		{"weight rewritten", baseNotes, []*db.Link{{ID: "link-1", Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "user", Weight: 9.9}}},
		{"link id rewritten", baseNotes, []*db.Link{{ID: "link-other", Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "user"}}},
		{"retype reference to related", baseNotes, []*db.Link{{Source: "note-a", Target: "note-b", LinkType: "reference", SourceType: "user"}}},
		{"title rewritten", []*db.Note{{ID: "note-a", Title: "different"}, {ID: "note-b", Title: "B"}}, baseLinks},
		{"reversed input order", []*db.Note{baseNotes[1], baseNotes[0]}, baseLinks},
		{"duplicate link row", baseNotes, append(append([]*db.Link{}, baseLinks...), baseLinks[0])},
	}

	baseHash := InputHash(baseNotes, baseLinks, nil, params)
	baseResult := engine.ClusterGraph(baseNotes, baseLinks, map[string][]float32{}, params, nil)

	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			hash := InputHash(mutation.notes, mutation.links, nil, params)
			require.Equal(t, baseHash, hash, "test premise: this mutation must preserve the fingerprint")
			result := engine.ClusterGraph(mutation.notes, mutation.links, map[string][]float32{}, params, nil)
			assert.Equal(t, assignmentsOf(baseResult), assignmentsOf(result),
				"same fingerprint but different partition — the memo would serve a stale partition")
		})
	}
}

func assignmentsOf(result *engine.ClusteringResult) map[string][2]string {
	out := make(map[string][2]string, len(result.Assignments))
	for _, a := range result.Assignments {
		out[a.NoteID] = [2]string{a.ClusterID, a.SubclusterID}
	}
	return out
}

func TestForceRecalculateScopeBypassesMemoButKeepsInheritance(t *testing.T) {
	svc, fp, c, _ := newServiceFixture(t)
	fp.notes, fp.links = serviceInput()
	ctx := context.Background()

	first, _, err := svc.ComputeForGraph(ctx, "user-1", fp.notes, fp.links, true)
	require.NoError(t, err)
	firstCluster := clusterOf(first, "note-a")
	require.Equal(t, 1, fp.vectorCalls)

	// Plain recalculation with unchanged inputs is cheap: no vector reload.
	require.NoError(t, svc.RecalculateScope(ctx, "user-1"))
	assert.Equal(t, 1, fp.vectorCalls, "unchanged inputs must hit the memoized result")

	// Forced recalculation pays the engine again even with unchanged inputs —
	// the memo is exactly what a repair run cannot trust.
	require.NoError(t, svc.ForceRecalculateScope(ctx, "user-1"))
	assert.Equal(t, 2, fp.vectorCalls, "force must bypass the memoized result")

	// …but inheritance survives: the repair does not churn stable ids.
	state, err := c.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	require.NotNil(t, state)
	kept := false
	for _, cluster := range state.Clusters {
		if cluster.ID == firstCluster {
			kept = true
		}
	}
	assert.True(t, kept, "forced recalculation must inherit ids from the persisted previous state")
}

func TestFilterForScope(t *testing.T) {
	assert.Equal(t, db.NotesFilter{IsPublic: true}, FilterForScope("public"))
	assert.Equal(t, db.NotesFilter{}, FilterForScope("skip-auth"))
	assert.Equal(t, db.NotesFilter{UserID: "user-9"}, FilterForScope("user-9"))
}

func clusterOf(result *engine.ClusteringResult, noteID string) string {
	for _, assignment := range result.Assignments {
		if assignment.NoteID == noteID {
			return assignment.ClusterID
		}
	}
	return ""
}
