package queue

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/infrastructure/queue/tasks"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

// AsynqClient implements the common.TaskQueue port using asynq.
type AsynqClient struct {
	client             *asynq.Client
	backupEnabled      bool
	nlpPipelineEnabled bool
	qualityEnabled     bool
	systemEventLogger  common.SystemEventLogger
	systemEventService string
}

// NewAsynqClient creates a new asynq client.
// redisAddr is the Redis address, e.g. "localhost:6379".
// backupEnabled controls whether backup tasks are enqueued.
// nlpPipelineEnabled gates nlp:normalize tasks (NLP-4 switch, default off).
// qualityEnabled gates quality:assess tasks (NOTE-QUALITY-1, default off).
func NewAsynqClient(redisAddr string, backupEnabled bool, nlpPipelineEnabled bool, qualityEnabled bool) (*AsynqClient, error) {
	redisAddr = strings.TrimPrefix(redisAddr, "redis://")
	client := asynq.NewClient(asynq.RedisClientOpt{Addr: redisAddr})
	return &AsynqClient{client: client, backupEnabled: backupEnabled, nlpPipelineEnabled: nlpPipelineEnabled, qualityEnabled: qualityEnabled}, nil
}

func (c *AsynqClient) EnqueueBackupToCloud(ctx context.Context, localPath, remoteKey, backupDate string) error {
	task, err := tasks.NewBackupToCloudTask(localPath, remoteKey, backupDate)
	if err != nil {
		return err
	}
	_, err = c.client.EnqueueContext(ctx, task)
	return err
}

func (c *AsynqClient) EnqueueBackupOnNoteChange(ctx context.Context) error {
	if !c.backupEnabled {
		return nil
	}
	task, err := tasks.NewDatabaseBackupTask()
	if err != nil {
		return err
	}
	_, err = c.client.EnqueueContext(ctx, task)
	return err
}

func (c *AsynqClient) EnqueueRefreshRecommendations(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	task, err := tasks.NewRefreshRecommendationsTask(noteID, delay, noteTaskHeaders(ctx))
	return c.enqueueBuiltNoteTask(ctx, TypeRefreshRecommendations, noteID.String(), delay, task, err)
}

func (c *AsynqClient) EnqueueRecalculateLinkWeights(ctx context.Context, noteID uuid.UUID, delay time.Duration) error {
	task, err := tasks.NewRecalculateLinkWeightsTask(noteID, delay, noteTaskHeaders(ctx))
	return c.enqueueBuiltNoteTask(ctx, TypeRecalculateLinkWeights, noteID.String(), delay, task, err)
}

func (c *AsynqClient) EnqueueExtractKeywords(ctx context.Context, noteID string, topN int) error {
	return c.EnqueueExtractKeywordsDelayed(ctx, noteID, topN, 0)
}

// EnqueueExtractKeywordsDelayed schedules keyword extraction with a delay.
func (c *AsynqClient) EnqueueExtractKeywordsDelayed(ctx context.Context, noteID string, topN int, delay time.Duration) error {
	log.Printf("EnqueueExtractKeywords called for note %s (delay=%v)", noteID, delay)
	return c.enqueueNoteTaskPayload(ctx, TypeExtractKeywords, noteID, ExtractKeywordsTaskPayload{NoteID: noteID, TopN: topN}, delay)
}

// EnqueueComputeEmbedding schedules embedding computation for a note.
func (c *AsynqClient) EnqueueComputeEmbedding(ctx context.Context, noteID string) error {
	return c.EnqueueComputeEmbeddingDelayed(ctx, noteID, 0)
}

// EnqueueComputeEmbeddingDelayed schedules embedding computation with a delay.
func (c *AsynqClient) EnqueueComputeEmbeddingDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	log.Printf("EnqueueComputeEmbedding called for note %s (delay=%v)", noteID, delay)
	return c.enqueueNoteTaskPayload(ctx, TypeComputeEmbedding, noteID, ComputeEmbeddingTaskPayload{NoteID: noteID}, delay)
}

