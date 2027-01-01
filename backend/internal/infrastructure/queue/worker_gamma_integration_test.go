//go:build integration
// +build integration

package queue

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pgvector/pgvector-go"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"knowledge-graph/internal/application/recommendation"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/infrastructure/db/postgres"
	infevents "knowledge-graph/internal/infrastructure/events"
	"knowledge-graph/internal/infrastructure/nlp"
	"knowledge-graph/internal/infrastructure/outbox"
	"knowledge-graph/internal/testutil"
)

// identicalVec builds a 384-dim vector; identical vectors give cosine 1.0.
func identicalVec(v float32) []float32 {
	vec := make([]float32, 384)
	for i := range vec {
		vec[i] = v
	}
	return vec
}

// LINKS-1 integration: a compute-embedding task stores the embedding, then
// creates at most two gamma links and publishes one LinkCreated per link.
func TestWorker_ComputeEmbeddingCreatesGammaLinks(t *testing.T) {
	database, cleanup := testutil.SetupTestVectorDB(t)
	defer cleanup()

	database.Exec("CREATE EXTENSION IF NOT EXISTS vector")
	if err := database.AutoMigrate(&postgres.UserModel{}, &postgres.NoteModel{}, &postgres.NoteEmbeddingModel{}, &postgres.LinkModel{}, &postgres.LinkSuppressionModel{}, &outbox.Model{}); err != nil {
		t.Fatalf("failed to migrate models: %v", err)
	}

	ctx := context.Background()
	noteRepo := outbox.NewNoteRepository(postgres.NewNoteRepository(database, nil), database)
	embeddingRepo := postgres.NewEmbeddingRepository(database, "test-model")
	linkRepo := outbox.NewLinkRepository(postgres.NewLinkRepository(database), database)

	saveNote := func(title string) *note.Note {
		tv, _ := note.NewTitle(title)
		cv, _ := note.NewContent("body of " + title)
		md, _ := note.NewMetadata(nil)
		n := note.NewNote(tv, cv, note.MustType("star"), md)
		require.NoError(t, noteRepo.Save(ctx, n))
		return n
	}

	source := saveNote("source")
	targets := []*note.Note{saveNote("t1"), saveNote("t2"), saveNote("t3")}

	// Targets already have embeddings identical to what the NLP stub returns.
	vec := pgvector.NewVector(identicalVec(0.1))
	for _, tn := range targets {
		require.NoError(t, embeddingRepo.Upsert(ctx, tn.ID(), vec))
	}

	nlpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/embed", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"embedding": identicalVec(0.1)})
	}))
	defer nlpServer.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	publisher := infevents.NewPublisher(rdb, "graph:events")

	sub := rdb.Subscribe(ctx, "graph:events")
	defer sub.Close()
	for {
		msg, err := sub.ReceiveTimeout(ctx, time.Second)
		if err != nil {
			t.Fatal("subscription not confirmed")
		}
		if _, ok := msg.(*redis.Subscription); ok {
			break
		}
	}

	nlpClient := nlp.NewNLPClient(nlpServer.URL, nil, time.Hour, "")
	gammaGen := recommendation.NewGammaLinkGenerator(embeddingRepo, linkRepo, 2, 0.6)
	w := NewWorker(noteRepo, nil, embeddingRepo, nlpClient, nil, nil, gammaGen, nil, 0, nil, false, "")

	payload, err := json.Marshal(ComputeEmbeddingTaskPayload{NoteID: source.ID().String()})
	require.NoError(t, err)
	task := asynq.NewTask(TypeComputeEmbedding, payload)

	require.NoError(t, w.HandleComputeEmbedding(ctx, task))

	// SYNC-1 A2: LinkCreated rows sit in graph_outbox; the relayer delivers
	// them to the channel. Flush now — the worker process does this on a
	// ticker.
	relayer := outbox.NewRelayer(database, publisher, 0, 50)
	if _, err := relayer.Flush(ctx); err != nil {
		t.Fatalf("outbox flush failed: %v", err)
	}

	// At most two gamma links, all on pairs with the source, all
	// source_type='gamma'. Persisted direction is canonical (smaller UUID ->
	// larger UUID), so the embedding source can sit on either endpoint.
	links, err := linkRepo.FindBySourceType(ctx, "gamma")
	require.NoError(t, err)
	require.LessOrEqual(t, len(links), 2)
	require.NotEmpty(t, links)
	for _, l := range links {
		assert.True(t, l.SourceNoteID() == source.ID() || l.TargetNoteID() == source.ID())
		assert.Equal(t, "gamma", l.SourceType().String())
	}

	// One LinkCreated event per created link; NoteCreated events from the
	// fixture's own saves ride the same channel — skip them.
	gotLinks := 0
	for i := 0; i < 20 && gotLinks < len(links); i++ {
		msg, err := sub.ReceiveTimeout(ctx, 2*time.Second)
		require.NoError(t, err, "expected LinkCreated event %d", gotLinks)
		pubMsg, ok := msg.(*redis.Message)
		require.True(t, ok)

		var ev infevents.Event
		require.NoError(t, json.Unmarshal([]byte(pubMsg.Payload), &ev))
		if ev.Event != "LinkCreated" {
			continue
		}
		gotLinks++

		var lp infevents.LinkEventPayload
		require.NoError(t, json.Unmarshal(ev.Payload, &lp))
		assert.True(t, lp.SourceNoteID == source.ID().String() || lp.TargetNoteID == source.ID().String())
	}
	require.Equal(t, len(links), gotLinks)
}

