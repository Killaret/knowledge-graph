package config

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// JSONConfig represents the structure of knowledge-graph.config.json
type JSONConfig struct {
	Backend struct {
		AppEnv         string `json:"app_env"`
		SystemLogLevel string `json:"system_log_level"`
		// EventLogRetentionDays is the purge window of the VERIFY-LOG-1
		// durable journal; zero disables the purge.
		EventLogRetentionDays int `json:"event_log_retention_days"`
		Server                struct {
			RateLimit struct {
				Enabled       bool           `json:"enabled"`
				Requests      int            `json:"requests"`
				WindowSeconds int            `json:"window_seconds"`
				Endpoints     map[string]int `json:"endpoints"`
				FallbackPorts []string       `json:"fallback_ports"`
			} `json:"rate_limit"`
		} `json:"server"`
		Database struct {
			RetryMaxAttempts      int  `json:"retry_max_attempts"`
			RetryDelaySeconds     int  `json:"retry_delay_seconds"`
			MigrationsFailOnError bool `json:"migrations_fail_on_error"`
			Pool                  struct {
				MaxOpenConns           int `json:"max_open_conns"`
				MaxIdleConns           int `json:"max_idle_conns"`
				ConnMaxLifetimeSeconds int `json:"conn_max_lifetime_seconds"`
				ConnMaxIdleTimeSeconds int `json:"conn_max_idle_time_seconds"`
				StatsIntervalSeconds   int `json:"stats_interval_seconds"`
			} `json:"pool"`
		} `json:"database"`
		Search struct {
			FulltextLanguages []string           `json:"fulltext_languages"`
			RankingWeights    map[string]float64 `json:"ranking_weights"`
			FallbackToILike   bool               `json:"fallback_to_ilike"`
		} `json:"search"`
		Recommendation struct {
			Depth                   int     `json:"depth"`
			Decay                   float64 `json:"decay"`
			TopN                    int     `json:"top_n"`
			Alpha                   float64 `json:"alpha"`
			Beta                    float64 `json:"beta"`
			Gamma                   float64 `json:"gamma"`
			CacheTTLSeconds         int     `json:"cache_ttl_seconds"`
			TaskDelaySeconds        int     `json:"task_delay_seconds"`
			BatchRateLimit          int     `json:"batch_rate_limit"`
			FallbackEnabled         bool    `json:"fallback_enabled"`
			FallbackTTLSeconds      int     `json:"fallback_ttl_seconds"`
			FallbackSemanticEnabled bool    `json:"fallback_semantic_enabled"`
			KeywordEnabled          bool    `json:"keyword_enabled"`
			BFSAggregation          string  `json:"bfs_aggregation"`
			BFSNormalize            bool    `json:"bfs_normalize"`
			KeywordSimilarityMethod string  `json:"keyword_similarity_method"`
			KeywordTverskyAlpha     float64 `json:"keyword_tversky_alpha"`
			KeywordTverskyBeta      float64 `json:"keyword_tversky_beta"`
			GammaLinkMinScore       float64 `json:"gamma_link_min_score"`
			GammaLinkMaxNeighbors   int     `json:"gamma_link_max_neighbors"`
		} `json:"recommendation"`
		Pagination struct {
			DefaultLimit int `json:"default_limit"`
			MaxLimit     int `json:"max_limit"`
		} `json:"pagination"`
		Graph struct {
			LoadDepth        int `json:"load_depth"`
			DefaultLimit     int `json:"default_limit"`
			MaxLimit         int `json:"max_limit"`
			LinkDefaultLimit int `json:"link_default_limit"`
			LinkMaxLimit     int `json:"link_max_limit"`
		} `json:"graph"`
		Embedding struct {
			SimilarityLimit int `json:"similarity_limit"`
		} `json:"embedding"`
		Asynq struct {
			Concurrency  int `json:"concurrency"`
			QueueDefault int `json:"queue_default"`
			QueueMaxLen  int `json:"queue_max_len"`
		} `json:"asynq"`
		Outbox struct {
			RelayIntervalMs   int `json:"relay_interval_ms"`
			BatchSize         int `json:"batch_size"`
			SentRetentionDays int `json:"sent_retention_days"`
		} `json:"outbox"`
		Redis struct {
			FlushOnStartup bool `json:"flush_on_startup"`
		} `json:"redis"`
		Auth struct {
			FrontendURL                  string `json:"frontend_url"`
			JWTSecret                    string `json:"jwt_secret"`
			JWTAccessTTLSeconds          int    `json:"jwt_access_ttl_seconds"`
			JWTRefreshTTLSeconds         int    `json:"jwt_refresh_ttl_seconds"`
			Argon2Time                   uint32 `json:"argon2_time"`
			Argon2Memory                 uint32 `json:"argon2_memory"`
			Argon2Threads                uint8  `json:"argon2_threads"`
			APIKeyEnabled                bool   `json:"api_key_enabled"`
			StaticAPIKey                 string `json:"static_api_key"`
			SkipAuth                     bool   `json:"skip_auth"` // Disable auth for testing
			YandexClientID               string `json:"yandex_client_id"`
			YandexClientSecret           string `json:"yandex_client_secret"`
			PKCEEnabled                  bool   `json:"pkce_enabled"`
			PKCECodeChallengeLength      int    `json:"pkce_code_challenge_length"`
			SMTPHost                     string `json:"smtp_host"`
			SMTPPort                     int    `json:"smtp_port"`
			SMTPUser                     string `json:"smtp_user"`
			SMTPPassword                 string `json:"smtp_password"`
			SMTPFrom                     string `json:"smtp_from"`
			PasswordResetTTLSeconds      int    `json:"password_reset_ttl_seconds"`
			PasswordPolicyMinLength      int    `json:"password_policy_min_length"`
			PasswordPolicyRequireUpper   bool   `json:"password_policy_require_upper"`
			PasswordPolicyRequireLower   bool   `json:"password_policy_require_lower"`
			PasswordPolicyRequireDigit   bool   `json:"password_policy_require_digit"`
			PasswordPolicyRequireSpecial bool   `json:"password_policy_require_special"`
		} `json:"auth"`
	} `json:"backend"`
	Backup struct {
		Enabled   bool   `json:"enabled"`
		LocalPath string `json:"local_path"`
		Cloud     struct {
			Enabled  bool   `json:"enabled"`
			Provider string `json:"provider"`
			Yandex   struct {
				OAuthToken   string `json:"oauth_token"`
				BackupFolder string `json:"backup_folder"`
				MaxBackups   int    `json:"max_backups"`
			} `json:"yandex"`
		} `json:"cloud"`
		Schedule      string `json:"schedule"`
		RetentionDays int    `json:"retention_days"`
	} `json:"backup"`
	MongoDB struct {
		URL      string `json:"url"`
		Database string `json:"database"`
	} `json:"mongodb"`
	// NLP — top-level section shared with the Python service. Only the
	// keys the Go side consumes are mapped; the rest are read by nlp-service.
	NLP struct {
		Pipeline struct {
			Enabled bool `json:"enabled"`
		} `json:"pipeline"`
		History struct {
			Enabled bool `json:"enabled"`
		} `json:"history"`
		Normalization struct {
			MinCosine float64 `json:"min_cosine"`
		} `json:"normalization"`
		// NOTE-QUALITY-1 stage 1: signals + gates, no score.
		Quality struct {
			Enabled              bool    `json:"enabled"`
			CollectionProseShare float64 `json:"collection_prose_share"`
			CollectionMinLinks   int     `json:"collection_min_links"`
			SentenceMinWords     int     `json:"sentence_min_words"`
			FragmentMaxWords     int     `json:"fragment_max_words"`
			MojibakeShare        float64 `json:"mojibake_share"`
			LegacyTruncatedRunes int     `json:"legacy_truncated_runes"`
		} `json:"quality"`
	} `json:"nlp"`
}

