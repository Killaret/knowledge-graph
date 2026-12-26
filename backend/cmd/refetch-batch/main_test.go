package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"knowledge-graph/internal/application/refetch"
)

func TestPrepareOutDirRequiresAbsolutePath(t *testing.T) {
	_, err := prepareOutDir(filepath.Join("relative", "out"))
	require.ErrorContains(t, err, "absolute")
}

func TestPrepareOutDirRejectsRepositoryPath(t *testing.T) {
	cwd, err := os.Getwd()
	require.NoError(t, err)
	root := findRepoRoot(cwd)
	require.NotEmpty(t, root)
	_, err = prepareOutDir(filepath.Join(root, "tmp-refetch-report"))
	require.ErrorContains(t, err, ".git ancestor")
}

func TestPrepareOutDirAcceptsEmptyOutsideDirectory(t *testing.T) {
	out := filepath.Join(t.TempDir(), "report")
	got, err := prepareOutDir(out)
	require.NoError(t, err)
	assert.Equal(t, filepath.Clean(out), filepath.Clean(got))
	entries, err := os.ReadDir(out)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestPrepareOutDirRejectsNonEmptyDirectory(t *testing.T) {
	out := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(out, "old.txt"), []byte("old"), 0o600))
	_, err := prepareOutDir(out)
	require.ErrorContains(t, err, "must be empty")
}

// Review 77: the boundary must hold for *every* copy of the repository, not
// just the one the binary was started from — a `.git` ancestor of the output
// path itself is what gets checked, so a foreign worktree is caught as well.
func TestPrepareOutDirRejectsForeignWorktreeAncestor(t *testing.T) {
	fakeRepo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(fakeRepo, ".git"), 0o700))
	nested := filepath.Join(fakeRepo, "docs", "private-report")
	_, err := prepareOutDir(nested)
	require.ErrorContains(t, err, ".git ancestor")

	// A worktree checkout carries `.git` as a file, not a directory — same rejection.
	worktree := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: /elsewhere"), 0o600))
	_, err = prepareOutDir(filepath.Join(worktree, "out"))
	require.ErrorContains(t, err, ".git ancestor")
}

func TestPrepareOutDirAcceptsSiblingOfRepo(t *testing.T) {
	base := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(base, "repo", ".git"), 0o700))
	out, err := prepareOutDir(filepath.Join(base, "outside", "report"))
	require.NoError(t, err)
	assert.NotEmpty(t, out)
}

type recordingDerivativeEnqueuer struct {
	calls   []recordedDerivativeCall
	kwErr   error
	normErr error
}

type recordedDerivativeCall struct {
	method string
	noteID string
	topN   int
	delay  time.Duration
}

func (r *recordingDerivativeEnqueuer) EnqueueExtractKeywordsDelayed(_ context.Context, noteID string, topN int, delay time.Duration) error {
	r.calls = append(r.calls, recordedDerivativeCall{method: "extract-keywords", noteID: noteID, topN: topN, delay: delay})
	return r.kwErr
}

func (r *recordingDerivativeEnqueuer) EnqueueNormalizeNoteDelayed(_ context.Context, noteID string, delay time.Duration) error {
	r.calls = append(r.calls, recordedDerivativeCall{method: "normalize", noteID: noteID, delay: delay})
	return r.normErr
}

func TestDerivativeScheduleSpreadsByIndex(t *testing.T) {
	spacing := 18 * time.Second
	gap := 5 * time.Second
	kw0, norm0 := derivativeSchedule(0, spacing, gap)
	assert.Equal(t, time.Duration(0), kw0)
	assert.Equal(t, gap, norm0)
	kw3, norm3 := derivativeSchedule(3, spacing, gap)
	assert.Equal(t, 54*time.Second, kw3)
	assert.Equal(t, 59*time.Second, norm3)
	// Every note's normalize trails its keywords by exactly one gap, and two
	// consecutive notes never share a firing instant.
	kw1, _ := derivativeSchedule(1, spacing, gap)
	assert.NotEqual(t, kw0, kw1)
	assert.Equal(t, gap, norm3-kw3)
}

func TestEnqueueNoteDerivativesPassesScheduleAndAttemptsBoth(t *testing.T) {
	q := &recordingDerivativeEnqueuer{}
	err := enqueueNoteDerivatives(context.Background(), q, "note-1", 36*time.Second, 41*time.Second)
	require.NoError(t, err)
	require.Equal(t, []recordedDerivativeCall{
		{method: "extract-keywords", noteID: "note-1", topN: 10, delay: 36 * time.Second},
		{method: "normalize", noteID: "note-1", delay: 41 * time.Second},
	}, q.calls)

	// A failing keywords enqueue must not swallow the normalize attempt.
	q = &recordingDerivativeEnqueuer{kwErr: errors.New("redis down")}
	err = enqueueNoteDerivatives(context.Background(), q, "note-2", 0, 5*time.Second)
	require.ErrorContains(t, err, "redis down")
	assert.Len(t, q.calls, 2)
	assert.Equal(t, "normalize", q.calls[1].method)
}

