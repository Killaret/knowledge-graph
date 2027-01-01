package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"knowledge-graph/internal/application/refetch"
	"knowledge-graph/internal/config"
	"knowledge-graph/internal/infrastructure/db"
	"knowledge-graph/internal/infrastructure/db/postgres"
	infranlp "knowledge-graph/internal/infrastructure/nlp"
	"knowledge-graph/internal/infrastructure/outbox"
	"knowledge-graph/internal/infrastructure/queue"
	"knowledge-graph/internal/infrastructure/web"
)

type normalizeValidator struct {
	client *infranlp.NLPClient
}

func (v *normalizeValidator) Validate(ctx context.Context, title, content string) error {
	_, err := v.client.Normalize(ctx, content, title)
	return err
}

func findRepoRoot(start string) string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// pathHasGitAncestor walks up from path and reports whether any ancestor
// directory — or the path itself — contains a `.git` entry (directory or
// worktree file). Unlike the earlier cwd-root check this catches output into
// *every* copy of the repository: a different worktree, a bare clone parent,
// or a checkout the binary was never started from (review 77).
func pathHasGitAncestor(path string) bool {
	dir := path
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// prepareOutDir is a data-safety boundary: reports contain private note text,
// so they must be explicit absolute paths outside every copy of the repository.
func prepareOutDir(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("-out is required")
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("-out must be an absolute path outside the repository")
	}
	out, err := filepath.Abs(filepath.Clean(raw))
	if err != nil {
		return "", err
	}
	if pathHasGitAncestor(out) {
		return "", fmt.Errorf("-out must be outside every repository copy: a .git ancestor exists for %s", out)
	}
	info, err := os.Stat(out)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(out, 0o700); err != nil {
			return "", err
		}
		return out, nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("-out exists and is not a directory")
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	if len(entries) != 0 {
		return "", errors.New("-out directory must be empty so an old review cannot be mistaken for a new one")
	}
	return out, nil
}

func loadCandidateIDs(idsFile, inventoryFile, section string) ([]uuid.UUID, string, error) {
	if (idsFile == "") == (inventoryFile == "") {
		return nil, "", errors.New("exactly one of -ids-file or -inventory-md is required")
	}
	if idsFile != "" {
		data, err := os.ReadFile(idsFile)
		if err != nil {
			return nil, "", err
		}
		ids, err := refetch.ParsePlainIDs(string(data))
		return ids, idsFile, err
	}
	data, err := os.ReadFile(inventoryFile)
	if err != nil {
		return nil, "", err
	}
	ids, err := refetch.ParseInventorySectionIDs(string(data), section)
	return ids, inventoryFile, err
}

func loadManifest(path string) (refetch.Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return refetch.Manifest{}, err
	}
	var manifest refetch.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return refetch.Manifest{}, err
	}
	return manifest, nil
}

func verifyManifestConfirmation(manifest refetch.Manifest, confirmation string) error {
	if confirmation == "" {
		return errors.New("apply requires -confirm-manifest-hash")
	}
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported manifest version %d", manifest.Version)
	}
	if !manifest.NLPValidated {
		return errors.New("manifest was produced without NLP derivative validation")
	}
	computed := refetch.ManifestHash(manifest.Items)
	if computed != manifest.ManifestHash {
		return fmt.Errorf("manifest content does not match its own hash: stored %s, computed %s", manifest.ManifestHash, computed)
	}
	if !strings.EqualFold(strings.TrimSpace(confirmation), manifest.ManifestHash) {
		return fmt.Errorf("confirmation hash does not match reviewed manifest %s", manifest.ManifestHash)
	}
	return nil
}

func selectApplyItems(items []refetch.BatchItem, idsFile string) ([]refetch.BatchItem, error) {
	selected := map[uuid.UUID]bool{}
	if idsFile != "" {
		data, err := os.ReadFile(idsFile)
		if err != nil {
			return nil, err
		}
		ids, err := refetch.ParsePlainIDs(string(data))
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			selected[id] = true
		}
	}
	out := make([]refetch.BatchItem, 0)
	matched := map[uuid.UUID]bool{}
	for _, item := range items {
		if item.Status != refetch.StatusReady {
			continue
		}
		if len(selected) != 0 {
			id, err := uuid.Parse(item.NoteID)
			if err != nil || !selected[id] {
				continue
			}
			matched[id] = true
		}
		out = append(out, item)
	}
	if len(selected) != 0 {
		var missing []string
		for id := range selected {
			if !matched[id] {
				missing = append(missing, id.String())
			}
		}
		if len(missing) != 0 {
			return nil, fmt.Errorf("apply ids are absent from ready manifest rows: %s", strings.Join(missing, ", "))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no ready manifest rows selected")
	}
	return out, nil
}