type Config struct {
	// App environment (development, test, production)
	AppEnv string

	// Server
	SystemLogLevel               string
	EventLogRetentionDays        int
	ServerPort                   string
	ServerRateLimitEnabled       bool
	ServerRateLimitRequests      int
	ServerRateLimitWindowSeconds int
	ServerRateLimitEndpoints     map[string]int
	ServerFallbackPorts          []string

	// Database
	DatabaseURL                        string
	DatabaseRetryMaxAttempts           int
	DatabaseRetryDelaySeconds          int
	MigrationsFailOnError              bool
	DatabasePoolMaxOpenConns           int
	DatabasePoolMaxIdleConns           int
	DatabasePoolConnMaxLifetimeSeconds int
	DatabasePoolConnMaxIdleTimeSeconds int
	DatabasePoolStatsIntervalSeconds   int

	// Redis
	RedisURL            string
	RedisFlushOnStartup bool
	EventChannel        string

	// Graph event outbox (SYNC-1 A2)
	OutboxRelayInterval     time.Duration
	OutboxBatchSize         int
	OutboxSentRetentionDays int

	// NLP
	NLPServiceURL    string
	NLPModelName     string
	NLPInternalToken string

	// NLP-4 normalization pipeline (artifacts in MongoDB; vectors untouched
	// MODEL-2: on by default — embeddings are computed over nlp_artifacts
	// normalized text. Pipeline=false means no nlp:normalize tasks at all.
	NLPPipelineEnabled        bool
	NLPHistoryEnabled         bool    // keep superseded artifact versions
	NLPNormalizationMinCosine float64 // rollback guard, model-scale dependent

	// NOTE-QUALITY-1 stage 1 (assessment task + quality API). Disabled means
	// no quality:assess tasks and {"enabled": false} from the endpoint.
	NLPQualityEnabled              bool
	NLPQualityCollectionProseShare float64
	NLPQualityCollectionMinLinks   int
	NLPQualitySentenceMinWords     int
	NLPQualityFragmentMaxWords     int
	NLPQualityMojibakeShare        float64
	NLPQualityLegacyTruncatedRunes int

	// Search
	SearchFulltextLanguages []string
	SearchRankingWeights    map[string]float64
	SearchFallbackToILike   bool

	// Recommendations (graph)
	RecommendationAlpha      float64
	RecommendationBeta       float64
	RecommendationDepth      int
	RecommendationDecay      float64
	RecommendationCacheTTL   time.Duration
	EmbeddingSimilarityLimit int

	// Graph loading (visualization)
	GraphLoadDepth int // Depth of graph loading for visualization

	// Pagination
	PaginationDefaultLimit int
	PaginationMaxLimit     int

	// Graph API limits
	GraphDefaultLimit     int
	GraphMaxLimit         int
	GraphLinkDefaultLimit int
	GraphLinkMaxLimit     int

	// Graph service integration
	GraphServiceURL           string        // HTTP URL of the graph analytics service
	GraphServiceInternalToken string        // Shared secret for internal service calls
	GraphServiceTimeout       time.Duration // HTTP client timeout for graph service calls

	// New parameters for improved recommendation algorithm
	RecommendationGamma                   float64       // Coefficient for additional component
	BFSAggregation                        string        // BFS aggregation method: "max", "sum", "avg"
	BFSNormalize                          bool          // Normalize weights in BFS
	RecommendationTopN                    int           // Number of recommendations to save
	RecommendationTaskDelaySeconds        int           // Delay before task execution (dedup)
	RecommendationBatchRateLimit          int           // Rate limit for batch processing
	RecommendationFallbackEnabled         bool          // Enable fallback to Redis
	RecommendationFallbackTTL             time.Duration // TTL for fallback cache
	RecommendationFallbackSemanticEnabled bool          // Enable fallback for semantic neighbors
	RecommendationKeywordEnabled          bool          // Enable keyword component (gamma)
	RecommendationKeywordSimilarityMethod string        // Keyword similarity method: jaccard, overlap, tversky, weighted_jaccard, cosine
	RecommendationKeywordTverskyAlpha     float64       // Alpha parameter for Tversky index
	RecommendationKeywordTverskyBeta      float64       // Beta parameter for Tversky index
	GammaLinkMinScore                     float64       // Minimum cosine similarity for an automatic (gamma) link; below it no link is created
	GammaLinkMaxNeighbors                 int           // True ceiling of distinct gamma neighbours per note, both directions (decision 153)
	AsynqConcurrency                      int           // Asynq concurrency level
	AsynqQueueDefault                     int           // Asynq default queue priority
	AsynqQueueMaxLen                      int           // Maximum queue length

	// MongoDB
	MongoDBURL      string
	MongoDBDatabase string

	// Auth / App
	FrontendURL                  string
	JWTSecret                    string
	JWTAccessTTL                 time.Duration
	JWTRefreshTTL                time.Duration
	Argon2Time                   uint32
	Argon2Memory                 uint32
	Argon2Threads                uint8
	APIKeyEnabled                bool
	StaticAPIKey                 string
	SkipAuth                     bool // Disable auth for testing
	YandexClientID               string
	YandexClientSecret           string
	PKCEEnabled                  bool
	PKCECodeChallengeLength      int
	SMTPHost                     string
	SMTPPort                     int
	SMTPUser                     string
	SMTPPassword                 string
	SMTPFrom                     string
	PasswordResetTTL             time.Duration
	PasswordPolicyMinLength      int
	PasswordPolicyRequireUpper   bool
	PasswordPolicyRequireLower   bool
	PasswordPolicyRequireDigit   bool
	PasswordPolicyRequireSpecial bool

	// Backup configuration
	BackupEnabled          bool
	BackupCloudEnabled     bool
	BackupCloudProvider    string
	BackupLocalPath        string
	BackupSchedule         string
	BackupRetentionDays    int
	BackupYandexOAuthToken string
	BackupYandexFolder     string
	BackupYandexMaxBackups int
}

