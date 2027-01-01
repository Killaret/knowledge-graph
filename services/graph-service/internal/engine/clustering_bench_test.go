package engine

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"knowledge-graph-graph-service/internal/db"
)

// P11-4 criterion 9 measurement fixture. 1000 notes in 10 thematic blobs of
// 384 dimensions — the production model size — with sparse manual links. The
// generator is seeded and independent of the engine seed so measurements are
// reproducible across runs and machines.
func benchClusteringInput(n, blobs, dims int, rng *rand.Rand) ([]*db.Note, []*db.Link, map[string][]float32) {
	centroids := make([][]float32, blobs)
	for b := 0; b < blobs; b++ {
		centroid := make([]float32, dims)
		for d := 0; d < dims; d++ {
			centroid[d] = float32(rng.NormFloat64())
		}
		normalize32(centroid)
		centroids[b] = centroid
	}

	notes := make([]*db.Note, 0, n)
	embeddings := make(map[string][]float32, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("note-%05d", i)
		notes = append(notes, &db.Note{ID: id, Title: id})
		vec := make([]float32, dims)
		centroid := centroids[i%blobs]
		for d := 0; d < dims; d++ {
			vec[d] = centroid[d] + float32(rng.NormFloat64()*0.15)
		}
		normalize32(vec)
		embeddings[id] = vec
	}

	links := make([]*db.Link, 0, n/5)
	for i := 0; i < n/5; i++ {
		from := fmt.Sprintf("note-%05d", rng.Intn(n))
		to := fmt.Sprintf("note-%05d", rng.Intn(n))
		if from == to {
			continue
		}
		links = append(links, &db.Link{
			ID: fmt.Sprintf("link-%05d", i), Source: from, Target: to,
			LinkType: "related", SourceType: "user",
		})
	}
	return notes, links, embeddings
}

func normalize32(v []float32) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := float32(math.Sqrt(sum))
	if norm == 0 {
		return
	}
	for i := range v {
		v[i] /= norm
	}
}

func BenchmarkClusterGraph1000(b *testing.B) {
	rng := rand.New(rand.NewSource(7))
	notes, links, embeddings := benchClusteringInput(1000, 10, 384, rng)
	params := DefaultClusteringParams()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result := ClusterGraph(notes, links, embeddings, params, nil)
		if len(result.Assignments) != 1000 {
			b.Fatalf("expected 1000 assignments, got %d", len(result.Assignments))
		}
	}
}

func BenchmarkBuildClusteringEdges1000(b *testing.B) {
	rng := rand.New(rand.NewSource(7))
	notes, links, embeddings := benchClusteringInput(1000, 10, 384, rng)
	params := DefaultClusteringParams()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		edges := BuildClusteringEdges(notes, links, embeddings, params)
		if len(edges) == 0 {
			b.Fatalf("expected non-empty edge set")
		}
	}
}
