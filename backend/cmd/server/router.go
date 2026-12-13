package main

import (
	"fmt"
	"time"

	"knowledge-graph/internal/interfaces/api/notificationhandler"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/config"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/domain/notification"
	"knowledge-graph/internal/interfaces/api/graphhandler"
	achievementhandler "knowledge-graph/internal/interfaces/api/handlers/achievement"
	authhandler "knowledge-graph/internal/interfaces/api/handlers/auth"
	backphandler "knowledge-graph/internal/interfaces/api/handlers/backup"
	drafthandler "knowledge-graph/internal/interfaces/api/handlers/draft"
	settingshandler "knowledge-graph/internal/interfaces/api/handlers/settings"
	sharehandler "knowledge-graph/internal/interfaces/api/handlers/share"
	userhandler "knowledge-graph/internal/interfaces/api/handlers/user"
	"knowledge-graph/internal/interfaces/api/linkhandler"
	"knowledge-graph/internal/interfaces/api/middleware"
	"knowledge-graph/internal/interfaces/api/notehandler"
	"knowledge-graph/internal/interfaces/api/taghandler"
)

// cacheControlMiddleware sets private, per-user cache headers and declares
// that the response varies on the Authorization header and cookies.
// Public shared caching is not used for any API response because endpoints
// such as /graph/public return different content for different users.
func cacheControlMiddleware(maxAge int) gin.HandlerFunc {
	return func(c *gin.Context) {
		value := "private, max-age=0"
		if maxAge > 0 {
			value = fmt.Sprintf("private, max-age=%d", maxAge)
		}
		c.Writer.Header().Set("Cache-Control", value)
		c.Writer.Header().Add("Vary", "Authorization, Cookie")
		c.Next()
	}
}

