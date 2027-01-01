package subscriber

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/clustering"
	"knowledge-graph-graph-service/internal/config"
	"knowledge-graph-graph-service/internal/db"
	"knowledge-graph-graph-service/internal/engine"
)

type mockPostgresClient struct{}

func (m *mockPostgresClient) GetNotes(ctx context.Context, filter db.NotesFilter) ([]*db.Note, []*db.Link, error) {
	return []*db.Note{
			{ID: "note-1", Title: "Note 1"},
			{ID: "note-2", Title: "Note 2"},
		}, []*db.Link{
			{Source: "note-1", Target: "note-2", LinkType: "related", Weight: 0.5},
		}, nil
}

func (m *mockPostgresClient) GetEmbeddings(ctx context.Context, noteIDs []string) (map[string][]float32, error) {
	return make(map[string][]float32), nil
}

func (m *mockPostgresClient) GetEmbeddingStates(ctx context.Context, noteIDs []string) ([]db.EmbeddingState, error) {
	return []db.EmbeddingState{}, nil
}

func (m *mockPostgresClient) GetNoteNeighbors(ctx context.Context, filter db.NotesFilter, noteID string, depth int) ([]*db.Neighbor, error) {
	return nil, nil
}

func (m *mockPostgresClient) GetShortestPath(ctx context.Context, filter db.NotesFilter, fromID, toID string) ([]string, int, float64, error) {
	return nil, 0, 0, nil
}

func (m *mockPostgresClient) GetRecommendationCandidates(ctx context.Context, filter db.NotesFilter, noteID string, depth, limit int) ([]*db.RecommendationCandidate, error) {
	return nil, nil
}

func (m *mockPostgresClient) RefreshClosureView(ctx context.Context) error {
	return nil
}

func (m *mockPostgresClient) GetNoteOwnerIDs(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (m *mockPostgresClient) GetNoteKeywords(ctx context.Context, noteIDs []string) ([]db.NoteKeyword, error) {
	return []db.NoteKeyword{}, nil
}

func (m *mockPostgresClient) GetClusterNames(ctx context.Context, scope string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (m *mockPostgresClient) SetClusterName(ctx context.Context, scope, clusterID, name string) error {
	return nil
}

// countingPostgresClient records closure refreshes for debounce tests.
type countingPostgresClient struct {
	mockPostgresClient
	mu        sync.Mutex
	refreshes int
}

func (m *countingPostgresClient) RefreshClosureView(ctx context.Context) error {
	m.mu.Lock()
	m.refreshes++
	m.mu.Unlock()
	return nil
}

func (m *countingPostgresClient) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refreshes
}

// LINKS-1 rework: REFRESH on a dense graph takes seconds to minutes, so link
// events must coalesce into one debounced refresh instead of blocking the
// subscriber once per event. A synchronous implementation fails this test:
// ten events would land ten refreshes, not one.
func TestLinkEvents_DebounceClosureRefresh(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &countingPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)

	subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)
	subscriber.closureDebounce = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go subscriber.closureRefreshLoop(ctx)

	payloadBytes, err := json.Marshal(LinkEventPayload{
		SourceNoteID: "note-1",
		TargetNoteID: "note-2",
		UserID:       "user-1",
	})
	require.NoError(t, err)

	for i := 0; i < 10; i++ {
		event := Event{
			EventID: "evt-burst",
			Event:   "LinkCreated",
			Payload: payloadBytes,
		}
		require.NoError(t, subscriber.processEvent(ctx, event))
	}

	// The whole burst must collapse into a single refresh after quiet.
	assert.Eventually(t, func() bool {
		return postgres.count() == 1
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, postgres.count(), "ten LinkCreated events must debounce to one refresh")

	// A later event after the quiet window schedules a second refresh.
	require.NoError(t, subscriber.processEvent(ctx, Event{
		EventID: "evt-later",
		Event:   "LinkCreated",
		Payload: payloadBytes,
	}))
	assert.Eventually(t, func() bool {
		return postgres.count() == 2
	}, 2*time.Second, 10*time.Millisecond)
}

// recalcCountingPostgresClient counts canonical graph loads: each debounced
// recalculation pass loads one scope, so the counter measures passes×scopes.
type recalcCountingPostgresClient struct {
	mockPostgresClient
	mu    sync.Mutex
	loads int
}

func (m *recalcCountingPostgresClient) GetNotes(ctx context.Context, filter db.NotesFilter) ([]*db.Note, []*db.Link, error) {
	m.mu.Lock()
	m.loads++
	m.mu.Unlock()
	return m.mockPostgresClient.GetNotes(ctx, filter)
}

func (m *recalcCountingPostgresClient) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loads
}

