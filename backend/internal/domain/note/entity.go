package note

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ContentStatus is the durable machine-readable evidence about a note's
// content usability (AUTHWALL-1/2). Server-owned: written by import creation,
// inventory marking and the explicit reviewed decision. The raw value is never
// accepted from note create/update requests and is preserved verbatim through
// ordinary edits; only reviewed=true/false may transition it. The zero value is
// a normal note — the column stays NULL for it.
type ContentStatus string

const (
	// ContentStatusNone is the zero value: nothing unusual about the content.
	ContentStatusNone ContentStatus = ""
	// ContentStatusUnavailable marks notes whose capture carries no usable
	// content — login-wall stubs, empty or meta-only extractions. They are
	// excluded from gamma/automatic links.
	ContentStatusUnavailable ContentStatus = "unavailable"
	// ContentStatusNeedsReview marks short imported captures that may be
	// useful but have no direct evidence of an unavailable capture. They are
	// excluded from embeddings/gamma until the user explicitly verifies them.
	ContentStatusNeedsReview ContentStatus = "needs_review"
)

// IsValid reports whether the value belongs to the 1.0 vocabulary. The
// database CHECK constraint is the real guard; this serves write paths.
func (s ContentStatus) IsValid() bool {
	return s == ContentStatusNone || s == ContentStatusUnavailable || s == ContentStatusNeedsReview
}

// ExcludesFromEmbedding is the single domain predicate for statuses whose
// content must not feed embeddings or gamma/automatic links.
func (s ContentStatus) ExcludesFromEmbedding() bool {
	return s == ContentStatusUnavailable || s == ContentStatusNeedsReview
}

type Note struct {
	id                  uuid.UUID
	title               Title
	content             Content
	type_               NoteType
	metadata            Metadata
	creatorID           *uuid.UUID
	isPublic            bool
	isImported          bool
	contentStatus       ContentStatus
	dueAt               *time.Time
	remindBeforeSeconds *int64
	doneAt              *time.Time
	createdAt           time.Time
	updatedAt           time.Time
}

// NoteOption configures a Note during construction.
type NoteOption func(*Note)

// WithIsPublic sets the public visibility flag on a reconstructed note.
func WithIsPublic(isPublic bool) NoteOption {
	return func(n *Note) {
		n.isPublic = isPublic
	}
}

// WithIsImported records explicit import provenance. Manual CRUD never sets
// it; import pipelines set it at creation time instead of inferring provenance
// later from source_url or content shape.
func WithIsImported(isImported bool) NoteOption {
	return func(n *Note) {
		n.isImported = isImported
	}
}

// WithID sets a specific id on a newly created note.
// Used by importers that generate note IDs ahead of time so links can reference them.
func WithID(id uuid.UUID) NoteOption {
	return func(n *Note) {
		n.id = id
	}
}

// WithContentStatus sets or restores the server-owned content status. It is
// for trusted server paths (import creation, repository reconstruction and
// operational marking); clients still cannot write the raw field directly.
func WithContentStatus(status ContentStatus) NoteOption {
	return func(n *Note) {
		n.contentStatus = status
	}
}

// WithCometFields restores comet scheduling fields when reconstructing a note.
// The fields are kept for any type so re-typing a comet does not lose the date.
func WithCometFields(dueAt *time.Time, remindBeforeSeconds *int64, doneAt *time.Time) NoteOption {
	return func(n *Note) {
		n.dueAt = dueAt
		n.remindBeforeSeconds = remindBeforeSeconds
		n.doneAt = doneAt
	}
}

