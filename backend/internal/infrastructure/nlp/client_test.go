package nlp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"knowledge-graph/internal/application/common"
)

// TestNLPClient_ExtractKeywords_Success тестирует успешное извлечение ключевых слов
func TestNLPClient_ExtractKeywords_Success(t *testing.T) {
	// Создаём тестовый сервер
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Проверяем метод и путь
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/extract_keywords" {
			t.Errorf("expected /extract_keywords, got %s", r.URL.Path)
		}

		// Проверяем Content-Type
		contentType := r.Header.Get("Content-Type")
		if contentType != "application/json" {
			t.Errorf("expected Content-Type application/json, got %s", contentType)
		}

		// Проверяем тело запроса
		var reqBody map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}

		// Возвращаем тестовый ответ — новый контракт NLP-2: keyword = лемма,
		// surface = форма из текста, extractor = чем посчитано
		response := map[string]interface{}{
			"extractor": "keybert-hybrid-0.9",
			"keywords": []Keyword{
				{Keyword: "machine", Surface: "machine", Weight: 0.8},
				{Keyword: "learning", Surface: "learning", Weight: 0.7},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	// Создаём клиент
	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")

	// Вызываем метод
	ctx := context.Background()
	res, err := client.ExtractKeywords(ctx, "machine learning", "", 5)

	// Проверяем результат
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Extractor != "keybert-hybrid-0.9" {
		t.Errorf("expected extractor 'keybert-hybrid-0.9', got %s", res.Extractor)
	}
	keywords := res.Keywords
	if len(keywords) != 2 {
		t.Errorf("expected 2 keywords, got %d", len(keywords))
	}
	if keywords[0].Keyword != "machine" {
		t.Errorf("expected first keyword 'machine', got %s", keywords[0].Keyword)
	}
	if keywords[0].Surface != "machine" {
		t.Errorf("expected surface 'machine', got %s", keywords[0].Surface)
	}
	if keywords[0].Weight != 0.8 {
		t.Errorf("expected weight 0.8, got %f", keywords[0].Weight)
	}
}

// TestNLPClient_ExtractKeywords_HTTPError тестирует обработку HTTP ошибок
func TestNLPClient_ExtractKeywords_HTTPError(t *testing.T) {
	// Создаём тестовый сервер, возвращающий ошибку
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, err := w.Write([]byte("internal server error"))
		require.NoError(t, err)
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	_, err := client.ExtractKeywords(ctx, "test", "", 5)

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// Проверяем что ошибка содержит информацию о статусе 500
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected error to contain '500', got %v", err)
	}
}

// TestNLPClient_ExtractKeywords_InvalidJSON тестирует обработку невалидного JSON
func TestNLPClient_ExtractKeywords_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte("invalid json"))
		require.NoError(t, err)
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	_, err := client.ExtractKeywords(ctx, "test", "", 5)

	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

// TestNLPClient_Embed_Success тестирует успешное получение эмбеддинга
func TestNLPClient_Embed_Success(t *testing.T) {
	expectedEmbedding := []float32{0.1, 0.2, 0.3, 0.4}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embed" {
			t.Errorf("expected /embed, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}

		response := map[string]interface{}{
			"embedding": expectedEmbedding,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	embedding, err := client.Embed(ctx, "test text", "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(embedding) != len(expectedEmbedding) {
		t.Errorf("expected embedding length %d, got %d", len(expectedEmbedding), len(embedding))
	}
	for i, v := range expectedEmbedding {
		if embedding[i] != v {
			t.Errorf("expected embedding[%d] = %f, got %f", i, v, embedding[i])
		}
	}
}

// TestNLPClient_Embed_SendsTitle проверяет, что title уходит отдельным полем
// (CHUNK-1: сервис инжектирует заголовок в каждый чанк при EMBED_CHUNKING=on)
func TestNLPClient_Embed_SendsTitle(t *testing.T) {
	var gotBody map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"embedding":  []float32{0.1},
			"chunks":     2,
			"no_content": false,
		}))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	_, err := client.Embed(context.Background(), "note body", "Note Title")
	require.NoError(t, err)
	require.Equal(t, "note body", gotBody["text"])
	require.Equal(t, "Note Title", gotBody["title"])
}