func TestVerifyManifestConfirmationBindsExactHash(t *testing.T) {
	item := refetch.BatchItem{NoteID: uuid.NewString(), Status: refetch.StatusReady, CurrentHash: "a", ProposedHash: "b"}
	manifest := refetch.NewManifest("test", "section", true, []refetch.BatchItem{item})
	require.NoError(t, verifyManifestConfirmation(manifest, manifest.ManifestHash))
	require.ErrorContains(t, verifyManifestConfirmation(manifest, ""), "requires")
	require.ErrorContains(t, verifyManifestConfirmation(manifest, "wrong"), "does not match")
	unvalidated := refetch.NewManifest("test", "section", false, []refetch.BatchItem{item})
	require.ErrorContains(t, verifyManifestConfirmation(unvalidated, unvalidated.ManifestHash), "without NLP")
	unvalidated.NLPValidated = true
	unvalidated.Version = 2
	require.ErrorContains(t, verifyManifestConfirmation(unvalidated, unvalidated.ManifestHash), "unsupported manifest version")
	manifest.Items[0].ProposedHash = "changed"
	require.ErrorContains(t, verifyManifestConfirmation(manifest, manifest.ManifestHash), "does not match its own hash")
}

func TestSelectApplyItemsOnlyReadyAndOptionalSubset(t *testing.T) {
	readyID := uuid.New()
	otherReadyID := uuid.New()
	items := []refetch.BatchItem{
		{NoteID: readyID.String(), Status: refetch.StatusReady},
		{NoteID: uuid.NewString(), Status: refetch.StatusUnchanged},
		{NoteID: otherReadyID.String(), Status: refetch.StatusReady},
	}
	all, err := selectApplyItems(items, "")
	require.NoError(t, err)
	require.Len(t, all, 2)

	idsFile := filepath.Join(t.TempDir(), "ids.txt")
	require.NoError(t, os.WriteFile(idsFile, []byte(readyID.String()+"\n"), 0o600))
	selected, err := selectApplyItems(items, idsFile)
	require.NoError(t, err)
	require.Len(t, selected, 1)
	assert.Equal(t, readyID.String(), selected[0].NoteID)

	badIDs := filepath.Join(t.TempDir(), "bad-ids.txt")
	require.NoError(t, os.WriteFile(badIDs, []byte(uuid.NewString()+"\n"), 0o600))
	_, err = selectApplyItems(items, badIDs)
	require.ErrorContains(t, err, "absent from ready")
}

func TestManifestJSONOmitsFullNoteContent(t *testing.T) {
	item := refetch.BatchItem{
		NoteID:          uuid.NewString(),
		Status:          refetch.StatusReady,
		CurrentContent:  "private current text",
		ProposedContent: "private proposed text",
	}
	data, err := json.Marshal(item)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "private current text")
	assert.NotContains(t, string(data), "private proposed text")
}

func TestPreviewHTMLContainsOwnerComparisonAndHash(t *testing.T) {
	item := refetch.BatchItem{
		NoteID:          uuid.NewString(),
		Status:          refetch.StatusReady,
		SourceURL:       "https://example.com/a",
		CurrentTitle:    "Old",
		ProposedTitle:   "New",
		CurrentContent:  "private current text",
		ProposedContent: "private proposed text",
		CurrentHash:     "curhash",
		ProposedHash:    "newhash",
		FetchedAt:       time.Now().UTC(),
	}
	manifest := refetch.NewManifest("test-source", "section", true, []refetch.BatchItem{item})
	html := renderPreviewHTML(manifest)
	assert.Contains(t, html, manifest.ManifestHash)
	assert.Contains(t, html, "private current text")
	assert.Contains(t, html, "private proposed text")
	assert.Contains(t, html, "Запись возможна только")
	assert.False(t, strings.Contains(html, "<script src="))
}

func TestPreviewHTMLDoesNotCreateJavascriptLinks(t *testing.T) {
	item := refetch.BatchItem{NoteID: uuid.NewString(), Status: refetch.StatusReady, SourceURL: "javascript:alert(1)", ProposedContent: "new"}
	html := renderPreviewHTML(refetch.NewManifest("test", "section", false, []refetch.BatchItem{item}))
	assert.NotContains(t, html, "href=\"javascript:")
	assert.Contains(t, html, "<code>javascript:alert(1)</code>")
}
