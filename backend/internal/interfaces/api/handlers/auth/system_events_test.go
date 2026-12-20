//go:build !integration
// +build !integration

package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"knowledge-graph/internal/application/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type captureSystemEventLogger struct {
	events []common.SystemEvent
}

func (l *captureSystemEventLogger) EmitSystemEvent(_ context.Context, event common.SystemEvent) {
	l.events = append(l.events, event)
}

func TestLoginEmitsSucceededSystemEventWithoutSecrets(t *testing.T) {
	h, userRepo, refreshRepo, tokenStore, _ := setupUnitHandler(t)
	logger := &captureSystemEventLogger{}
	h.SetSystemEventLogger(logger)

	u := newTestUser(t, "validuser", "valid@example.com", "Password123!")
	userRepo.On("FindByLogin", mock.Anything, "validuser").Return(u, nil)
	refreshRepo.On("Create", mock.Anything, mock.AnythingOfType("*auth.RefreshToken")).Return(nil)
	tokenStore.On("StoreRefreshToken", mock.Anything, mock.AnythingOfType("string"), mock.AnythingOfType("string"), mock.AnythingOfType("time.Time")).Return(nil)

	body, _ := json.Marshal(LoginRequest{Login: "validuser", Password: "Password123!"})
	c, w := newJSONContext(http.MethodPost, "/auth/login", body)
	c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), "req-login-1"))
	h.Login(c)

	require.Equal(t, http.StatusOK, w.Code)
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "auth.login.succeeded", event.Event)
	assert.Equal(t, "info", event.Level)
	assert.Equal(t, "backend", event.Service)
	assert.Equal(t, "interfaces", event.Layer)
	assert.Equal(t, "req-login-1", event.RequestID)
	assert.Equal(t, u.ID().String(), event.Data["user_id"])
	assert.Equal(t, "validuser", event.Data["login"])
	assert.Equal(t, "password", event.Data["auth_method"])
	_, hasPassword := event.Data["password"]
	assert.False(t, hasPassword)
}

func TestLoginEmitsFailedSystemEventWithoutSecrets(t *testing.T) {
	h, userRepo, _, _, _ := setupUnitHandler(t)
	logger := &captureSystemEventLogger{}
	h.SetSystemEventLogger(logger)

	u := newTestUser(t, "validuser", "valid@example.com", "Password123!")
	userRepo.On("FindByLogin", mock.Anything, "validuser").Return(u, nil)

	body, _ := json.Marshal(LoginRequest{Login: "validuser", Password: "WrongPassword123!"})
	c, w := newJSONContext(http.MethodPost, "/auth/login", body)
	c.Request = c.Request.WithContext(common.WithRequestID(c.Request.Context(), "req-login-2"))
	h.Login(c)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Len(t, logger.events, 1)
	event := logger.events[0]
	assert.Equal(t, "auth.login.failed", event.Event)
	assert.Equal(t, "warn", event.Level)
	assert.Equal(t, "req-login-2", event.RequestID)
	assert.Equal(t, "invalid_credentials", event.Data["reason_class"])
	assert.Equal(t, u.ID().String(), event.Data["user_id"])
	_, hasPassword := event.Data["password"]
	assert.False(t, hasPassword)
}
