package refetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/domain/note"
)

// BatchStatus is the machine-readable per-note verdict. Only "ready" items may
// be shown to the owner as candidates; apply additionally re-checks the exact
// reviewed hash before writing.
type BatchStatus string

const (
	StatusReady                 BatchStatus = "ready"
	StatusUnchanged             BatchStatus = "unchanged"
	StatusMissingNote           BatchStatus = "missing_note"
	StatusReadFailed            BatchStatus = "read_failed"
	StatusNoSourceURL           BatchStatus = "no_source_url"
	StatusFetchFailed           BatchStatus = "fetch_failed"
	StatusEmptyExtraction       BatchStatus = "empty_extraction"
	StatusStubExtraction        BatchStatus = "stub_extraction"
	StatusAuthwallSuspected     BatchStatus = "authwall_suspected"
	StatusInvalidResult         BatchStatus = "invalid_result"
	StatusNLPValidationFailed   BatchStatus = "nlp_validation_failed"
	StatusApplied               BatchStatus = "applied"
	StatusBaselineMismatch      BatchStatus = "baseline_mismatch"
	StatusSourceChanged         BatchStatus = "source_changed"
	StatusPreviousContentExists BatchStatus = "previous_content_exists"
)

const stubExtractionRunes = 200

var uuidPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

// BatchItem is one preview row. Full current/proposed content is intentionally
// excluded from JSON: it belongs to the private owner-facing HTML report, not
// to the machine manifest that is passed back to apply.
type BatchItem struct {
	NoteID          string      `json:"note_id"`
	Status          BatchStatus `json:"status"`
	Reason          string      `json:"reason,omitempty"`
	SourceURL       string      `json:"source_url,omitempty"`
	CurrentTitle    string      `json:"current_title,omitempty"`
	ProposedTitle   string      `json:"proposed_title,omitempty"`
	CurrentHash     string      `json:"current_hash,omitempty"`
	ProposedHash    string      `json:"proposed_hash,omitempty"`
	CurrentRunes    int         `json:"current_runes,omitempty"`
	ProposedRunes   int         `json:"proposed_runes,omitempty"`
	ExtractedRunes  int         `json:"extracted_runes,omitempty"`
	NoiseDropped    int         `json:"noise_dropped,omitempty"`
	SectionsDropped int         `json:"sections_dropped,omitempty"`
	TitleChanged    bool        `json:"title_changed,omitempty"`
	NLPValidation   string      `json:"nlp_validation,omitempty"`
	Error           string      `json:"error,omitempty"`
	FetchedAt       time.Time   `json:"fetched_at"`
	CurrentContent  string      `json:"-"`
	ProposedContent string      `json:"-"`
}

// Manifest binds owner confirmation to the reviewed versions. Hash is computed
// over the stable per-item identity/status/hash fields, never over prose.
type Manifest struct {
	Version      int                 `json:"version"`
	GeneratedAt  time.Time           `json:"generated_at"`
	Source       string              `json:"source"`
	Section      string              `json:"section,omitempty"`
	NLPValidated bool                `json:"nlp_validated"`
	Items        []BatchItem         `json:"items"`
	Counts       map[BatchStatus]int `json:"counts"`
	ManifestHash string              `json:"manifest_hash"`
}

// NoteReader is the read slice required by the batch use case.
type NoteReader interface {
	FindByID(ctx context.Context, id uuid.UUID) (*note.Note, error)
}

// NLPValidator checks derivative computability without writing artifacts.
type NLPValidator interface {
	Validate(ctx context.Context, title, content string) error
}

// BatchRunner performs read-only previews and explicit confirmed applies.
type BatchRunner struct {
	notes     NoteReader
	service   *Service
	validator NLPValidator
}

func NewBatchRunner(notes NoteReader, service *Service, validator NLPValidator) *BatchRunner {
	return &BatchRunner{notes: notes, service: service, validator: validator}
}

// VersionHash is the exact title+content identity used by preview/apply binding.
func VersionHash(title, content string) string {
	sum := sha256.Sum256([]byte(title + "\x00" + content))
	return hex.EncodeToString(sum[:])
}

