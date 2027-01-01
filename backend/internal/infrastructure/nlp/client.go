package nlp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/redis/go-redis/v9"

	"knowledge-graph/internal/application/common"
)

// Keyword представляет одно ключевое слово с весом
type Keyword struct {
	Keyword string  `json:"keyword"` // canonical lemma
	Surface string  `json:"surface"` // surface form as written in the text
	Weight  float64 `json:"weight"`
}

// KeywordsResult — ответ /extract_keywords: слова + имя экстрактора,
// которым они посчитаны (пишется в note_keywords.extractor).
type KeywordsResult struct {
	Extractor string    `json:"extractor"`
	Keywords  []Keyword `json:"keywords"`
}

// Error is the stable machine-readable classification of an NLP external-call
// failure. The wrapped error keeps the human-readable diagnostic; decision
// events emit only Class/StatusCode/Attempts/Retryable, never Error().
type Error struct {
	Class      string
	StatusCode int
	Attempts   int
	Retryable  bool
	Err        error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func newError(class string, statusCode, attempts int, retryable bool, err error) *Error {
	return &Error{Class: class, StatusCode: statusCode, Attempts: attempts, Retryable: retryable, Err: err}
}

// ErrorClass returns the agreed VERIFY-LOG-1 taxonomy for NLP/external calls.
func ErrorClass(err error) string {
	var nlpErr *Error
	if errors.As(err, &nlpErr) {
		return nlpErr.Class
	}
	return "external_error"
}

// ErrorStatusCode returns the HTTP status when the failure reached NLP.
func ErrorStatusCode(err error) int {
	var nlpErr *Error
	if errors.As(err, &nlpErr) {
		return nlpErr.StatusCode
	}
	return 0
}

// ErrorAttempts returns how many outbound attempts were made before the failure.
func ErrorAttempts(err error) int {
	var nlpErr *Error
	if errors.As(err, &nlpErr) && nlpErr.Attempts > 0 {
		return nlpErr.Attempts
	}
	return 1
}

// ErrorRetryable reports whether retrying the external call can succeed under
// the taxonomy; queue-level retry policy remains owned by worker/asynq.
func ErrorRetryable(err error) bool {
	var nlpErr *Error
	if errors.As(err, &nlpErr) {
		return nlpErr.Retryable
	}
	return true
}

func httpErrorClass(statusCode int) string {
	switch {
	case statusCode == http.StatusTooManyRequests:
		return "rate_limited"
	case statusCode >= 500:
		return "http_5xx"
	case statusCode >= 400:
		return "http_4xx"
	default:
		return "unexpected_status"
	}
}

func retryableHTTPStatus(statusCode int) bool {
	return statusCode == http.StatusTooManyRequests || statusCode >= 500
}

// EmbedResult carries the small amount of outcome metadata needed by decision
// events. The vector itself is never logged.
type EmbedResult struct {
	Embedding []float32
	CacheHit  bool
}

const InternalAuthHeader = "X-Internal-Auth"

// NLPClient — клиент для вызова Python-микросервиса
type NLPClient struct {
	httpClient    *http.Client
	baseURL       string
	redis         *redis.Client
	cacheTTL      time.Duration
	internalToken string
	maxRetries    uint64
	retryDelay    time.Duration
}

// NewNLPClient создаёт новый клиент
// redisClient может быть nil, тогда кэширование отключено
func NewNLPClient(baseURL string, redisClient *redis.Client, cacheTTL time.Duration, internalToken string) *NLPClient {
	return &NLPClient{
		httpClient:    &http.Client{Timeout: 10 * time.Second},
		baseURL:       baseURL,
		redis:         redisClient,
		cacheTTL:      cacheTTL,
		internalToken: internalToken,
		maxRetries:    3,
		retryDelay:    1 * time.Second,
	}
}

// NewMockNLPClient создаёт mock клиент для тестирования
// Возвращает предопределенные keywords и embedding без HTTP запросов
func NewMockNLPClient() *NLPClient {
	return &NLPClient{
		httpClient: &http.Client{Timeout: 10 * time.Second},
		baseURL:    "mock://nlp",
		redis:      nil,
		cacheTTL:   0,
		maxRetries: 0,
		retryDelay: 0,
	}
}

// requestBuilder создаёт новый HTTP запрос с заданным телом
type requestBuilder func() (*http.Request, error)

// doWithRetry выполняет HTTP запрос с retry логикой и exponential backoff
func (c *NLPClient) doWithRetry(ctx context.Context, buildReq requestBuilder) (*http.Response, error) {
	var resp *http.Response
	var lastErr error
	attempts := 0

	// Настраиваем exponential backoff
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = c.retryDelay
	b.MaxInterval = 5 * time.Second
	b.MaxElapsedTime = 15 * time.Second

	op := func() error {
		attempts++
		// Создаём новый запрос для каждой попытки
		req, err := buildReq()
		if err != nil {
			return backoff.Permanent(newError("request_build_error", 0, attempts, false, err))
		}

		resp, err = c.httpClient.Do(req)
		if err != nil {
			lastErr = newError("transport_error", 0, attempts, true, fmt.Errorf("http request failed: %w", err))
			return lastErr
		}

		// Retry on 5xx errors and 429 (rate limit)
		if resp.StatusCode >= 500 || resp.StatusCode == 429 {
			resp.Body.Close()
			lastErr = newError(httpErrorClass(resp.StatusCode), resp.StatusCode, attempts, true, fmt.Errorf("nlp service returned %d", resp.StatusCode))
			return lastErr
		}

		return nil
	}

	notify := func(err error, duration time.Duration) {
		fmt.Printf("[NLP] Retry after %v: %v\n", duration, err)
	}

	// Выполняем с retry
	if err := backoff.RetryNotify(op, backoff.WithMaxRetries(b, c.maxRetries), notify); err != nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, err
	}

	return resp, nil
}

