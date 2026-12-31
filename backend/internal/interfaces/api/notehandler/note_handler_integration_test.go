//go:build integration

package notehandler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"knowledge-graph/internal/config"
	"knowledge-graph/internal/domain/note"
	"knowledge-graph/internal/infrastructure/db/postgres"
	"knowledge-graph/internal/interfaces/api/middleware"
	"knowledge-graph/internal/testutil"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

// NoteHandlerIntegrationTestSuite - интеграционные тесты для NoteHandler
type NoteHandlerIntegrationTestSuite struct {
	suite.Suite
	db         *gorm.DB
	repo       *postgres.NoteRepository
	router     *gin.Engine
	cleanup    func()
	testUserID uuid.UUID
}

func (s *NoteHandlerIntegrationTestSuite) SetupSuite() {
	// Поднимаем тестовую БД
	s.db, s.cleanup = testutil.SetupTestDB(s.T())

	// Миграция всех моделей
	models := []interface{}{
		&postgres.NoteModel{},
		&postgres.LinkModel{},
		&postgres.NoteKeywordModel{},
		&postgres.UserModel{},
		&postgres.UserRoleModel{},
		&postgres.TagModel{},
		&postgres.NoteTagModel{},
	}
	err := s.db.AutoMigrate(models...)
	s.Require().NoError(err, "failed to migrate models")

	// Создаем репозиторий
	s.repo = postgres.NewNoteRepository(s.db, nil)

	// Создаем хендлер
	handler := New(
		s.repo,
		nil, // taskQueue - nil для тестов
		nil, // suggestionsHandler
		nil, // affectedNotesSvc
		0,   // taskDelay
		nil, // recRepo
		nil, // embeddingRepo
		nil, // cacheClient
		&config.Config{
			RecommendationTopN:                    10,
			RecommendationFallbackEnabled:         false,
			RecommendationFallbackSemanticEnabled: false,
			PaginationDefaultLimit:                20,
			PaginationMaxLimit:                    100,
		},
		nil, // graphCache
		nil, // achievementService
		nil, // importSvc
	)

	// Настраиваем Gin
	gin.SetMode(gin.TestMode)
	s.router = gin.New()

	// Middleware: подставляет тестового пользователя, чтобы List/Search
	// возвращали заметки текущего пользователя, а не только публичные.
	s.router.Use(func(c *gin.Context) {
		c.Set(middleware.ContextUserIDKey, s.testUserID)
		c.Set(middleware.ContextRoleKey, "user")
		c.Next()
	})

	// Регистрируем маршруты
	s.router.POST("/notes", handler.Create)
	s.router.POST("/notes/import/batch", handler.ImportBatch)
	s.router.GET("/notes", handler.List)
	s.router.GET("/notes/:id", handler.Get)
	s.router.PUT("/notes/:id", handler.Update)
	s.router.DELETE("/notes/:id", handler.Delete)
	s.router.GET("/notes/:id/suggestions", handler.GetSuggestions)
	s.router.GET("/notes/search", handler.Search)
}

func (s *NoteHandlerIntegrationTestSuite) TearDownSuite() {
	s.cleanup()
}

func (s *NoteHandlerIntegrationTestSuite) SetupTest() {
	// Очищаем таблицы перед каждым тестом
	err := testutil.TruncateTables(s.db)
	s.Require().NoError(err, "failed to truncate tables")

	// Создаем тестового пользователя и фиксируем его ID для middleware.
	s.testUserID = uuid.New()
	err = s.db.Create(&postgres.UserModel{
		ID:           s.testUserID,
		Login:        "testuser",
		Email:        "test@example.com",
		PasswordHash: "test-hash",
		CreatedAt:    time.Now(),
	}).Error
	s.Require().NoError(err, "failed to create test user")
}

// AUTHWALL-1: the machine-readable status is visible in the API and owned by
// the server — never settable through note write requests.

