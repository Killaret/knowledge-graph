package main

import (
	"encoding/json"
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
	require.ErrorContains(t, err, "outside repository")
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
