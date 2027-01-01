package config

import (
	"os"
	"testing"
	"time"

	"knowledge-graph-graph-service/internal/engine"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CONFIG-AUDIT-1: documented precedence is env > knowledge-graph.config.json >
// built-in default. Each test pins one step of that chain.

func TestFullLimitEnvOverridesJSONFile(t *testing.T) {
	// The repo config sets graph_service.full_limit=500; env must win.
	t.Setenv("GRAPH_FULL_LIMIT", "777")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, 777, cfg.FullLimit)
}

func TestFullLimitFromJSONWhenNoEnv(t *testing.T) {
	if _, set := os.LookupEnv("GRAPH_FULL_LIMIT"); set {
		t.Skip("GRAPH_FULL_LIMIT set in the environment")
	}
	// loadJSONConfig resolves the repo file via runtime.Caller; if that fails
	// the built-in default is 500 too, so assert against the JSON value.
	jsonCfg := loadJSONConfig()
	require.NotNil(t, jsonCfg, "knowledge-graph.config.json must load in tests")
	require.Equal(t, 500, jsonCfg.GraphService.FullLimit, "repo config must pin full_limit")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, jsonCfg.GraphService.FullLimit, cfg.FullLimit)
}

func TestLimitHelperPrecedence(t *testing.T) {
	t.Setenv("CONFIG_AUDIT_TEST_LIMIT", "42")

	// env > JSON getter > built-in default
	got := getIntEnv("CONFIG_AUDIT_TEST_LIMIT", getJSONInt(&JSONConfig{}, func(j *JSONConfig) int { return 7 }, 3))
	assert.Equal(t, 42, got)

	// no env → JSON value; nil JSON → default
	os.Unsetenv("CONFIG_AUDIT_TEST_LIMIT")
	jsonCfg := &JSONConfig{}
	jsonCfg.GraphService.FullLimit = 7
	assert.Equal(t, 7, getIntEnv("CONFIG_AUDIT_TEST_LIMIT", getJSONInt(jsonCfg, func(j *JSONConfig) int { return j.GraphService.FullLimit }, 3)))
	assert.Equal(t, 3, getIntEnv("CONFIG_AUDIT_TEST_LIMIT", getJSONInt(nil, func(j *JSONConfig) int { return j.GraphService.FullLimit }, 3)))
}

func TestClusteringDefaultsComeFromEngineAndRepoJSON(t *testing.T) {
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, engine.DefaultClusteringParams(), cfg.Clustering)

	jsonCfg := loadJSONConfig()
	require.NotNil(t, jsonCfg, "knowledge-graph.config.json must load in tests")
	require.NotNil(t, jsonCfg.GraphService.Clustering.Alpha, "repo config must pin clustering.alpha")
	assert.InDelta(t, engine.DefaultClusteringParams().Alpha, *jsonCfg.GraphService.Clustering.Alpha, 1e-9)
}

func TestRecomputeBudgetPinnedAndParsed(t *testing.T) {
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, 2*time.Second, cfg.ClusteringRecomputeBudget,
		"the criterion-9 budget is pinned from the 1000-note measurement (~180ms per recompute, x10 headroom)")

	assert.Equal(t, 0*time.Second, loadRecomputeBudget(nil), "missing config disables the guard")
	zero := 0.0
	jsonCfg := &JSONConfig{}
	jsonCfg.GraphService.Clustering.RecomputeBudgetSeconds = &zero
	assert.Equal(t, 0*time.Second, loadRecomputeBudget(jsonCfg), "non-positive values disable the guard")
	half := 0.5
	jsonCfg.GraphService.Clustering.RecomputeBudgetSeconds = &half
	assert.Equal(t, 500*time.Millisecond, loadRecomputeBudget(jsonCfg), "fractional seconds are valid calibration")
}

func TestLoadClusteringParamsPartialJSONKeepsDefaultsAndHonorsZero(t *testing.T) {
	alpha := 0.0
	neighbors := 0
	jsonCfg := &JSONConfig{}
	jsonCfg.GraphService.Clustering.Alpha = &alpha
	jsonCfg.GraphService.Clustering.SemanticNeighbors = &neighbors

	params := loadClusteringParams(jsonCfg)

	assert.Equal(t, 0.0, params.Alpha, "explicit zero is a calibration value, not a missing key")
	assert.Equal(t, 0, params.SemanticNeighbors)
	assert.Equal(t, engine.DefaultClusteringParams().Beta, params.Beta, "missing keys keep engine defaults")
	assert.Equal(t, engine.DefaultClusteringParams().LinkTypeBase, params.LinkTypeBase)
}

func TestLoadClusteringParamsFixedTypeAndOriginValues(t *testing.T) {
	dependency := 0.91
	gamma := 0.17
	jsonCfg := &JSONConfig{}
	jsonCfg.GraphService.Clustering.LinkTypeBase.Dependency = &dependency
	jsonCfg.GraphService.Clustering.SourceTypeOrigin.Gamma = &gamma

	params := loadClusteringParams(jsonCfg)

	assert.Equal(t, dependency, params.LinkTypeBase["dependency"])
	assert.Equal(t, gamma, params.SourceTypeOrigin["gamma"])
	assert.Equal(t, engine.DefaultClusteringParams().LinkTypeBase["related"], params.LinkTypeBase["related"])
	assert.Equal(t, engine.DefaultClusteringParams().SourceTypeOrigin["user"], params.SourceTypeOrigin["user"])
}
