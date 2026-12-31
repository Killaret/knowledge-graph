// Command authwall-mark applies the AUTHWALL-1 status to the notes the single
// classifier flags, and purges their embedding rows. It is the only writer of
// content_status in 1.0 — deliberately outside the note write API.
//
// Safety shape:
//
//		go run ./cmd/authwall-mark --dsn "postgresql://…" \
//		    --expect-hash 871d4718… [--dry-run]
//
//	  - the classifier is re-run on the live corpus and MUST reproduce the
//	    inventory hash passed in --expect-hash, or the tool refuses to write:
//	    the marking is bound to the reviewed inventory, not to whatever the
//	    corpus happens to hold today;
//	  - one transaction: status update + embedding purge, nothing else. Note
//	    content, metadata, manual links are never touched (acceptance 4);
//	  - --dry-run prints the plan without writing.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"knowledge-graph/internal/application/contentstatus"
	"knowledge-graph/internal/infrastructure/db"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL DSN of the corpus COPY (never the personal stack)")
	expectHash := flag.String("expect-hash", "", "reproducibility hash of the reviewed inventory run — the tool refuses to write on mismatch")
	dryRun := flag.Bool("dry-run", false, "print the plan without writing")
	flag.Parse()

	if *dsn == "" || *expectHash == "" {
		log.Fatal("--dsn and --expect-hash are required")
	}

	database, err := db.Connect(*dsn)
	if err != nil {
		log.Fatalf("connect failed: %v", err)
	}
	ctx := context.Background()

	type noteRow struct {
		ID        uuid.UUID
		Title     string
		Content   string
		SourceURL *string
	}
	var raw []noteRow
	if err := database.WithContext(ctx).
		Table("notes").
		Select("id, title, content, metadata->>'source_url' AS source_url").
		Where("deleted_at IS NULL").
		Scan(&raw).Error; err != nil {
		log.Fatalf("load notes: %v", err)
	}

	rows := make([]contentstatus.Row, 0, len(raw))
	var flagged []uuid.UUID
	for _, n := range raw {
		sourceURL := ""
		if n.SourceURL != nil {
			sourceURL = *n.SourceURL
		}
		v := contentstatus.Classify(n.Title, n.Content, sourceURL)
		rows = append(rows, contentstatus.Row{
			NoteID: n.ID, Status: v.Status, Reason: v.Reason,
			ImportShaped: v.ImportShaped, BodyRunes: v.BodyRunes,
		})
		if v.Status == contentstatus.StatusUnavailable {
			flagged = append(flagged, n.ID)
		}
	}

	rep := contentstatus.Summarize(rows, nil)
	if rep.ReproducibilitySHA256 != *expectHash {
		log.Fatalf("REFUSING to write: corpus hash %s != expected %s — the corpus drifted from the reviewed inventory",
			rep.ReproducibilitySHA256, *expectHash)
	}

	log.Printf("corpus matches reviewed inventory hash %s", rep.ReproducibilitySHA256[:16])
	log.Printf("plan: mark %d notes unavailable, purge their embedding rows", len(flagged))
	if *dryRun {
		log.Printf("dry-run: nothing written")
		return
	}

	err = database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("UPDATE notes SET content_status = 'unavailable' WHERE id IN ?", flagged)
		if res.Error != nil {
			return fmt.Errorf("mark status: %w", res.Error)
		}
		log.Printf("status written on %d rows", res.RowsAffected)
		res = tx.Exec("DELETE FROM note_embeddings WHERE note_id IN ?", flagged)
		if res.Error != nil {
			return fmt.Errorf("purge embeddings: %w", res.Error)
		}
		log.Printf("embedding rows purged: %d", res.RowsAffected)
		return nil
	})
	if err != nil {
		log.Fatalf("marking failed: %v", err)
	}
	log.Printf("done: %d notes marked content-unavailable", len(flagged))
}
