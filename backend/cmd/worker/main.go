package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"knowledge-graph/internal/application/comet"
	"knowledge-graph/internal/application/graph"
	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/application/linkweight"
	appquality "knowledge-graph/internal/application/quality"
	"knowledge-graph/internal/application/recommendation"
	"knowledge-graph/internal/config"
	graphDomain "knowledge-graph/internal/domain/graph"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/infrastructure/backup"
	infracache "knowledge-graph/internal/infrastructure/cache"
	"knowledge-graph/internal/infrastructure/cloud"
	"knowledge-graph/internal/infrastructure/db"
	"knowledge-graph/internal/infrastructure/db/postgres"
	"knowledge-graph/internal/infrastructure/email"
	"knowledge-graph/internal/infrastructure/events"
	"knowledge-graph/internal/infrastructure/mongo"
	"knowledge-graph/internal/infrastructure/nlp"
	"knowledge-graph/internal/infrastructure/outbox"
	"knowledge-graph/internal/infrastructure/queue"
	"knowledge-graph/internal/infrastructure/queue/tasks"
	"knowledge-graph/internal/infrastructure/systemlog"
	"knowledge-graph/internal/infrastructure/web"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Printf("FATAL: Failed to load configuration: %v", err)
		os.Exit(1)
	}

	// Override NLP URL from environment (environment has priority over config)
	if nlpServiceURL := os.Getenv("NLP_SERVICE_URL"); nlpServiceURL != "" {
		cfg.NLPServiceURL = nlpServiceURL
		log.Printf("NLP_SERVICE_URL from environment: %s", nlpServiceURL)
	}

	// Override DATABASE_URL from environment (environment has priority over config)
	if databaseURL := os.Getenv("DATABASE_URL"); databaseURL != "" {
		cfg.DatabaseURL = databaseURL
		log.Printf("DATABASE_URL from environment: %s", maskURL(databaseURL))
	}

	// Override REDIS_URL from environment (environment has priority over config)
	if redisURL := os.Getenv("REDIS_URL"); redisURL != "" {
		cfg.RedisURL = redisURL
		log.Printf("REDIS_URL from environment: %s", redisURL)
	}

	log.Printf("Worker config loaded: DatabaseURL=%s, RedisURL=%s, NLPServiceURL=%s",
		maskURL(cfg.DatabaseURL), cfg.RedisURL, cfg.NLPServiceURL)
	systemEventLogger := systemlog.NewLogger(os.Stdout, systemlog.ParseLevel(cfg.SystemLogLevel))
	// Инициализация БД
	database, err := db.ConnectWithPool(cfg.DatabaseURL, db.PoolConfig{
		MaxOpenConns:           cfg.DatabasePoolMaxOpenConns,
		MaxIdleConns:           cfg.DatabasePoolMaxIdleConns,
		ConnMaxLifetimeSeconds: cfg.DatabasePoolConnMaxLifetimeSeconds,
		ConnMaxIdleTimeSeconds: cfg.DatabasePoolConnMaxIdleTimeSeconds,
	})
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	log.Println("Worker: Connected to PostgreSQL")

	// VERIFY-LOG-1 stage A: durable=yes events (worker.task.failed and the
	// operational set) are mirrored into event_log by the asynchronous writer.
	// The table itself is created by the backend migrations; until they run,
	// inserts surface as counted operational errors, never as worker failures.
	eventLogWriter := systemlog.NewEventLogWriter(database, systemlog.WithEventLogRetentionDays(cfg.EventLogRetentionDays))
	systemEventLogger.AttachDurableSink(eventLogWriter)
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		if err := eventLogWriter.Close(closeCtx); err != nil {
			log.Printf("[eventlog] WARNING: writer shutdown incomplete: %v", err)
		}
	}()

	// Redis для кэша
	redisAddr := cfg.RedisURL
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	log.Println("Starting worker, connecting to Redis at", redisAddr)
	redisClient := redis.NewClient(&redis.Options{
		Addr:            redisAddr,
		PoolSize:        10,
		MinIdleConns:    1,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: 1 * time.Minute,
	})
	defer func() {
		if err := redisClient.Close(); err != nil {
			log.Printf("Error closing redis client: %v", err)
		}
	}()

	// Клиент кэша
	cacheClient := infracache.NewRedisCacheClient(redisClient)

	// Репозитории. SYNC-1 A2: записи заметок и связей идут через
	// outbox-декораторы — событие графа пишется в той же транзакции, а
	// ретранслятор доставляет его в Redis. Базовые репозитории остаются для
	// мест, которым нужен конкретный тип (качество) или чтение без записи.
	noteRepo := outbox.NewNoteRepository(postgres.NewNoteRepository(database, cacheClient), database)
	linkRepo := outbox.NewLinkRepository(postgres.NewLinkRepository(database), database)
	keywordRepo := postgres.NewKeywordRepository(database)
	embeddingRepo := postgres.NewEmbeddingRepository(database, cfg.NLPModelName)
	recRepo := postgres.NewRecommendationRepository(database)

	// URL Python-сервиса (внутри Docker – nlp:5000, локально – localhost:5000)
	nlpURL := cfg.NLPServiceURL
	if nlpURL == "" {
		nlpURL = "http://localhost:5000"
	}
	nlpClient := nlp.NewNLPClient(nlpURL, redisClient, 24*time.Hour, cfg.NLPInternalToken)

	// Task queue client for the import worker to enqueue note processing tasks.
	queueClient, err := queue.NewAsynqClient(redisAddr, cfg.BackupEnabled, cfg.NLPPipelineEnabled, cfg.NLPQualityEnabled)
	if err != nil {
		log.Printf("[Worker] WARNING: failed to create asynq client: %v", err)
		queueClient = nil
	}
	if queueClient != nil {
		defer func() {
			if err := queueClient.Close(); err != nil {
				log.Printf("[Worker] error closing asynq client: %v", err)
			}
		}()
	}

	importSvc := importer.NewService(noteRepo, cacheClient, queueClient, web.NewImportFetcher())
	// SMART-CREATE-1: drain import:responses:pending (TZ §4) and fail document
	// tasks that waited longer than 10 minutes for the Java answer.
	docQueue := queue.NewDocumentQueue(redisClient)
	importSvc.SetDocumentQueue(docQueue)
	docCtx, stopDocResults := context.WithCancel(context.Background())
	defer stopDocResults()
	go importSvc.RunDocumentResultLoop(docCtx, 5*time.Second, 10*time.Minute)

	// SYNC-1 A2: graph events no longer leave through handler calls — the
	// outbox relayer drains graph_outbox to the Redis channel. Started here
	// in the worker, the only long-running writer process.
	var eventPublisher *events.Publisher
	if cfg.EventChannel != "" && redisClient != nil {
		eventPublisher = events.NewPublisher(redisClient, cfg.EventChannel)
	} else {
		log.Println("[Worker] EVENT_CHANNEL not set or Redis unavailable — graph events will accumulate in graph_outbox")
	}
	relayer := outbox.NewRelayer(database, eventPublisher, cfg.OutboxRelayInterval, cfg.OutboxBatchSize)
	relayCtx, stopRelay := context.WithCancel(context.Background())
	defer stopRelay()
	go relayer.Run(relayCtx)

	gammaGen := recommendation.NewGammaLinkGenerator(embeddingRepo, linkRepo, cfg.GammaLinkMaxNeighbors, cfg.GammaLinkMinScore)
	taskDelay := time.Duration(cfg.RecommendationTaskDelaySeconds) * time.Second

	// NLP-4: artifacts live in MongoDB. The worker connects whenever Mongo
	// is configured — even with the pipeline flag off — so nlp:normalize
	// tasks enqueued manually (nlp-artifacts-recompute) and artifact
	// cleanup on note deletion still work.
	var artifactsStore queue.NlpArtifactsStore
	var artifactsRepo *mongo.NlpArtifactsRepository
	var mongoClient *mongo.Client
	if cfg.MongoDBURL != "" {
		mc, err := mongo.NewClient(context.Background(), cfg.MongoDBURL, cfg.MongoDBDatabase)
		if err != nil {
			log.Printf("[Worker] WARNING: failed to connect to MongoDB at %s: %v — NLP-4 artifacts disabled", maskURL(cfg.MongoDBURL), err)
		} else {
			mongoClient = mc
			defer func() {
				if err := mongoClient.Close(context.Background()); err != nil {
					log.Printf("[MongoDB] Error closing client: %v", err)
				}
			}()
			repo := mongo.NewNlpArtifactsRepository(mongoClient)
			if err := repo.EnsureIndexes(context.Background()); err != nil {
				log.Printf("[Worker] WARNING: failed to ensure nlp_artifacts indexes: %v", err)
			}
			artifactsRepo = repo
			artifactsStore = repo
			log.Printf("[MongoDB] Connected to %s/%s (nlp_artifacts store ready)", maskURL(cfg.MongoDBURL), cfg.MongoDBDatabase)
		}
	} else {
		log.Println("[MongoDB] MONGO_URL not configured — NLP-4 artifacts disabled")
	}

	// Воркер (обработчик задач)
	worker := queue.NewWorker(noteRepo, keywordRepo, embeddingRepo, nlpClient, cacheClient, importSvc,
		gammaGen, queueClient, taskDelay,
		artifactsStore, cfg.NLPHistoryEnabled, cfg.NLPModelName)
	worker.UseSystemEvents(systemEventLogger)

	// MODEL-2: when the pipeline is on, embeddings are computed over the
	// normalized nlp_artifacts text and normalize chains a re-embed.
	if cfg.NLPPipelineEnabled {
		worker.UseNlpPipeline(queueClient)
	}

	// NOTE-QUALITY-1: the assessor needs Mongo (quality_log + artifact
	// stamps). Gated by nlp.quality.enabled — off means the handler no-ops
	// and nothing is enqueued.
	if installQualityPipeline(worker, cfg, mongoClient, noteRepo, artifactsRepo, postgres.NewQualityStatsRepository(database), nlpClient, queueClient) {
		log.Println("[Worker] NOTE-QUALITY-1 quality assessment enabled")
	} else if cfg.NLPQualityEnabled {
		log.Println("[Worker] NLP_QUALITY_ENABLED set but MongoDB is unavailable — quality assessment disabled")
	}

	// Graph traversal service for recommendations
	neighborLoader := graph.NewNeighborLoader(linkRepo, noteRepo)

	// Link weight recalculation service
	weightRecalc := linkweight.NewRecalculator(linkRepo, noteRepo, nlpClient)

	// Create keyword similarity strategy from config
	keywordSimilarity, err := recommendation.NewKeywordSimilarity(
		cfg.RecommendationKeywordSimilarityMethod,
		cfg.RecommendationKeywordTverskyAlpha,
		cfg.RecommendationKeywordTverskyBeta,
	)
	if err != nil {
		log.Printf("FATAL: Invalid keyword similarity method: %v", err)
		os.Exit(1)
	}
	log.Printf("Worker: Using keyword similarity method: %s", cfg.RecommendationKeywordSimilarityMethod)

	// Create keyword matcher with the configured similarity
	keywordMatcher := recommendation.NewKeywordMatcherImpl(keywordRepo, keywordSimilarity)

	traversalSvc := graphDomain.NewTraversalServiceWithWeights(
		neighborLoader,
		cfg.RecommendationDepth,
		cfg.RecommendationDecay,
		cfg.BFSAggregation,
		cfg.BFSNormalize,
		cfg.RecommendationAlpha,
		cfg.RecommendationBeta,
		cfg.RecommendationGamma,
	)

	// Set keyword matcher if gamma > 0
	if cfg.RecommendationGamma > 0 {
		traversalSvc.SetKeywordMatcher(keywordMatcher)
		log.Printf("Worker: Keyword component enabled (gamma=%.2f)", cfg.RecommendationGamma)
	} else {
		log.Printf("Worker: Keyword component disabled (gamma=%.2f)", cfg.RecommendationGamma)
	}

	// Refresh service for background recommendation calculation
	refreshSvc := recommendation.NewRefreshService(noteRepo, recRepo, traversalSvc, cfg.RecommendationTopN)

	// Backup service and runner for event-driven database backups.
	// Only register the backup handlers when backup is explicitly enabled,
	// so dev/test/personal stacks without the flag do not run backups.
	var backupSvc tasks.BackupServiceInterface
	var backupRunner tasks.DatabaseBackupRunner
	if cfg.BackupEnabled {
		backupSvc = buildBackupService(cfg)
		backupRunner = buildBackupRunner(cfg, backupSvc)
	} else {
		log.Println("[Worker] Database backup is disabled")
	}

	// Asynq сервер с конфигурацией
	queues := map[string]int{"default": cfg.AsynqQueueDefault}
	srv := queue.NewServer(redisAddr, cfg.AsynqConcurrency, queues)

	mux := queue.NewServeMux()
	mux.HandleFunc(queue.TypeExtractKeywords, queue.InstrumentNoteTaskHandler(queue.TypeExtractKeywords, systemEventLogger, worker.HandleExtractKeywords))
	mux.HandleFunc(queue.TypeComputeEmbedding, queue.InstrumentNoteTaskHandler(queue.TypeComputeEmbedding, systemEventLogger, worker.HandleComputeEmbedding))
	mux.HandleFunc(queue.TypeRecalculateLinkWeights, queue.InstrumentNoteTaskHandler(queue.TypeRecalculateLinkWeights, systemEventLogger, queue.RecalculateLinkWeightsHandler(weightRecalc)))
	mux.HandleFunc(queue.TypeRefreshRecommendations, queue.InstrumentNoteTaskHandler(queue.TypeRefreshRecommendations, systemEventLogger, queue.RefreshRecommendationsHandler(refreshSvc)))
	mux.HandleFunc(queue.TypeImportBookmarks, worker.HandleImportBookmarks)
	mux.HandleFunc(queue.TypeNormalizeNote, queue.InstrumentNoteTaskHandler(queue.TypeNormalizeNote, systemEventLogger, worker.HandleNormalizeNote))
	mux.HandleFunc(queue.TypeNlpArtifactsCleanup, queue.InstrumentNoteTaskHandler(queue.TypeNlpArtifactsCleanup, systemEventLogger, worker.HandleNlpArtifactsCleanup))
	mux.HandleFunc(queue.TypeAssessQuality, queue.InstrumentNoteTaskHandler(queue.TypeAssessQuality, systemEventLogger, worker.HandleAssessQuality))
	// COMET-1 stage C: comet reminders. In-app delivery is unconditional;
	// email goes only when SMTP is configured (Console sender otherwise).
	{
		notificationRepo := postgres.NewNotificationRepository(database)
		userRepo := postgres.NewUserRepository(database, postgres.NewRoleRepository(database))
		var emailSender comet.ReminderEmailSender
		if cfg.SMTPHost != "" {
			emailSender = email.FromConfig(cfg)
		}
		reminderSvc := comet.NewReminderService(noteRepo, notificationRepo, userRepo, emailSender)
		mux.HandleFunc(queue.TypeCometRemind, queue.CometRemindHandler(reminderSvc))
	}
	mux.HandleFunc(tasks.TypeCleanupSoftDeleted,
		queue.CleanupSoftDeletedHandler(softDeletedCleanup{purger: noteRepo, db: database, outboxKeepDays: cfg.OutboxSentRetentionDays}))
	if cfg.BackupEnabled {
		mux.HandleFunc(queue.TypeDatabaseBackup, queue.BackupDatabaseHandler(backupRunner))
		if backupSvc != nil {
			mux.HandleFunc(queue.TypeBackupToCloud, queue.BackupToCloudHandler(backupSvc))
		}
	}

	// NOTE-DELETE-1: daily trash purge — the task defaults to a 90-day
	// retention window (see tasks.NewCleanupSoftDeletedTask).
	scheduler := asynq.NewScheduler(asynq.RedisClientOpt{Addr: redisAddr}, nil)
	if cleanupTask, err := tasks.NewCleanupSoftDeletedTask(0, nil); err != nil {
		log.Printf("[Worker] WARNING: failed to build trash cleanup task: %v", err)
	} else if _, err := scheduler.Register("@daily", cleanupTask); err != nil {
		log.Printf("[Worker] WARNING: failed to schedule trash cleanup: %v", err)
	} else {
		go func() {
			if err := scheduler.Run(); err != nil {
				log.Printf("[Worker] scheduler stopped: %v", err)
			}
		}()
		defer scheduler.Shutdown()
		log.Println("[Worker] daily trash cleanup scheduled (retention 90 days)")
	}

	log.Printf("Worker started with config: Concurrency=%d, QueueMaxLen=%d", cfg.AsynqConcurrency, cfg.AsynqQueueMaxLen)

	// Setup graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Run server in a goroutine
	errChan := make(chan error, 1)
	go func() {
		log.Println("Worker started, listening for tasks...")
		if err := srv.Run(mux); err != nil {
			errChan <- err
		}
	}()

	// Wait for shutdown signal or error
	select {
	case sig := <-sigChan:
		log.Printf("Received signal %v, initiating graceful shutdown...", sig)
		// Stop accepting new tasks and wait for ongoing tasks to complete
		srv.Stop()
		// Close resources
		if err := redisClient.Close(); err != nil {
			log.Printf("Error closing redis client: %v", err)
		}
		log.Println("Worker shut down gracefully")
	case err := <-errChan:
		log.Fatalf("Worker error: %v", err)
	}
}

