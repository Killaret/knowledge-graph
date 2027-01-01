package engine

import (
	"strings"
	"testing"

	"knowledge-graph-graph-service/internal/db"
)

func namingResult() *ClusteringResult {
	return &ClusteringResult{
		Clusters: []*ClusterMembership{
			{ID: "c1", NoteIDs: []string{"n1", "n2", "n3", "n4"}},
			{ID: "c2", NoteIDs: []string{"n5", "n6", "n7", "n8"}},
		},
		Subclusters: []*ClusterMembership{
			{ID: "s1", ParentID: "c1", NoteIDs: []string{"n1", "n2"}},
			{ID: "s2", ParentID: "c1", NoteIDs: []string{"n3", "n4"}},
		},
	}
}

func kw(noteID, lemma, surface string) db.NoteKeyword {
	return db.NoteKeyword{NoteID: noteID, Lemma: lemma, Surface: surface}
}

func TestComputeClusterNames_BasicTFIDF(t *testing.T) {
	result := namingResult()
	keywords := []db.NoteKeyword{
		// c1 theme: go/golang in every member note
		kw("n1", "go", "Go"), kw("n1", "goroutine", "горутины"),
		kw("n2", "go", "Go"), kw("n2", "channel", "каналы"),
		kw("n3", "go", "Go"), kw("n3", "goroutine", "горутины"),
		kw("n4", "go", "Go"), kw("n4", "test", "тесты"),
		// c2 theme: postgres
		kw("n5", "postgres", "PostgreSQL"), kw("n5", "index", "индексы"),
		kw("n6", "postgres", "PostgreSQL"), kw("n6", "migration", "миграции"),
		kw("n7", "postgres", "PostgreSQL"), kw("n7", "index", "индексы"),
		kw("n8", "postgres", "PostgreSQL"), kw("n8", "vacuum", "VACUUM"),
	}
	names := ComputeClusterNames(result, keywords)

	c1 := names["c1"]
	if !strings.Contains(c1, "Go") {
		t.Fatalf("cluster c1 name %q must contain the dominant surface 'Go'", c1)
	}
	if strings.Contains(c1, "PostgreSQL") {
		t.Fatalf("cluster c1 name %q must not contain the other cluster's theme", c1)
	}
	// tf=4 for 'go', others tf=2 — 'go' leads; exactly three keywords join.
	parts := strings.Split(c1, " · ")
	if len(parts) != 3 {
		t.Fatalf("cluster name %q must join three keywords, got %d", c1, len(parts))
	}
	if parts[0] != "Go" {
		t.Fatalf("highest-scoring surface must lead the name, got %q", c1)
	}
}

func TestComputeClusterNames_IDFPenalizesUbiquitousLemma(t *testing.T) {
	result := namingResult()
	keywords := []db.NoteKeyword{
		// 'zametka' appears in every note of the graph — strong inside c1 but
		// worthless as a contrast.
		kw("n1", "zametka", "заметка"), kw("n2", "zametka", "заметка"),
		kw("n3", "zametka", "заметка"), kw("n4", "zametka", "заметка"),
		kw("n5", "zametka", "заметка"), kw("n6", "zametka", "заметка"),
		kw("n7", "zametka", "заметка"), kw("n8", "zametka", "заметка"),
		// distinctive c1 theme with lower tf
		kw("n1", "go", "Go"), kw("n2", "go", "Go"), kw("n3", "go", "Go"),
		kw("n1", "chan", "каналы"), kw("n2", "chan", "каналы"),
		kw("n1", "gin", "Gin"),
	}
	names := ComputeClusterNames(result, keywords)
	if strings.Contains(names["c1"], "заметка") {
		t.Fatalf("ubiquitous lemma must lose to the distinctive one, got %q", names["c1"])
	}
	if !strings.Contains(names["c1"], "Go") {
		t.Fatalf("distinctive lemma must win, got %q", names["c1"])
	}
}