// ---------- AUTHWALL-1: content-unavailable exclusion ----------

// markUnavailable applies the status exactly the way the 1.0 marking tool
// does — direct SQL, no domain write path by design.
func markUnavailable(t *testing.T, database *gorm.DB, ids ...uuid.UUID) {
	t.Helper()
	markContentStatus(t, database, "unavailable", ids...)
}

func markContentStatus(t *testing.T, database *gorm.DB, status string, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		require.NoError(t, database.Exec(
			"UPDATE notes SET content_status = ? WHERE id = ?", status, id).Error)
	}
}

// Acceptance fixture: a note carrying either excluded status gets no new gamma links —
// even with a stale embedding row left over from before the marking, the
// hardest case. Content notes keep linking: the counterweight proving the
// fixture exercises a live path. Every identical vector here has cosine 1.0
// with every other, so without the status filter the stub×stub pair would be
// the strongest candidate in the corpus — that is the mutation the spec
// demands stay red.
func TestWorker_ExcludedContentStatusesExcludedFromGamma(t *testing.T) {
	database, cleanup := testutil.SetupTestVectorDB(t)
	defer cleanup()

	database.Exec("CREATE EXTENSION IF NOT EXISTS vector")
	if err := database.AutoMigrate(&postgres.UserModel{}, &postgres.NoteModel{}, &postgres.NoteEmbeddingModel{}, &postgres.LinkModel{}, &postgres.LinkSuppressionModel{}, &outbox.Model{}); err != nil {
		t.Fatalf("failed to migrate models: %v", err)
	}

	ctx := context.Background()
	noteRepo := postgres.NewNoteRepository(database, nil)
	embeddingRepo := postgres.NewEmbeddingRepository(database, "test-model")
	linkRepo := postgres.NewLinkRepository(database)

	saveNote := func(title string) *note.Note {
		tv, _ := note.NewTitle(title)
		cv, _ := note.NewContent("body of " + title)
		md, _ := note.NewMetadata(nil)
		n := note.NewNote(tv, cv, note.MustType("star"), md)
		require.NoError(t, noteRepo.Save(ctx, n))
		return n
	}

	stub1 := saveNote("stub one")
	stub2 := saveNote("stub two")
	stubFresh := saveNote("stub fresh")
	review1 := saveNote("review one")
	review2 := saveNote("review two")
	reviewFresh := saveNote("review fresh")
	content1 := saveNote("content one")
	content2 := saveNote("content two")
	contentFresh := saveNote("content fresh")

	// Pre-marking legacy state: the older notes carry embedding rows, all
	// identical — cosine 1.0 across the board. The two "fresh" notes never
	// got embedded: they exercise the recompute scan, where the flagged one
	// must stay invisible while the content one is picked up — the pair of
	// assertions that keeps the missing-model predicate honest.
	vec := pgvector.NewVector(identicalVec(0.1))
	for _, n := range []*note.Note{stub1, stub2, review1, review2, content1, content2} {
		require.NoError(t, embeddingRepo.Upsert(ctx, n.ID(), vec))
	}
	markUnavailable(t, database, stub1.ID(), stub2.ID(), stubFresh.ID())
	markContentStatus(t, database, "needs_review", review1.ID(), review2.ID(), reviewFresh.ID())

	// The regeneration corpus excludes the flagged notes…
	corpus, err := embeddingRepo.FindNoteIDsWithModel(ctx)
	require.NoError(t, err)
	assert.NotContains(t, corpus, stub1.ID())
	assert.NotContains(t, corpus, stub2.ID())
	assert.NotContains(t, corpus, review1.ID())
	assert.NotContains(t, corpus, review2.ID())
	assert.Contains(t, corpus, content1.ID())
	assert.Contains(t, corpus, content2.ID())

	// …and full regeneration over that corpus links nothing touching them —
	// not even as the neighbour side, which the corpus constraint alone
	// would not cover.
	gammaGen := recommendation.NewGammaLinkGenerator(embeddingRepo, linkRepo, 6, 0.5)
	planned, err := gammaGen.GenerateForNotes(ctx, corpus)
	require.NoError(t, err)
	for source, links := range planned {
		for _, l := range links {
			for _, flaggedID := range []uuid.UUID{stub1.ID(), stub2.ID(), review1.ID(), review2.ID()} {
				assert.NotEqual(t, flaggedID, l.SourceNoteID())
				assert.NotEqual(t, flaggedID, l.TargetNoteID())
			}
			_ = source
		}
	}

	// Counterweight: the content×content pair MUST be planned — a fixture
	// where nothing links at all proves nothing about the filter.
	foundContentPair := false
	for _, links := range planned {
		for _, l := range links {
			pair := [2]uuid.UUID{l.SourceNoteID(), l.TargetNoteID()}
			if (pair[0] == content1.ID() && pair[1] == content2.ID()) ||
				(pair[0] == content2.ID() && pair[1] == content1.ID()) {
				foundContentPair = true
			}
		}
	}
	assert.True(t, foundContentPair, "content pair must survive — meaningful links are the counterweight")

	// The recompute scan never re-enqueues the flagged notes either —
	// otherwise the worker would purge forever.
	missing, err := embeddingRepo.FindNoteIDsMissingModel(ctx)
	require.NoError(t, err)
	assert.NotContains(t, missing, stub1.ID())
	assert.NotContains(t, missing, stub2.ID())
	assert.NotContains(t, missing, review1.ID())
	assert.NotContains(t, missing, review2.ID())
	assert.NotContains(t, missing, stubFresh.ID(), "unembedded unavailable note must stay invisible to recompute")
	assert.NotContains(t, missing, reviewFresh.ID(), "unembedded needs-review note must stay invisible to recompute")
	assert.Contains(t, missing, contentFresh.ID(), "unembedded content note MUST be picked up — the counterweight")
}

