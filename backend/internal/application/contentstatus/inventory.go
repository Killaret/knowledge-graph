package contentstatus

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Row is one inventory record. Deliberately text-free: no title, no content —
// ids, metrics and domains only, matching the quality-recompute export
// hygiene. Rows with ids stay in the local artifact outside Git; the Git
// report carries only aggregates.
type Row struct {
	NoteID       uuid.UUID `json:"note_id"`
	Status       string    `json:"status"`
	Reason       string    `json:"reason"`
	ImportShaped bool      `json:"import_shaped"`
	IsImported   bool      `json:"is_imported"`
	BodyRunes    int       `json:"body_runes"`
	Domain       string    `json:"domain,omitempty"`
	Kind         string    `json:"kind"`
	AuthwallHits bool      `json:"authwall_heuristic"`
	Annotated    bool      `json:"annotated"`
	HasEmbedding bool      `json:"has_embedding"`
	GammaDegree  int       `json:"gamma_degree"`
	Borderline   bool      `json:"borderline"`
}

// borderlineBodyRunes — the owner-review zone above the thin threshold.
// Measured on the owner corpus copy: nothing import-shaped lives in
// [200, 1000) except catalog-shaped judgment calls (product listings, book
// pages) — exactly the notes a human, not a threshold, must decide. They keep
// their status but are listed for review.
const borderlineBodyRunes = 1000

// Borderline reports whether an available imported row sits in the evidence
// gap zone — candidates for the owner-review skip list, never auto-flagged.
// Provenance is explicit here too: a manual note that merely looks import-shaped
// is not a review candidate. Conflicting evidence cannot exist by construction:
// heuristic or annotation evidence already makes the row unavailable.
func Borderline(v Verdict) bool {
	if v.Status != StatusNone || !v.IsImported {
		return false
	}
	return v.BodyRunes >= thinBodyRunes && v.BodyRunes < borderlineBodyRunes
}

// Report is the reproducible aggregate — the only part that may enter Git.
type Report struct {
	TotalNotes            int            `json:"total_notes"`
	ImportNotes           int            `json:"import_notes"`
	ManualNotes           int            `json:"manual_notes"`
	Unavailable           int            `json:"unavailable"`
	NeedsReview           int            `json:"needs_review"`
	Available             int            `json:"available"`
	BorderlineCount       int            `json:"borderline"`
	ByReason              map[string]int `json:"by_reason"`
	UnavailableByDomain   map[string]int `json:"unavailable_by_domain"`
	KindOfUnavailable     map[string]int `json:"kind_of_unavailable"`
	EmbeddingOnFlagged    int            `json:"embedding_on_flagged"`
	GammaTotal            int            `json:"gamma_total"`
	GammaCandCand         int            `json:"gamma_flagged_flagged"`
	GammaCandContent      int            `json:"gamma_flagged_content"`
	GammaContentContent   int            `json:"gamma_content_content"`
	ReproducibilitySHA256 string         `json:"reproducibility_sha256"`
}

// Summarize aggregates rows and the live gamma pairs into the report.
// gammaPairs holds normalized unordered pairs of note ids with live
// source_type='gamma' links. Deterministic: same input — same output hash.
func Summarize(rows []Row, gammaPairs [][2]uuid.UUID) Report {
	rep := Report{
		ByReason:            map[string]int{},
		UnavailableByDomain: map[string]int{},
		KindOfUnavailable:   map[string]int{},
	}
	flagged := map[uuid.UUID]bool{}
	for _, r := range rows {
		rep.TotalNotes++
		if r.IsImported {
			rep.ImportNotes++
		} else {
			rep.ManualNotes++
		}
		switch r.Status {
		case StatusUnavailable:
			rep.Unavailable++
			flagged[r.NoteID] = true
			rep.ByReason[r.Reason]++
			if r.Domain != "" {
				rep.UnavailableByDomain[r.Domain]++
			}
			rep.KindOfUnavailable[r.Kind]++
			if r.HasEmbedding {
				rep.EmbeddingOnFlagged++
			}
		case StatusNeedsReview:
			rep.NeedsReview++
			flagged[r.NoteID] = true
			rep.ByReason[r.Reason]++
			if r.HasEmbedding {
				rep.EmbeddingOnFlagged++
			}
		default:
			rep.Available++
		}
		if r.Borderline {
			rep.BorderlineCount++
		}
	}
	rep.GammaTotal = len(gammaPairs)
	for _, p := range gammaPairs {
		a, b := flagged[p[0]], flagged[p[1]]
		switch {
		case a && b:
			rep.GammaCandCand++
		case a || b:
			rep.GammaCandContent++
		default:
			rep.GammaContentContent++
		}
	}
	rep.ReproducibilitySHA256 = reproducibilityHash(rows)
	return rep
}