// buildBackupService creates the cloud backup service when configured.
func buildBackupService(cfg *config.Config) tasks.BackupServiceInterface {
	if !cfg.BackupCloudEnabled {
		return nil
	}
	if cfg.BackupCloudProvider != "yandex" {
		log.Printf("[Worker] WARNING: unsupported cloud backup provider: %s", cfg.BackupCloudProvider)
		return nil
	}
	if cfg.BackupYandexOAuthToken == "" {
		log.Printf("[Worker] WARNING: Yandex backup enabled but token is empty")
		return nil
	}

	svc, err := cloud.NewYandexDiskService(cloud.YandexDiskConfig{
		OAuthToken: cfg.BackupYandexOAuthToken,
	})
	if err != nil {
		log.Printf("[Worker] WARNING: failed to create Yandex backup service: %v", err)
		return nil
	}
	return svc
}

// buildBackupRunner creates the database backup runner used by the worker.
func buildBackupRunner(cfg *config.Config, uploader backup.Uploader) *backup.Runner {
	return backup.NewRunner(
		cfg.DatabaseURL,
		cfg.BackupLocalPath,
		cfg.BackupRetentionDays,
		backup.WithUploader(uploader),
		backup.WithRemoteFolder(cfg.BackupYandexFolder),
		backup.WithMongo(cfg.MongoDBURL, cfg.MongoDBDatabase),
	)
}

