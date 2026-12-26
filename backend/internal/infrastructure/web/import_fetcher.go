package web

import (
	"bytes"
	"context"
	"fmt"
	"io"
	importer "knowledge-graph/internal/application/import"
	"knowledge-graph/internal/shared/textutil"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	maxFetchBodySize = 1 << 20 // 1 MiB
	maxTitleRunes    = 200
)

// ImportFetcher fetches a web page and extracts its structured content
// (URL-HEADING-1 stage A). It is the production implementation of
// importer.ContentExtractor.
type ImportFetcher struct {
	client          *http.Client
	contentMaxRunes int
}

// NewImportFetcher creates an ImportFetcher with safe defaults. The section
// budget comes from IMPORT_CONTENT_MAX_RUNES (default 20000, stage A).
func NewImportFetcher() *ImportFetcher {
	return &ImportFetcher{
		client:          newSecureHTTPClient(10 * time.Second),
		contentMaxRunes: contentMaxRunesFromEnv(),
	}
}

// NewImportFetcherWithClient creates an ImportFetcher with a custom HTTP client.
// The client transport is wrapped in the same URL policy as the production
// client; tests map public-looking hosts onto httptest listeners instead of
// disabling that policy.
func NewImportFetcherWithClient(client *http.Client) *ImportFetcher {
	f := NewImportFetcher()
	if client != nil {
		cloned := *client
		cloned.Transport = wrapTransportWithURLPolicy(cloned.Transport)
		f.client = &cloned
	}
	return f
}

// isValidRedirectURL is the network-layer guard for both the initial request
// and every redirect target. The application service performs the same check
// earlier for user-facing validation; this copy is deliberate defense in
// depth at the point where the request is executed.
func isValidRedirectURL(raw string) bool {
	return importer.IsAllowedURL(raw)
}

type urlPolicyTransport struct {
	base http.RoundTripper
}

func (t urlPolicyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !isValidRedirectURL(req.URL.String()) {
		return nil, fmt.Errorf("URL is not allowed: %s", req.URL.Redacted())
	}
	return t.base.RoundTrip(req)
}

func wrapTransportWithURLPolicy(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if _, ok := base.(urlPolicyTransport); ok {
		return base
	}
	return urlPolicyTransport{base: base}
}

func newSecureHTTPClient(timeout time.Duration) *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	var transport *http.Transport
	if ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	transport.DialContext = dialPublicAddress
	return &http.Client{
		Timeout:   timeout,
		Transport: wrapTransportWithURLPolicy(transport),
	}
}

func dialPublicAddress(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}

	publicIPs := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if isPublicIP(ip) {
			publicIPs = append(publicIPs, ip)
		}
	}
	if len(publicIPs) == 0 {
		return nil, fmt.Errorf("host %q does not resolve to a public IP", host)
	}

	dialer := &net.Dialer{}
	var lastErr error
	for _, ip := range publicIPs {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

var nonRoutableIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func isPublicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, prefix := range nonRoutableIPPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func contentMaxRunesFromEnv() int {
	if v := os.Getenv("IMPORT_CONTENT_MAX_RUNES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return defaultContentMaxRunes
}

// Extract fetches the URL, parses HTML and returns the structured page
// (title candidates, outline, Markdown body, related links, truncation
// metadata). The URL policy is enforced here as well as in the application
// layer: this is the last boundary before a network request and it also covers
// redirect targets through urlPolicyTransport.
func (f *ImportFetcher) Extract(ctx context.Context, rawURL string) (*importer.ExtractedPage, error) {
	if !isValidRedirectURL(rawURL) {
		return nil, fmt.Errorf("URL is not allowed: %s", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KnowledgeGraphBot/1.0")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, &importer.HTTPStatusError{Code: resp.StatusCode}
	}

	// Read the (1 MiB-capped) body fully: charset detection needs to inspect
	// the bytes anyway, and buffering lets us override an uncertain guess —
	// x/net falls back to windows-1252 on pages without a declaration
	// (Confluence: <meta charset="">), which garbles legitimate UTF-8.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBodySize))
	if err != nil {
		return nil, err
	}

	doc, err := html.Parse(decodeHTMLBody(body, resp.Header.Get("Content-Type")))
	if err != nil {
		return nil, err
	}

	page := extractPage(doc, rawURL, f.contentMaxRunes)

	// Sanitize so we never pass an invalid UTF-8 string further up.
	page.Title = textutil.SanitizeUTF8(cleanText(page.Title))
	page.Text = textutil.SanitizeUTF8(page.Text)
	for i := range page.TitleCandidates {
		page.TitleCandidates[i] = textutil.SanitizeUTF8(cleanText(page.TitleCandidates[i]))
	}
	for i := range page.Outline {
		page.Outline[i].Text = textutil.SanitizeUTF8(page.Outline[i].Text)
	}

	// Truncate the title without splitting multi-byte runes.
	page.Title = textutil.TruncateToMaxRunes(page.Title, maxTitleRunes)

	return page, nil
}

// decodeHTMLBody converts body to a UTF-8 reader based on the declared
// Content-Type or a <meta charset> declaration. When detection is not
// certain, HTML5 mandates UTF-8 — an uncertain guess (x/net falls back to
// windows-1252 on pages without a declaration, e.g. Confluence's
// <meta charset="">) must not decode, or legitimate UTF-8 is garbled.
func decodeHTMLBody(body []byte, contentType string) io.Reader {
	enc, _, certain := charset.DetermineEncoding(body, contentType)
	var reader io.Reader = bytes.NewReader(body)
	if certain && enc != nil {
		reader = enc.NewDecoder().Reader(reader)
	}
	return reader
}

func extractTitle(n *html.Node) string {
	if n.Type == html.ElementNode && n.Data == "title" {
		return cleanText(extractText(n))
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if t := extractTitle(c); t != "" {
			return t
		}
	}
	return ""
}

func cleanText(s string) string {
	s = strings.TrimSpace(s)
	lines := strings.Split(s, "\n")
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, "\n")
}

func extractText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(extractText(c))
	}
	return b.String()
}