// loadJSONConfig loads configuration from knowledge-graph.config.json
// Returns nil if file doesn't exist or cannot be read
func loadJSONConfig() *JSONConfig {
	// Determine path to project root (where knowledge-graph.config.json is located)
	// Try several possible file locations
	possiblePaths := []string{
		"knowledge-graph.config.json", // current directory
	}

	// Add path relative to this file location (backend/internal/config)
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		// From project root: backend/internal/config -> ../../../knowledge-graph.config.json
		configDir := filepath.Dir(filename)
		projectRoot := filepath.Join(configDir, "..", "..", "..")
		possiblePaths = append(possiblePaths, filepath.Join(projectRoot, "knowledge-graph.config.json"))
	}

	var data []byte
	var err error

	for _, path := range possiblePaths {
		data, err = os.ReadFile(path)
		if err == nil {
			// MODEL-2-REGEN-1: абсолютный путь — контрольная регенерация 2026-12-31
			// молча прочитала чужой застывший конфиг из CWD, а относительная форма
			// «knowledge-graph.config.json» в логе не позволяла это увидеть.
			display := path
			if abs, absErr := filepath.Abs(path); absErr == nil {
				display = abs
			}
			log.Printf("[Config] Loading JSON config from: %s", display)
			break
		}
	}

	if err != nil {
		// Try to load configuration from separate config/*.json files
		configDir := filepath.Join(filepath.Dir(filename), "..", "..", "..", "config")
		if mergedConfig := loadJSONConfigParts(configDir); mergedConfig != nil {
			log.Printf("[Config] Loaded JSON config from folder: %s", configDir)
			return mergedConfig
		}

		log.Printf("[Config] knowledge-graph.config.json not found, using env vars only")
		return nil
	}

	// CONFIG-1: unmarshal onto a struct pre-seeded with the built-in defaults —
	// keys the file omits keep their defaults instead of silently becoming
	// zero values; values the file sets (including explicit 0/false/"") apply.
	jsonCfg := defaultJSONConfig()
	if err := json.Unmarshal(data, jsonCfg); err != nil {
		log.Printf("[Config] Failed to parse knowledge-graph.config.json: %v, using env vars only", err)
		return nil
	}

	log.Printf("[Config] JSON config loaded successfully")
	return jsonCfg
}

// Load loads configuration from environment variables.
// If a variable is not set, the default value from JSON config is used (if available),
// otherwise the built-in default value is used.
// For required variables (DatabaseURL), mustGetEnv is used.
func loadJSONConfigParts(configDir string) *JSONConfig {
	stat, err := os.Stat(configDir)
	if err != nil || !stat.IsDir() {
		return nil
	}

	entries, err := os.ReadDir(configDir)
	if err != nil {
		log.Printf("[Config] Failed to read config dir %s: %v", configDir, err)
		return nil
	}

	merged := map[string]any{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		filePath := filepath.Join(configDir, entry.Name())
		raw, err := os.ReadFile(filePath)
		if err != nil {
			log.Printf("[Config] Failed to read config part %s: %v", filePath, err)
			return nil
		}

		var part map[string]any
		if err := json.Unmarshal(raw, &part); err != nil {
			log.Printf("[Config] Failed to parse config part %s: %v", filePath, err)
			return nil
		}

		merged = mergeJSONObjects(merged, part)
	}

	// Same pre-seed as the single-file path — merged parts may omit keys too.
	jsonCfg := defaultJSONConfig()
	if err := json.Unmarshal([]byte(mustJSON(merged)), jsonCfg); err != nil {
		log.Printf("[Config] Failed to unmarshal merged config parts: %v", err)
		return nil
	}

	return jsonCfg
}

func mergeJSONObjects(dst, src map[string]any) map[string]any {
	for key, srcValue := range src {
		if dstValue, ok := dst[key]; ok && isMap(dstValue) && isMap(srcValue) {
			dst[key] = mergeJSONObjects(dstValue.(map[string]any), srcValue.(map[string]any))
			continue
		}
		dst[key] = srcValue
	}
	return dst
}

func isMap(value any) bool {
	_, ok := value.(map[string]any)
	return ok
}

func mustJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func (c *Config) IsTest() bool       { return c.AppEnv == "test" }
func (c *Config) IsProduction() bool { return c.AppEnv == "production" }

func Load() (*Config, error) {
	// Load JSON config as source of default values
	return resolveConfig(loadJSONConfig())
}