func NewNote(title Title, content Content, noteType NoteType, metadata Metadata, opts ...NoteOption) *Note {
	now := time.Now()
	if !noteType.IsValid() {
		noteType = Unknown()
	}
	n := &Note{
		id:        uuid.New(),
		title:     title,
		content:   content,
		type_:     noteType,
		metadata:  metadata,
		creatorID: nil,
		createdAt: now,
		updatedAt: now,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// NewNoteWithCreator creates a new note with a creator ID
func NewNoteWithCreator(title Title, content Content, noteType NoteType, metadata Metadata, creatorID uuid.UUID, opts ...NoteOption) *Note {
	now := time.Now()
	if !noteType.IsValid() {
		noteType = Unknown()
	}
	n := &Note{
		id:        uuid.New(),
		title:     title,
		content:   content,
		type_:     noteType,
		metadata:  metadata,
		creatorID: &creatorID,
		createdAt: now,
		updatedAt: now,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// ReconstructNote reconstructs a note from saved data (used by repository)
func ReconstructNote(id uuid.UUID, title Title, content Content, noteType NoteType, metadata Metadata, createdAt, updatedAt time.Time, opts ...NoteOption) *Note {
	if !noteType.IsValid() {
		noteType = Unknown()
	}
	n := &Note{
		id:        id,
		title:     title,
		content:   content,
		type_:     noteType,
		metadata:  metadata,
		creatorID: nil,
		createdAt: createdAt,
		updatedAt: updatedAt,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// ReconstructNoteWithCreator reconstructs a note with creator ID
func ReconstructNoteWithCreator(id uuid.UUID, title Title, content Content, noteType NoteType, metadata Metadata, creatorID *uuid.UUID, createdAt, updatedAt time.Time, opts ...NoteOption) *Note {
	if !noteType.IsValid() {
		noteType = Unknown()
	}
	n := &Note{
		id:        id,
		title:     title,
		content:   content,
		type_:     noteType,
		metadata:  metadata,
		creatorID: creatorID,
		createdAt: createdAt,
		updatedAt: updatedAt,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// Getters
func (n *Note) ID() uuid.UUID {
	return n.id
}

func (n *Note) Title() Title {
	return n.title
}

func (n *Note) Content() Content {
	return n.content
}

func (n *Note) Metadata() Metadata {
	return n.metadata
}

func (n *Note) Type() string {
	return n.type_.String()
}

func (n *Note) CreatorID() *uuid.UUID {
	return n.creatorID
}

func (n *Note) IsPublic() bool {
	return n.isPublic
}

// ContentStatus returns the server-owned content usability evidence — the
// zero value for normal notes.
func (n *Note) ContentStatus() ContentStatus {
	return n.contentStatus
}

// IsImported reports explicit import provenance. It is orthogonal to content
// shape: a manual note may carry source_url and remains manual.
func (n *Note) IsImported() bool {
	return n.isImported
}

// SetContentStatus applies an explicit server-side review decision. Ordinary
// client edits never call it; the user-review path uses ContentStatusNone to
// verify a note or ContentStatusUnavailable to reject it.
func (n *Note) SetContentStatus(status ContentStatus) error {
	if !status.IsValid() {
		return fmt.Errorf("invalid content status %q", status)
	}
	n.contentStatus = status
	n.updatedAt = time.Now()
	return nil
}

// ClearContentStatus marks the note verified by an explicit user decision.
func (n *Note) ClearContentStatus() {
	n.contentStatus = ContentStatusNone
	n.updatedAt = time.Now()
}

// IsOwnedBy reports whether userID matches the note's creator. It is a
// pure id comparison: callers MUST combine it with an "identity present"
// check — anonymous callers carry uuid.Nil, and the seeded test user of
// the test stack legitimately authenticates as uuid.Nil (migration 019),
// so Nil-vs-Nil alone cannot mean "not owned".
func (n *Note) IsOwnedBy(userID uuid.UUID) bool {
	return n.creatorID != nil && *n.creatorID == userID
}

func (n *Note) SetCreatorID(creatorID uuid.UUID) {
	n.creatorID = &creatorID
	n.updatedAt = time.Now()
}

func (n *Note) SetType(noteType NoteType) {
	if noteType.IsValid() {
		n.type_ = noteType
		n.updatedAt = time.Now()
	}
}

func (n *Note) SetIsPublic(isPublic bool) {
	n.isPublic = isPublic
	n.updatedAt = time.Now()
}

func (n *Note) DueAt() *time.Time {
	return n.dueAt
}

func (n *Note) RemindBeforeSeconds() *int64 {
	return n.remindBeforeSeconds
}

func (n *Note) DoneAt() *time.Time {
	return n.doneAt
}

// SetCometFields replaces the comet scheduling fields. A reminder offset is
// meaningless without a due date, so clearing dueAt clears the offset too.
func (n *Note) SetCometFields(dueAt *time.Time, remindBeforeSeconds *int64, doneAt *time.Time) error {
	if dueAt == nil && remindBeforeSeconds != nil {
		return fmt.Errorf("remind_before requires due_at")
	}
	n.dueAt = dueAt
	n.remindBeforeSeconds = remindBeforeSeconds
	n.doneAt = doneAt
	n.updatedAt = time.Now()
	return nil
}

// RemindAt returns the moment a reminder is due, or nil when the note has no
// date or no reminder offset. Done notes are not reminded.
func (n *Note) RemindAt() *time.Time {
	if n.dueAt == nil || n.remindBeforeSeconds == nil || n.doneAt != nil {
		return nil
	}
	t := n.dueAt.Add(-time.Duration(*n.remindBeforeSeconds) * time.Second)
	return &t
}

func (n *Note) CreatedAt() time.Time {
	return n.createdAt
}

func (n *Note) UpdatedAt() time.Time {
	return n.updatedAt
}

// Mutation methods with validation
func (n *Note) UpdateTitle(newTitle Title) error {
	if newTitle.String() == "" {
		return fmt.Errorf("cannot update with empty title")
	}
	n.title = newTitle
	n.updatedAt = time.Now()
	return nil
}

func (n *Note) UpdateContent(newContent Content) error {
	if newContent.String() == "" {
		return fmt.Errorf("cannot update with empty content")
	}
	n.content = newContent
	n.updatedAt = time.Now()
	return nil
}

func (n *Note) UpdateMetadata(newMetadata Metadata) error {
	if newMetadata.Value() == nil {
		return fmt.Errorf("cannot update with nil metadata")
	}
	n.metadata = newMetadata
	n.updatedAt = time.Now()
	return nil
}