// Acceptance fixture on the worker path: a compute-embedding task for either
// flagged status purges the stale embedding and never calls the NLP service —
// so no gamma generation can follow.
func TestWorker_ComputeEmbeddingSkipsExcludedContentStatuses(t *testing.T) {
	database, cleanup := testutil.SetupTestVectorDB(t)
	defer cleanup()

	database.Exec("CREATE EXTENSION IF NOT EXISTS vector")
	if err := database.AutoMigrate(&postgres.UserModel{}, &postgres.NoteModel{}, &postgres.NoteEmbeddingModel{}, &postgres.LinkModel{}, &postgres.LinkSuppressionModel{}, &outbox.Model{}); err != nil {
		t.Fatalf("failed to migrate models: %v", err)
	}

	ctx := context.Background()
	noteRepo := outbox.NewNoteRepository(postgres.NewNoteRepository(database, nil), database)
	embeddingRepo := postgres.NewEmbeddingRepository(database, "test-model")
	linkRepo := outbox.NewLinkRepository(postgres.NewLinkRepository(database), database)

	tv, _ := note.NewTitle("flagged stub")
	cv, _ := note.NewContent("## [x](http://x.test/)")
	md, _ := note.NewMetadata(nil)
	flagged := note.NewNote(tv, cv, note.MustType("star"), md)
	require.NoError(t, noteRepo.Save(ctx, flagged))
	reviewTv, _ := note.NewTitle("review thin import")
	reviewCv, _ := note.NewContent("short imported capture")
	review := note.NewNote(reviewTv, reviewCv, note.MustType("star"), md)
	require.NoError(t, noteRepo.Save(ctx, review))

	// stale pre-marking embeddings — the purge must remove exactly these rows
	require.NoError(t, embeddingRepo.Upsert(ctx, flagged.ID(), pgvector.NewVector(identicalVec(0.1))))
	require.NoError(t, embeddingRepo.Upsert(ctx, review.ID(), pgvector.NewVector(identicalVec(0.1))))
	markUnavailable(t, database, flagged.ID())
	markContentStatus(t, database, "needs_review", review.ID())

	nlpCalls := 0
	nlpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nlpCalls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"embedding": identicalVec(0.1)})
	}))
	defer nlpServer.Close()

	nlpClient := nlp.NewNLPClient(nlpServer.URL, nil, time.Hour, "")
	gammaGen := recommendation.NewGammaLinkGenerator(embeddingRepo, linkRepo, 2, 0.6)
	w := NewWorker(noteRepo, nil, embeddingRepo, nlpClient, nil, nil, gammaGen, nil, 0, nil, false, "")

	for _, flaggedID := range []uuid.UUID{flagged.ID(), review.ID()} {
		payload, err := json.Marshal(ComputeEmbeddingTaskPayload{NoteID: flaggedID.String()})
		require.NoError(t, err)
		require.NoError(t, w.HandleComputeEmbedding(ctx, asynq.NewTask(TypeComputeEmbedding, payload)))
	}

	assert.Zero(t, nlpCalls, "NLP must not be invoked for unavailable or needs-review notes")

	var rows int64
	require.NoError(t, database.Raw(
		"SELECT count(*) FROM note_embeddings WHERE note_id IN ?", []uuid.UUID{flagged.ID(), review.ID()}).Scan(&rows).Error)
	assert.Zero(t, rows, "stale embedding rows must be purged for both excluded statuses")

	links, err := linkRepo.FindBySourceType(ctx, "gamma")
	require.NoError(t, err)
	assert.Empty(t, links, "no gamma links may follow a skipped embedding")
}