// resolveConfig builds the effective Config: env vars win over JSON fields,
// JSON fields over built-in defaults. It is split from Load so tests can
// compare the nil-config path against a defaults-seeded struct — the drift
// guard for defaultJSONConfig.
func resolveConfig(jsonCfg *JSONConfig) (*Config, error) {
	cfg := &Config{
		// App environment (env > JSON > development)
		AppEnv: getEnv("APP_ENV", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.AppEnv }, "development")),

		// Server
		SystemLogLevel:               getEnv("SYSTEM_LOG_LEVEL", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.SystemLogLevel }, "info")),
		EventLogRetentionDays:        getIntEnv("EVENT_LOG_RETENTION_DAYS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.EventLogRetentionDays }, 30)),
		ServerPort:                   getEnv("SERVER_PORT", "8080"),
		ServerRateLimitEnabled:       getBoolEnv("SERVER_RATE_LIMIT_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Server.RateLimit.Enabled }, true)),
		ServerRateLimitRequests:      getIntEnv("SERVER_RATE_LIMIT_REQUESTS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Server.RateLimit.Requests }, 100)),
		ServerRateLimitWindowSeconds: getIntEnv("SERVER_RATE_LIMIT_WINDOW_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Server.RateLimit.WindowSeconds }, 60)),
		ServerRateLimitEndpoints:     nil, // Loaded separately below
		ServerFallbackPorts:          nil, // Loaded separately below

		// Database
		DatabaseURL:               "", // Will be set below after error check
		DatabaseRetryMaxAttempts:  getIntEnv("DATABASE_RETRY_MAX_ATTEMPTS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.RetryMaxAttempts }, 3)),
		DatabaseRetryDelaySeconds: getIntEnv("DATABASE_RETRY_DELAY_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.RetryDelaySeconds }, 5)),
		MigrationsFailOnError:     getBoolEnv("MIGRATIONS_FAIL_ON_ERROR", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Database.MigrationsFailOnError }, false)),

		// Database connection pool
		DatabasePoolMaxOpenConns:           getIntEnv("POSTGRES_MAX_OPEN_CONNS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.Pool.MaxOpenConns }, 25)),
		DatabasePoolMaxIdleConns:           getIntEnv("POSTGRES_MAX_IDLE_CONNS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.Pool.MaxIdleConns }, 5)),
		DatabasePoolConnMaxLifetimeSeconds: getIntEnv("POSTGRES_CONN_MAX_LIFETIME_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.Pool.ConnMaxLifetimeSeconds }, 300)),
		DatabasePoolConnMaxIdleTimeSeconds: getIntEnv("POSTGRES_CONN_MAX_IDLE_TIME_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.Pool.ConnMaxIdleTimeSeconds }, 60)),
		DatabasePoolStatsIntervalSeconds:   getIntEnv("POSTGRES_POOL_STATS_INTERVAL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Database.Pool.StatsIntervalSeconds }, 300)),

		// Redis & NLP
		RedisURL:                getEnv("REDIS_URL", "localhost:6379"),
		RedisFlushOnStartup:     getBoolEnv("REDIS_FLUSH_ON_STARTUP", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Redis.FlushOnStartup }, false)),
		EventChannel:            getEnv("EVENT_CHANNEL", "graph:events"),
		OutboxRelayInterval:     time.Duration(getIntEnv("OUTBOX_RELAY_INTERVAL_MS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Outbox.RelayIntervalMs }, 500))) * time.Millisecond,
		OutboxBatchSize:         getIntEnv("OUTBOX_BATCH_SIZE", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Outbox.BatchSize }, 100)),
		OutboxSentRetentionDays: getIntEnv("OUTBOX_SENT_RETENTION_DAYS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Outbox.SentRetentionDays }, 30)),
		NLPServiceURL:           getEnv("NLP_SERVICE_URL", "http://localhost:5000"),
		NLPModelName:            getEnv("NLP_MODEL_NAME", "paraphrase-multilingual-MiniLM-L12-v2"),
		NLPInternalToken:        getEnv("NLP_INTERNAL_TOKEN", ""),

		// Search
		SearchFulltextLanguages: getJSONStringSliceOrDefault(jsonCfg, func(j *JSONConfig) []string { return j.Backend.Search.FulltextLanguages }, slices.Clone(defaultFulltextLanguages)),
		SearchRankingWeights:    nil, // Loaded separately below
		SearchFallbackToILike:   getBoolEnv("SEARCH_FALLBACK_TO_ILIKE", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Search.FallbackToILike }, true)),

		// Recommendation settings (env var > JSON config > built-in default)
		RecommendationAlpha:      getFloatEnv("RECOMMENDATION_ALPHA", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.Alpha }, 0.5)),
		RecommendationBeta:       getFloatEnv("RECOMMENDATION_BETA", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.Beta }, 0.5)),
		RecommendationDepth:      getIntEnv("RECOMMENDATION_DEPTH", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.Depth }, 3)),
		RecommendationDecay:      getFloatEnv("RECOMMENDATION_DECAY", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.Decay }, 0.5)),
		RecommendationCacheTTL:   time.Duration(getIntEnv("RECOMMENDATION_CACHE_TTL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.CacheTTLSeconds }, 300))) * time.Second,
		EmbeddingSimilarityLimit: getIntEnv("EMBEDDING_SIMILARITY_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Embedding.SimilarityLimit }, 30)),

		// Graph loading
		GraphLoadDepth: getIntEnv("GRAPH_LOAD_DEPTH", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Graph.LoadDepth }, 2)),

		// Pagination
		PaginationDefaultLimit: getIntEnv("PAGINATION_DEFAULT_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Pagination.DefaultLimit }, 20)),
		PaginationMaxLimit:     getIntEnv("PAGINATION_MAX_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Pagination.MaxLimit }, 100)),

		// Graph API limits
		GraphDefaultLimit:     getIntEnv("GRAPH_DEFAULT_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Graph.DefaultLimit }, 100)),
		GraphMaxLimit:         getIntEnv("GRAPH_MAX_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Graph.MaxLimit }, 1000)),
		GraphLinkDefaultLimit: getIntEnv("GRAPH_LINK_DEFAULT_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Graph.LinkDefaultLimit }, 500)),
		GraphLinkMaxLimit:     getIntEnv("GRAPH_LINK_MAX_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Graph.LinkMaxLimit }, 5000)),

		// Graph service integration
		GraphServiceURL:           getEnv("GRAPH_SERVICE_URL", "http://graph-service:9091"),
		GraphServiceInternalToken: getEnv("GRAPH_SERVICE_INTERNAL_TOKEN", ""),
		GraphServiceTimeout:       time.Duration(getIntEnv("GRAPH_SERVICE_TIMEOUT_SECONDS", 5)) * time.Second,

		// New parameters
		RecommendationGamma:                   getFloatEnv("RECOMMENDATION_GAMMA", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.Gamma }, 0.2)),
		BFSAggregation:                        getEnv("BFS_AGGREGATION", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Recommendation.BFSAggregation }, "max")),
		BFSNormalize:                          getBoolEnv("BFS_NORMALIZE", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Recommendation.BFSNormalize }, true)),
		RecommendationTopN:                    getIntEnv("RECOMMENDATION_TOP_N", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.TopN }, 20)),
		RecommendationTaskDelaySeconds:        getIntEnv("RECOMMENDATION_TASK_DELAY_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.TaskDelaySeconds }, 5)),
		RecommendationBatchRateLimit:          getIntEnv("RECOMMENDATION_BATCH_RATE_LIMIT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.BatchRateLimit }, 10)),
		RecommendationFallbackEnabled:         getBoolEnv("RECOMMENDATION_FALLBACK_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Recommendation.FallbackEnabled }, true)),
		RecommendationFallbackTTL:             time.Duration(getIntEnv("RECOMMENDATION_FALLBACK_TTL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Recommendation.FallbackTTLSeconds }, 3600))) * time.Second,
		RecommendationFallbackSemanticEnabled: getBoolEnv("RECOMMENDATION_FALLBACK_SEMANTIC_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Recommendation.FallbackSemanticEnabled }, true)),
		RecommendationKeywordEnabled:          getBoolEnv("RECOMMENDATION_KEYWORD_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Recommendation.KeywordEnabled }, true)),
		GammaLinkMinScore:                     resolveGammaLinkMinScore(jsonCfg),
		GammaLinkMaxNeighbors:                 resolveGammaLinkMaxNeighbors(jsonCfg),
		RecommendationKeywordSimilarityMethod: getEnv("RECOMMENDATION_KEYWORD_SIMILARITY_METHOD", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Recommendation.KeywordSimilarityMethod }, "jaccard")),
		RecommendationKeywordTverskyAlpha:     getFloatEnv("RECOMMENDATION_KEYWORD_TVERSKY_ALPHA", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.KeywordTverskyAlpha }, 0.5)),
		RecommendationKeywordTverskyBeta:      getFloatEnv("RECOMMENDATION_KEYWORD_TVERSKY_BETA", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.Backend.Recommendation.KeywordTverskyBeta }, 0.5)),
		AsynqConcurrency:                      getIntEnv("ASYNQ_CONCURRENCY", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Asynq.Concurrency }, 10)),
		AsynqQueueDefault:                     getIntEnv("ASYNQ_QUEUE_DEFAULT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Asynq.QueueDefault }, 1)),
		AsynqQueueMaxLen:                      getIntEnv("ASYNQ_QUEUE_MAX_LEN", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Asynq.QueueMaxLen }, 10000)),

		// MongoDB configuration
		MongoDBURL:      getEnv("MONGO_URL", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.MongoDB.URL }, "mongodb://localhost:27017")),
		MongoDBDatabase: getEnv("MONGO_DATABASE", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.MongoDB.Database }, "knowledge_graph")),

		// NLP-4 pipeline flags
		NLPPipelineEnabled:        getBoolEnv("NLP_PIPELINE_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.NLP.Pipeline.Enabled }, false)),
		NLPHistoryEnabled:         getBoolEnv("NLP_HISTORY_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.NLP.History.Enabled }, true)),
		NLPNormalizationMinCosine: resolveNormalizationMinCosine(jsonCfg),

		// NOTE-QUALITY-1
		NLPQualityEnabled:              getBoolEnv("NLP_QUALITY_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.NLP.Quality.Enabled }, false)),
		NLPQualityCollectionProseShare: getFloatEnv("NLP_QUALITY_COLLECTION_PROSE_SHARE", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.NLP.Quality.CollectionProseShare }, 0.3)),
		NLPQualityCollectionMinLinks:   getIntEnv("NLP_QUALITY_COLLECTION_MIN_LINKS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.NLP.Quality.CollectionMinLinks }, 3)),
		NLPQualitySentenceMinWords:     getIntEnv("NLP_QUALITY_SENTENCE_MIN_WORDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.NLP.Quality.SentenceMinWords }, 4)),
		NLPQualityFragmentMaxWords:     getIntEnv("NLP_QUALITY_FRAGMENT_MAX_WORDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.NLP.Quality.FragmentMaxWords }, 3)),
		NLPQualityMojibakeShare:        getFloatEnv("NLP_QUALITY_MOJIBAKE_SHARE", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 { return j.NLP.Quality.MojibakeShare }, 0.01)),
		NLPQualityLegacyTruncatedRunes: getIntEnv("NLP_QUALITY_LEGACY_TRUNCATED_RUNES", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.NLP.Quality.LegacyTruncatedRunes }, 4990)),

		// Auth / App configuration
		FrontendURL:                  getEnv("FRONTEND_URL", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.FrontendURL }, "")),
		JWTSecret:                    getEnv("JWT_SECRET", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.JWTSecret }, "")),
		JWTAccessTTL:                 time.Duration(getIntEnv("JWT_ACCESS_TTL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.JWTAccessTTLSeconds }, 900))) * time.Second,
		JWTRefreshTTL:                time.Duration(getIntEnv("JWT_REFRESH_TTL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.JWTRefreshTTLSeconds }, 604800))) * time.Second,
		Argon2Time:                   getUint32Env("ARGON2_TIME", getJSONUint32OrDefault(jsonCfg, func(j *JSONConfig) uint32 { return j.Backend.Auth.Argon2Time }, 3)),
		Argon2Memory:                 getUint32Env("ARGON2_MEMORY", getJSONUint32OrDefault(jsonCfg, func(j *JSONConfig) uint32 { return j.Backend.Auth.Argon2Memory }, 65536)),
		Argon2Threads:                getUint8Env("ARGON2_THREADS", getJSONUint8OrDefault(jsonCfg, func(j *JSONConfig) uint8 { return j.Backend.Auth.Argon2Threads }, 4)),
		APIKeyEnabled:                getBoolEnv("API_KEY_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.APIKeyEnabled }, true)),
		StaticAPIKey:                 getEnv("STATIC_API_KEY", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.StaticAPIKey }, "")),
		SkipAuth:                     getBoolEnv("SKIP_AUTH", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.SkipAuth }, false)),
		YandexClientID:               getEnv("YANDEX_CLIENT_ID", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.YandexClientID }, "")),
		YandexClientSecret:           getEnv("YANDEX_CLIENT_SECRET", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.YandexClientSecret }, "")),
		PKCEEnabled:                  getBoolEnv("PKCE_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.PKCEEnabled }, true)),
		PKCECodeChallengeLength:      getIntEnv("PKCE_CODE_CHALLENGE_LENGTH", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.PKCECodeChallengeLength }, 128)),
		SMTPHost:                     getEnv("SMTP_HOST", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.SMTPHost }, "")),
		SMTPPort:                     getIntEnv("SMTP_PORT", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.SMTPPort }, 587)),
		SMTPUser:                     getEnv("SMTP_USER", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.SMTPUser }, "")),
		SMTPPassword:                 getEnv("SMTP_PASSWORD", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.SMTPPassword }, "")),
		SMTPFrom:                     getEnv("SMTP_FROM", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backend.Auth.SMTPFrom }, "noreply@example.com")),
		PasswordResetTTL:             time.Duration(getIntEnv("PASSWORD_RESET_TTL_SECONDS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.PasswordResetTTLSeconds }, 900))) * time.Second,
		PasswordPolicyMinLength:      getIntEnv("PASSWORD_POLICY_MIN_LENGTH", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backend.Auth.PasswordPolicyMinLength }, 10)),
		PasswordPolicyRequireUpper:   getBoolEnv("PASSWORD_POLICY_REQUIRE_UPPER", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.PasswordPolicyRequireUpper }, true)),
		PasswordPolicyRequireLower:   getBoolEnv("PASSWORD_POLICY_REQUIRE_LOWER", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.PasswordPolicyRequireLower }, true)),
		PasswordPolicyRequireDigit:   getBoolEnv("PASSWORD_POLICY_REQUIRE_DIGIT", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.PasswordPolicyRequireDigit }, true)),
		PasswordPolicyRequireSpecial: getBoolEnv("PASSWORD_POLICY_REQUIRE_SPECIAL", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backend.Auth.PasswordPolicyRequireSpecial }, true)),

		// Backup configuration
		BackupEnabled:          getBoolEnv("BACKUP_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backup.Enabled }, false)),
		BackupCloudEnabled:     getBoolEnv("BACKUP_CLOUD_ENABLED", getJSONBoolOrDefault(jsonCfg, func(j *JSONConfig) bool { return j.Backup.Cloud.Enabled }, false)),
		BackupCloudProvider:    getEnv("BACKUP_CLOUD_PROVIDER", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backup.Cloud.Provider }, "r2")),
		BackupLocalPath:        getEnv("BACKUP_LOCAL_PATH", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backup.LocalPath }, "./backups")),
		BackupSchedule:         getEnv("BACKUP_SCHEDULE", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backup.Schedule }, "0 2 * * *")),
		BackupRetentionDays:    getIntEnv("BACKUP_RETENTION_DAYS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backup.RetentionDays }, 7)),
		BackupYandexOAuthToken: getEnv("BACKUP_YANDEX_OAUTH_TOKEN", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backup.Cloud.Yandex.OAuthToken }, "")),
		BackupYandexFolder:     getEnv("BACKUP_YANDEX_FOLDER", getJSONStringOrDefault(jsonCfg, func(j *JSONConfig) string { return j.Backup.Cloud.Yandex.BackupFolder }, "/KnowledgeGraphBackups")),
		BackupYandexMaxBackups: getIntEnv("BACKUP_YANDEX_MAX_BACKUPS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int { return j.Backup.Cloud.Yandex.MaxBackups }, 10)),
	}

	// Load complex types from JSON (no env var override for these)
	if jsonCfg != nil {
		cfg.ServerRateLimitEndpoints = getJSONIntMapOrDefault(jsonCfg, func(j *JSONConfig) map[string]int { return j.Backend.Server.RateLimit.Endpoints }, maps.Clone(defaultRateLimitEndpoints))
		cfg.ServerFallbackPorts = getJSONStringSliceOrDefault(jsonCfg, func(j *JSONConfig) []string { return j.Backend.Server.RateLimit.FallbackPorts }, slices.Clone(defaultFallbackPorts))
		cfg.SearchRankingWeights = getJSONFloatMapOrDefault(jsonCfg, func(j *JSONConfig) map[string]float64 { return j.Backend.Search.RankingWeights }, maps.Clone(defaultRankingWeights))
	} else {
		// Set defaults when no JSON config
		cfg.ServerRateLimitEndpoints = maps.Clone(defaultRateLimitEndpoints)
		cfg.ServerFallbackPorts = slices.Clone(defaultFallbackPorts)
		cfg.SearchRankingWeights = maps.Clone(defaultRankingWeights)
	}

	// Load required environment variable
	dbURL, err := mustGetEnv("DATABASE_URL")
	if err != nil {
		return nil, err
	}
	cfg.DatabaseURL = dbURL

	if cfg.JWTSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET must be set via environment variable or configuration")
	}

	if cfg.SkipAuth && !cfg.IsTest() {
		return nil, fmt.Errorf("SKIP_AUTH=true is only allowed when APP_ENV=test; current APP_ENV=%s", cfg.AppEnv)
	}

	return cfg, nil
}