// reproducibilityHash binds the report to the exact row set: sorted
// id+status+reason+body_runes fingerprints. A re-run on the same corpus copy
// must reproduce it bit-for-bit — that is acceptance criterion 1.
func reproducibilityHash(rows []Row) string {
	fps := make([]string, 0, len(rows))
	for _, r := range rows {
		fps = append(fps, fmt.Sprintf("%s|%s|%s|%d|%t", r.NoteID, r.Status, r.Reason, r.BodyRunes, r.IsImported))
	}
	sort.Strings(fps)
	h := sha256.New()
	for _, fp := range fps {
		h.Write([]byte(fp))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// RenderMarkdown renders the aggregate report for docs. Text-free: counts,
// domains, hashes. Domain names are part of the spec-mandated distribution.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	b.WriteString("# AUTHWALL-2 — инвентарь импортного контента корпуса (агрегаты)\n\n")
	b.WriteString("Воспроизводимый отчёт инструмента `cmd/authwall-inventory`. Только агрегаты: ")
	b.WriteString("id и контент остаются в локальном артефакте вне Git.\n\n")
	fmt.Fprintf(&b, "- заметок живых: **%d** (импортных %d, ручных %d)\n", rep.TotalNotes, rep.ImportNotes, rep.ManualNotes)
	fmt.Fprintf(&b, "- контент недоступен: **%d**; требует проверки: **%d**; содержательные/ручные без пометки: %d; пограничные (разбор владельца): %d\n", rep.Unavailable, rep.NeedsReview, rep.Available, rep.BorderlineCount)
	fmt.Fprintf(&b, "- с embedding-вектором из помеченных: %d\n", rep.EmbeddingOnFlagged)
	fmt.Fprintf(&b, "- воспроизводимость SHA256: `%s`\n\n", rep.ReproducibilitySHA256)
	b.WriteString("## По причинам\n\n")
	for _, k := range sortedKeys(rep.ByReason) {
		fmt.Fprintf(&b, "- `%s`: %d\n", k, rep.ByReason[k])
	}
	b.WriteString("\n## По доменам (только помеченные)\n\n")
	for _, k := range sortedKeysByCount(rep.UnavailableByDomain) {
		fmt.Fprintf(&b, "- %s: %d\n", k, rep.UnavailableByDomain[k])
	}
	b.WriteString("\n## Кросс-проверка quality kind среди помеченных\n\n")
	for _, k := range sortedKeys(rep.KindOfUnavailable) {
		fmt.Fprintf(&b, "- `%s`: %d\n", k, rep.KindOfUnavailable[k])
	}
	b.WriteString("\n## Gamma-шум до фильтра\n\n")
	fmt.Fprintf(&b, "- живых gamma-пар: %d\n", rep.GammaTotal)
	fmt.Fprintf(&b, "- помеченный × помеченный: **%d**\n", rep.GammaCandCand)
	fmt.Fprintf(&b, "- помеченный × содержательный: **%d**\n", rep.GammaCandContent)
	fmt.Fprintf(&b, "- содержательный × содержательный: %d\n", rep.GammaContentContent)
	return b.String()
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeysByCount(m map[string]int) []string {
	keys := sortedKeys(m)
	sort.SliceStable(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	return keys
}
