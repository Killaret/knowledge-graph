// Package contentstatus implements the AUTHWALL-1 machine-readable verdict:
// whether a note has usable content or its capture is unavailable (login-wall
// stub, empty or meta-only extraction). The classifier is the single
// consistent implementation — the inventory, the marking tool and the
// acceptance fixtures all run through it, and it reuses the canonical signals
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
	BodyRunes    int
}

// Classify decides whether a note's content is usable. Manual notes (no
// source_url, no import first-line) are outside the classifier entirely —
// the acceptance fixture "an ordinary short note never becomes a stub" is
// structural, not a tune.
func Classify(title, content, sourceURL string) Verdict {
	body, hadLink := quality.SplitImportBody(content)
	importShaped := sourceURL != "" || hadLink
	trimmed := strings.TrimSpace(body)
	v := Verdict{
		ImportShaped: importShaped,
		BodyRunes:    utf8.RuneCountInString(trimmed),
	}
	if !importShaped {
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
		v.Status, v.Reason = StatusUnavailable, "thin-body"
		return v
	}
	v.Status, v.Reason = StatusNone, "substantial-content"
	return v
}
