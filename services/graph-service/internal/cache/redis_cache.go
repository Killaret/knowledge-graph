package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"knowledge-graph-graph-service/internal/config"
	"knowledge-graph-graph-service/internal/engine"

	"github.com/redis/go-redis/v9"
)

type RedisCache struct {
	client        *redis.Client
	noteLayoutTTL time.Duration
	fullLayoutTTL time.Duration
	deltaTTL      time.Duration
	snapshotTTL   time.Duration
}

func NewRedisCache(client *redis.Client) *RedisCache {
	return &RedisCache{client: client}
}

// NewRedisCacheWithConfig creates a cache with TTLs loaded from config.
func NewRedisCacheWithConfig(client *redis.Client, cfg *config.Config) *RedisCache {
	return &RedisCache{
		client:        client,
		noteLayoutTTL: cfg.NoteLayoutTTL,
		fullLayoutTTL: cfg.FullLayoutTTL,
		deltaTTL:      cfg.DeltaTTL,
		snapshotTTL:   cfg.SnapshotTTL,
	}
}

func (c *RedisCache) cacheKey(parts ...string) string {
	return fmt.Sprintf("graph-service:%s", strings.Join(parts, ":"))
}

func (c *RedisCache) LoadNoteLayout(ctx context.Context, userID, noteID string, depth int) (*engine.LayoutResponse, string, error) {
	key := c.cacheKey("note", userID, noteID, fmt.Sprintf("depth-%d", depth))
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, "", err
	}
	var stored struct {
		Layout *engine.LayoutResponse `json:"layout"`
		Hash   string                 `json:"hash"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, "", err
	}
	return stored.Layout, stored.Hash, nil
}

func (c *RedisCache) SaveNoteLayout(ctx context.Context, userID, noteID string, depth int, layout *engine.LayoutResponse, hash string) error {
	key := c.cacheKey("note", userID, noteID, fmt.Sprintf("depth-%d", depth))
	payload, err := json.Marshal(map[string]interface{}{
		"layout": layout,
		"hash":   hash,
	})
	if err != nil {
		return err
	}
	ttl := c.noteLayoutTTL
	if ttl == 0 {
		ttl = 5 * time.Minute
	}
	return c.client.Set(ctx, key, payload, ttl).Err()
}

func (c *RedisCache) loadFullLayout(ctx context.Context, cacheKind, userID string) (*engine.LayoutResponse, string, error) {
	key := c.cacheKey(cacheKind, userID)
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, "", err
	}
	var stored struct {
		Layout *engine.LayoutResponse `json:"layout"`
		Hash   string                 `json:"hash"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, "", err
	}
	return stored.Layout, stored.Hash, nil
}

func (c *RedisCache) LoadFullLayout(ctx context.Context, userID string) (*engine.LayoutResponse, string, error) {
	return c.loadFullLayout(ctx, "full", userID)
}

// gRPC layout responses do not carry the HTTP clustering contract. Their cache
// entries are therefore a separate namespace: a warmup or delta on one protocol
// must never poison the other's served data shape.
func (c *RedisCache) LoadFullLayoutGRPC(ctx context.Context, userID string) (*engine.LayoutResponse, string, error) {
	return c.loadFullLayout(ctx, "grpc-full", userID)
}

func (c *RedisCache) saveFullLayout(ctx context.Context, cacheKind, userID string, layout *engine.LayoutResponse, hash string) error {
	key := c.cacheKey(cacheKind, userID)
	payload, err := json.Marshal(map[string]interface{}{
		"layout": layout,
		"hash":   hash,
	})
	if err != nil {
		return err
	}
	ttl := c.fullLayoutTTL
	if ttl == 0 {
		ttl = 5 * time.Minute
	}
	return c.client.Set(ctx, key, payload, ttl).Err()
}

func (c *RedisCache) SaveFullLayout(ctx context.Context, userID string, layout *engine.LayoutResponse, hash string) error {
	return c.saveFullLayout(ctx, "full", userID, layout, hash)
}

func (c *RedisCache) SaveFullLayoutGRPC(ctx context.Context, userID string, layout *engine.LayoutResponse, hash string) error {
	return c.saveFullLayout(ctx, "grpc-full", userID, layout, hash)
}