// TestNLPClient_ExtractKeywords_SendsTitle проверяет поле title в /extract_keywords
func TestNLPClient_ExtractKeywords_SendsTitle(t *testing.T) {
	var gotBody map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"extractor": "keybert-hybrid-0.9",
			"keywords":  []Keyword{},
		}))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	_, err := client.ExtractKeywords(context.Background(), "note body", "Note Title", 5)
	require.NoError(t, err)
	require.Equal(t, "note body", gotBody["text"])
	require.Equal(t, "Note Title", gotBody["title"])
	require.Equal(t, float64(5), gotBody["top_n"])
}

// TestNLPClient_Embed_CacheHit тестирует получение эмбеддинга из кэша
func TestNLPClient_Embed_CacheHit(t *testing.T) {
	expectedEmbedding := []float32{0.5, 0.6, 0.7}
	callCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		response := map[string]interface{}{
			"embedding": expectedEmbedding,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	// Создаём мок Redis клиента (nil - кэширование отключено для этого теста)
	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	// Первый вызов
	_, err := client.Embed(ctx, "test text", "")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	// Второй вызов с тем же текстом (без кэша Redis должен сделать новый запрос)
	_, err = client.Embed(ctx, "test text", "")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	// Проверяем что сервер был вызван 2 раза (без кэша)
	if callCount != 2 {
		t.Errorf("expected 2 calls without cache, got %d", callCount)
	}
}

// TestNLPClient_Embed_EmptyText тестирует эмбеддинг пустого текста
func TestNLPClient_Embed_EmptyText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"embedding": []float32{0.0, 0.0, 0.0},
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	_, err := client.Embed(ctx, "", "")

	if err != nil {
		t.Fatalf("unexpected error for empty text: %v", err)
	}
}

// TestNLPClient_ExtractKeywords_EmptyResponse тестирует пустой ответ
func TestNLPClient_ExtractKeywords_EmptyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"keywords": []Keyword{},
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	res, err := client.ExtractKeywords(ctx, "test", "", 5)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Keywords) != 0 {
		t.Errorf("expected 0 keywords, got %d", len(res.Keywords))
	}
}

func TestNLPClient_InternalAuthHeader_AllProtectedMethods(t *testing.T) {
	const token = "client-internal-secret"
	seen := make(map[string]string)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = r.Header.Get(InternalAuthHeader)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/extract_keywords":
			_, _ = w.Write([]byte(`{"extractor":"test","keywords":[]}`))
		case "/embed":
			_, _ = w.Write([]byte(`{"embedding":[0.1,0.2]}`))
		case "/similarity":
			_, _ = w.Write([]byte(`{"similarity":0.5}`))
		case "/normalize":
			_, _ = w.Write([]byte(`{"normalized_text":"hello","chunks":[],"metrics":{"raw_tokens":1,"norm_tokens":1,"compression":1,"iterations":1,"stop_reason":"skipped_short","emb_cosine":null},"rolled_back":false,"rollback_reason":"","skipped":true,"pipeline_version":"norm-v1"}`))
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, time.Minute, token)
	ctx := context.Background()

	_, err := client.ExtractKeywords(ctx, "hello", "", 5)
	require.NoError(t, err)
	_, err = client.Embed(ctx, "hello", "")
	require.NoError(t, err)
	_, err = client.Similarity(ctx, "a", "b")
	require.NoError(t, err)
	_, err = client.Normalize(ctx, "hello", "")
	require.NoError(t, err)
	require.NoError(t, client.HealthCheck(ctx))

	for _, path := range []string{"/extract_keywords", "/embed", "/similarity", "/normalize"} {
		assert.Equal(t, token, seen[path], path)
	}
	assert.Empty(t, seen["/health"], "health is deliberately unauthenticated")
}

// TestNLPClient_NewNLPClient тестирует создание клиента
func TestNLPClient_NewNLPClient(t *testing.T) {
	client := NewNLPClient("http://localhost:8080", nil, 5*time.Minute, "")

	if client == nil {
		t.Fatal("expected non-nil client")
	}
	if client.baseURL != "http://localhost:8080" {
		t.Errorf("expected baseURL http://localhost:8080, got %s", client.baseURL)
	}
	if client.httpClient == nil {
		t.Error("expected non-nil httpClient")
	}
	if client.httpClient.Timeout != 10*time.Second {
		t.Errorf("expected timeout 10s, got %v", client.httpClient.Timeout)
	}
}