// maskURL hides sensitive info in URLs for logging
func maskURL(url string) string {
	if url == "" {
		return "(empty)"
	}
	// Simple masking - replace password with ***
	if idx := findSubstring(url, "://"); idx != -1 {
		remaining := url[idx+3:]
		if atIdx := findSubstring(remaining, "@"); atIdx != -1 {
			// Has credentials
			if colonIdx := findSubstring(remaining[:atIdx], ":"); colonIdx != -1 {
				return url[:idx+3+colonIdx+1] + "***" + url[idx+3+atIdx:]
			}
		}
	}
	return url
}

func findSubstring(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// installQualityPipeline wires the NOTE-QUALITY-1 assessor into the worker
// when both the feature flag and its Mongo storage are present; otherwise
// the worker stays a no-op for quality tasks and nothing is enqueued.
// Returns whether the pipeline was installed.
func installQualityPipeline(w *queue.Worker, cfg *config.Config, mongoClient *mongo.Client,
	noteRepo note.Repository, artifactsRepo *mongo.NlpArtifactsRepository,
	stats appquality.StatsReader, nlpClient *nlp.NLPClient, enq queue.QualityEnqueuer) bool {
	if !cfg.NLPQualityEnabled || mongoClient == nil {
		return false
	}
	qualityLog := mongo.NewQualityLogRepository(mongoClient)
	if err := qualityLog.EnsureIndexes(context.Background()); err != nil {
		log.Printf("[Worker] WARNING: failed to ensure quality_log indexes: %v", err)
	}
	assessor := queue.NewQualityAssessor(noteRepo, artifactsRepo, qualityLog, stats, nlpClient,
		appquality.Thresholds{
			CollectionProseShare: cfg.NLPQualityCollectionProseShare,
			CollectionMinLinks:   cfg.NLPQualityCollectionMinLinks,
			SentenceMinWords:     cfg.NLPQualitySentenceMinWords,
			FragmentMaxWords:     cfg.NLPQualityFragmentMaxWords,
			MojibakeShare:        cfg.NLPQualityMojibakeShare,
			LegacyTruncatedRunes: cfg.NLPQualityLegacyTruncatedRunes,
		})
	w.UseQuality(assessor, enq)
	return true
}
