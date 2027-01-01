package engine

import (
	"math"
	"sort"
	"strings"

	"knowledge-graph-graph-service/internal/db"
)

// clusterNameKeywordCount is the 2–3 keyword target from the P11-4 spec. Fewer
// distinct lemmas in the group yield a shorter name; the count is never
// padded with noise words.
const clusterNameKeywordCount = 3

// ComputeClusterNames derives automatic display names for every cluster and
// subcluster of the partition. TF-IDF is computed over lemmas: for a cluster
// the corpus is the whole partitioned graph, for a subcluster it is its parent
// cluster — exactly the contrast the spec asks for. Names render the surface
// form (the keyword as written), not the lemma. The function is pure and
// deterministic: ties break on lemma text, never on map iteration order.
func ComputeClusterNames(result *ClusteringResult, keywords []db.NoteKeyword) map[string]string {
	names := map[string]string{}
	if result == nil {
		return names
	}

	byNote := keywordsByNote(keywords)
	// The cluster corpus is the whole partitioned graph: a lemma that every
	// note in the graph carries must score nothing for any single cluster.
	graphCorpus := []string{}
	for _, cluster := range result.Clusters {
		if cluster != nil {
			graphCorpus = append(graphCorpus, cluster.NoteIDs...)
		}
	}
	for _, cluster := range result.Clusters {
		if cluster == nil {
			continue
		}
		names[cluster.ID] = nameGroup(cluster.NoteIDs, graphCorpus, byNote)
	}
	parentByID := map[string]*ClusterMembership{}
	for _, cluster := range result.Clusters {
		if cluster != nil {
			parentByID[cluster.ID] = cluster
		}
	}
	for _, sub := range result.Subclusters {
		if sub == nil {
			continue
		}
		corpus := sub.NoteIDs
		if parent, ok := parentByID[sub.ParentID]; ok && parent != nil {
			corpus = parent.NoteIDs
		}
		names[sub.ID] = nameGroup(sub.NoteIDs, corpus, byNote)
	}
	return names
}

// keywordsByNote indexes rows per note. Lemmas are unique per note by the
// note_keywords primary key, so no deduplication is needed here.
func keywordsByNote(rows []db.NoteKeyword) map[string][]db.NoteKeyword {
	out := make(map[string][]db.NoteKeyword, len(rows))
	for _, row := range rows {
		if row.NoteID == "" || row.Lemma == "" {
			continue
		}
		out[row.NoteID] = append(out[row.NoteID], row)
	}
	return out
}

// nameGroup picks the highest-scoring lemmas of the group against the corpus
// and joins their surface forms. tf is the count of member notes carrying the
// lemma; idf is the smoothed inverse document frequency over the corpus.
func nameGroup(memberIDs, corpusIDs []string, byNote map[string][]db.NoteKeyword) string {
	if len(memberIDs) == 0 {
		return ""
	}

	documentFreq := map[string]int{}
	for _, noteID := range corpusIDs {
		for _, row := range byNote[noteID] {
			documentFreq[row.Lemma]++
		}
	}

	type candidate struct {
		lemma string
		tf    int
		score float64
	}
	tfByLemma := map[string]int{}
	for _, noteID := range memberIDs {
		for _, row := range byNote[noteID] {
			tfByLemma[row.Lemma]++
		}
	}
	candidates := make([]candidate, 0, len(tfByLemma))
	n := float64(len(corpusIDs))
	for lemma, tf := range tfByLemma {
		df := documentFreq[lemma]
		// Unsmoothed ln(N/df): a lemma present in every corpus document scores
		// exactly zero — it carries no contrast and must not name the group.
		// Members are always a subset of the corpus, so df >= tf >= 1 and the
		// logarithm cannot go negative.
		idf := math.Log(n / float64(df))
		score := float64(tf) * idf
		if score <= 0 {
			// df == N: the lemma is everywhere in the corpus and names nothing.
			// It is excluded rather than padded in — a zero-contrast keyword in
			// the name is noise the user reads as information.
			continue
		}
		candidates = append(candidates, candidate{lemma: lemma, tf: tf, score: score})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].tf != candidates[j].tf {
			return candidates[i].tf > candidates[j].tf
		}
		return candidates[i].lemma < candidates[j].lemma
	})

	limit := clusterNameKeywordCount
	if len(candidates) < limit {
		limit = len(candidates)
	}
	parts := make([]string, 0, limit)
	for _, cand := range candidates[:limit] {
		parts = append(parts, surfaceFor(cand.lemma, memberIDs, byNote))
	}
	return strings.Join(parts, " · ")
}

// surfaceFor chooses the surface form most frequent among the group's member
// notes; ties break alphabetically so the choice does not depend on input
// order. A missing surface falls back to the lemma itself.
func surfaceFor(lemma string, memberIDs []string, byNote map[string][]db.NoteKeyword) string {
	counts := map[string]int{}
	for _, noteID := range memberIDs {
		for _, row := range byNote[noteID] {
			if row.Lemma != lemma {
				continue
			}
			surface := row.Surface
			if surface == "" {
				surface = row.Lemma
			}
			counts[surface]++
		}
	}
	best := lemma
	bestCount := -1
	// Deterministic order: alphabetical scan with strict improvement keeps the
	// alphabetically first surface among equally frequent ones.
	forms := make([]string, 0, len(counts))
	for form := range counts {
		forms = append(forms, form)
	}
	sort.Strings(forms)
	for _, form := range forms {
		if counts[form] > bestCount {
			best = form
			bestCount = counts[form]
		}
	}
	return best
}