// ManifestHash binds confirmation to every candidate row and reviewed version.
func ManifestHash(items []BatchItem) string {
	h := sha256.New()
	for _, item := range items {
		// JSON string escaping is part of the binding: a URL containing a
		// delimiter or newline cannot inject a second logical row into the hash.
		row, _ := json.Marshal(struct {
			NoteID       string      `json:"note_id"`
			Status       BatchStatus `json:"status"`
			CurrentHash  string      `json:"current_hash"`
			ProposedHash string      `json:"proposed_hash"`
			SourceURL    string      `json:"source_url"`
		}{item.NoteID, item.Status, item.CurrentHash, item.ProposedHash, item.SourceURL})
		_, _ = h.Write(row)
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ParsePlainIDs accepts one UUID per line; blank lines and # comments are ignored.
func ParsePlainIDs(data string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for lineNo, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, err := uuid.Parse(line)
		if err != nil {
			return nil, fmt.Errorf("line %d is not a UUID: %q", lineNo+1, line)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no UUIDs found")
	}
	return out, nil
}

// ParseInventorySectionIDs extracts UUIDs only from the named markdown section.
// The section may carry a count suffix, e.g. "## Candidates (57)".
func ParseInventorySectionIDs(data, section string) ([]uuid.UUID, error) {
	section = strings.TrimSpace(section)
	if section == "" {
		return nil, errors.New("section is required")
	}
	inSection := false
	found := false
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "## ") {
			title := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			base := title
			if idx := strings.Index(base, " ("); idx >= 0 {
				base = base[:idx]
			}
			if idx := strings.Index(base, " —"); idx >= 0 {
				base = base[:idx]
			}
			base = strings.TrimSpace(base)
			now := title == section || base == section
			if inSection && !now {
				break
			}
			inSection = now
			found = found || now
			continue
		}
		if !inSection {
			continue
		}
		for _, match := range uuidPattern.FindAllString(line, -1) {
			id, err := uuid.Parse(match)
			if err == nil && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("inventory section %q not found", section)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("inventory section %q contains no UUIDs", section)
	}
	return out, nil
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isNotFound(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not found")
}

func looksLikeAuthwall(title, text string) bool {
	if len([]rune(text)) > 2000 {
		return false
	}
	haystack := strings.ToLower(title + "\n" + text)
	patterns := []string{
		"sign in", "log in", "login", "access denied", "permission denied",
		"subscribe to continue", "create an account", "authentication required",
		"войдите", "войти", "авториз", "пароль", "доступ запрещ", "доступ ограничен",
		"оформите подписку", "нужна подписка",
	}
	hits := 0
	for _, pattern := range patterns {
		if strings.Contains(haystack, pattern) {
			hits++
		}
	}
	titleHits := 0
	lowerTitle := strings.ToLower(title)
	for _, pattern := range patterns {
		if strings.Contains(lowerTitle, pattern) {
			titleHits++
		}
	}
	return hits >= 2 || (titleHits > 0 && hits >= 1)
}

func sanitizeNLPValidationError(err error) string {
	if err == nil {
		return ""
	}
	raw := err.Error()
	if strings.HasPrefix(raw, "nlp service returned ") {
		status := strings.TrimPrefix(raw, "nlp service returned ")
		if idx := strings.Index(status, ":"); idx >= 0 {
			status = status[:idx]
		}
		detail := "validation failed"
		if strings.Contains(raw, "string_too_long") {
			detail = "string_too_long"
		}
		return fmt.Sprintf("nlp service returned %s: %s (response body omitted)", status, detail)
	}
	return raw
}

func classifyPreviewError(err error) (BatchStatus, string) {
	// The status code is matched numerically through the typed extractor
	// error: substring hunting for "401"/"403" inside arbitrary error text
	// false-positives on URLs, byte counts and port numbers (review 77).
	var statusErr *importer.HTTPStatusError
	if errors.As(err, &statusErr) && (statusErr.Code == 401 || statusErr.Code == 403) {
		return StatusAuthwallSuspected, "source rejected anonymous fetch"
	}
	lower := strings.ToLower(errorString(err))
	if strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden") {
		return StatusAuthwallSuspected, "source rejected anonymous fetch"
	}
	switch {
	case errors.Is(err, ErrNoSourceURL):
		return StatusNoSourceURL, "metadata.source_url is absent"
	case errors.Is(err, ErrInvalidResult):
		return StatusInvalidResult, "extracted data cannot form a valid note"
	case errors.Is(err, ErrFetchFailed):
		return StatusFetchFailed, "source fetch/extraction failed"
	default:
		return StatusInvalidResult, "unexpected refetch failure"
	}
}

// PreviewOne reads and evaluates exactly one candidate. It never mutates state.
func (r *BatchRunner) PreviewOne(ctx context.Context, id uuid.UUID) BatchItem {
	item := BatchItem{NoteID: id.String(), FetchedAt: time.Now().UTC()}
	n, err := r.notes.FindByID(ctx, id)
	if err != nil {
		if isNotFound(err) {
			item.Status, item.Reason = StatusMissingNote, "note id is absent"
		} else {
			item.Status, item.Reason, item.Error = StatusReadFailed, "note could not be read", errorString(err)
		}
		return item
	}
	item.CurrentTitle = n.Title().String()
	item.CurrentContent = n.Content().String()
	item.CurrentRunes = len([]rune(item.CurrentContent))
	item.CurrentHash = VersionHash(item.CurrentTitle, item.CurrentContent)

	preview, err := r.service.Preview(ctx, n)
	if err != nil {
		item.Status, item.Reason = classifyPreviewError(err)
		item.Error = errorString(err)
		return item
	}
	item.SourceURL = preview.SourceURL
	item.ProposedTitle = preview.SuggestedTitle
	item.ProposedContent = preview.Content
	item.ProposedRunes = preview.ContentRunes
	item.ExtractedRunes = preview.ExtractedRunes
	item.NoiseDropped = preview.NoiseDropped
	item.SectionsDropped = preview.SectionsDropped
	item.TitleChanged = item.CurrentTitle != item.ProposedTitle
	item.ProposedHash = VersionHash(item.ProposedTitle, item.ProposedContent)

	switch {
	case preview.ExtractedRunes == 0:
		item.Status, item.Reason = StatusEmptyExtraction, "extractor returned no body text"
		return item
	case looksLikeAuthwall(preview.SuggestedTitle, preview.ExtractedText):
		item.Status, item.Reason = StatusAuthwallSuspected, "short extracted text looks like a login/paywall stub"
		return item
	case preview.ExtractedRunes < stubExtractionRunes:
		item.Status, item.Reason = StatusStubExtraction, fmt.Sprintf("extractor returned only %d runes", preview.ExtractedRunes)
		return item
	case item.CurrentHash == item.ProposedHash:
		item.Status, item.Reason = StatusUnchanged, "refetched version is identical"
		return item
	}

	if r.validator != nil {
		if err := r.validator.Validate(ctx, item.ProposedTitle, item.ProposedContent); err != nil {
			item.Status = StatusNLPValidationFailed
			item.Reason = "NLP derivative chain rejected the proposed version"
			item.NLPValidation = "failed"
			item.Error = sanitizeNLPValidationError(err)
			return item
		}
		item.NLPValidation = "passed"
	} else {
		item.NLPValidation = "not_configured"
	}
	item.Status = StatusReady
	item.Reason = "candidate differs and passed automatic guards"
	return item
}

// Preview processes ids in input order, isolating every per-note failure.
func (r *BatchRunner) Preview(ctx context.Context, ids []uuid.UUID) []BatchItem {
	items := make([]BatchItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, r.PreviewOne(ctx, id))
	}
	return items
}

