// Command authwall-mark reclassifies imported notes on a corpus copy and
// purges embedding rows for notes whose content is excluded from gamma. It is
// the only bulk writer of content_status in 1.0 — deliberately outside the
// ordinary note write API.
//
// Safety shape:
//
//		go run ./cmd/authwall-mark --dsn "postgresql://…" \
//		    --expect-hash 871d4718…            # default: dry-run, writes nothing
//		go run ./cmd/authwall-mark --dsn "postgresql://…" \
//		    --expect-hash 871d4718… --apply    # explicit write
//
//	  - the target DSN must unambiguously identify host and database and must
//	    not look like the Personal stack;
//	  - the classifier is re-run on the target corpus and MUST reproduce the
//	    inventory hash passed in --expect-hash, or the tool refuses even an
//	    explicit --apply: the marking is bound to the reviewed inventory;
//	  - one transaction: content_status update + embedding purge, nothing else.
//	    Note content, metadata and manual links are never touched;
//	  - without --apply the tool is a dry-run even when --dry-run is omitted.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"knowledge-graph/internal/application/contentstatus"
	"knowledge-graph/internal/infrastructure/db"
)

type targetDSNInfo struct {
	Host     string
	Port     string
	Database string
	User     string
}

type markNoteRow struct {
	ID         uuid.UUID
	Title      string
	Content    string
	SourceURL  *string
	IsImported bool
}

type markPlan struct {
	rows           []contentstatus.Row
	unavailableIDs []uuid.UUID
	needsReviewIDs []uuid.UUID
	report         contentstatus.Report
}

func main() {
	dsn := flag.String("dsn", markDSNDefault(), "PostgreSQL DSN of the corpus COPY (never the personal stack); required explicitly — DATABASE_URL is never used as a fallback")
	expectHash := flag.String("expect-hash", "", "reproducibility hash of the reviewed inventory run — the tool refuses to write on mismatch")
	apply := flag.Bool("apply", false, "write the reclassification; without this flag the tool is always a dry-run")
	dryRun := flag.Bool("dry-run", false, "print the plan without writing (redundant: dry-run is the default)")
	flag.Parse()

	if err := validateRequiredMarkFlags(*dsn, *expectHash); err != nil {
		log.Fatal(err)
	}
	write, err := decideWriteMode(*apply, *dryRun)
	if err != nil {
		log.Fatal(err)
	}

	target, err := validateTargetDSN(*dsn)
	if err != nil {
		log.Fatalf("unsafe target DSN: %v", err)
	}

	database, err := db.Connect(*dsn)
	if err != nil {
		log.Fatalf("connect failed: %v", err)
	}
	ctx := context.Background()

	raw, err := loadMarkNotes(ctx, database)
	if err != nil {
		log.Fatalf("load notes: %v", err)
	}
	plan := buildMarkPlan(raw)

	if plan.report.ReproducibilitySHA256 != *expectHash {
		log.Fatalf("REFUSING to write: corpus hash %s != expected %s — the corpus drifted from the reviewed inventory",
			plan.report.ReproducibilitySHA256, *expectHash)
	}

	log.Printf("target host=%s port=%s database=%s user=%s", target.Host, target.Port, target.Database, target.User)
	log.Printf("corpus matches reviewed inventory hash=%s", plan.report.ReproducibilitySHA256)
	log.Printf("rows scanned=%d needs_review=%d unavailable=%d manual_or_available=%d",
		plan.report.TotalNotes, plan.report.NeedsReview, plan.report.Unavailable, plan.report.Available)
	log.Printf("plan: write needs_review on %d rows, unavailable on %d rows, purge embeddings for %d rows",
		len(plan.needsReviewIDs), len(plan.unavailableIDs), len(plan.needsReviewIDs)+len(plan.unavailableIDs))

	if !write {
		log.Printf("dry-run: nothing written (pass --apply to write)")
		return
	}

	statusRows, embeddingRows, err := applyMarkPlan(ctx, database, plan)
	if err != nil {
		log.Fatalf("marking failed: %v", err)
	}
	log.Printf("done: status rows written=%d embedding rows purged=%d", statusRows, embeddingRows)
}

// markDSNDefault is deliberately empty and ignores process environment. The
// only bulk writer must never infer a target from DATABASE_URL: on the owner
// machine that variable can point at a live stack, so omission must stop before
// connection rather than choose a database implicitly.
func markDSNDefault() string { return "" }

// validateRequiredMarkFlags keeps the only bulk writer explicit. In particular
// DATABASE_URL must never become an implicit target: on the owner machine that
// variable can point at a live stack, while a missing value would otherwise be
// noticed only after connect-time defaults had already chosen a database.
func validateRequiredMarkFlags(dsn, expectHash string) error {
	if strings.TrimSpace(dsn) == "" {
		return errors.New("--dsn is required explicitly; DATABASE_URL is not a safe fallback")
	}
	if strings.TrimSpace(expectHash) == "" {
		return errors.New("--expect-hash is required")
	}
	return nil
}

// decideWriteMode makes the safe default explicit and testable: absence of
// --apply is always a dry-run, even when --dry-run itself was omitted.
func decideWriteMode(apply, dryRun bool) (bool, error) {
	if apply && dryRun {
		return false, errors.New("--apply and --dry-run conflict: writes require exactly one explicit decision, --apply")
	}
	return apply, nil
}