func TestComputeClusterNames_SubclusterCorpusIsParent(t *testing.T) {
	result := namingResult()
	keywords := []db.NoteKeyword{
		// 'go' is everywhere in parent c1: distinctive graph-wide, useless for
		// telling s1 apart from s2 inside the parent.
		kw("n1", "go", "Go"), kw("n2", "go", "Go"), kw("n3", "go", "Go"), kw("n4", "go", "Go"),
		// s1 theme — deliberately few distinct lemmas: a zero-contrast 'go'
		// must be excluded outright, not merely outranked.
		kw("n1", "goroutine", "горутины"), kw("n2", "goroutine", "горутины"),
		kw("n1", "chan", "каналы"),
		// s2 theme
		kw("n3", "test", "тесты"), kw("n4", "test", "тесты"),
	}
	names := ComputeClusterNames(result, keywords)
	if strings.Contains(names["s1"], "Go") {
		t.Fatalf("parent-ubiquitous lemma must not name the subcluster, got %q", names["s1"])
	}
	if !strings.Contains(names["s1"], "горутины") {
		t.Fatalf("subcluster s1 must take its own theme, got %q", names["s1"])
	}
	if !strings.Contains(names["s2"], "тесты") {
		t.Fatalf("subcluster s2 must take its own theme, got %q", names["s2"])
	}
}

func TestComputeClusterNames_DeterministicUnderInputShuffle(t *testing.T) {
	result := namingResult()
	base := []db.NoteKeyword{
		kw("n1", "go", "Go"), kw("n1", "goroutine", "горутины"),
		kw("n2", "go", "Go"), kw("n2", "goroutine", "горутины"),
		kw("n3", "go", "Go"), kw("n4", "go", "Go"),
		kw("n5", "postgres", "PostgreSQL"), kw("n6", "postgres", "PostgreSQL"),
		kw("n7", "postgres", "PostgreSQL"), kw("n8", "postgres", "PostgreSQL"),
	}
	first := ComputeClusterNames(result, base)
	for i := 0; i < 10; i++ {
		shuffled := make([]db.NoteKeyword, 0, len(base))
		for j := range base {
			shuffled = append(shuffled, base[(j+i)%len(base)])
		}
		got := ComputeClusterNames(result, shuffled)
		if got["c1"] != first["c1"] || got["c2"] != first["c2"] {
			t.Fatalf("names must not depend on row order: %q vs %q", first, got)
		}
	}
}

func TestComputeClusterNames_SurfaceSelection(t *testing.T) {
	result := namingResult()
	keywords := []db.NoteKeyword{
		// two surfaces for one lemma; the majority spelling must win
		kw("n1", "go", "Go"), kw("n2", "go", "Go"), kw("n3", "go", "Golang"),
		kw("n1", "x", "x1"), kw("n2", "x", "x2"), // tie: alphabetical x1 wins
		kw("n4", "empty", ""),                    // empty surface falls back to lemma
		kw("n5", "pg", "pg"),
	}
	names := ComputeClusterNames(result, keywords)
	c1 := names["c1"]
	if strings.Contains(c1, "Golang") {
		t.Fatalf("minority surface must not win, got %q", c1)
	}
	if !strings.Contains(c1, "x1") {
		t.Fatalf("alphabetically first surface must win ties, got %q", c1)
	}
	_ = names["c2"]
}

func TestComputeClusterNames_NoKeywordsEmptyNotMissing(t *testing.T) {
	result := namingResult()
	names := ComputeClusterNames(result, nil)
	name, ok := names["c1"]
	if !ok {
		t.Fatalf("every membership id must be present in the names map even without keywords")
	}
	if name != "" {
		t.Fatalf("keywordless cluster must have empty name, got %q", name)
	}
}

func TestComputeClusterNames_NilResult(t *testing.T) {
	names := ComputeClusterNames(nil, []db.NoteKeyword{kw("n1", "go", "Go")})
	if len(names) != 0 {
		t.Fatalf("nil result must yield no names")
	}
}