// EnqueueNormalizeNote schedules NLP-4 normalization for a note.
// When the pipeline flag is off the call is a no-op — prod behaves exactly
// as before, no task enters the queue.
func (c *AsynqClient) EnqueueNormalizeNote(ctx context.Context, noteID string) error {
	return c.EnqueueNormalizeNoteDelayed(ctx, noteID, 0)
}

// EnqueueNormalizeNoteDelayed schedules NLP-4 normalization after the given
// delay. The REFETCH-1 throttle uses it to spread the normalize → embedding →
// gamma cascade instead of firing it in the same instant as keywords/embedding.
func (c *AsynqClient) EnqueueNormalizeNoteDelayed(ctx context.Context, noteID string, delay time.Duration) error {
	if !c.nlpPipelineEnabled {
		return nil
	}
	return c.enqueueNoteTaskPayload(ctx, TypeNormalizeNote, noteID, NormalizeNotePayload{NoteID: noteID}, delay)
}

// EnqueueNlpArtifactsCleanup schedules removal of a note's nlp_artifacts.
// Not gated by the pipeline flag: cleanup also removes artifacts written
// while the flag was on, so it enqueues whenever the queue is available.
// The worker no-ops when the artifacts store is absent.
func (c *AsynqClient) EnqueueNlpArtifactsCleanup(ctx context.Context, noteID string) error {
	return c.enqueueNoteTaskPayload(ctx, TypeNlpArtifactsCleanup, noteID, NlpArtifactsCleanupPayload{NoteID: noteID}, 0)
}

// EnqueueAssessQuality schedules a NOTE-QUALITY-1 assessment. Gated by
// nlp.quality.enabled — off means no task enters the queue, and the worker
// handler is a no-op as well (defence in depth: a task enqueued while the
// flag was on may land after it was switched off).
func (c *AsynqClient) EnqueueAssessQuality(ctx context.Context, noteID string, trigger string) error {
	if !c.qualityEnabled {
		return nil
	}
	return c.enqueueNoteTaskPayload(ctx, TypeAssessQuality, noteID, AssessQualityPayload{NoteID: noteID, Trigger: trigger}, 0)
}

func (c *AsynqClient) EnqueueNotification(ctx context.Context, payload []byte) error {
	task := asynq.NewTask(TypeNotificationAchievement, payload)
	_, err := c.client.EnqueueContext(ctx, task)
	return err
}

// EnqueueCometRemind schedules a comet:remind task for the exact moment the
// reminder is due (COMET-1 stage C). A remindAt in the past fires immediately.
func (c *AsynqClient) EnqueueCometRemind(ctx context.Context, noteID uuid.UUID, remindAt time.Time) error {
	task, err := tasks.NewCometRemindTask(noteID, remindAt)
	if err != nil {
		return err
	}
	var opts []asynq.Option
	if delay := time.Until(remindAt); delay > 0 {
		opts = append(opts, asynq.ProcessIn(delay))
	}
	_, err = c.client.EnqueueContext(ctx, task, opts...)
	return err
}

// EnqueueImportBookmarks schedules an async batch import of captured web pages.
func (c *AsynqClient) EnqueueImportBookmarks(ctx context.Context, userID uuid.UUID, taskID string, items []byte) error {
	payload, err := json.Marshal(ImportBookmarksPayload{
		TaskID: taskID,
		UserID: userID.String(),
		Items:  items,
	})
	if err != nil {
		return err
	}
	task := asynq.NewTaskWithHeaders(TypeImportBookmarks, payload, noteTaskHeaders(ctx), asynq.TaskID(taskID), asynq.MaxRetry(3), asynq.Timeout(10*time.Minute))
	_, err = c.client.EnqueueContext(ctx, task)
	return err
}

// Close closes the client.
func (c *AsynqClient) Close() error {
	return c.client.Close()
}
