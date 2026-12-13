package middleware

import (
	"unicode"

	"knowledge-graph/internal/application/common"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxRequestIDLength = 128

// RequestIDMiddleware establishes one correlation id for the HTTP request. A
// well-formed inbound X-Request-ID is preserved; missing or malformed values
// are replaced rather than trusted, because the id is copied into logs.
func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader(common.RequestIDHeader)
		if !isValidRequestID(requestID) {
			requestID = uuid.NewString()
		}
		c.Set("request_id", requestID)
		c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), requestID))
		c.Writer.Header().Set(common.RequestIDHeader, requestID)
		c.Next()
	}
}

// GetRequestID returns the request correlation id from gin context or the
// underlying request context. It is empty when middleware was not installed.
func GetRequestID(c *gin.Context) string {
	if id, exists := c.Get("request_id"); exists {
		if s, ok := id.(string); ok {
			return s
		}
	}
	return common.RequestIDFromContext(c.Request.Context())
}

func isValidRequestID(value string) bool {
	if value == "" || len(value) > maxRequestIDLength {
		return false
	}
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		switch r {
		case '-', '_', '.', ':':
			continue
		default:
			return false
		}
	}
	return true
}
