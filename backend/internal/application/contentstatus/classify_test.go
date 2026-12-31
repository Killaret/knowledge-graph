package contentstatus

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// importBody builds the canonical import shape: first-line link heading + body.
func importShape(url, body string) string {
	return "## [Title](" + url + ")\n\n" + body
}

// AUTHWALL-2: manual notes are outside the classifier even when they are short,
// empty, or mention login. Provenance is explicit, not inferred from content.
func TestClassify_ManualShortNoteIsNeverStub(t *testing.T) {
	for _, tc := range []struct{ name, title, content string }{
		{"plain short", "Мысль", "короткая заметка"},
		{"manual mentioning login twice", "Как я чинил вход", "войти не получалось, пароль не подходил"},
		{"empty manual", "Черновик", ""},
	} {
		v := Classify(tc.title, tc.content, "", false)
		assert.Equal(t, StatusNone, v.Status, tc.name)
		assert.False(t, v.ImportShaped, tc.name)
	}
}

// A login form or redirect remains unavailable through the canonical heuristic
// even when the extracted template is longer than the thin-body threshold.
func TestClassify_LoginFormContentIsFlagged(t *testing.T) {
	form := strings.Repeat("Войдите в аккаунт. ", 6) +
		"Введите пароль. Sign in to continue. Authentication required. " +
		strings.Repeat("Дополнительный текст шаблона страницы входа. ", 12)
	assert.Greater(t, len([]rune(form)), thinBodyRunes, "fixture must exceed the thin threshold")
	v := Classify("Вход в сервис", importShape("https://app.example.com/login", form), "https://app.example.com/login", true)
	assert.Equal(t, StatusUnavailable, v.Status)
	assert.Equal(t, "authwall-heuristic", v.Reason)
}

// Thin login-looking capture without canonical direct evidence is exactly the
// AUTHWALL-2 review case: short import, but no proof of an unavailable capture.
func TestClassify_LoginRedirectThinCaptureNeedsReview(t *testing.T) {
	body := "Криптобиржа BingX: страница входа в аккаунт."
	v := Classify("BingX: вход", importShape("https://bingx.com/ru/accounts/login?redirect=", body), "https://bingx.com/ru/accounts/login?redirect=", true)
	assert.Equal(t, StatusNeedsReview, v.Status)
}

// Import shape with an empty body after the first-line link — nothing captured.
func TestClassify_EmptyBodyAfterImportLinkIsFlagged(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"nothing after link", "## [100 книг](http://x.example/)\n\n"},
		{"whitespace only", "## [100 книг](http://x.example/)\n\n  \n\t\n"},
	} {
		v := Classify("100 книг", tc.content, "http://x.example/", true)
		assert.Equal(t, StatusUnavailable, v.Status, tc.name)
		assert.Equal(t, "empty-body", v.Reason, tc.name)
	}
}

// AUTHWALL-2: a thin imported body is reviewable evidence, not proof of an
// unavailable capture. It enters the needs_review queue at the same boundary.
func TestClassify_ThinImportedBodyNeedsReviewAtBoundary(t *testing.T) {
	body199 := strings.Repeat("а", 199)
	v := Classify("Thin", importShape("http://x.example/", body199), "http://x.example/", true)
	assert.Equal(t, StatusNeedsReview, v.Status)
	assert.Equal(t, "thin-body", v.Reason)
	assert.Equal(t, 199, v.BodyRunes)
}

func TestClassify_BodyAtThresholdIsAvailable(t *testing.T) {
	body200 := strings.Repeat("а", 200)
	v := Classify("Border", importShape("http://x.example/", body200), "http://x.example/", true)
	assert.Equal(t, StatusNone, v.Status)
	assert.Equal(t, "substantial-content", v.Reason)
}

// Real substantial import — normal case, no flag.
func TestClassify_SubstantialImportIsAvailable(t *testing.T) {
	body := "Первый абзац содержательной статьи с достаточным числом слов и смысла.\n\n" +
		"Второй абзац продолжает материал, приводит примеры и детали реализации. " +
		strings.Repeat("Ещё подробности и анализ. ", 10)
	v := Classify("Статья", importShape("http://x.example/a", body), "http://x.example/a", true)
	assert.Equal(t, StatusNone, v.Status)
}

// Owner annotation is deliberate markup: «за авторизацией» in the body means
// the owner already judged the page — trust it regardless of body length.
func TestClassify_OwnerAnnotationIsFlagged(t *testing.T) {
	body := "Урок курса Go Basics: структуры в Go. Страница за авторизацией. " + strings.Repeat("Дополнительные слова описания. ", 20)
	v := Classify("Хекслет", importShape("https://ru.hexlet.io/courses/go-basics/lessons/x", body), "https://ru.hexlet.io/courses/go-basics/lessons/x", true)
	assert.Equal(t, StatusUnavailable, v.Status)
	assert.Equal(t, "owner-annotation", v.Reason)
}

// ImportShaped remains diagnostic, but provenance decides: a manual note with
// source_url is not classified as an import and never becomes thin.
func TestClassify_SourceURLAloneDoesNotMakeManualNoteImport(t *testing.T) {
	v := Classify("Thin", "единственная короткая строка", "http://x.example/", false)
	assert.True(t, v.ImportShaped)
	assert.Equal(t, StatusNone, v.Status)
	assert.Equal(t, "manual-note", v.Reason)
}

// The heuristic must not fire on long real content merely mentioning login —
// the canonical cap keeps substantial articles out (consistency with refetch).
func TestClassify_LongLoginMentionIsNotAuthwall(t *testing.T) {
	body := "Разбор механизмов аутентификации: войти можно по паролю или ключу. " +
		strings.Repeat("Техническая статья о протоколах и реализации. ", 50)
	assert.Greater(t, len([]rune(body)), 2000)
	v := Classify("Auth deep dive", importShape("http://x.example/auth", body), "http://x.example/auth", true)
	assert.Equal(t, StatusNone, v.Status)
}