func (s *NoteHandlerIntegrationTestSuite) TestContentStatus_VisibleInAPI() {
	id := s.createTestNote("Imported stub", "## [x](http://x.test/)", "star")
	s.Require().NoError(s.db.Exec(
		"UPDATE notes SET content_status = 'unavailable' WHERE id = ?", id).Error)

	req, _ := http.NewRequest("GET", "/notes/"+id, nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	s.Require().Equal(200, w.Code)
	s.Contains(w.Body.String(), `"content_status":"unavailable"`, "status must be visible in GET — spec requirement")
}

func (s *NoteHandlerIntegrationTestSuite) TestContentStatus_NormalNoteOmitsIt() {
	id := s.createTestNote("Manual", "short note", "star")
	req, _ := http.NewRequest("GET", "/notes/"+id, nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	s.Require().Equal(200, w.Code)
	s.Contains(w.Body.String(), `"content_status":null`, "normal notes read as null")
}

// The server-owned invariant: a client cannot set or clear the status through
// the write API — the field is absent from the request contract by design.
func (s *NoteHandlerIntegrationTestSuite) TestContentStatus_NotSettableViaPut() {
	id := s.createTestNote("Manual", "short note", "star")
	body := map[string]interface{}{
		"title":          "Manual",
		"content":        "edited content here",
		"content_status": "unavailable",
	}
	jsonBody, _ := json.Marshal(body)
	req, _ := http.NewRequest("PUT", "/notes/"+id, bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	s.Require().Equal(200, w.Code)
	s.NotContains(w.Body.String(), `"content_status":"unavailable"`, "client must not set the status")

	var raw *string
	s.Require().NoError(s.db.Raw("SELECT content_status FROM notes WHERE id = ?", id).Scan(&raw).Error)
	s.Nil(raw, "column stays NULL despite the client attempt")
}

// End to end through the API: editing a marked note preserves the status —
// the spec's «признак переживает редактирование» on the real path.
func (s *NoteHandlerIntegrationTestSuite) TestContentStatus_SurvivesEditViaPut() {
	id := s.createTestNote("Imported stub", "## [x](http://x.test/)", "star")
	s.Require().NoError(s.db.Exec(
		"UPDATE notes SET content_status = 'unavailable' WHERE id = ?", id).Error)

	body := map[string]interface{}{
		"title":    "Imported stub",
		"content":  "## [x](http://x.test/) owner added text",
		"metadata": map[string]interface{}{"source_url": "http://x.test/"},
	}
	jsonBody, _ := json.Marshal(body)
	req, _ := http.NewRequest("PUT", "/notes/"+id, bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	s.Require().Equal(200, w.Code)
	s.Contains(w.Body.String(), `"content_status":"unavailable"`, "edit response still carries the status")

	var raw *string
	s.Require().NoError(s.db.Raw("SELECT content_status FROM notes WHERE id = ?", id).Scan(&raw).Error)
	s.Require().NotNil(raw)
	s.Equal("unavailable", *raw)
}

// AUTHWALL-2: provenance is explicit even when a manual note carries
// source_url-shaped metadata. Shape alone must not make it an import.
func (s *NoteHandlerIntegrationTestSuite) TestImportProvenance_ManualSourceURLStaysManual() {
	reqBody := map[string]interface{}{
		"title":          "Manual",
		"content":        "short",
		"type":           "star",
		"is_imported":    true,
		"content_status": "unavailable",
		"metadata": map[string]interface{}{
			"source_url": "https://example.com/source",
		},
	}
	jsonBody, _ := json.Marshal(reqBody)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)
	s.Require().Equal(201, w.Code)
	s.Contains(w.Body.String(), `"is_imported":false`, "client-supplied provenance must be ignored on manual create")
	s.Contains(w.Body.String(), `"content_status":null`, "client-supplied status must be ignored on manual create")

	var imported bool
	s.Require().NoError(s.db.Raw("SELECT is_imported FROM notes WHERE title = 'Manual'").Scan(&imported).Error)
	s.False(imported)
}

// Real API+SQL path: a thin import/batch note is explicit provenance plus
// needs_review. The Java source-text handler depends on this shared contract.
func (s *NoteHandlerIntegrationTestSuite) TestImportBatch_ThinImportRoundTripsReviewState() {
	body := map[string]interface{}{
		"notes": []map[string]interface{}{{
			"title":      "Thin import",
			"content":    "## [Thin](https://example.com/thin)\n\nshort",
			"type":       "asteroid",
			"source_url": "https://example.com/thin",
			"reviewed":   true,
		}},
	}
	jsonBody, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes/import/batch", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)
	s.Require().Equal(200, w.Code, w.Body.String())
	s.Contains(w.Body.String(), `"is_imported":true`)
	s.Contains(w.Body.String(), `"content_status":"needs_review"`, "a reviewed key inside an import item must not bypass triage")
	s.Contains(w.Body.String(), `"needs_review":1`)

	var imported bool
	var status *string
	s.Require().NoError(s.db.Raw(
		"SELECT is_imported, content_status FROM notes WHERE title = 'Thin import'",
	).Row().Scan(&imported, &status))
	s.True(imported)
	s.Require().NotNil(status)
	s.Equal("needs_review", *status)
}

// The explicit review decision, not arbitrary content_status input, is the
// only client-controlled transition. This proves the SQL round-trip; queue
// recomputation is covered in handler unit tests because this suite has no queue.
func (s *NoteHandlerIntegrationTestSuite) TestReviewedDecision_ClearsAndRejectsThroughRealSQL() {
	id := s.createTestNote("Imported", "short", "asteroid")
	s.Require().NoError(s.db.Exec(
		"UPDATE notes SET is_imported = true, content_status = 'needs_review' WHERE id = ?", id).Error)

	put := func(payload string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest("PUT", "/notes/"+id, bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, req)
		return w
	}

	w := put(`{"reviewed":true}`)
	s.Require().Equal(200, w.Code, w.Body.String())
	s.Contains(w.Body.String(), `"content_status":null`)
	var status *string
	s.Require().NoError(s.db.Raw("SELECT content_status FROM notes WHERE id = ?", id).Scan(&status).Error)
	s.Nil(status)

	w = put(`{"reviewed":false}`)
	s.Require().Equal(200, w.Code, w.Body.String())
	s.Contains(w.Body.String(), `"content_status":"unavailable"`)
	s.Require().NoError(s.db.Raw("SELECT content_status FROM notes WHERE id = ?", id).Scan(&status).Error)
	s.Require().NotNil(status)
	s.Equal("unavailable", *status)
}

// Enum/type adversarial case: the decision is a boolean, not a truthy string.
// A malformed value must fail validation before any note mutation.
func (s *NoteHandlerIntegrationTestSuite) TestReviewedDecision_RejectsNonBoolean() {
	id := s.createTestNote("Imported", "short", "asteroid")
	s.Require().NoError(s.db.Exec(
		"UPDATE notes SET is_imported = true, content_status = 'needs_review' WHERE id = ?", id).Error)

	req, _ := http.NewRequest("PUT", "/notes/"+id, bytes.NewBufferString(`{"reviewed":"yes"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	s.Require().Equal(400, w.Code, w.Body.String())

	var status *string
	s.Require().NoError(s.db.Raw("SELECT content_status FROM notes WHERE id = ?", id).Scan(&status).Error)
	s.Require().NotNil(status)
	s.Equal("needs_review", *status)
}

// createTestNote создает тестовую заметку через API
func (s *NoteHandlerIntegrationTestSuite) createTestNote(title, content, noteType string) string {
	reqBody := map[string]interface{}{
		"title":    title,
		"content":  content,
		"type":     noteType,
		"metadata": map[string]interface{}{},
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)

	s.Equal(201, w.Code)

	var wrappedResponse map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &wrappedResponse)
	s.NoError(err)

	data := wrappedResponse["data"].(map[string]interface{})
	return data["id"].(string)
}

// TestCreateNote - создание заметки
func (s *NoteHandlerIntegrationTestSuite) TestCreateNote() {
	reqBody := map[string]interface{}{
		"title":   "Test Note",
		"content": "Test content",
		"type":    "star",
		"metadata": map[string]interface{}{
			"source": "test",
		},
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	s.router.ServeHTTP(w, req)

	s.Equal(201, w.Code)

	var wrappedResponse map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &wrappedResponse)
	s.NoError(err)
	data := wrappedResponse["data"].(map[string]interface{})
	s.NotEmpty(data["id"])
	s.Equal("Test Note", data["title"])
	s.Equal("Test content", data["content"])
	s.Equal("star", data["type"])
}

// TestCreateNote_InvalidJSON - невалидный JSON
func (s *NoteHandlerIntegrationTestSuite) TestCreateNote_InvalidJSON() {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer([]byte("invalid json")))
	req.Header.Set("Content-Type", "application/json")

	s.router.ServeHTTP(w, req)

	s.Equal(400, w.Code)
}

// TestCreateNote_EmptyTitle - пустой заголовок
func (s *NoteHandlerIntegrationTestSuite) TestCreateNote_EmptyTitle() {
	reqBody := map[string]interface{}{
		"title":   "",
		"content": "content",
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	s.router.ServeHTTP(w, req)

	s.Equal(400, w.Code)
}

// TestGetNote - получение заметки
func (s *NoteHandlerIntegrationTestSuite) TestGetNote() {
	id := s.createTestNote("Get Me", "content", "star")

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/"+id, nil)
	s.router.ServeHTTP(w, req)

	s.Equal(200, w.Code)

	var wrappedResponse map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &wrappedResponse)
	s.NoError(err)
	data := wrappedResponse["data"].(map[string]interface{})
	s.Equal(id, data["id"])
	s.Equal("Get Me", data["title"])
}

// TestGetNote_NotFound - получение несуществующей заметки
func (s *NoteHandlerIntegrationTestSuite) TestGetNote_NotFound() {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/"+uuid.New().String(), nil)
	s.router.ServeHTTP(w, req)

	s.Equal(404, w.Code)
}

// TestGetNote_InvalidID - невалидный ID
func (s *NoteHandlerIntegrationTestSuite) TestGetNote_InvalidID() {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/invalid-uuid", nil)
	s.router.ServeHTTP(w, req)

	s.Equal(400, w.Code)
}

// TestUpdateNote - обновление заметки
func (s *NoteHandlerIntegrationTestSuite) TestUpdateNote() {
	id := s.createTestNote("Original", "content", "star")

	reqBody := map[string]interface{}{
		"title":   "Updated Title",
		"content": "Updated content",
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("PUT", "/notes/"+id, bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)

	s.Equal(200, w.Code)

	var wrappedResponse map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &wrappedResponse)
	s.NoError(err)
	data := wrappedResponse["data"].(map[string]interface{})
	s.Equal("Updated Title", data["title"])
	s.Equal("Updated content", data["content"])
}

// TestUpdateNote_NotFound - обновление несуществующей
func (s *NoteHandlerIntegrationTestSuite) TestUpdateNote_NotFound() {
	reqBody := map[string]interface{}{
		"title": "Updated",
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("PUT", "/notes/"+uuid.New().String(), bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)

	s.Equal(404, w.Code)
}

// TestDeleteNote - удаление заметки
func (s *NoteHandlerIntegrationTestSuite) TestDeleteNote() {
	id := s.createTestNote("Delete Me", "content", "star")

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("DELETE", "/notes/"+id, nil)
	s.router.ServeHTTP(w, req)

	s.Equal(204, w.Code)

	// Проверяем что удалена
	w2 := httptest.NewRecorder()
	req2, _ := http.NewRequest("GET", "/notes/"+id, nil)
	s.router.ServeHTTP(w2, req2)
	s.Equal(404, w2.Code)
}

// TestDeleteNote_NotFound - удаление несуществующей
func (s *NoteHandlerIntegrationTestSuite) TestDeleteNote_NotFound() {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("DELETE", "/notes/"+uuid.New().String(), nil)
	s.router.ServeHTTP(w, req)

	s.Equal(404, w.Code)
}

// TestListNotes - список заметок
func (s *NoteHandlerIntegrationTestSuite) TestListNotes() {
	// Создаем несколько заметок
	s.createTestNote("Note 1", "content 1", "star")
	s.createTestNote("Note 2", "content 2", "planet")
	s.createTestNote("Note 3", "content 3", "comet")

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes?limit=2&offset=0", nil)
	s.router.ServeHTTP(w, req)

	s.Equal(200, w.Code)

	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	s.NoError(err)
	s.NotNil(response["notes"])
	s.Equal(float64(3), response["total"])
	s.Equal(float64(2), response["limit"])
}

// TestSearchNotes - поиск заметок
func (s *NoteHandlerIntegrationTestSuite) TestSearchNotes() {
	// Создаем заметки
	ctx := s.db.Statement.Context
	title, _ := note.NewTitle("Golang Tutorial")
	content, _ := note.NewContent("Learn Go programming")
	metadata, _ := note.NewMetadata(map[string]interface{}{})
	n := note.NewNote(title, content, note.MustType("star"), metadata)
	s.repo.Save(ctx, n)

	title2, _ := note.NewTitle("Python Guide")
	content2, _ := note.NewContent("Learn Python programming")
	n2 := note.NewNote(title2, content2, note.MustType("star"), metadata)
	s.repo.Save(ctx, n2)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/search?q=golang&page=1&size=10", nil)
	s.router.ServeHTTP(w, req)

	s.Equal(200, w.Code)

	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	s.NoError(err)
	s.NotNil(response["data"])
	s.NotNil(response["total"])
}

// TestGetSuggestions - получение рекомендаций
func (s *NoteHandlerIntegrationTestSuite) TestGetSuggestions() {
	id := s.createTestNote("Suggestions Test", "content", "star")

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/"+id+"/suggestions?limit=5", nil)
	s.router.ServeHTTP(w, req)

	// Должен вернуть 202 Accepted (нет данных, но запрос принят)
	s.Equal(202, w.Code)

	// Проверяем заголовок
	s.Equal("true", w.Header().Get("X-Recommendations-Stale"))
}

// TestGetSuggestions_InvalidLimit - невалидный limit
func (s *NoteHandlerIntegrationTestSuite) TestGetSuggestions_InvalidLimit() {
	id := s.createTestNote("Test", "content", "star")

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/notes/"+id+"/suggestions?limit=abc", nil)
	s.router.ServeHTTP(w, req)

	// Должен использовать дефолтное значение
	s.Equal(202, w.Code)
}

// TestCreateAndGet_FullFlow - полный цикл создания и получения
func (s *NoteHandlerIntegrationTestSuite) TestCreateAndGet_FullFlow() {
	// Создаем
	reqBody := map[string]interface{}{
		"title":   "Full Flow Test",
		"content": "Testing complete flow",
		"type":    "galaxy",
		"metadata": map[string]interface{}{
			"priority": "high",
		},
	}
	jsonBody, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/notes", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	s.router.ServeHTTP(w, req)

	s.Equal(201, w.Code)

	var createWrappedResponse map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &createWrappedResponse)
	s.NoError(err)

	createData := createWrappedResponse["data"].(map[string]interface{})
	id := createData["id"].(string)

	// Получаем
	w2 := httptest.NewRecorder()
	req2, _ := http.NewRequest("GET", "/notes/"+id, nil)
	s.router.ServeHTTP(w2, req2)

	s.Equal(200, w2.Code)

	var getWrappedResponse map[string]interface{}
	err = json.Unmarshal(w2.Body.Bytes(), &getWrappedResponse)
	s.NoError(err)
	getData := getWrappedResponse["data"].(map[string]interface{})
	s.Equal("Full Flow Test", getData["title"])
	s.Equal("galaxy", getData["type"])
}

// Запускаем тесты
func TestNoteHandlerIntegrationSuite(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	suite.Run(t, new(NoteHandlerIntegrationTestSuite))
}