// P11-4: partitions recalculate themselves off graph events, debounced — the
// spec's «пачка правок даёт один пересчёт». Ten note events in one burst must
// produce one pass over the affected scopes (the event's user plus public),
// not ten.
func TestNoteEvents_DebounceClusteringRecalc(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &recalcCountingPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)
	svc := clustering.NewService(postgres, cacheClient, engine.DefaultClusteringParams(), 100, 0)

	subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)
	subscriber.clusteringSvc = svc
	subscriber.clusteringDebounce = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go subscriber.clusteringRecalcLoop(ctx)

	payloadBytes, err := json.Marshal(NoteEventPayload{NoteID: "note-1", UserID: "user-1"})
	require.NoError(t, err)

	for i := 0; i < 10; i++ {
		require.NoError(t, subscriber.processEvent(ctx, Event{
			EventID: "evt-note-burst",
			Event:   "NoteCreated",
			Payload: payloadBytes,
		}))
	}

	assert.Eventually(t, func() bool {
		return postgres.count() == 2
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 2, postgres.count(), "one burst = one pass over user-1 and public, not ten passes")

	state, err := cacheClient.LoadClusteringState(ctx, "user-1")
	require.NoError(t, err)
	assert.NotNil(t, state, "debounced recalculation must persist the user-scope partition")
	publicState, err := cacheClient.LoadClusteringState(ctx, "public")
	require.NoError(t, err)
	assert.NotNil(t, publicState, "publish/unpublish crosses the public boundary without its own event")
	skipAuthState, err := cacheClient.LoadClusteringState(ctx, "skip-auth")
	require.NoError(t, err)
	assert.Nil(t, skipAuthState, "skip-auth is a test-mode scope and must not exist outside SKIP_AUTH")

	// A later event after the quiet window schedules a second pass.
	require.NoError(t, subscriber.processEvent(ctx, Event{
		EventID: "evt-note-later",
		Event:   "NoteUpdated",
		Payload: payloadBytes,
	}))
	assert.Eventually(t, func() bool {
		return postgres.count() == 4
	}, 2*time.Second, 10*time.Millisecond)
}

// A subscriber built for invalidation-only unit tests has no clustering
// service; recalculation requests must be a no-op instead of panicking.
func TestNoteEvents_NilClusteringServiceDoesNotPanic(t *testing.T) {
	subscriber := NewRedisSubscriber(nil, &mockPostgresClient{}, nil, "test-channel", 100)
	require.NotPanics(t, func() {
		subscriber.requestClusteringRecalc("user-1")
	})
}

func TestEventParsing(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		wantErr bool
		event   string
	}{
		{
			name: "valid note created event",
			payload: `{
				"event_id": "evt-123",
				"event": "NoteCreated",
				"payload": {"note_id": "note-1", "user_id": "user-1"}
			}`,
			wantErr: false,
			event:   "NoteCreated",
		},
		{
			name: "valid note updated event",
			payload: `{
				"event_id": "evt-124",
				"event": "NoteUpdated",
				"payload": {"note_id": "note-2", "user_id": "user-1"}
			}`,
			wantErr: false,
			event:   "NoteUpdated",
		},
		{
			name: "valid link created event",
			payload: `{
				"event_id": "evt-125",
				"event": "LinkCreated",
				"payload": {"source_note_id": "note-1", "target_note_id": "note-2", "user_id": "user-1"}
			}`,
			wantErr: false,
			event:   "LinkCreated",
		},
		{
			name:    "invalid JSON",
			payload: `{invalid}`,
			wantErr: true,
		},
		{
			name: "missing event field",
			payload: `{
				"event_id": "evt-126",
				"payload": {}
			}`,
			wantErr: false,
			event:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var event Event
			err := json.Unmarshal([]byte(tt.payload), &event)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.event, event.Event)
			}
		})
	}
}

func TestEventAcknowledgment(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &mockPostgresClient{}
	cache := cache.NewRedisCache(redisClient)

	subscriber := NewRedisSubscriber(redisClient, postgres, cache, "test-channel", 100)

	ctx := context.Background()

	// Simulate receiving an event
	eventPayload := `{
		"event_id": "evt-test-ack",
		"event": "NoteCreated",
		"payload": {"note_id": "note-1", "user_id": "user-1"}
	}`

	// Process the event
	subscriber.handleEvent(ctx, eventPayload)

	// Check that event is acknowledged
	eventKey := "event:evt-test-ack"
	result, err := redisClient.HGetAll(ctx, eventKey).Result()
	require.NoError(t, err)

	var updatedTracking EventTracking
	var data []byte
	if val, ok := result[""]; ok {
		data = []byte(val)
	} else if val, ok := result["data"]; ok {
		data = []byte(val)
	}

	if len(data) > 0 {
		err = json.Unmarshal(data, &updatedTracking)
		require.NoError(t, err)
		assert.True(t, updatedTracking.IsAcknowledged)
		assert.False(t, updatedTracking.TimestampProcessed.IsZero())
	}
}