func setRequestCorrelationHeader(ctx context.Context, req *http.Request) {
	if requestID := common.RequestIDFromContext(ctx); requestID != "" {
		req.Header.Set(common.RequestIDHeader, requestID)
	}
}

func (c *NLPClient) setInternalAuthHeader(req *http.Request) {
	if c.internalToken != "" {
		req.Header.Set(InternalAuthHeader, c.internalToken)
	}
}

// ExtractKeywords вызывает /extract_keywords и возвращает список ключевых слов
// вместе с именем экстрактора, которым они посчитаны.
func (c *NLPClient) ExtractKeywords(ctx context.Context, text string, title string, topN int) (*KeywordsResult, error) {
	reqBody := map[string]interface{}{
		"text":  text,
		"title": title,
		"top_n": topN,
	}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	buildReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/extract_keywords", bytes.NewReader(jsonBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		c.setInternalAuthHeader(req)
		return req, nil
	}

	resp, err := c.doWithRetry(ctx, buildReq)
	if err != nil {
		return nil, fmt.Errorf("http request failed after retries: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			fmt.Printf("Warning: failed to close response body: %v\n", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("nlp service returned %d: %s", resp.StatusCode, body)
	}

	var result KeywordsResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &result, nil
}

// Embed вызывает /embed и возвращает вектор ([]float32)
// Результат кэшируется в Redis (если redisClient передан)
func (c *NLPClient) Embed(ctx context.Context, text string, title string) ([]float32, error) {
	result, err := c.EmbedDetailed(ctx, text, title)
	if err != nil {
		return nil, err
	}
	return result.Embedding, nil
}

// EmbedDetailed is Embed plus outcome metadata for VERIFY-LOG-1. Cache hits
// are explicit because the inventory distinguishes them from network calls.
func (c *NLPClient) EmbedDetailed(ctx context.Context, text string, title string) (*EmbedResult, error) {
	// Проверяем кэш
	if c.redis != nil {
		hash := sha256.Sum256([]byte(title + "\x00" + text))
		key := "embed:" + hex.EncodeToString(hash[:])
		cached, err := c.redis.Get(ctx, key).Bytes()
		if err == nil {
			// десериализуем из JSON
			var embedding []float32
			if err := json.Unmarshal(cached, &embedding); err == nil {
				return &EmbedResult{Embedding: embedding, CacheHit: true}, nil
			}
			// если ошибка декодирования, просто продолжаем
		}
	}

	reqBody := map[string]interface{}{"text": text, "title": title}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, newError("marshal_error", 0, 0, false, fmt.Errorf("failed to marshal request: %w", err))
	}

	buildReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/embed", bytes.NewReader(jsonBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		setRequestCorrelationHeader(ctx, req)
		c.setInternalAuthHeader(req)
		return req, nil
	}

	resp, err := c.doWithRetry(ctx, buildReq)
	if err != nil {
		return nil, fmt.Errorf("http request failed after retries: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			fmt.Printf("Warning: failed to close response body: %v\n", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, newError(httpErrorClass(resp.StatusCode), resp.StatusCode, 1, retryableHTTPStatus(resp.StatusCode), fmt.Errorf("nlp service returned %d: %s", resp.StatusCode, body))
	}

	var result struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, newError("decode_error", resp.StatusCode, 1, false, fmt.Errorf("failed to decode response: %w", err))
	}
	if len(result.Embedding) == 0 {
		return nil, newError("invalid_response", resp.StatusCode, 1, false, fmt.Errorf("nlp service returned empty embedding"))
	}

	// Сохраняем в кэш
	if c.redis != nil {
		hash := sha256.Sum256([]byte(title + "\x00" + text))
		key := "embed:" + hex.EncodeToString(hash[:])
		data, _ := json.Marshal(result.Embedding)
		_ = c.redis.Set(ctx, key, data, c.cacheTTL).Err() // ошибку игнорируем
	}

	return &EmbedResult{Embedding: result.Embedding, CacheHit: false}, nil
}