// resolveGammaLinkMinScore wires env -> JSON -> default 0.42 (owner decision
// 157, MODEL-2-CAL-2), plus a guard: an explicit non-positive value would
// silently link every note to any neighbour — the exact failure the threshold
// exists to prevent — so it is clamped to the default with a log line.
// (A *missing* key no longer reaches here as zero: defaultJSONConfig seeds
// before unmarshal, CONFIG-1.)
func resolveGammaLinkMinScore(jsonCfg *JSONConfig) float64 {
	const fallback = 0.42
	v := getFloatEnv("GAMMA_LINK_MIN_SCORE", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 {
		return j.Backend.Recommendation.GammaLinkMinScore
	}, fallback))
	if v <= 0 {
		log.Printf("[Config] gamma_link_min_score resolved to %v (non-positive); using default %v", v, fallback)
		return fallback
	}
	return v
}

// resolveGammaLinkMaxNeighbors wires env -> JSON -> default 6 (MODEL-2-CAL-2
// п.7): the true ceiling of distinct gamma neighbours per note. Zero and
// negative values roll back to 6 with a log line — a non-positive cap would
// silently disable all automatic linking.
func resolveGammaLinkMaxNeighbors(jsonCfg *JSONConfig) int {
	const fallback = 6
	v := getIntEnv("GAMMA_LINK_MAX_NEIGHBORS", getJSONIntOrDefault(jsonCfg, func(j *JSONConfig) int {
		return j.Backend.Recommendation.GammaLinkMaxNeighbors
	}, fallback))
	if v <= 0 {
		log.Printf("[Config] gamma_link_max_neighbors resolved to %v (non-positive); using default %v", v, fallback)
		return fallback
	}
	return v
}

