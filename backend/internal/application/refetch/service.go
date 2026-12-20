// Package refetch contains the shared note re-fetch use case. HTTP handlers
// and the batch operator command use the same extraction → title/content →
// previous_content backup path; neither layer reimplements it with SQL.
package refetch

import (
	"context"
	"errors"
	"fmt"
	"time"

	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/domain/note"
)

var (
	// ErrNoSourceURL marks notes that cannot be re-fetched at all.
	ErrNoSourceURL = errors.New("note has no source_url")
	// ErrFetchFailed wraps network, HTTP and extractor failures.
	ErrFetchFailed = errors.New("failed to fetch source page")
	// ErrInvalidResult marks extraction output that cannot become a valid note.
	ErrInvalidResult = errors.New("refetched content is invalid")
	// ErrSaveFailed marks repository persistence failure after the replacement was built.
	ErrSaveFailed = errors.New("failed to save refetched note")
)

// Extractor is the infrastructure port used by the use case.
type Extractor interface {
	Extract(ctx context.Context, rawURL string) (*importer.ExtractedPage, error)
}

// NoteRepository is the write slice needed by Apply. FindByID stays with the
// caller so HTTP ownership checks and batch preconditions remain outside.
type NoteRepository interface {
	Save(ctx context.Context, n *note.Note) error
}

// Service orchestrates re-fetching one note through the stage-A extraction contract.
type Service struct {
	extractor Extractor
}

func NewService(extractor Extractor) *Service {
	return &Service{extractor: extractor}
}

// SourceURL reads metadata.source_url — the only URL the refetch contract trusts.
func SourceURL(n *note.Note) string {
	if n == nil {
		return ""
	}
	u, _ := n.Metadata().Value()["source_url"].(string)
	return u
}

// Preview is the proposed replacement. Content is included because batch
// preview is the owner-facing evidence; the HTTP endpoint selects only the
// metadata fields it historically exposes.
type Preview struct {
	SourceURL       string
	SuggestedTitle  string
	TitleCandidates []string
	TitleSource     string
	Outline         []importer.OutlineEntry
	NoiseDropped    int
	SectionsDropped int
	Content         string
	ExtractedText   string
	ContentRunes    int
	ExtractedRunes  int
	CurrentRunes    int
}

// ApplyResult reports the applied replacement. Restorable is always true after
// a successful write because previous_content was written first.
type ApplyResult struct {
	Title        string
	ContentRunes int
	Restorable   bool
}

func chooseTitle(page *importer.ExtractedPage, override string) string {
	if override != "" {
		return override
	}
	title := page.Title
	if len(page.TitleCandidates) > 0 {
		title = page.TitleCandidates[0]
	}
	return title
}

// BuildVersion applies the exact title selection and Markdown envelope used by
// the manual refetch endpoint. It is pure and therefore directly testable.
func BuildVersion(sourceURL string, page *importer.ExtractedPage, titleOverride string) (string, string, error) {
	if page == nil {
		return "", "", fmt.Errorf("%w: empty extraction", ErrInvalidResult)
	}
	title := chooseTitle(page, titleOverride)
	content := importer.BuildContent(title, sourceURL, page.Text)
	if _, err := note.NewContent(content); err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidResult, err)
	}
	if _, err := note.NewTitle(title); err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidResult, err)
	}
	return title, content, nil
}

func (s *Service) fetch(ctx context.Context, n *note.Note) (string, *importer.ExtractedPage, error) {
	if s == nil || s.extractor == nil {
		return "", nil, fmt.Errorf("%w: extractor unavailable", ErrFetchFailed)
	}
	sourceURL := SourceURL(n)
	if sourceURL == "" {
		return "", nil, ErrNoSourceURL
	}
	page, err := s.extractor.Extract(ctx, sourceURL)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrFetchFailed, err)
	}
	return sourceURL, page, nil
}

// Preview fetches and proposes a replacement without mutating the note.
func (s *Service) Preview(ctx context.Context, n *note.Note) (*Preview, error) {
	sourceURL, page, err := s.fetch(ctx, n)
	if err != nil {
		return nil, err
	}
	title, content, err := BuildVersion(sourceURL, page, "")
	if err != nil {
		return nil, err
	}
	return &Preview{
		SourceURL:       sourceURL,
		SuggestedTitle:  title,
		TitleCandidates: append([]string(nil), page.TitleCandidates...),
		TitleSource:     page.TitleSource,
		Outline:         append([]importer.OutlineEntry(nil), page.Outline...),
		NoiseDropped:    page.NoiseDropped,
		SectionsDropped: page.SectionsDropped,
		Content:         content,
		ExtractedText:   page.Text,
		ContentRunes:    len([]rune(content)),
		ExtractedRunes:  len([]rune(page.Text)),
		CurrentRunes:    len([]rune(n.Content().String())),
	}, nil
}

// Apply fetches, replaces title+content and stores the exact prior version in
// metadata.previous_content before saving through the repository port. Queue
// fan-out is deliberately not part of the use case: HTTP enqueues per-note
// tasks, while the batch driver performs one explicit final recompute instead.
func (s *Service) Apply(ctx context.Context, repo NoteRepository, n *note.Note, titleOverride string) (*ApplyResult, error) {
	sourceURL, page, err := s.fetch(ctx, n)
	if err != nil {
		return nil, err
	}
	title, content, err := BuildVersion(sourceURL, page, titleOverride)
	if err != nil {
		return nil, err
	}
	return s.ApplyVersion(ctx, repo, n, title, content)
}

// ApplyVersion writes an already fetched and verified version. Batch apply uses
// it only after re-fetching and comparing the version hash with the reviewed
// manifest; it is not a bypass around extraction.
func (s *Service) ApplyVersion(ctx context.Context, repo NoteRepository, n *note.Note, title, content string) (*ApplyResult, error) {
	newContent, err := note.NewContent(content)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResult, err)
	}
	newTitle, err := note.NewTitle(title)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResult, err)
	}

	meta := n.Metadata().Value()
	if meta == nil {
		meta = map[string]any{}
	}
	meta["previous_content"] = map[string]any{
		"title":    n.Title().String(),
		"content":  n.Content().String(),
		"saved_at": time.Now().UTC().Format(time.RFC3339),
	}
	newMeta, err := note.NewMetadata(meta)
	if err != nil {
		return nil, fmt.Errorf("%w: metadata: %v", ErrInvalidResult, err)
	}
	if err := n.UpdateMetadata(newMeta); err != nil {
		return nil, fmt.Errorf("%w: metadata: %v", ErrInvalidResult, err)
	}
	if err := n.UpdateTitle(newTitle); err != nil {
		return nil, fmt.Errorf("%w: title: %v", ErrInvalidResult, err)
	}
	if err := n.UpdateContent(newContent); err != nil {
		return nil, fmt.Errorf("%w: content: %v", ErrInvalidResult, err)
	}
	if repo == nil {
		return nil, fmt.Errorf("%w: repository unavailable", ErrInvalidResult)
	}
	if err := repo.Save(ctx, n); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSaveFailed, err)
	}
	return &ApplyResult{Title: n.Title().String(), ContentRunes: len([]rune(n.Content().String())), Restorable: true}, nil
}
