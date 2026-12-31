package main

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"knowledge-graph/internal/application/contentstatus"
)

func TestValidateRequiredMarkFlags_DSNMustBeExplicit(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgresql://personal:secret@personal-db:5432/knowledge_personal")
	require.Empty(t, markDSNDefault(), "DATABASE_URL must not become the bulk writer target implicitly")
	require.Error(t, validateRequiredMarkFlags("", "abc"))
	require.Error(t, validateRequiredMarkFlags("   ", "abc"))
	require.Error(t, validateRequiredMarkFlags("postgresql://u:p@host:5432/copy", ""))
	require.NoError(t, validateRequiredMarkFlags("postgresql://u:p@host:5432/copy", "abc"))
}

func TestParseTargetDSN_URLReportsHostDatabaseWithoutPassword(t *testing.T) {
	info, err := validateTargetDSN("postgresql://kb_user:secret@db.example.com:5433/authwall_copy?sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "db.example.com", info.Host)
	require.Equal(t, "5433", info.Port)
	require.Equal(t, "authwall_copy", info.Database)
	require.Equal(t, "kb_user", info.User)
}

func TestParseTargetDSN_KeyValueAccepted(t *testing.T) {
	info, err := validateTargetDSN("host=postgres-test port=15434 user=kb_user password=secret dbname=authwall_copy sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "postgres-test", info.Host)
	require.Equal(t, "15434", info.Port)
	require.Equal(t, "authwall_copy", info.Database)
}

func TestValidateTargetDSN_RejectsAmbiguousTargets(t *testing.T) {
	for _, raw := range []string{
		"postgresql://kb_user:secret@db.example.com:5432",
		"host=postgres-test user=kb_user password=secret",
		"dbname=authwall_copy user=kb_user password=secret",
		"not-a-dsn",
	} {
		_, err := validateTargetDSN(raw)
		require.Error(t, err, raw)
		require.Contains(t, err.Error(), "ambiguous")
	}
}

func TestValidateTargetDSN_RejectsPersonalLikeTargets(t *testing.T) {
	for _, raw := range []string{
		"postgresql://personal:secret@postgres_personal:5432/knowledge_personal",
		"host=localhost port=55432 user=kb_user password=secret dbname=knowledge_personal",
		"host=personal-copy port=5432 user=kb_user password=secret dbname=authwall_copy",
	} {
		_, err := validateTargetDSN(raw)
		require.Error(t, err, raw)
		require.Contains(t, strings.ToLower(err.Error()), "personal")
	}
}

func TestDecideWriteMode_DefaultIsDryRun(t *testing.T) {
	write, err := decideWriteMode(false, false)
	require.NoError(t, err)
	require.False(t, write, "omitting --apply must never write")

	write, err = decideWriteMode(false, true)
	require.NoError(t, err)
	require.False(t, write)

	write, err = decideWriteMode(true, false)
	require.NoError(t, err)
	require.True(t, write)

	_, err = decideWriteMode(true, true)
	require.Error(t, err)
}

func TestBuildMarkPlan_ThinImportedRowsNeedReview(t *testing.T) {
	thinID := uuid.New()
	unavailableID := uuid.New()
	manualID := uuid.New()
	plan := buildMarkPlan([]markNoteRow{
		{ID: thinID, Title: "Thin", Content: "## [Thin](https://example.com)\n\nshort", SourceURL: strptr("https://example.com"), IsImported: true},
		{ID: unavailableID, Title: "Empty", Content: "## [Empty](https://example.com)\n\n", SourceURL: strptr("https://example.com"), IsImported: true},
		{ID: manualID, Title: "Manual", Content: "short", SourceURL: strptr("https://example.com"), IsImported: false},
	})

	require.Equal(t, []uuid.UUID{thinID}, plan.needsReviewIDs)
	require.Equal(t, []uuid.UUID{unavailableID}, plan.unavailableIDs)
	require.Equal(t, 1, plan.report.NeedsReview)
	require.Equal(t, 1, plan.report.Unavailable)
	require.Equal(t, 1, plan.report.Available)
	require.Equal(t, contentstatus.StatusNeedsReview, plan.rows[0].Status)
}

func strptr(s string) *string { return &s }