// resolveNormalizationMinCosine wires env -> JSON -> default 0.7, clamped to
// (0, 1]: a threshold outside the cosine range would either roll back every
// note (>1) or never fire (<=0) — both silently disable the guard it exists
// to provide. Same reasoning as resolveGammaLinkMinScore.
func resolveNormalizationMinCosine(jsonCfg *JSONConfig) float64 {
	const fallback = 0.7
	v := getFloatEnv("NLP_NORMALIZATION_MIN_COSINE", getJSONFloatOrDefault(jsonCfg, func(j *JSONConfig) float64 {
		return j.NLP.Normalization.MinCosine
	}, fallback))
	if v <= 0 || v > 1 {
		log.Printf("[Config] nlp.normalization.min_cosine resolved to %v (out of (0,1]); using default %v", v, fallback)
		return fallback
	}
	return v
}

// Shared defaults for JSON config's complex types — one source for the
// no-file path (resolveConfig else-branch), the seeded struct, and the helper
// fallback argument.
var (
	defaultRateLimitEndpoints = map[string]int{
		"notes_create": 30,
		"links_create": 50,
		"notes_update": 20,
	}
	defaultFallbackPorts  = []string{"8081", "8082"}
	defaultRankingWeights = map[string]float64{
		"russian": 1.0,
		"simple":  1.0,
	}
	defaultFulltextLanguages = []string{"russian", "simple"}
)

