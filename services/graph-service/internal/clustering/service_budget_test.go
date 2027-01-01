package clustering

import (
	"bytes"
	"fmt"
	"context"
	"log"
	"testing"
	"time"

	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The criterion-9 budget guard: an over-budget recomputation must surface as
// a warning naming the scope and the budget, not pass silently.
func TestRecomputeBudgetWarning(t *testing.T) {
	var buf bytes.Buffer
	original := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(original) })

	svc, fp, c, mr := newServiceFixture(t)
	_ = c
	_ = mr
	// A negative-ish trick is impossible — the budget is positive but tiny, so
	// any real computation crosses it.
	svc = NewService(fp, svc.cache, engine.DefaultClusteringParams(), 500, time.Nanosecond)
	fp.states = []db.EmbeddingState{}

	// The fixture must be large enough for the compute to measurably cross even
	// a nanosecond budget: on coarse-grained clocks a trivially small input can
	// time as exactly zero and the guard would never fire in the test.
	notes := make([]*db.Note, 0, 200)
	for i := 0; i < 200; i++ {
		notes = append(notes, &db.Note{ID: fmt.Sprintf("note-%03d", i), Title: "n"})
	}
	links := []*db.Link{}
	_, _, err := svc.ComputeForGraph(context.Background(), "user-1", notes, links, true)
	require.NoError(t, err)
	assert.Contains(t, buf.String(), "over the configured budget", "crossing the budget must log the warning")
	assert.Contains(t, buf.String(), "user-1", "the warning names the scope")

	// Disabled guard: zero budget never warns, even on the same work.
	buf.Reset()
	svcQuiet := NewService(fp, svc.cache, engine.DefaultClusteringParams(), 100, 0)
	// force recompute to bypass the warm memo
	require.NoError(t, svcQuiet.ForceRecalculateScope(context.Background(), "user-1"))
	assert.NotContains(t, buf.String(), "over the configured budget", "zero budget disables the guard")
}