func connect() (*config.Config, *outbox.NoteRepository, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("load configuration: %w", err)
	}
	database, err := db.Connect(cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("database connection: %w", err)
	}
	repo := outbox.NewNoteRepository(postgres.NewNoteRepository(database, nil), database)
	return cfg, repo, nil
}

// derivativeEnqueuer is the slice of the task queue the batch apply needs.
// *queue.AsynqClient satisfies it; tests record calls instead.
type derivativeEnqueuer interface {
	EnqueueExtractKeywordsDelayed(ctx context.Context, noteID string, topN int, delay time.Duration) error
	EnqueueNormalizeNoteDelayed(ctx context.Context, noteID string, delay time.Duration) error
}

// derivativeSchedule spreads the post-apply NLP load across notes instead of
// firing every derivative the moment all writes finish (review 77, blocker 3:
// the unthrottled fan-out deadlocked the NLP service on 2026-12-20). Note at
// apply index i gets extract-keywords at i×spacing and normalize at
// i×spacing+gap, measured from the start of the apply loop. Normalize trails
// keywords because it heads the normalize → embedding → gamma cascade — the
// heavy part of a note's derivatives then runs one note at a time.
func derivativeSchedule(index int, spacing, gap time.Duration) (keywordsDelay, normalizeDelay time.Duration) {
	base := time.Duration(index) * spacing
	return base, base + gap
}

// enqueueNoteDerivatives enqueues both derivative tasks for one applied note.
// The tasks are attempted independently: a Redis failure on one must not
// silently drop the other — the post-run verification checklist catches
// partial coverage, a missing sibling would hide it.
func enqueueNoteDerivatives(ctx context.Context, q derivativeEnqueuer, noteID string, keywordsDelay, normalizeDelay time.Duration) error {
	kwErr := q.EnqueueExtractKeywordsDelayed(ctx, noteID, 10, keywordsDelay)
	normErr := q.EnqueueNormalizeNoteDelayed(ctx, noteID, normalizeDelay)
	return errors.Join(kwErr, normErr)
}