func (c *RedisCache) loadDelta(ctx context.Context, cacheKind, userID, lastHash string) (*engine.DeltaResponse, error) {
	key := c.cacheKey(cacheKind, userID, lastHash)
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, err
	}
	var delta engine.DeltaResponse
	if err := json.Unmarshal(raw, &delta); err != nil {
		return nil, err
	}
	return &delta, nil
}

func (c *RedisCache) LoadDelta(ctx context.Context, userID, lastHash string) (*engine.DeltaResponse, error) {
	return c.loadDelta(ctx, "delta", userID, lastHash)
}

func (c *RedisCache) LoadDeltaGRPC(ctx context.Context, userID, lastHash string) (*engine.DeltaResponse, error) {
	return c.loadDelta(ctx, "grpc-delta", userID, lastHash)
}

func (c *RedisCache) saveDelta(ctx context.Context, cacheKind, userID, lastHash string, delta *engine.DeltaResponse) error {
	key := c.cacheKey(cacheKind, userID, lastHash)
	payload, err := json.Marshal(delta)
	if err != nil {
		return err
	}
	ttl := c.deltaTTL
	if ttl == 0 {
		ttl = 1 * time.Minute
	}
	return c.client.Set(ctx, key, payload, ttl).Err()
}

func (c *RedisCache) SaveDelta(ctx context.Context, userID, lastHash string, delta *engine.DeltaResponse) error {
	return c.saveDelta(ctx, "delta", userID, lastHash, delta)
}

func (c *RedisCache) SaveDeltaGRPC(ctx context.Context, userID, lastHash string, delta *engine.DeltaResponse) error {
	return c.saveDelta(ctx, "grpc-delta", userID, lastHash, delta)
}

// Snapshot is an immutable served-layout record keyed by the data hash the
// client holds. Snapshots survive event-based cache invalidation: only the
// "full" current pointer is cleared, so a delta can always be computed against
// the version the client actually has — or answered with resync once the
// snapshot expires.
type Snapshot struct {
	Layout     *engine.LayoutResponse `json:"layout"`
	LayoutKind string                 `json:"layout_kind"`
}

func (c *RedisCache) snapshotKey(cacheKind, userID, hash string) string {
	return c.cacheKey(cacheKind, userID, hash)
}

