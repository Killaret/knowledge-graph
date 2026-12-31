package quality

import "strings"

// SplitImportBody separates the body of an import-shaped note from its
// first-line link heading. hadLink is false when the first line is not the
// import marker — then body is the content unchanged. This is the shared
// shape parser: quality kind measurement, the refetch pipeline vocabulary and
// the AUTHWALL-1 classifier all read the same import shape.
func SplitImportBody(content string) (body string, hadLink bool) {
	lines := strings.SplitN(content, "\n", 2)
	if importFirstRe.MatchString(strings.TrimSpace(lines[0])) {
		if len(lines) == 1 {
			return "", true
		}
		return lines[1], true
	}
	return content, false
}

// HasImportFirstLine reports whether the content starts with the import link
// heading (## [title](http...)) — one half of the import shape, the other
// being metadata.source_url.
func HasImportFirstLine(content string) bool {
	lines := strings.SplitN(content, "\n", 2)
	return importFirstRe.MatchString(strings.TrimSpace(lines[0]))
}
