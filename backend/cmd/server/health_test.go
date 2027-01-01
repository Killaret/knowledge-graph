package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"knowledge-graph/internal/config"
	nlp "knowledge-graph/internal/infrastructure/nlp"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type fakeRedisPinger struct {
	err error
}

func (f *fakeRedisPinger) Ping(ctx context.Context) error {
	return f.err
}

func setupMockDB(t *testing.T) (*gorm.DB, *sql.DB, sqlmock.Sqlmock, func()) {
	sqlDB, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	require.NoError(t, err)

	// gorm.Open may call Ping during initialization
	mock.ExpectPing()

	dialector := postgres.New(postgres.Config{Conn: sqlDB})
	db, err := gorm.Open(dialector, &gorm.Config{})
	require.NoError(t, err)

	return db, sqlDB, mock, func() { sqlDB.Close() }
}

func TestHealthHandler_Healthy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing()

	redisPinger := &fakeRedisPinger{}

	nlpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer nlpServer.Close()

	cfg := &config.Config{
		NLPServiceURL:          nlpServer.URL,
		RecommendationCacheTTL: time.Hour,
	}
	nlpClient := nlp.NewNLPClient(cfg.NLPServiceURL, nil, cfg.RecommendationCacheTTL, "")

	handler := newHealthHandler(sqlDB, redisPinger, nlpClient)
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "healthy")
}

func TestHealthHandler_DatabaseDown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing().WillReturnError(errors.New("db down"))

	cfg := &config.Config{}
	nlpClient := nlp.NewNLPClient(cfg.NLPServiceURL, nil, cfg.RecommendationCacheTTL, "")
	handler := newHealthHandler(sqlDB, nil, nlpClient)
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "db down")
}

func TestHealthHandler_RedisDown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing()

	redisPinger := &fakeRedisPinger{err: errors.New("redis down")}

	cfg := &config.Config{}
	nlpClient := nlp.NewNLPClient(cfg.NLPServiceURL, nil, cfg.RecommendationCacheTTL, "")
	handler := newHealthHandler(sqlDB, redisPinger, nlpClient)
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestHealthHandler_NLPUnhealthyButOptional(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing()

	nlpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer nlpServer.Close()

	cfg := &config.Config{
		NLPServiceURL:          nlpServer.URL,
		RecommendationCacheTTL: time.Hour,
	}
	nlpClient := nlp.NewNLPClient(cfg.NLPServiceURL, nil, cfg.RecommendationCacheTTL, "")
	handler := newHealthHandler(sqlDB, nil, nlpClient)
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "unhealthy")
}

type blockingRedisPinger struct {
	release <-chan struct{}
}

func (b *blockingRedisPinger) Ping(ctx context.Context) error {
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type signalingNLPHealthChecker struct {
	started chan<- struct{}
	release <-chan struct{}
}

func (s *signalingNLPHealthChecker) HealthCheck(ctx context.Context) error {
	select {
	case s.started <- struct{}{}:
	default:
	}
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestHealthHandler_ChecksDependenciesConcurrently(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing()

	redisRelease := make(chan struct{})
	nlpStarted := make(chan struct{}, 1)
	nlpRelease := make(chan struct{})
	redisPinger := &blockingRedisPinger{release: redisRelease}
	nlpChecker := &signalingNLPHealthChecker{started: nlpStarted, release: nlpRelease}

	handler := newHealthHandler(sqlDB, redisPinger, nlpChecker)
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	responseDone := make(chan struct{})
	go func() {
		r.ServeHTTP(w, req)
		close(responseDone)
	}()

	select {
	case <-nlpStarted:
	case <-time.After(300 * time.Millisecond):
		close(redisRelease)
		close(nlpRelease)
		t.Fatal("NLP health check did not start while Redis check was still blocked; checks are sequential")
	}

	close(redisRelease)
	close(nlpRelease)

	select {
	case <-responseDone:
	case <-time.After(time.Second):
		t.Fatal("health response did not finish after releasing dependency checks")
	}
	assert.Equal(t, http.StatusOK, w.Code)
}

type contextAwareHangingNLPHealthChecker struct{}

func (c *contextAwareHangingNLPHealthChecker) HealthCheck(ctx context.Context) error {
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("nlp hung")
	}
}

func TestHealthHandler_HangingNLPStaysWithinHealthcheckBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, sqlDB, mock, cleanup := setupMockDB(t)
	defer cleanup()

	mock.ExpectPing()

	handler := newHealthHandler(sqlDB, nil, &contextAwareHangingNLPHealthChecker{})
	r := gin.New()
	r.GET("/health", handler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	started := time.Now()
	r.ServeHTTP(w, req)
	elapsed := time.Since(started)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "unhealthy")
	if elapsed >= 2500*time.Millisecond {
		t.Fatalf("optional hanging NLP made /health take %v; Docker healthcheck timeout is 5s", elapsed)
	}
}