// SYNC-1 rework: under SKIP_AUTH the test stack caches layouts under the
// literal "skip-auth" key while events carry the seeded user's id — user-keyed
// invalidation alone leaves the deleted note on the canvas until TTL.
// Mutation "skip the skipAuth branch" turns the first half red; "always
// invalidate" turns the second.
func TestSkipAuthCacheInvalidation(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &mockPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)

	ctx := context.Background()

	seed := func() (string, string) {
		fullKey := config.CacheKey("full", "skip-auth")
		deltaKey := config.CacheKey("delta", "skip-auth", "snap")
		require.NoError(t, redisClient.Set(ctx, fullKey, "{}", time.Minute).Err())
		require.NoError(t, redisClient.Set(ctx, deltaKey, "{}", time.Minute).Err())
		return fullKey, deltaKey
	}
	exists := func(key string) int64 {
		n, _ := redisClient.Exists(ctx, key).Result()
		return n
	}
	deletedPayload, err := json.Marshal(NoteEventPayload{
		NoteID: "note-1",
		UserID: "00000000-0000-0000-0000-000000000000",
	})
	require.NoError(t, err)
	event := Event{EventID: "evt-skip", Event: "NoteDeleted", Payload: deletedPayload}

	t.Run("skip-auth keys are dropped in test mode", func(t *testing.T) {
		fullKey, deltaKey := seed()
		subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)
		subscriber.skipAuth = true
		require.NoError(t, subscriber.processEvent(ctx, event))
		assert.Equal(t, int64(0), exists(fullKey), "skip-auth full cache must be invalidated")
		assert.Equal(t, int64(0), exists(deltaKey), "skip-auth delta cache must be invalidated")
	})

	t.Run("skip-auth keys stay when the flag is off", func(t *testing.T) {
		fullKey, deltaKey := seed()
		subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)
		require.NoError(t, subscriber.processEvent(ctx, event))
		assert.Equal(t, int64(1), exists(fullKey), "production mode must not touch the test key")
		assert.Equal(t, int64(1), exists(deltaKey))
	})
}

func TestCacheInvalidation(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &mockPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)

	ctx := context.Background()

	// Pre-populate cache with some data
	cacheKey := "graph-service:full:user-1"
	cacheData := `{"nodes": [{"id": "note-1"}], "links": []}`
	err := redisClient.Set(ctx, cacheKey, cacheData, 5*time.Minute).Err()
	require.NoError(t, err)

	// Verify cache exists
	exists, _ := redisClient.Exists(ctx, cacheKey).Result()
	assert.Equal(t, int64(1), exists)

	// Create subscriber and handle event
	subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)

	eventPayload := `{
		"event_id": "evt-test-invalidate",
		"event": "NoteCreated",
		"payload": {"note_id": "note-2", "user_id": "user-1"}
	}`

	subscriber.handleEvent(ctx, eventPayload)

	// Verify cache was invalidated
	exists, _ = redisClient.Exists(ctx, cacheKey).Result()
	assert.Equal(t, int64(0), exists, "Cache should be invalidated")
}

func TestNoteEventHandling(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &mockPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)

	subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)

	ctx := context.Background()

	tests := []struct {
		name    string
		payload interface{}
	}{
		{
			name: "NoteCreated",
			payload: NoteEventPayload{
				NoteID: "note-1",
				UserID: "user-1",
			},
		},
		{
			name: "NoteUpdated",
			payload: NoteEventPayload{
				NoteID: "note-2",
				UserID: "user-1",
			},
		},
		{
			name: "NoteDeleted",
			payload: NoteEventPayload{
				NoteID: "note-3",
				UserID: "user-1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payloadBytes, err := json.Marshal(tt.payload)
			require.NoError(t, err)
			event := Event{
				EventID: "evt-" + tt.name,
				Event:   tt.name,
				Payload: payloadBytes,
			}

			err = subscriber.processEvent(ctx, event)
			assert.NoError(t, err)
		})
	}
}

func TestLinkEventHandling(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer redisClient.Close()
	defer mr.Close()

	postgres := &mockPostgresClient{}
	cacheClient := cache.NewRedisCache(redisClient)

	subscriber := NewRedisSubscriber(redisClient, postgres, cacheClient, "test-channel", 100)

	ctx := context.Background()

	tests := []struct {
		name    string
		payload interface{}
	}{
		{
			name: "LinkCreated",
			payload: LinkEventPayload{
				SourceNoteID: "note-1",
				TargetNoteID: "note-2",
				UserID:       "user-1",
			},
		},
		{
			name: "LinkUpdated",
			payload: LinkEventPayload{
				SourceNoteID: "note-1",
				TargetNoteID: "note-2",
				UserID:       "user-1",
			},
		},
		{
			name: "LinkDeleted",
			payload: LinkEventPayload{
				SourceNoteID: "note-1",
				TargetNoteID: "note-2",
				UserID:       "user-1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payloadBytes, err := json.Marshal(tt.payload)
			require.NoError(t, err)
			event := Event{
				EventID: "evt-" + tt.name,
				Event:   tt.name,
				Payload: payloadBytes,
			}

			err = subscriber.processEvent(ctx, event)
			assert.NoError(t, err)
		})
	}
}