// defaultJSONConfig returns a JSONConfig pre-seeded with every built-in
// default. Unmarshalling a config file on top of it leaves absent keys at
// their defaults instead of the zero value — the failure behind CONFIG-1,
// where a loaded JSON silently zeroed every key it did not mention. Fields
// whose default IS the zero value ("" / false / 0) are not listed.
func defaultJSONConfig() *JSONConfig {
	cfg := &JSONConfig{}

	cfg.Backend.AppEnv = "development"
	cfg.Backend.SystemLogLevel = "info"
	cfg.Backend.EventLogRetentionDays = 30
	cfg.Backend.Server.RateLimit.Enabled = true
	cfg.Backend.Server.RateLimit.Requests = 100
	cfg.Backend.Server.RateLimit.WindowSeconds = 60
	// Cloned: json.Unmarshal merges maps and may replace slices in place —
	// the package-level defaults must never be mutated through a loaded config.
	cfg.Backend.Server.RateLimit.Endpoints = maps.Clone(defaultRateLimitEndpoints)
	cfg.Backend.Server.RateLimit.FallbackPorts = slices.Clone(defaultFallbackPorts)

	cfg.Backend.Database.RetryMaxAttempts = 3
	cfg.Backend.Database.RetryDelaySeconds = 5
	cfg.Backend.Database.Pool.MaxOpenConns = 25
	cfg.Backend.Database.Pool.MaxIdleConns = 5
	cfg.Backend.Database.Pool.ConnMaxLifetimeSeconds = 300
	cfg.Backend.Database.Pool.ConnMaxIdleTimeSeconds = 60
	cfg.Backend.Database.Pool.StatsIntervalSeconds = 300

	cfg.Backend.Search.FulltextLanguages = slices.Clone(defaultFulltextLanguages)
	cfg.Backend.Search.RankingWeights = maps.Clone(defaultRankingWeights)
	cfg.Backend.Search.FallbackToILike = true

	cfg.Backend.Recommendation.Depth = 3
	cfg.Backend.Recommendation.Decay = 0.5
	cfg.Backend.Recommendation.TopN = 20
	cfg.Backend.Recommendation.Alpha = 0.5
	cfg.Backend.Recommendation.Beta = 0.5
	cfg.Backend.Recommendation.Gamma = 0.2
	cfg.Backend.Recommendation.CacheTTLSeconds = 300
	cfg.Backend.Recommendation.TaskDelaySeconds = 5
	cfg.Backend.Recommendation.BatchRateLimit = 10
	cfg.Backend.Recommendation.FallbackEnabled = true
	cfg.Backend.Recommendation.FallbackTTLSeconds = 3600
	cfg.Backend.Recommendation.FallbackSemanticEnabled = true
	cfg.Backend.Recommendation.KeywordEnabled = true
	cfg.Backend.Recommendation.BFSAggregation = "max"
	cfg.Backend.Recommendation.BFSNormalize = true
	cfg.Backend.Recommendation.KeywordSimilarityMethod = "jaccard"
	cfg.Backend.Recommendation.KeywordTverskyAlpha = 0.5
	cfg.Backend.Recommendation.KeywordTverskyBeta = 0.5
	cfg.Backend.Recommendation.GammaLinkMinScore = 0.42
	cfg.Backend.Recommendation.GammaLinkMaxNeighbors = 6

	cfg.Backend.Pagination.DefaultLimit = 20
	cfg.Backend.Pagination.MaxLimit = 100

	cfg.Backend.Graph.LoadDepth = 2
	cfg.Backend.Graph.DefaultLimit = 100
	cfg.Backend.Graph.MaxLimit = 1000
	cfg.Backend.Graph.LinkDefaultLimit = 500
	cfg.Backend.Graph.LinkMaxLimit = 5000

	cfg.Backend.Embedding.SimilarityLimit = 30

	cfg.Backend.Asynq.Concurrency = 10
	cfg.Backend.Asynq.QueueDefault = 1
	cfg.Backend.Asynq.QueueMaxLen = 10000

	cfg.Backend.Outbox.RelayIntervalMs = 500
	cfg.Backend.Outbox.BatchSize = 100
	cfg.Backend.Outbox.SentRetentionDays = 30

	cfg.Backend.Auth.JWTAccessTTLSeconds = 900
	cfg.Backend.Auth.JWTRefreshTTLSeconds = 604800
	cfg.Backend.Auth.Argon2Time = 3
	cfg.Backend.Auth.Argon2Memory = 65536
	cfg.Backend.Auth.Argon2Threads = 4
	cfg.Backend.Auth.APIKeyEnabled = true
	cfg.Backend.Auth.PKCEEnabled = true
	cfg.Backend.Auth.PKCECodeChallengeLength = 128
	cfg.Backend.Auth.SMTPPort = 587
	cfg.Backend.Auth.SMTPFrom = "noreply@example.com"
	cfg.Backend.Auth.PasswordResetTTLSeconds = 900
	cfg.Backend.Auth.PasswordPolicyMinLength = 10
	cfg.Backend.Auth.PasswordPolicyRequireUpper = true
	cfg.Backend.Auth.PasswordPolicyRequireLower = true
	cfg.Backend.Auth.PasswordPolicyRequireDigit = true
	cfg.Backend.Auth.PasswordPolicyRequireSpecial = true

	cfg.MongoDB.URL = "mongodb://localhost:27017"
	cfg.MongoDB.Database = "knowledge_graph"

	cfg.NLP.History.Enabled = true
	cfg.NLP.Normalization.MinCosine = 0.7

	cfg.NLP.Quality.CollectionProseShare = 0.3
	cfg.NLP.Quality.CollectionMinLinks = 3
	cfg.NLP.Quality.SentenceMinWords = 4
	cfg.NLP.Quality.FragmentMaxWords = 3
	cfg.NLP.Quality.MojibakeShare = 0.01
	cfg.NLP.Quality.LegacyTruncatedRunes = 4990

	cfg.Backup.Cloud.Provider = "r2"
	cfg.Backup.LocalPath = "./backups"
	cfg.Backup.Schedule = "0 2 * * *"
	cfg.Backup.RetentionDays = 7
	cfg.Backup.Cloud.Yandex.BackupFolder = "/KnowledgeGraphBackups"
	cfg.Backup.Cloud.Yandex.MaxBackups = 10

	return cfg
}

