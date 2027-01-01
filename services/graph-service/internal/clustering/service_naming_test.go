package clustering

import (
	"context"
	"errors"
	"testing"

	"knowledge-graph-graph-service/internal/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// namingInput builds two disconnected triads: without cross-links Louvain
// keeps them in separate communities, which is exactly what gives cluster
// naming its contrast — a lemma of one triad is rare in the other.
func namingInput() ([]*db.Note, []*db.Link) {
	return []*db.Note{
			{ID: "note-a", Title: "A"},
			{ID: "note-b", Title: "B"},
			{ID: "note-c", Title: "C"},
			{ID: "note-x", Title: "X"},
			{ID: "note-y", Title: "Y"},
			{ID: "note-z", Title: "Z"},
		}, []*db.Link{
			{ID: "link-1", Source: "note-a", Target: "note-b", LinkType: "related", SourceType: "user"},
			{ID: "link-2", Source: "note-b", Target: "note-c", LinkType: "related", SourceType: "user"},
			{ID: "link-3", Source: "note-x", Target: "note-y", LinkType: "related", SourceType: "user"},
			{ID: "link-4", Source: "note-y", Target: "note-z", LinkType: "related", SourceType: "user"},
		}
}


func TestComputeForGraphMemoHitRefreshesNames(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := namingInput()
	fp.keywords = []db.NoteKeyword{
		{NoteID: "note-a", Lemma: "alpha", Surface: "альфа"},
		{NoteID: "note-b", Lemma: "alpha", Surface: "альфа"},
		{NoteID: "note-c", Lemma: "alpha", Surface: "альфа"},
		{NoteID: "note-x", Lemma: "omega", Surface: "омега"},
		{NoteID: "note-y", Lemma: "omega", Surface: "омега"},
		{NoteID: "note-z", Lemma: "omega", Surface: "омега"},
	}

	first, hash1, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	require.NotEmpty(t, first.Names)
	alphaCluster := ""
	for _, cl := range first.Clusters {
		for _, id := range cl.NoteIDs {
			if id == "note-a" {
							 alphaCluster = cl.ID
					 }
		 }
	}
	require.NotEmpty(t, alphaCluster, "note-a must belong to some cluster")
	require.Contains(t, first.Names[alphaCluster], "альфа")

	// Keyword re-extraction without any embedding change: the partition input
	// fingerprint does not move, the memo hits — and the names must still
	// follow the new keywords rather than going stale inside the memo.
	fp.keywords = []db.NoteKeyword{
		{NoteID: "note-a", Lemma: "beta", Surface: "бета"},
		{NoteID: "note-b", Lemma: "beta", Surface: "бета"},
		{NoteID: "note-c", Lemma: "beta", Surface: "бета"},
		{NoteID: "note-x", Lemma: "omega", Surface: "омега"},
		{NoteID: "note-y", Lemma: "omega", Surface: "омега"},
		{NoteID: "note-z", Lemma: "omega", Surface: "омега"},
	}
	second, hash2, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	assert.Equal(t, hash1, hash2, "keywords are not a partition input: the fingerprint must not move")
	assert.Equal(t, 1, fp.vectorCalls, "memo hit must not decode vectors")
	require.Contains(t, second.Names[alphaCluster], "бета", "memoized partition must not memoize names")
}

func TestComputeForGraphUserRenameWinsAndSurvivesRecompute(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := namingInput()
	fp.keywords = []db.NoteKeyword{
		{NoteID: "note-a", Lemma: "alpha", Surface: "альфа"},
		{NoteID: "note-b", Lemma: "alpha", Surface: "альфа"},
	}

	first, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)

	fp.renames = map[string]string{}
	for _, cluster := range first.Clusters {
		fp.renames[cluster.ID] = "ручное имя " + cluster.ID
	}

	renamed, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	for _, cluster := range first.Clusters {
		assert.Equal(t, "ручное имя "+cluster.ID, renamed.Names[cluster.ID], "user rename must beat the automatic name")
	}

	// Grow the graph: the input fingerprint moves, recomputation inherits the
	// ids — and the renames riding those ids must survive.
	notes = append(notes, &db.Note{ID: "note-d", Title: "D"})
	links = append(links, &db.Link{ID: "link-3", Source: "note-c", Target: "note-d", LinkType: "related", SourceType: "user"})
	grown, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	inherited := 0
	for _, cluster := range grown.Clusters {
		if want, ok := fp.renames[cluster.ID]; ok {
			assert.Equal(t, want, grown.Names[cluster.ID], "rename must follow the inherited id")
			inherited++
		}
	}
	assert.Positive(t, inherited, "at least one cluster id must survive the growth for this test to mean anything")
}

func TestComputeForGraphOrphanedRenameIgnored(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := namingInput()
	fp.renames = map[string]string{"cluster-that-does-not-exist": "призрак"}

	result, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	_, ok := result.Names["cluster-that-does-not-exist"]
	assert.False(t, ok, "a rename for an id outside the partition must not materialize a phantom entry")
}

func TestComputeForGraphKeywordErrorIsReturned(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := namingInput()
	fp.keywordsErr = errors.New("keywords backend down")

	_, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.Error(t, err, "keyword failure must surface, not silently serve nameless clusters")
	assert.Contains(t, err.Error(), "keywords")
}

func TestComputeForGraphRenameErrorIsReturned(t *testing.T) {
	svc, fp, _, _ := newServiceFixture(t)
	notes, links := namingInput()
	fp.renamesErr = errors.New("rename backend down")

	_, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.Error(t, err, "rename failure must surface, not silently drop user data from the serve")
	assert.Contains(t, err.Error(), "rename")
}
