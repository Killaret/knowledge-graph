package quality

import "strings"

// authwallMaxRunes caps the login-wall heuristic: a long body is real content
// even when it mentions a sign-in form somewhere inside. The value is the
// refetch pipeline's historical constant — one implementation, one threshold.
const authwallMaxRunes = 2000

// LooksLikeAuthwall reports whether a title+text pair reads as a login or
// paywall stub rather than real page content. The heuristic is the canonical
// detector shared by the refetch preview pipeline and the AUTHWALL-1
// inventory/classifier: it fires on enough independent login/paywall markers,
// or one marker anchored in the title plus one anywhere.
//
// Pure: no IO, no model calls. Moved here from application/refetch so the
// inventory does not grow a second inconsistent classifier (AUTHWALL-1 spec).
func LooksLikeAuthwall(title, text string) bool {
	if len([]rune(text)) > authwallMaxRunes {
		return false
	}
	haystack := strings.ToLower(title + "\n" + text)
	patterns := []string{
		"sign in", "log in", "login", "access denied", "permission denied",
		"subscribe to continue", "create an account", "authentication required",
		"войдите", "войти", "авториз", "пароль", "доступ запрещ", "доступ ограничен",
		"оформите подписку", "нужна подписка",
	}
	hits := 0
	for _, pattern := range patterns {
		if strings.Contains(haystack, pattern) {
			hits++
		}
	}
	titleHits := 0
	lowerTitle := strings.ToLower(title)
	for _, pattern := range patterns {
		if strings.Contains(lowerTitle, pattern) {
			titleHits++
		}
	}
	return hits >= 2 || (titleHits > 0 && hits >= 1)
}