// Helper functions for JSON config with fallbacks
func getJSONIntOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) int, defaultValue int) int {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}

func getJSONFloatOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) float64, defaultValue float64) float64 {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}

func getJSONStringOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) string, defaultValue string) string {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}

func getJSONBoolOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) bool, defaultValue bool) bool {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}

func getJSONStringSliceOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) []string, defaultValue []string) []string {
	if jsonCfg == nil {
		return defaultValue
	}
	result := getter(jsonCfg)
	if result == nil {
		return defaultValue
	}
	return result
}

func getJSONIntMapOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) map[string]int, defaultValue map[string]int) map[string]int {
	if jsonCfg == nil {
		return defaultValue
	}
	result := getter(jsonCfg)
	if result == nil {
		return defaultValue
	}
	return result
}

func getJSONFloatMapOrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) map[string]float64, defaultValue map[string]float64) map[string]float64 {
	if jsonCfg == nil {
		return defaultValue
	}
	result := getter(jsonCfg)
	if result == nil {
		return defaultValue
	}
	return result
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func mustGetEnv(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("required environment variable %s is not set", key)
	}
	return value, nil
}

func getIntEnv(key string, defaultValue int) int {
	if str := os.Getenv(key); str != "" {
		if val, err := strconv.Atoi(str); err == nil {
			return val
		}
	}
	return defaultValue
}

func getFloatEnv(key string, defaultValue float64) float64 {
	if str := os.Getenv(key); str != "" {
		if val, err := strconv.ParseFloat(str, 64); err == nil {
			return val
		}
	}
	return defaultValue
}

func getBoolEnv(key string, defaultValue bool) bool {
	if str := os.Getenv(key); str != "" {
		if val, err := strconv.ParseBool(str); err == nil {
			return val
		}
	}
	return defaultValue
}

func getUint32Env(key string, defaultValue uint32) uint32 {
	if str := os.Getenv(key); str != "" {
		if val, err := strconv.ParseUint(str, 10, 32); err == nil {
			return uint32(val)
		}
	}
	return defaultValue
}

func getUint8Env(key string, defaultValue uint8) uint8 {
	if str := os.Getenv(key); str != "" {
		if val, err := strconv.ParseUint(str, 10, 8); err == nil {
			return uint8(val)
		}
	}
	return defaultValue
}

func getJSONUint32OrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) uint32, defaultValue uint32) uint32 {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}

func getJSONUint8OrDefault(jsonCfg *JSONConfig, getter func(*JSONConfig) uint8, defaultValue uint8) uint8 {
	if jsonCfg == nil {
		return defaultValue
	}
	return getter(jsonCfg)
}