// Similarity вызывает /similarity и возвращает косинусную близость [0, 1]
// Результат кэшируется в Redis (если redisClient передан)
func (c *NLPClient) Similarity(ctx context.Context, textA, textB string) (float64, error) {
	if textA == "" || textB == "" {
		return 0.0, nil
	}

	// Кэш по детерминированному ключу: лексикографически меньший текст — первый
	a, b := textA, textB
	if textA > textB {
		a, b = textB, textA
	}
	cacheKey := "similarity:" + sha256Hash(a+"\x00"+b)

	if c.redis != nil {
		cached, err := c.redis.Get(ctx, cacheKey).Float64()
		if err == nil {
			return cached, nil
		}
	}

	reqBody := map[string]interface{}{
		"text_a": textA,
		"text_b": textB,
	}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return 0.0, fmt.Errorf("failed to marshal similarity request: %w", err)
	}

	buildReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/similarity", bytes.NewReader(jsonBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		c.setInternalAuthHeader(req)
		return req, nil
	}

	resp, err := c.doWithRetry(ctx, buildReq)
	if err != nil {
		return 0.0, fmt.Errorf("similarity request failed after retries: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			fmt.Printf("Warning: failed to close response body: %v\n", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return 0.0, fmt.Errorf("nlp service returned %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Similarity float64 `json:"similarity"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0.0, fmt.Errorf("failed to decode similarity response: %w", err)
	}

	// Сохраняем в кэш
	if c.redis != nil {
		_ = c.redis.Set(ctx, cacheKey, result.Similarity, c.cacheTTL).Err()
	}

	return result.Similarity, nil
}

// NormalizeChunk — один структурный чанк нормализованного текста (CHUNK-1).
type NormalizeChunk struct {
	Idx         int      `json:"idx"`
	Text        string   `json:"text"`
	HeadingPath []string `json:"heading_path"`
	CharSpan    [2]int   `json:"char_span"`
	TokenCount  int      `json:"token_count"`
	Kind        string   `json:"kind"`
	ForcedSplit bool     `json:"forced_split"`
}

// NormalizeMetrics — метрики одного прохода нормализации.
type NormalizeMetrics struct {
	RawTokens   int      `json:"raw_tokens"`
	NormTokens  int      `json:"norm_tokens"`
	Compression float64  `json:"compression"`
	Iterations  int      `json:"iterations"`
	StopReason  string   `json:"stop_reason"`
	EmbCosine   *float64 `json:"emb_cosine"`
}

// NormalizeResult — ответ /normalize: производный артефакт для Mongo,
// исходный текст заметки им не заменяется.
type NormalizeResult struct {
	NormalizedText  string           `json:"normalized_text"`
	Chunks          []NormalizeChunk `json:"chunks"`
	Metrics         NormalizeMetrics `json:"metrics"`
	RolledBack      bool             `json:"rolled_back"`
	RollbackReason  string           `json:"rollback_reason"`
	Skipped         bool             `json:"skipped"`
	PipelineVersion string           `json:"pipeline_version"`
}

// Normalize вызывает /normalize и возвращает нормализованный текст с чанками.
// Результат не кэшируется — дедупликация происходит на уровне артефактов
// (source_hash), а не на уровне текста.
func (c *NLPClient) Normalize(ctx context.Context, text string, title string) (*NormalizeResult, error) {
	reqBody := map[string]interface{}{
		"text":  text,
		"title": title,
	}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	buildReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/normalize", bytes.NewReader(jsonBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		c.setInternalAuthHeader(req)
		return req, nil
	}

	resp, err := c.doWithRetry(ctx, buildReq)
	if err != nil {
		return nil, fmt.Errorf("http request failed after retries: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			fmt.Printf("Warning: failed to close response body: %v\n", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("nlp service returned %d: %s", resp.StatusCode, body)
	}

	var result NormalizeResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &result, nil
}

// sha256Hash возвращает SHA-256 хеш строки в hex
func sha256Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// HealthCheck проверяет доступность NLP сервиса
func (c *NLPClient) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/health", nil)
	if err != nil {
		return fmt.Errorf("failed to create health request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("nlp health check failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("nlp health check returned status %d", resp.StatusCode)
	}

	return nil
}
