package contentstatus

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func idAt(i byte) uuid.UUID {
	var u uuid.UUID
	u[15] = i
	return u
}

func row(id uuid.UUID, status, reason string, importShaped bool, bodyRunes int) Row {
	return Row{NoteID: id, Status: status, Reason: reason, ImportShaped: importShaped, IsImported: importShaped, BodyRunes: bodyRunes, Kind: KindTextShim}
}

// KindTextShim avoids importing quality in test fixtures just for a string.
const KindTextShim = "text"

func TestSummarize_CountsAndGammaMatrix(t *testing.T) {
	a, b, c, d := idAt(1), idAt(2), idAt(3), idAt(4)
	rows := []Row{
		row(a, StatusNeedsReview, "thin-body", true, 100),
		row(b, StatusUnavailable, "empty-body", true, 0),
		row(c, StatusNone, "substantial-content", true, 3000),
		row(d, StatusNone, "manual-note", false, 50),
	}
	pairs := [][2]uuid.UUID{
		{a, b}, // flagged x flagged
		{a, c}, // flagged x content
		{c, d}, // content x content
	}
	rep := Summarize(rows, pairs)
	assert.Equal(t, 4, rep.TotalNotes)
	assert.Equal(t, 3, rep.ImportNotes)
	assert.Equal(t, 1, rep.ManualNotes)
	assert.Equal(t, 1, rep.Unavailable)
	assert.Equal(t, 1, rep.NeedsReview)
	assert.Equal(t, 2, rep.Available)
	assert.Equal(t, 1, rep.ByReason["thin-body"])
	assert.Equal(t, 1, rep.ByReason["empty-body"])
	assert.Equal(t, 3, rep.GammaTotal)
	assert.Equal(t, 1, rep.GammaCandCand)
	assert.Equal(t, 1, rep.GammaCandContent)
	assert.Equal(t, 1, rep.GammaContentContent)
	assert.NotEmpty(t, rep.ReproducibilitySHA256)
}

// Acceptance criterion 1: the same corpus re-run reproduces the same hash,
// regardless of row order.
func TestSummarize_ReproducibilityHashIsOrderIndependent(t *testing.T) {
	a, b := idAt(1), idAt(2)
	r1 := row(a, StatusUnavailable, "thin-body", true, 100)
	r2 := row(b, StatusNone, "substantial-content", true, 900)
	h1 := Summarize([]Row{r1, r2}, nil).ReproducibilitySHA256
	h2 := Summarize([]Row{r2, r1}, nil).ReproducibilitySHA256
	assert.Equal(t, h1, h2)
	// and a different status changes it
	r2b := row(b, StatusUnavailable, "thin-body", true, 900)
	h3 := Summarize([]Row{r1, r2b}, nil).ReproducibilitySHA256
	assert.NotEqual(t, h1, h3)
}

func TestSummarize_AUTHWALL2_ProvenanceIsPartOfHashAndCounts(t *testing.T) {
	a := idAt(1)
	imported := row(a, StatusNone, "substantial-content", true, 900)
	manual := imported
	manual.IsImported = false
	manual.ImportShaped = true // shape diagnostic may remain true; provenance does not

	repImported := Summarize([]Row{imported}, nil)
	repManual := Summarize([]Row{manual}, nil)
	assert.Equal(t, 1, repImported.ImportNotes)
	assert.Equal(t, 0, repManual.ImportNotes)
	assert.Equal(t, 1, repManual.ManualNotes)
	assert.NotEqual(t, repImported.ReproducibilitySHA256, repManual.ReproducibilitySHA256)
}

func TestBorderline_GapZoneOnly(t *testing.T) {
	assert.True(t, Borderline(Verdict{Status: StatusNone, IsImported: true, BodyRunes: 250}))
	assert.False(t, Borderline(Verdict{Status: StatusNone, IsImported: true, BodyRunes: 199}))
	assert.True(t, Borderline(Verdict{Status: StatusNone, IsImported: true, BodyRunes: 600}))
	assert.False(t, Borderline(Verdict{Status: StatusNone, IsImported: true, BodyRunes: 1200}))
	assert.False(t, Borderline(Verdict{Status: StatusUnavailable, IsImported: true, BodyRunes: 250}))
	assert.False(t, Borderline(Verdict{Status: StatusNone, IsImported: false, ImportShaped: true, BodyRunes: 250}),
		"manual import-shaped text is diagnostic only, never a review candidate")
}

func TestRenderMarkdown_IsTextFree(t *testing.T) {
	rep := Summarize([]Row{
		{NoteID: idAt(1), Status: StatusUnavailable, Reason: "thin-body", ImportShaped: true, BodyRunes: 100, Domain: "example.com", Kind: "stub"},
		{NoteID: idAt(2), Status: StatusNeedsReview, Reason: "thin-body", ImportShaped: true, BodyRunes: 100},
	}, nil)
	md := RenderMarkdown(rep)
	assert.Contains(t, md, "thin-body")
	assert.Contains(t, md, "example.com")
	assert.Contains(t, md, rep.ReproducibilitySHA256)
	assert.Contains(t, md, "требует проверки: **1**")
	// no note ids in the aggregate markdown — ids stay in the local rows file
	assert.NotContains(t, md, idAt(1).String())
}