func loadMarkNotes(ctx context.Context, database *gorm.DB) ([]markNoteRow, error) {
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
	out := make([]markNoteRow, 0, len(raw))
	for _, r := range raw {
		out = append(out, markNoteRow{ID: r.ID, Title: r.Title, Content: r.Content, SourceURL: r.SourceURL, IsImported: r.IsImported})
	}
	return out, nil
}

func buildMarkPlan(raw []markNoteRow) markPlan {
	rows := make([]contentstatus.Row, 0, len(raw))
	unavailable := make([]uuid.UUID, 0)
	needsReview := make([]uuid.UUID, 0)
	for _, n := range raw {
		sourceURL := ""
		if n.SourceURL != nil {
			sourceURL = *n.SourceURL
		}
		v := contentstatus.Classify(n.Title, n.Content, sourceURL, n.IsImported)
		rows = append(rows, contentstatus.Row{
			NoteID: n.ID, Status: v.Status, Reason: v.Reason,
			ImportShaped: v.ImportShaped, IsImported: n.IsImported, BodyRunes: v.BodyRunes,
		})
		switch v.Status {
		case contentstatus.StatusUnavailable:
			unavailable = append(unavailable, n.ID)
		case contentstatus.StatusNeedsReview:
			needsReview = append(needsReview, n.ID)
		}
	}
	sort.Slice(unavailable, func(i, j int) bool { return unavailable[i].String() < unavailable[j].String() })
	sort.Slice(needsReview, func(i, j int) bool { return needsReview[i].String() < needsReview[j].String() })
	return markPlan{
		rows:           rows,
		unavailableIDs: unavailable,
		needsReviewIDs: needsReview,
		report:         contentstatus.Summarize(rows, nil),
	}
}

func applyMarkPlan(ctx context.Context, database *gorm.DB, plan markPlan) (statusRows, embeddingRows int64, err error) {
	err = database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(plan.needsReviewIDs) > 0 {
			res := tx.Exec("UPDATE notes SET content_status = 'needs_review', updated_at = updated_at WHERE id IN ?", plan.needsReviewIDs)
			if res.Error != nil {
				return fmt.Errorf("mark needs_review: %w", res.Error)
			}
			statusRows += res.RowsAffected
		}
		if len(plan.unavailableIDs) > 0 {
			res := tx.Exec("UPDATE notes SET content_status = 'unavailable', updated_at = updated_at WHERE id IN ?", plan.unavailableIDs)
			if res.Error != nil {
				return fmt.Errorf("mark unavailable: %w", res.Error)
			}
			statusRows += res.RowsAffected
		}

		flagged := make([]uuid.UUID, 0, len(plan.needsReviewIDs)+len(plan.unavailableIDs))
		flagged = append(flagged, plan.needsReviewIDs...)
		flagged = append(flagged, plan.unavailableIDs...)
		if len(flagged) > 0 {
			res := tx.Exec("DELETE FROM note_embeddings WHERE note_id IN ?", flagged)
			if res.Error != nil {
				return fmt.Errorf("purge embeddings: %w", res.Error)
			}
			embeddingRows = res.RowsAffected
		}
		return nil
	})
	return statusRows, embeddingRows, err
}

// validateTargetDSN is deliberately conservative. A missing host or database
// is ambiguous because connect-time defaults can silently redirect the only
// bulk writer. Any personal-looking host, database or user is rejected even
// when the rest of the DSN is valid.
func validateTargetDSN(raw string) (targetDSNInfo, error) {
	info, err := parseTargetDSN(raw)
	if err != nil {
		return targetDSNInfo{}, fmt.Errorf("ambiguous target DSN: %w", err)
	}
	if info.Host == "" || info.Database == "" {
		return targetDSNInfo{}, errors.New("ambiguous target DSN: host and database are required explicitly")
	}
	probe := strings.ToLower(info.Host + "\n" + info.Database + "\n" + info.User)
	if strings.Contains(probe, "personal") {
		return targetDSNInfo{}, fmt.Errorf("personal-like target refused (host=%q database=%q user=%q)", info.Host, info.Database, info.User)
	}
	return info, nil
}

func parseTargetDSN(raw string) (targetDSNInfo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return targetDSNInfo{}, errors.New("empty DSN")
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return targetDSNInfo{}, err
		}
		if u.Scheme != "postgres" && u.Scheme != "postgresql" {
			return targetDSNInfo{}, fmt.Errorf("unsupported scheme %q", u.Scheme)
		}
		info := targetDSNInfo{
			Host:     u.Hostname(),
			Port:     u.Port(),
			Database: strings.TrimPrefix(u.Path, "/"),
		}
		if u.User != nil {
			info.User = u.User.Username()
		}
		if info.Port == "" {
			info.Port = "5432"
		}
		return info, nil
	}

	fields := make(map[string]string)
	for _, part := range strings.Fields(raw) {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		fields[strings.ToLower(key)] = strings.Trim(value, "'")
	}
	info := targetDSNInfo{
		Host:     fields["host"],
		Port:     fields["port"],
		Database: fields["dbname"],
		User:     fields["user"],
	}
	if info.Port == "" {
		info.Port = "5432"
	}
	if len(fields) == 0 {
		return targetDSNInfo{}, errors.New("neither URL nor key=value DSN")
	}
	return info, nil
}