// TestKeywordStruct тестирует структуру Keyword
func TestKeywordStruct(t *testing.T) {
	kw := Keyword{
		Keyword: "test",
		Weight:  0.9,
	}

	if kw.Keyword != "test" {
		t.Errorf("expected keyword 'test', got %s", kw.Keyword)
	}
	if kw.Weight != 0.9 {
		t.Errorf("expected weight 0.9, got %f", kw.Weight)
	}
}

// TestNLPClient_HealthCheck_Success тестирует успешную проверку здоровья NLP сервиса
func TestNLPClient_HealthCheck_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("expected /health, got %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	if err := client.HealthCheck(ctx); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestNLPClient_HealthCheck_Error тестирует ошибку проверки здоровья
func TestNLPClient_HealthCheck_Error(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	if err := client.HealthCheck(ctx); err == nil {
		t.Fatal("expected error")
	}
}

// TestNLPClient_Embed_RedisCache тестирует кэширование эмбеддингов в Redis
func TestNLPClient_Embed_RedisCache(t *testing.T) {
	expectedEmbedding := []float32{0.1, 0.2, 0.3}
	callCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		response := map[string]interface{}{
			"embedding": expectedEmbedding,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	client := NewNLPClient(server.URL, rdb, time.Hour, "")
	ctx := context.Background()

	first, err := client.Embed(ctx, "cached text", "")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	second, err := client.Embed(ctx, "cached text", "")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	if callCount != 1 {
		t.Errorf("expected 1 HTTP call, got %d", callCount)
	}

	if len(first) != len(second) {
		t.Fatalf("embedding lengths differ")
	}
}

// TestNLPClient_Similarity_Success тестирует успешный подсчет схожести
func TestNLPClient_Similarity_Success(t *testing.T) {
	expectedSimilarity := 0.85

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/similarity" {
			t.Errorf("expected /similarity, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		if reqBody["text_a"] != "text a" || reqBody["text_b"] != "text b" {
			t.Errorf("unexpected request body: %v", reqBody)
		}

		response := map[string]interface{}{"similarity": expectedSimilarity}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	similarity, err := client.Similarity(ctx, "text a", "text b")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if similarity != expectedSimilarity {
		t.Errorf("expected similarity %f, got %f", expectedSimilarity, similarity)
	}
}

// TestNLPClient_Similarity_EmptyText тестирует схожесть пустого текста
func TestNLPClient_Similarity_EmptyText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server should not be called for empty text")
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	ctx := context.Background()

	similarity, err := client.Similarity(ctx, "", "text b")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if similarity != 0.0 {
		t.Errorf("expected 0.0 for empty text, got %f", similarity)
	}
}

// TestNLPClient_Similarity_RedisCache тестирует кэширование схожести в Redis
func TestNLPClient_Similarity_RedisCache(t *testing.T) {
	expectedSimilarity := 0.95
	callCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		response := map[string]interface{}{"similarity": expectedSimilarity}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	client := NewNLPClient(server.URL, rdb, time.Hour, "")
	ctx := context.Background()

	first, err := client.Similarity(ctx, "text a", "text b")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	second, err := client.Similarity(ctx, "text a", "text b")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	if callCount != 1 {
		t.Errorf("expected 1 HTTP call, got %d", callCount)
	}
	if first != second {
		t.Errorf("expected cached value %f, got %f", first, second)
	}
}

// TestNLPClient_ExtractKeywords_Retry тестирует retry при 500
func TestNLPClient_ExtractKeywords_Retry(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		response := map[string]interface{}{
			"keywords": []Keyword{{Keyword: "retry", Weight: 0.9}},
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		require.NoError(t, json.NewEncoder(w).Encode(response))
	}))
	defer server.Close()

	client := &NLPClient{
		httpClient: &http.Client{Timeout: 10 * time.Second},
		baseURL:    server.URL,
		redis:      nil,
		cacheTTL:   time.Hour,
		maxRetries: 2,
		retryDelay: 1 * time.Millisecond,
	}

	ctx := context.Background()
	res, err := client.ExtractKeywords(ctx, "test", "", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Keywords) != 1 || res.Keywords[0].Keyword != "retry" {
		t.Errorf("unexpected keywords: %v", res.Keywords)
	}
}

