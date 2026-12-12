package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// DBPinger abstracts a database connection that can be pinged.
type DBPinger interface {
	PingContext(ctx context.Context) error
}

// RedisPinger abstracts a Redis client that can be pinged.
type RedisPinger interface {
	Ping(ctx context.Context) error
}

// NLPHealthChecker abstracts an NLP service client that exposes a health check.
type NLPHealthChecker interface {
	HealthCheck(ctx context.Context) error
}

const healthDependencyTimeout = 2 * time.Second

// newHealthHandler returns a health check handler that checks all dependencies
func newHealthHandler(database DBPinger, redisClient RedisPinger, nlpClient NLPHealthChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), healthDependencyTimeout)
		defer cancel()

		health := gin.H{
			"status":    "healthy",
			"timestamp": time.Now().UTC(),
			"version":   "1.0.0",
		}
		status := http.StatusOK

		var databaseResult <-chan error
		if database != nil {
			ch := make(chan error, 1)
			go func() { ch <- database.PingContext(ctx) }()
			databaseResult = ch
		}

		var redisResult <-chan error
		if redisClient != nil {
			ch := make(chan error, 1)
			go func() { ch <- redisClient.Ping(ctx) }()
			redisResult = ch
		}

		var nlpResult <-chan error
		if nlpClient != nil {
			ch := make(chan error, 1)
			go func() { ch <- nlpClient.HealthCheck(ctx) }()
			nlpResult = ch
		}

		awaitResult := func(result <-chan error) error {
			select {
			case err := <-result:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		// Check database
		if database != nil {
			if err := awaitResult(databaseResult); err != nil {
				health["database"] = gin.H{"status": "unhealthy", "error": err.Error()}
				status = http.StatusServiceUnavailable
			} else {
				health["database"] = gin.H{"status": "healthy"}
			}
		} else {
			health["database"] = gin.H{"status": "disabled"}
		}

		// Check Redis
		if redisClient != nil {
			if err := awaitResult(redisResult); err != nil {
				health["redis"] = gin.H{"status": "unhealthy", "error": err.Error()}
				status = http.StatusServiceUnavailable
			} else {
				health["redis"] = gin.H{"status": "healthy"}
			}
		} else {
			health["redis"] = gin.H{"status": "disabled"}
		}

		// Check NLP service
		if nlpClient != nil {
			if err := awaitResult(nlpResult); err != nil {
				health["nlp"] = gin.H{"status": "unhealthy", "error": err.Error()}
				// Don't mark as unhealthy if NLP is optional
			} else {
				health["nlp"] = gin.H{"status": "healthy"}
			}
		} else {
			health["nlp"] = gin.H{"status": "disabled"}
		}

		c.JSON(status, health)
	}
}

// compile-time interface assertions
var _ DBPinger = (*sql.DB)(nil)