// Deleting a target note cascades its gamma links — FK ON DELETE CASCADE on
// note_links must not leave orphan rows.
func TestWorker_GammaLinkRemovedWithTarget(t *testing.T) {
	database, cleanup := testutil.SetupTestVectorDB(t)
	defer cleanup()

	database.Exec("CREATE EXTENSION IF NOT EXISTS vector")
	if err := database.AutoMigrate(&postgres.UserModel{}, &postgres.NoteModel{}, &postgres.NoteEmbeddingModel{}, &postgres.LinkModel{}, &postgres.LinkSuppressionModel{}); err != nil {
		t.Fatalf("failed to migrate models: %v", err)
	}

	ctx := context.Background()
	noteRepo := postgres.NewNoteRepository(database, nil)
	linkRepo := postgres.NewLinkRepository(database)

	saveNote := func(title string) *note.Note {
		tv, _ := note.NewTitle(title)
		cv, _ := note.NewContent("body")
		md, _ := note.NewMetadata(nil)
		n := note.NewNote(tv, cv, note.MustType("star"), md)
		require.NoError(t, noteRepo.Save(ctx, n))
		return n
	}

	source := saveNote("src")
	target := saveNote("tgt")

	l, err := linkRepo.FindBySourceType(ctx, "gamma")
	require.NoError(t, err)
	require.Empty(t, l)

	// Insert a gamma link directly.
	gamma := newGammaLink(t, source.ID(), target.ID())
	require.NoError(t, linkRepo.Save(ctx, gamma))

	require.NoError(t, noteRepo.Delete(ctx, target.ID()))

	links, err := linkRepo.FindBySourceType(ctx, "gamma")
	require.NoError(t, err)
	assert.Empty(t, links, "gamma link must be removed when the target note is deleted")
}