// Counts summarizes rows without assuming that one status implies another.
func Counts(items []BatchItem) map[BatchStatus]int {
	out := map[BatchStatus]int{}
	for _, item := range items {
		out[item.Status]++
	}
	return out
}

// NewManifest freezes the preview rows and their binding hash.
func NewManifest(source, section string, nlpValidated bool, items []BatchItem) Manifest {
	return Manifest{
		Version:      1,
		GeneratedAt:  time.Now().UTC(),
		Source:       source,
		Section:      section,
		NLPValidated: nlpValidated,
		Items:        items,
		Counts:       Counts(items),
		ManifestHash: ManifestHash(items),
	}
}

// ApplyOne applies one reviewed ready item only when both the current database
// baseline and a freshly fetched source version still match the manifest.
func (r *BatchRunner) ApplyOne(ctx context.Context, repo NoteRepository, item BatchItem) BatchItem {
	out := item
	out.FetchedAt = time.Now().UTC()
	out.Error = ""
	if item.Status != StatusReady {
		out.Reason = "only ready rows are eligible"
		return out
	}
	id, err := uuid.Parse(item.NoteID)
	if err != nil {
		out.Status, out.Reason = StatusInvalidResult, "manifest row has invalid UUID"
		return out
	}
	n, err := r.notes.FindByID(ctx, id)
	if err != nil {
		if isNotFound(err) {
			out.Status, out.Reason = StatusMissingNote, "note id is absent"
		} else {
			out.Status, out.Reason, out.Error = StatusReadFailed, "note could not be read", errorString(err)
		}
		return out
	}
	currentHash := VersionHash(n.Title().String(), n.Content().String())
	if currentHash != item.CurrentHash {
		out.Status = StatusBaselineMismatch
		out.Reason = "note changed after preview; refusing to overwrite owner edits"
		return out
	}
	if _, exists := n.Metadata().Value()["previous_content"]; exists {
		out.Status = StatusPreviousContentExists
		out.Reason = "existing restore point would be overwritten; restore or clear it first"
		return out
	}
	preview, err := r.service.Preview(ctx, n)
	if err != nil {
		out.Status, out.Reason = classifyPreviewError(err)
		out.Error = errorString(err)
		return out
	}
	freshHash := VersionHash(preview.SuggestedTitle, preview.Content)
	if freshHash != item.ProposedHash {
		out.Status = StatusSourceChanged
		out.Reason = "freshly fetched version differs from reviewed manifest"
		return out
	}
	if looksLikeAuthwall(preview.SuggestedTitle, preview.ExtractedText) {
		out.Status = StatusAuthwallSuspected
		out.Reason = "freshly fetched version looks like a login/paywall stub"
		return out
	}
	if preview.ExtractedRunes < stubExtractionRunes {
		out.Status = StatusStubExtraction
		out.Reason = "freshly fetched version no longer passes extraction guards"
		return out
	}
	result, err := r.service.ApplyVersion(ctx, repo, n, preview.SuggestedTitle, preview.Content)
	if err != nil {
		out.Status = StatusInvalidResult
		out.Reason = "refetch use case failed before/during save"
		out.Error = errorString(err)
		return out
	}
	out.Status = StatusApplied
	out.Reason = "applied exact reviewed version; previous_content restore point written"
	out.ProposedRunes = result.ContentRunes
	return out
}
