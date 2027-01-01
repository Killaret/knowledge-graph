package cache

import (
	"context"
	"testing"

	"knowledge-graph-graph-service/internal/engine"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewRedisCache tests the constructor
func TestNewRedisCache(t *testing.T) {
	// Test that nil client is handled gracefully
	var client *redis.Client
	cache := NewRedisCache(client)
	assert.NotNil(t, cache)
}

// TestCacheKey tests the key generation
func TestCacheKey(t *testing.T) {
	var client *redis.Client
	cache := NewRedisCache(client)

	// Test basic key generation
	key := cache.cacheKey("note", "123", "depth-2")
	assert.Equal(t, "graph-service:note:123:depth-2", key)

	// Test single part
	key = cache.cacheKey("full")
	assert.Equal(t, "graph-service:full", key)

	// Test multiple parts
	key = cache.cacheKey("delta", "user1", "hash123")
	assert.Equal(t, "graph-service:delta:user1:hash123", key)
}

// InvalidateScopeLayouts drops the served full-layout pointer and cached
// deltas of exactly one scope, while snapshots (the delta baselines clients
// hold) and other scopes survive.
func TestInvalidateScopeLayouts(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	c := NewRedisCache(client)
	ctx := context.Background()

	require.NoError(t, c.SaveFullLayout(ctx, "user-1", &engine.LayoutResponse{}, "hash-a"))
	require.NoError(t, c.SaveDelta(ctx, "user-1", "hash-a", &engine.DeltaResponse{}))
	require.NoError(t, c.SaveSnapshot(ctx, "user-1", "hash-a", "3d", &engine.LayoutResponse{}))
	require.NoError(t, c.SaveFullLayout(ctx, "public", &engine.LayoutResponse{}, "hash-p"))

	require.NoError(t, c.InvalidateScopeLayouts(ctx, "user-1"))

	full, _, err := c.LoadFullLayout(ctx, "user-1")
	assert.Nil(t, full, "the full-layout pointer of the scope is dropped")
	assert.ErrorIs(t, err, redis.Nil, "a miss surfaces as redis.Nil — callers gate on err == nil")
	delta, err := c.LoadDelta(ctx, "user-1", "hash-a")
	assert.Nil(t, delta, "cached deltas of the scope are dropped")
	assert.ErrorIs(t, err, redis.Nil)
	snap, err := c.LoadSnapshot(ctx, "user-1", "hash-a")
	require.NoError(t, err)
	assert.NotNil(t, snap, "snapshots survive — clients holding the version still get real deltas")
	publicFull, _, err := c.LoadFullLayout(ctx, "public")
	require.NoError(t, err)
	assert.NotNil(t, publicFull, "other scopes are untouched")
}
