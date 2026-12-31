// Command authwall-inventory walks a corpus copy and classifies every live
// note with the single AUTHWALL-2 classifier. It never writes to the
// database. Outputs: a text-free JSONL row artifact (ids — local only, never
// Git) and an aggregate markdown report (the only part that may enter Git).
//
//	go run ./cmd/authwall-inventory --dsn "postgresql://…" \
//	    --rows /path/rows.jsonl --report /path/report.md
//
// Reproducibility is acceptance criterion 1: a re-run on the same copy must
// print the same reproducibility hash.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"sort"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"knowledge-graph/internal/application/contentstatus"
	"knowledge-graph/internal/application/quality"
	"knowledge-graph/internal/infrastructure/db"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL DSN of the corpus COPY (never the personal stack)")
	rowsPath := flag.String("rows", "", "where to write the text-free JSONL rows (local artifact, outside Git)")
	reportPath := flag.String("report", "", "where to write the aggregate markdown report")
	flag.Parse()

	if *dsn == "" {
		log.Fatal("--dsn or DATABASE_URL is required")
	}
	if *rowsPath == "" || *reportPath == "" {
		log.Fatal("--rows and --report are required")
	}

	database, err := db.Connect(*dsn)
	if err != nil {
		log.Fatalf("connect failed: %v", err)
	}
	ctx := context.Background()

	notes, err := loadNotes(ctx, database)
	if err != nil {
		log.Fatalf("load notes: %v", err)
	}
	embeddings, err := loadEmbeddingIDs(ctx, database)
	if err != nil {
		log.Fatalf("load embeddings: %v", err)
	}
	gammaDegree, gammaPairs, err := loadGamma(ctx, database)
	if err != nil {
		log.Fatalf("load gamma: %v", err)
	}

	thresholds := quality.DefaultThresholds()
	rows := make([]contentstatus.Row, 0, len(notes))
	for _, n := range notes {
		v := contentstatus.Classify(n.Title, n.Content, n.SourceURL, n.IsImported)
		sig := quality.ComputeSignals(quality.Input{
			Title: n.Title, Content: n.Content, SourceURL: n.SourceURL,
		}, thresholds)
		rows = append(rows, contentstatus.Row{
			NoteID:       n.ID,
			Status:       v.Status,
			Reason:       v.Reason,
			ImportShaped: v.ImportShaped,
			IsImported:   n.IsImported,
			BodyRunes:    v.BodyRunes,
			Domain:       domainOf(n.SourceURL),
			Kind:         sig.Kind,
			AuthwallHits: quality.LooksLikeAuthwall(n.Title, n.Content),
			Annotated:    contentstatus.HasOwnerAnnotation(n.Content),
			HasEmbedding: embeddings[n.ID],
			GammaDegree:  gammaDegree[n.ID],
			Borderline:   contentstatus.Borderline(v),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].NoteID.String() < rows[j].NoteID.String() })

	rep := contentstatus.Summarize(rows, gammaPairs)

	if err := writeRows(*rowsPath, rows); err != nil {
		log.Fatalf("write rows: %v", err)
	}
	if err := os.WriteFile(*reportPath, []byte(contentstatus.RenderMarkdown(rep)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}

	log.Printf("notes=%d needs_review=%d unavailable=%d borderline=%d gamma fxF=%d fxC=%d cxC=%d hash=%s",
		rep.TotalNotes, rep.NeedsReview, rep.Unavailable, rep.BorderlineCount,
		rep.GammaCandCand, rep.GammaCandContent, rep.GammaContentContent,
		rep.ReproducibilitySHA256)
}

type noteRow struct {
	ID         uuid.UUID
	Title      string
	Content    string
	SourceURL  string
	IsImported bool
}

// loadNotes reads live notes with the metadata source URL. Content never
// leaves the process: rows and report are text-free.
func loadNotes(ctx context.Context, database *gorm.DB) ([]noteRow, error) {
	var raw []struct {
		ID         uuid.UUID `gorm:"column:id"`
		Title      string    `gorm:"column:title"`
		Content    string    `gorm:"column:content"`
		SourceURL  *string   `gorm:"column:source_url"`
		IsImported bool      `gorm:"column:is_imported"`
	}
	err := database.WithContext(ctx).
		Table("notes").
		Select("id, title, content, metadata->>'source_url' AS source_url, is_imported").
		Where("deleted_at IS NULL").
		Order("id").
		Scan(&raw).Error
	if err != nil {
		return nil, err
	}
	out := make([]noteRow, 0, len(raw))
	for _, r := range raw {
		n := noteRow{ID: r.ID, Title: r.Title, Content: r.Content, IsImported: r.IsImported}
		if r.SourceURL != nil {
			n.SourceURL = *r.SourceURL
		}
		out = append(out, n)
	}
	return out, nil
}

func loadEmbeddingIDs(ctx context.Context, database *gorm.DB) (map[uuid.UUID]bool, error) {
	var ids []uuid.UUID
	err := database.WithContext(ctx).
		Table("note_embeddings").
		Pluck("note_id", &ids).Error
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// loadGamma returns the live gamma degree per note and the normalized
// unordered gamma pairs. Directions collapse here: for the noise matrix only
// the pair matters.
func loadGamma(ctx context.Context, database *gorm.DB) (map[uuid.UUID]int, [][2]uuid.UUID, error) {
	var raw []struct {
		Source uuid.UUID `gorm:"column:source_note_id"`
		Target uuid.UUID `gorm:"column:target_note_id"`
	}
	err := database.WithContext(ctx).
		Table("links").
		Select("source_note_id, target_note_id").
		Where("source_type = 'gamma' AND deleted_at IS NULL").
		Scan(&raw).Error
	if err != nil {
		return nil, nil, err
	}
	degree := map[uuid.UUID]int{}
	pairSeen := map[[2]uuid.UUID]bool{}
	var pairs [][2]uuid.UUID
	for _, r := range raw {
		degree[r.Source]++
		degree[r.Target]++
		p := [2]uuid.UUID{r.Source, r.Target}
		if r.Target.String() < r.Source.String() {
			p = [2]uuid.UUID{r.Target, r.Source}
		}
		if !pairSeen[p] {
			pairSeen[p] = true
			pairs = append(pairs, p)
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] == pairs[j][0] {
			return pairs[i][1].String() < pairs[j][1].String()
		}
		return pairs[i][0].String() < pairs[j][0].String()
	})
	return degree, pairs, nil
}

func writeRows(path string, rows []contentstatus.Row) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return fmt.Errorf("encode row %s: %w", r.NoteID, err)
		}
	}
	return nil
}

// domainOf extracts the host for the spec-mandated domain distribution — the
// only URL fragment that leaves the machine.
func domainOf(rawurl string) string {
	if rawurl == "" {
		return ""
	}
	u, err := url.Parse(rawurl)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