// TestNLPClient_Normalize_Success: /normalize round-trip — request shape,
// artifact fields, chunk contract (NLP-4 criterion 2, Go side).
func TestNLPClient_Normalize_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/normalize", r.URL.Path)
		var reqBody map[string]interface{}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&reqBody))
		assert.Equal(t, "raw text", reqBody["text"])
		assert.Equal(t, "the title", reqBody["title"])

		cosine := 0.93
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"normalized_text": "clean text",
			"chunks": []map[string]interface{}{{
				"idx": 0, "text": "clean text", "heading_path": []string{"H"},
				"char_span": []int{0, 10}, "token_count": 2, "kind": "prose", "forced_split": false,
			}},
			"metrics": map[string]interface{}{
				"raw_tokens": 10, "norm_tokens": 2, "compression": 0.2,
				"iterations": 1, "stop_reason": "single_pass", "emb_cosine": cosine,
			},
			"rolled_back":      false,
			"rollback_reason":  "",
			"skipped":          false,
			"pipeline_version": "norm-v1",
		}))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	res, err := client.Normalize(context.Background(), "raw text", "the title")
	require.NoError(t, err)
	assert.Equal(t, "clean text", res.NormalizedText)
	assert.Equal(t, "norm-v1", res.PipelineVersion)
	assert.False(t, res.RolledBack)
	require.Len(t, res.Chunks, 1)
	assert.Equal(t, "clean text", res.Chunks[0].Text)
	assert.Equal(t, [2]int{0, 10}, res.Chunks[0].CharSpan)
	require.NotNil(t, res.Metrics.EmbCosine)
	assert.InDelta(t, 0.93, *res.Metrics.EmbCosine, 1e-6)
}

// Rolled-back response still decodes: source text returns with the flag set.
func TestNLPClient_Normalize_RolledBack(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"normalized_text":  "source text unchanged",
			"chunks":           []map[string]interface{}{},
			"metrics":          map[string]interface{}{"raw_tokens": 5, "norm_tokens": 5, "compression": 1.0, "iterations": 1, "stop_reason": "single_pass", "emb_cosine": 0.4},
			"rolled_back":      true,
			"rollback_reason":  "low_cosine",
			"pipeline_version": "norm-v1",
		}))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, 5*time.Minute, "")
	res, err := client.Normalize(context.Background(), "x", "")
	require.NoError(t, err)
	assert.True(t, res.RolledBack)
	assert.Equal(t, "low_cosine", res.RollbackReason)
}

func TestNLPClient_Normalize_HTTPError(t *testing.T) {
	client := &NLPClient{
		httpClient: &http.Client{Timeout: 5 * time.Second},
		maxRetries: 1,
		retryDelay: 1 * time.Millisecond,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client.baseURL = server.URL

	_, err := client.Normalize(context.Background(), "text", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestNLPClient_Embed_PropagatesRequestID(t *testing.T) {
	var gotRequestID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRequestID = r.Header.Get("X-Request-ID")
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{"embedding": []float32{0.1}}))
	}))
	defer server.Close()

	client := NewNLPClient(server.URL, nil, time.Minute, "")
	ctx := common.WithRequestID(context.Background(), "req-embed-correlation")
	_, err := client.Embed(ctx, "test text", "")
	require.NoError(t, err)
	require.Equal(t, "req-embed-correlation", gotRequestID)
}

func TestNLPClient_EmbedDetailed_ReportsCacheHit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{"embedding": []float32{0.2}}))
	}))
	defer server.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	client := NewNLPClient(server.URL, rdb, time.Hour, "")
	first, err := client.EmbedDetailed(context.Background(), "cached decision text", "")
	require.NoError(t, err)
	require.False(t, first.CacheHit)
	second, err := client.EmbedDetailed(context.Background(), "cached decision text", "")
	require.NoError(t, err)
	require.True(t, second.CacheHit)
}
