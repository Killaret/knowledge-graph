package contentstatus

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClassify_AUTHWALL2_ManualShortWithSourceURLStaysNormal(t *testing.T) {
	v := Classify("Manual", "короткая ручная заметка", "https://example.com/reference", false)
	assert.Equal(t, StatusNone, v.Status)
	assert.Equal(t, "manual-note", v.Reason)
}

func TestClassify_AUTHWALL2_ImportedThinBodyNeedsReview(t *testing.T) {
	body := strings.Repeat("а", 199)
	v := Classify("Thin", importShape("https://example.com/a", body), "https://example.com/a", true)
	assert.Equal(t, StatusNeedsReview, v.Status)
	assert.Equal(t, "thin-body", v.Reason)
	assert.Equal(t, 199, v.BodyRunes)
}

func TestClassify_AUTHWALL2_ImportedDirectEvidenceStaysUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		reason  string
	}{
		{"empty body", importShape("https://example.com/a", ""), "empty-body"},
		{"owner annotation", importShape("https://example.com/a", "Страница за авторизацией."), "owner-annotation"},
	} {
		v := Classify("Imported", tc.content, "https://example.com/a", true)
		assert.Equal(t, StatusUnavailable, v.Status, tc.name)
		assert.Equal(t, tc.reason, v.Reason, tc.name)
	}
}

func TestClassify_AUTHWALL2_ImportedSubstantialStaysNormal(t *testing.T) {
	body := strings.Repeat("содержательный текст импортной статьи. ", 20)
	v := Classify("Imported", importShape("https://example.com/a", body), "https://example.com/a", true)
	assert.Equal(t, StatusNone, v.Status)
	assert.Equal(t, "substantial-content", v.Reason)
}