func main() {
	mode := flag.String("mode", "preview", "preview or apply")
	idsFile := flag.String("ids-file", "", "plain UTF-8 file with one note UUID per line")
	inventoryFile := flag.String("inventory-md", "", "markdown inventory; UUIDs are taken only from -section")
	section := flag.String("section", "Кандидаты только на preview", "inventory section to read")
	outRaw := flag.String("out", "", "empty absolute output directory outside the repository")
	manifestPath := flag.String("manifest", "", "manifest.json reviewed by the owner (apply mode)")
	confirmation := flag.String("confirm-manifest-hash", "", "exact manifest hash confirmed by the owner (apply mode)")
	applyIDs := flag.String("apply-ids", "", "optional plain UUID subset for apply")
	nlpURL := flag.String("nlp-url", "", "NLP service URL used for derivative validation; defaults to NLP_SERVICE_URL")
	enqueueDerivatives := flag.Bool("enqueue-derivatives", false, "after each successful apply enqueue extract-keywords + normalize on the derivative schedule")
	fetchDelayMS := flag.Int("fetch-delay-ms", 500, "delay between source fetches")
	noteSpacingMS := flag.Int("note-spacing-ms", 18000, "spacing between consecutive notes' derivative batches; with the measured 8-19 s of NLP work per long note this keeps about one note in flight")
	derivativeGapMS := flag.Int("derivative-gap-ms", 5000, "gap between a note's extract-keywords and its normalize so the cascade never starts in the same second")
	flag.Parse()

	// Connect before touching the filesystem: a configuration or database
	// failure must not leave behind an empty output directory that would
	// then block the retry ("must be empty").
	cfg, repo, err := connect()
	if err != nil {
		log.Fatalf("FATAL: %v", err)
	}
	outDir, err := prepareOutDir(*outRaw)
	if err != nil {
		log.Fatalf("FATAL: %v", err)
	}
	resolvedNLPURL := *nlpURL
	if resolvedNLPURL == "" {
		resolvedNLPURL = cfg.NLPServiceURL
	}
	validator := &normalizeValidator{client: infranlp.NewNLPClient(resolvedNLPURL, nil, 0, cfg.NLPInternalToken)}
	service := refetch.NewService(web.NewImportFetcher())
	runner := refetch.NewBatchRunner(repo, service, validator)
	ctx := context.Background()
	delay := time.Duration(*fetchDelayMS) * time.Millisecond

	switch *mode {
	case "preview":
		ids, source, err := loadCandidateIDs(*idsFile, *inventoryFile, *section)
		if err != nil {
			log.Fatalf("FATAL: candidates: %v", err)
		}
		log.Printf("REFETCH-1 preview: %d candidates; output %s; NLP %s", len(ids), outDir, resolvedNLPURL)
		items := make([]refetch.BatchItem, 0, len(ids))
		for i, id := range ids {
			items = append(items, runner.PreviewOne(ctx, id))
			if i+1 < len(ids) && delay > 0 {
				time.Sleep(delay)
			}
			if (i+1)%10 == 0 || i+1 == len(ids) {
				log.Printf("preview progress: %d/%d", i+1, len(ids))
			}
		}
		manifest := refetch.NewManifest(source, *section, true, items)
		if err := writePreviewOutputs(outDir, manifest); err != nil {
			log.Fatalf("FATAL: write preview outputs: %v", err)
		}
		log.Printf("preview complete: %s", sortedCounts(manifest.Counts))
		log.Printf("review report: %s", filepath.Join(outDir, "report.html"))
		log.Printf("manifest hash: %s", manifest.ManifestHash)

	case "apply":
		if *manifestPath == "" {
			log.Fatalf("FATAL: apply requires -manifest")
		}
		manifest, err := loadManifest(*manifestPath)
		if err != nil {
			log.Fatalf("FATAL: read manifest: %v", err)
		}
		if err := verifyManifestConfirmation(manifest, *confirmation); err != nil {
			log.Fatalf("FATAL: %v", err)
		}
		selected, err := selectApplyItems(manifest.Items, *applyIDs)
		if err != nil {
			log.Fatalf("FATAL: %v", err)
		}
		// The derivative queue is opened before the first write: with
		// -enqueue-derivatives the operator contract includes the recompute,
		// so a dead Redis must fail the run while every note is still
		// untouched — not after half the writes already landed.
		var enqueuer derivativeEnqueuer
		var taskQueue *queue.AsynqClient
		if *enqueueDerivatives {
			taskQueue, err = queue.NewAsynqClient(cfg.RedisURL, cfg.BackupEnabled, true, cfg.NLPQualityEnabled)
			if err != nil {
				log.Fatalf("FATAL: derivative queue unavailable before any write: %v", err)
			}
			enqueuer = taskQueue
			defer func() {
				if err := taskQueue.Close(); err != nil {
					log.Printf("ERROR: close task queue: %v", err)
				}
			}()
		}
		spacing := time.Duration(*noteSpacingMS) * time.Millisecond
		gap := time.Duration(*derivativeGapMS) * time.Millisecond
		log.Printf("REFETCH-1 apply: %d selected ready rows; output %s; derivative spacing %s gap %s", len(selected), outDir, spacing, gap)
		results := make([]refetch.BatchItem, 0, len(selected))
		enqueued := make([]string, 0)
		for i, item := range selected {
			result := runner.ApplyOne(ctx, repo, item)
			results = append(results, result)
			if result.Status == refetch.StatusApplied {
				if enqueuer != nil {
					keywordsDelay, normalizeDelay := derivativeSchedule(i, spacing, gap)
					if err := enqueueNoteDerivatives(ctx, enqueuer, result.NoteID, keywordsDelay, normalizeDelay); err != nil {
						log.Printf("ERROR: enqueue derivatives %s: %v", result.NoteID, err)
					} else {
						enqueued = append(enqueued, result.NoteID)
					}
				}
			}
			if i+1 < len(selected) && delay > 0 {
				time.Sleep(delay)
			}
			if (i+1)%10 == 0 || i+1 == len(selected) {
				log.Printf("apply progress: %d/%d", i+1, len(selected))
			}
		}

		if err := writeApplyOutputs(outDir, results, enqueued); err != nil {
			log.Fatalf("FATAL: write apply outputs: %v", err)
		}
		log.Printf("apply complete: %s", sortedCounts(refetch.Counts(results)))
		log.Printf("derivative normalize+keywords enqueued for %d notes", len(enqueued))
		log.Printf("apply report: %s", filepath.Join(outDir, "apply-report.html"))
	default:
		log.Fatalf("FATAL: unknown -mode %q", *mode)
	}
}
