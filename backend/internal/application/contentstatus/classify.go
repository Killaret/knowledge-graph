// Package contentstatus implements the AUTHWALL-2 machine-readable verdict:
// manual/imported provenance plus normal/needs_review/unavailable content
// usability. The classifier is the single consistent implementation — import
// creation, the inventory, the marking tool and the acceptance fixtures all
// run through it, and it reuses the canonical signals
// (quality.LooksLikeAuthwall, the import shape parser, the refetch stub
// threshold) instead of growing a second inconsistent classifier.
package contentstatus

import (
	"strings"
	"unicode/utf8"

	"knowledge-graph/internal/application/quality"
)

// Status values of notes.content_status. StatusNone is the zero value — the
// column stays NULL for normal notes.
const (
	StatusNone        = ""
	StatusUnavailable = "unavailable"
	StatusNeedsReview = "needs_review"
)

// thinBodyRunes is the stub threshold of the refetch pipeline
// (stubExtractionRunes in application/refetch) applied to the stored body:
// fewer runes after the import first-line means the extraction produced no
// usable body text — a meta description at most, never real content.
const thinBodyRunes = 200

// ownerAnnotation is the owner's own prose markup for pages behind
// authorization — deliberate evidence, trusted regardless of body length.
const ownerAnnotation = "за авторизацией"

// HasOwnerAnnotation reports whether the owner's own «за авторизацией»
// markup is present — deliberate evidence, exported for the inventory rows.
func HasOwnerAnnotation(content string) bool {
	return strings.Contains(strings.ToLower(content), ownerAnnotation)
}

// Verdict is the classifier output. Status is the value for
// notes.content_status; Reason is a machine-ish explanation code kept for the
// inventory report, never stored on the note.
type Verdict struct {
	Status       string
	Reason       string
	ImportShaped bool
	IsImported   bool
	BodyRunes    int
}

// Classify decides whether a note's content is usable. Provenance is explicit:
// isImported comes from notes.is_imported, not from the shape of the content.
// Manual notes are outside the classifier even when the user happened to store
// a source URL or paste an import-looking first line. ImportShaped remains a
// diagnostic for inventory rows, but it is never the ownership decision.
func Classify(title, content, sourceURL string, isImported bool) Verdict {
	body, hadLink := quality.SplitImportBody(content)
	importShaped := sourceURL != "" || hadLink
	trimmed := strings.TrimSpace(body)
	v := Verdict{
		ImportShaped: importShaped,
		IsImported:   isImported,
		BodyRunes:    utf8.RuneCountInString(trimmed),
	}
	if !isImported {
		v.Status, v.Reason = StatusNone, "manual-note"
		return v
	}
	// The canonical login-wall heuristic fires independently of body length
	// (it caps itself) — a long login/paywall template is still a stub even
	// when the extractor produced more than the thin-body threshold of it.
	if quality.LooksLikeAuthwall(title, content) {
		v.Status, v.Reason = StatusUnavailable, "authwall-heuristic"
		return v
	}
	if HasOwnerAnnotation(trimmed) {
		v.Status, v.Reason = StatusUnavailable, "owner-annotation"
		return v
	}
	if v.BodyRunes == 0 {
		v.Status, v.Reason = StatusUnavailable, "empty-body"
		return v
	}
	if v.BodyRunes < thinBodyRunes {
		v.Status, v.Reason = StatusNeedsReview, "thin-body"
		return v
	}
	v.Status, v.Reason = StatusNone, "substantial-content"
	return v
}