// LoadSnapshot returns the layout previously served under hash, or nil when no
// snapshot exists (expired or never stored). A nil snapshot means the caller
// must answer resync — never fall back to the current full cache.
func (c *RedisCache) loadSnapshot(ctx context.Context, cacheKind, userID, hash string) (*Snapshot, error) {
	raw, err := c.client.Get(ctx, c.snapshotKey(cacheKind, userID, hash)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (c *RedisCache) LoadSnapshot(ctx context.Context, userID, hash string) (*Snapshot, error) {
	return c.loadSnapshot(ctx, "snapshot", userID, hash)
}

func (c *RedisCache) LoadSnapshotGRPC(ctx context.Context, userID, hash string) (*Snapshot, error) {
	return c.loadSnapshot(ctx, "grpc-snapshot", userID, hash)
}

func (c *RedisCache) saveSnapshot(ctx context.Context, cacheKind, userID, hash, layoutKind string, layout *engine.LayoutResponse) error {
	payload, err := json.Marshal(Snapshot{Layout: layout, LayoutKind: layoutKind})
	if err != nil {
		return err
	}
	ttl := c.snapshotTTL
	if ttl == 0 {
		// Several poll intervals by default; clients holding this hash keep
		// getting real deltas instead of a silent "everything added".
		ttl = 15 * time.Minute
	}
	return c.client.Set(ctx, c.snapshotKey(cacheKind, userID, hash), payload, ttl).Err()
}

func (c *RedisCache) SaveSnapshot(ctx context.Context, userID, hash, layoutKind string, layout *engine.LayoutResponse) error {
	return c.saveSnapshot(ctx, "snapshot", userID, hash, layoutKind, layout)
}

func (c *RedisCache) SaveSnapshotGRPC(ctx context.Context, userID, hash, layoutKind string, layout *engine.LayoutResponse) error {
	return c.saveSnapshot(ctx, "grpc-snapshot", userID, hash, layoutKind, layout)
}

// ClusteringStateRecord is the durable previous-partition state used for ID
// inheritance. Unlike result entries it is not a disposable layout cache:
// expiry or invalidation would silently rename every cluster after the next
// recalculation, so the record is stored without a TTL and survives
// InvalidateAll together with snapshots.
type ClusteringStateRecord struct {
	InputHash   string                      `json:"input_hash"`
	Clusters    []*engine.ClusterMembership `json:"clusters"`
	Subclusters []*engine.ClusterMembership `json:"subclusters"`
}

func (c *RedisCache) clusteringResultKey(scope, inputHash string) string {
	return c.cacheKey("clustering", "result", scope, inputHash)
}

func (c *RedisCache) clusteringStateKey(scope string) string {
	return c.cacheKey("clustering", "state", scope)
}

func (c *RedisCache) LoadClusteringResult(ctx context.Context, scope, inputHash string) (*engine.ClusteringResult, error) {
	raw, err := c.client.Get(ctx, c.clusteringResultKey(scope, inputHash)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result engine.ClusteringResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *RedisCache) SaveClusteringResult(ctx context.Context, scope, inputHash string, result *engine.ClusteringResult) error {
	payload, err := json.Marshal(result)
	if err != nil {
		return err
	}
	ttl := c.snapshotTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	return c.client.Set(ctx, c.clusteringResultKey(scope, inputHash), payload, ttl).Err()
}

func (c *RedisCache) LoadClusteringState(ctx context.Context, scope string) (*ClusteringStateRecord, error) {
	raw, err := c.client.Get(ctx, c.clusteringStateKey(scope)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state ClusteringStateRecord
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	return &state, nil
}

func (c *RedisCache) SaveClusteringState(ctx context.Context, scope string, state *ClusteringStateRecord) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	// Zero expiration is intentional: this is previous product state, not a
	// layout cache entry. Redis persistence/restart handling is a deployment
	// concern; deleting the key here would defeat stable-ID inheritance.
	return c.client.Set(ctx, c.clusteringStateKey(scope), payload, 0).Err()
}

// InvalidateAll clears every cache key except snapshots — historical
// snapshots are the baseline client deltas are computed against and must
// outlive cache clears until their own TTL expires.
func (c *RedisCache) InvalidateAll(ctx context.Context) error {
	pattern := c.cacheKey("*")
	snapshotPrefix := c.cacheKey("snapshot") + ":"
	clusteringStatePrefix := c.cacheKey("clustering", "state") + ":"
	iter := c.client.Scan(ctx, 0, pattern, 100).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()
		if strings.HasPrefix(key, snapshotPrefix) || strings.HasPrefix(key, clusteringStatePrefix) {
			continue
		}
		if err := c.client.Del(ctx, key).Err(); err != nil {
			return err
		}
	}
	return iter.Err()
}

// InvalidateScopeLayouts drops the served full-layout pointer and every
// cached delta of one visibility scope. Snapshot records deliberately stay:
// a client holding an older version must still get a real delta against the
// rebuilt layout instead of a silent resync. The subscriber uses this on
// graph events; the manual clustering-recalc command uses it after a forced
// recomputation so clients actually receive the fresh partition.
func (c *RedisCache) InvalidateScopeLayouts(ctx context.Context, scope string) error {
	for _, fullKind := range []string{"full", "grpc-full"} {
		if err := c.client.Del(ctx, c.cacheKey(fullKind, scope)).Err(); err != nil {
			return err
		}
	}
	for _, deltaKind := range []string{"delta", "grpc-delta"} {
		pattern := c.cacheKey(deltaKind, scope, "*")
		iter := c.client.Scan(ctx, 0, pattern, 100).Iterator()
		for iter.Next(ctx) {
			if err := c.client.Del(ctx, iter.Val()).Err(); err != nil {
				return err
			}
		}
		if err := iter.Err(); err != nil {
			return err
		}
	}
	return nil
}