// setupRouter configures the Gin router with all routes and middleware
func setupRouter(
	noteHandler *notehandler.Handler,
	linkHandler *linkhandler.Handler,
	graphHandler *graphhandler.Handler,
	tagHandler *taghandler.Handler,
	achievementHandler *achievementhandler.Handler,
	authHandler *authhandler.Handler,
	userHandler *userhandler.Handler,
	backupHandler *backphandler.Handler,
	settingsHandler *settingshandler.Handler,
	shareHandler *sharehandler.Handler,
	draftHandler *drafthandler.Handler,
	cfg *config.Config,
	healthHandler gin.HandlerFunc,
	metricsHandler gin.HandlerFunc,
	writeLimiter gin.HandlerFunc,
	jwtConfig *middleware.JWTConfig,
	apiKeyConfig *middleware.APIKeyConfig,
	skipAuthConfig *middleware.SkipAuthConfig,
	noteRepo note.Repository,
	notificationRepo notification.Repository,
	systemEventLogger common.SystemEventLogger,
) *gin.Engine {
	r := gin.Default()

	// Gzip middleware - compress responses
	r.Use(gzip.Gzip(gzip.DefaultCompression))

	// Recovery middleware - catches panics and returns 500
	r.Use(middleware.RecoveryMiddleware())

	// VERIFY-LOG-1: correlation id must exist before any observability or auth middleware.
	r.Use(middleware.RequestIDMiddleware())

	// CORS middleware - allow requests from frontend
	r.Use(corsMiddleware())

	// Structured logging middleware with token data
	r.Use(middleware.LoggingMiddleware())

	// SkipAuth middleware for testing (when SKIP_AUTH=true)
	if cfg.SkipAuth {
		r.Use(middleware.SkipAuth(skipAuthConfig))
	}

	// JWT middleware for authentication
	r.Use(middleware.JWTAuth(jwtConfig))

	// API Key middleware for authentication
	r.Use(middleware.APIKey(apiKeyConfig))

	// Rate limiting middleware (conditional)
	if cfg.ServerRateLimitEnabled {
		rateWindow := time.Duration(cfg.ServerRateLimitWindowSeconds) * time.Second
		r.Use(middleware.RateLimitMiddleware(cfg.ServerRateLimitRequests, rateWindow))
	}

	// Swagger UI
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler,
		ginSwagger.URL("/openapi.yaml"),
		ginSwagger.DeepLinking(true),
		ginSwagger.DocExpansion("list"),
	))

	// Serve OpenAPI spec
	r.StaticFile("/openapi.yaml", "./openAPI.yaml")

	// Health check endpoint
	r.GET("/health", healthHandler)

	// API v1 group
	v1 := r.Group("/api/v1")
	{
		// Auth routes (all write endpoints are rate-limited)
		v1.POST("/auth/register", writeLimiter, authHandler.Register)
		v1.POST("/auth/login", writeLimiter, authHandler.Login)
		v1.POST("/auth/logout", writeLimiter, authHandler.Logout)
		v1.POST("/auth/refresh", writeLimiter, authHandler.Refresh)
		v1.POST("/auth/forgot-password", writeLimiter, authHandler.ForgotPassword)
		v1.POST("/auth/reset-password", writeLimiter, authHandler.ResetPassword)
		v1.GET("/auth/yandex/login", authHandler.YandexLogin)
		v1.GET("/auth/yandex/callback", authHandler.YandexCallback)

		// User routes
		v1.GET("/users/me", userHandler.GetMe)
		v1.PUT("/users/me", writeLimiter, userHandler.UpdateMe)
		v1.DELETE("/users/me", writeLimiter, userHandler.DeleteMe)

		// API key routes
		v1.GET("/users/me/api-keys", userHandler.ListAPIKeys)
		v1.POST("/users/me/api-keys", writeLimiter, userHandler.CreateAPIKey)
		v1.DELETE("/users/me/api-keys/:id", writeLimiter, userHandler.RevokeAPIKey)

		// Settings routes
		v1.GET("/users/me/settings", settingsHandler.GetMySettings)
		v1.GET("/users/me/settings/:key", settingsHandler.GetSetting)
		v1.PUT("/users/me/settings", writeLimiter, settingsHandler.UpdateSetting)
		v1.DELETE("/users/me/settings/:key", writeLimiter, settingsHandler.DeleteSetting)
		v1.GET("/users/me/settings/galactic_mode", settingsHandler.GetGalacticMode)
		v1.POST("/users/me/settings/galactic_mode/toggle", writeLimiter, settingsHandler.ToggleGalacticMode)

		// SEC-1: object-level authorization on every /notes/:id route.
		// Read allows the owner and, for public notes, any caller; write is
		// owner-only. Refusals answer 404 so a foreign private note is
		// indistinguishable from a missing one.
		noteRead := middleware.RequireNoteAccess(noteRepo, middleware.NoteAccessRead, systemEventLogger)
		noteWrite := middleware.RequireNoteAccess(noteRepo, middleware.NoteAccessWrite, systemEventLogger)
		// Restore's target sits in the trash, so its access check must see
		// soft-deleted notes.
		noteWriteTrash := middleware.RequireNoteAccess(noteRepo, middleware.NoteAccessWriteIncludeDeleted, systemEventLogger)

		// Share routes
		v1.POST("/notes/:id/share", writeLimiter, noteWrite, shareHandler.ShareNote)
		v1.POST("/notes/:id/share-link", writeLimiter, noteWrite, shareHandler.CreateShareLink)
		v1.GET("/notes/:id/shares", noteWrite, shareHandler.ListNoteShares)
		v1.DELETE("/notes/:id/shares/:shareId", writeLimiter, noteWrite, shareHandler.RevokeShare)
		v1.DELETE("/share-links/:id", writeLimiter, shareHandler.RevokeShareLink)
		v1.GET("/share/:token", shareHandler.AccessSharedNote)

		// Draft routes (only if MongoDB is configured)
		if draftHandler != nil {
			v1.POST("/notes/:id/draft", writeLimiter, noteWrite, draftHandler.SaveDraft)
			v1.GET("/notes/:id/draft", noteWrite, draftHandler.GetDraft)
			v1.POST("/drafts/:draft_id/sync", writeLimiter, draftHandler.SyncDraft)
			v1.POST("/drafts/:draft_id/resolve", writeLimiter, draftHandler.ResolveConflict)
			v1.DELETE("/drafts/:draft_id", writeLimiter, draftHandler.DeleteDraft)
			v1.GET("/users/me/drafts", draftHandler.GetActiveDrafts)
		}

		// Achievements
		v1.GET("/achievements", achievementHandler.ListAchievements)
		v1.GET("/users/me/achievements", achievementHandler.GetUserAchievements)
		v1.POST("/users/me/achievements/:id/mark-seen", achievementHandler.MarkSeen)

		// Write operations with stricter rate limiting
		v1.POST("/notes", writeLimiter, noteHandler.Create)
		v1.POST("/notes/batch/create", writeLimiter, noteHandler.CreateBatch)
		v1.POST("/notes/batch/delete", writeLimiter, noteHandler.DeleteBatch)
		v1.POST("/import/bookmarklet", writeLimiter, noteHandler.Bookmarklet)
		v1.POST("/import/bookmarks/preview", writeLimiter, noteHandler.ImportBookmarksPreview)
		v1.POST("/import/bookmarks", writeLimiter, noteHandler.ImportBookmarks)
		v1.POST("/import/batch", writeLimiter, noteHandler.ImportBatch)
		v1.GET("/import/document/availability", noteHandler.ImportDocumentAvailability)
		v1.POST("/import/document", writeLimiter, noteHandler.ImportDocument)
		v1.GET("/import/:task_id/status", noteHandler.ImportBookmarksStatus)
		v1.GET("/notes/:id", cacheControlMiddleware(60), noteRead, noteHandler.Get)
		v1.PUT("/notes/:id", writeLimiter, noteWrite, noteHandler.Update)
		v1.POST("/notes/:id/publish", writeLimiter, noteWrite, noteHandler.Publish)
		v1.POST("/notes/:id/unpublish", writeLimiter, noteWrite, noteHandler.Unpublish)
		v1.DELETE("/notes/:id", writeLimiter, noteWrite, noteHandler.Delete)
		v1.POST("/notes/:id/restore", writeLimiter, noteWriteTrash, noteHandler.Restore)
		v1.GET("/notes/:id/suggestions", cacheControlMiddleware(60), noteRead, noteHandler.GetSuggestions)

		// NOTE-QUALITY-1: read answers with the same access rule as the note
		// itself; the manual trigger is a write action.
		v1.GET("/notes/:id/quality", noteRead, noteHandler.GetQuality)
		v1.POST("/notes/:id/quality/assess", writeLimiter, noteWrite, noteHandler.AssessQuality)

		// NOTE-QUALITY-1 part 3: re-fetch of truncated/stub imports. Preview
		// reads (no mutation, but it does fetch the source URL — user action);
		// apply and restore write.
		v1.POST("/notes/:id/refetch/preview", writeLimiter, noteRead, noteHandler.RefetchPreview)
		v1.POST("/notes/:id/refetch", writeLimiter, noteWrite, noteHandler.RefetchApply)
		v1.POST("/notes/:id/refetch/restore", writeLimiter, noteWrite, noteHandler.RefetchRestore)
		v1.GET("/notes", cacheControlMiddleware(60), noteHandler.List)
		v1.GET("/notes/search", cacheControlMiddleware(30), noteHandler.Search)
		// COMET-1: «Ближайшие дела» — overdue/upcoming/undated groups.
		v1.GET("/notes/comets", cacheControlMiddleware(30), noteHandler.Comets)
		// COMET-1 stage D: «Добавить в календарь» — .ics download of a dated comet.
		v1.GET("/notes/:id/calendar.ics", noteRead, noteHandler.CalendarICS)

		// COMET-1 stage C: in-app notifications (comet reminders).
		if notificationRepo != nil {
			notificationHandler := notificationhandler.New(notificationRepo)
			v1.GET("/notifications", cacheControlMiddleware(30), notificationHandler.List)
			v1.POST("/notifications/:id/read", writeLimiter, notificationHandler.MarkRead)
		}

		v1.POST("/links", writeLimiter, linkHandler.Create)
		v1.GET("/links/:id", linkHandler.Get)
		v1.PUT("/links/:id", writeLimiter, linkHandler.Update)
		v1.GET("/notes/:id/links", noteRead, linkHandler.GetByNote)
		v1.DELETE("/links/:id", writeLimiter, linkHandler.Delete)
		v1.DELETE("/notes/:id/links", writeLimiter, noteWrite, linkHandler.DeleteByNote)

		v1.GET("/notes/:id/graph", cacheControlMiddleware(300), noteRead, graphHandler.GetGraph)
		v1.GET("/graph/public", cacheControlMiddleware(300), graphHandler.GetPublicGraph)
		v1.GET("/graph/analytics", cacheControlMiddleware(300), graphHandler.GetAnalytics)
		v1.GET("/me/graph/cached", cacheControlMiddleware(60), graphHandler.GetCachedGraph)
		v1.GET("/me/graph/fresh", cacheControlMiddleware(0), graphHandler.GetFreshGraph)

		// Tag routes
		v1.POST("/tags", writeLimiter, tagHandler.Create)
		v1.GET("/tags", tagHandler.List)
		v1.GET("/tags/:id", tagHandler.Get)
		v1.PUT("/tags/:id", writeLimiter, tagHandler.Update)
		v1.DELETE("/tags/:id", writeLimiter, tagHandler.Delete)
		v1.POST("/notes/:id/tags", writeLimiter, noteWrite, tagHandler.AddTagToNote)
		v1.DELETE("/notes/:id/tags/:tagId", writeLimiter, noteWrite, tagHandler.RemoveTagFromNote)
		v1.GET("/notes/:id/tags", noteRead, tagHandler.GetTagsByNote)

		// Backup routes
		v1.POST("/backup/cloud", writeLimiter, backupHandler.TriggerCloudBackup)
		v1.GET("/backup/status", backupHandler.GetBackupStatus)

		// Metrics routes (admin only)
		v1.GET("/metrics/database", middleware.RequireAdmin(), metricsHandler)
	}

	return r
}
