package web

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	importer "knowledge-graph/internal/application/import"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

// goldenEntry mirrors expected.json: the human-verified expected values from
// the probe report (docs/tasks/URL-HEADING-1-findings-probe.md).
type goldenEntry struct {
	URL          string   `json:"url"`
	Title        string   `json:"title"`
	OutlineFirst []string `json:"outline_first"` // first outline texts, in order
	FetchError   bool     `json:"fetch_error"`   // page was a 4xx/5xx at probe time
}

// extractionInvariantEntry pins the pre-M1 extraction contract. M1 may move
// whitespace and block boundaries, but it must not add or drop content runes
// and must not alter title/outline/noise/budget metadata.
type extractionInvariantEntry struct {
	Title                   string                  `json:"title"`
	TitleCandidates         []string                `json:"title_candidates"`
	Outline                 []importer.OutlineEntry `json:"outline"`
	NoiseDropped            int                     `json:"noise_dropped"`
	SectionsDropped         int                     `json:"sections_dropped"`
	TextNonWhitespaceRunes  int                     `json:"text_nonwhitespace_runes"`
	TextNonWhitespaceSHA256 string                  `json:"text_nonwhitespace_sha256"`
}

func loadExtractionInvariant(t *testing.T) map[string]extractionInvariantEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "urlheading", "extraction_invariant.json"))
	require.NoError(t, err, "read extraction_invariant.json")
	var m map[string]extractionInvariantEntry
	require.NoError(t, json.Unmarshal(data, &m), "parse extraction_invariant.json")
	return m
}

func nonWhitespaceRunes(s string) []rune {
	var out []rune
	for _, r := range s {
		if !unicode.IsSpace(r) {
			out = append(out, r)
		}
	}
	return out
}

func loadGolden(t *testing.T) map[string]goldenEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "urlheading", "expected.json"))
	if err != nil {
		t.Fatalf("read expected.json: %v", err)
	}
	var m map[string]goldenEntry
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse expected.json: %v", err)
	}
	return m
}

func extractSnapshot(t *testing.T, id, rawURL string) *importer.ExtractedPage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "urlheading", id+".html"))
	if err != nil {
		t.Fatalf("open snapshot %s: %v", id, err)
	}
	// Snapshots carry no HTTP headers; "" mirrors a missing Content-Type.
	doc, err := html.Parse(decodeHTMLBody(data, ""))
	if err != nil {
		t.Fatalf("parse %s: %v", id, err)
	}
	return extractPage(doc, rawURL, defaultContentMaxRunes)
}

// TestGoldenURLHeading runs the 19-snapshot golden set (URL-HEADING-1 stage A,
// criterion 1): title matches expected.json exactly, outline entries are
// checked as an ordered subsequence — extra headings between the expected
// ones are fine. The spec's bar is ≥15/19 for both metrics; the per-page
// report is printed for docs/tasks/URL-HEADING-1-heading-extraction.md.
func TestGoldenURLHeading(t *testing.T) {
	expected := loadGolden(t)
	titleHits, outlineHits, graded := 0, 0, 0
	var report []string

	ids := make([]string, 0, len(expected))
	for id := range expected {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		exp := expected[id]
		if exp.FetchError {
			continue // 17: the 404 page never reaches extraction
		}
		graded++
		page := extractSnapshot(t, id, exp.URL)

		if page.Title == exp.Title {
			titleHits++
			report = append(report, fmt.Sprintf("%s title OK", id))
		} else {
			report = append(report, fmt.Sprintf("%s title MISS: got %q, want %q (candidates %v)",
				id, page.Title, exp.Title, page.TitleCandidates))
		}

		if outlineContainsSubsequence(page.Outline, exp.OutlineFirst) {
			outlineHits++
		} else {
			var got []string
			for _, h := range page.Outline {
				got = append(got, h.Text)
			}
			report = append(report, fmt.Sprintf("%s outline MISS: want subsequence %v, got %v",
				id, exp.OutlineFirst, got))
		}
	}

	for _, line := range report {
		t.Log(line)
	}
	t.Logf("titles %d/%d, outlines %d/%d", titleHits, graded, outlineHits, graded)
	// Spec bar: ≥15/19. The tuned extractor reaches 18/18 (all non-404
	// fixtures), so every miss is now a hard regression — an intentional
	// extractor change must update expected.json in the same commit.
	assert.GreaterOrEqual(t, titleHits, 15, "golden titles below the 15/19 bar")
	assert.GreaterOrEqual(t, outlineHits, 15, "golden outlines below the 15/19 bar")
	for _, line := range report {
		if strings.Contains(line, "MISS") {
			t.Errorf("golden regression: %s", line)
		}
	}
}

// TestGoldenExtractionInvariant is the EXTRACT-1.2 R3 guard: the M1 block
// model may change whitespace and line/block boundaries, but the sequence of
// non-whitespace runes and all extraction metadata must be byte-for-byte the
// pre-M1 contract on every non-404 golden snapshot.
func TestGoldenExtractionInvariant(t *testing.T) {
	expected := loadGolden(t)
	invariant := loadExtractionInvariant(t)

	ids := make([]string, 0, len(invariant))
	for id := range invariant {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	require.Len(t, ids, 18, "18 non-404 golden snapshots must be pinned")

	for _, id := range ids {
		exp := invariant[id]
		page := extractSnapshot(t, id, expected[id].URL)
		compact := nonWhitespaceRunes(page.Text)
		sum := sha256.Sum256([]byte(string(compact)))

		assert.Equal(t, exp.Title, page.Title, "%s title changed", id)
		assert.Equal(t, exp.TitleCandidates, page.TitleCandidates, "%s title candidates changed", id)
		assert.Equal(t, exp.Outline, page.Outline, "%s outline changed", id)
		assert.Equal(t, exp.NoiseDropped, page.NoiseDropped, "%s noise counter changed", id)
		assert.Equal(t, exp.SectionsDropped, page.SectionsDropped, "%s sections counter changed", id)
		assert.Equal(t, exp.TextNonWhitespaceRunes, len(compact), "%s non-whitespace rune count changed", id)
		assert.Equal(t, exp.TextNonWhitespaceSHA256, fmt.Sprintf("%x", sum), "%s non-whitespace rune sequence changed", id)
	}
}

// outlineContainsSubsequence reports whether want's texts appear in got in
// order.
func outlineContainsSubsequence(got []importer.OutlineEntry, want []string) bool {
	i := 0
	for _, h := range got {
		if i < len(want) && h.Text == want[i] {
			i++
		}
	}
	return i == len(want)
}

// TestGoldenDump prints actual extraction for every snapshot; used during
// development to fill expected.json. KG_DUMP=1 go test -run TestGoldenDump.
func TestGoldenDump(t *testing.T) {
	if os.Getenv("KG_DUMP") == "" {
		t.Skip("set KG_DUMP=1 to dump golden extraction")
	}
	entries, _ := os.ReadDir(filepath.Join("testdata", "urlheading"))
	expected := loadGolden(t)
	for _, e := range entries {
		name := e.Name()
		if filepath.Ext(name) != ".html" {
			continue
		}
		id := name[:len(name)-5]
		exp := expected[id]
		page := extractSnapshot(t, id, exp.URL)
		fmt.Printf("=== %s %s\n", id, exp.URL)
		fmt.Printf("TITLE: %q (source=%s)\n", page.Title, page.TitleSource)
		fmt.Printf("CANDS: %q\n", page.TitleCandidates)
		fmt.Printf("NOISE: %d dropped, sections_dropped=%d, links=%d\n",
			page.NoiseDropped, page.SectionsDropped, len(page.RelatedLinks))
		var ol []string
		for _, h := range page.Outline {
			ol = append(ol, fmt.Sprintf("h%d:%s", h.Level, h.Text))
		}
		fmt.Printf("OUTLINE: %v\n", ol)
		fmt.Printf("TEXT[%d runes]: %.300s\n", len([]rune(page.Text)), page.Text)
	}
}

// --- Mutation detectors and adversarial coverage (URL-HEADING-1, criteria
// 2/4/5 and the adversarial phase) ---

func parseHTML(t *testing.T, body string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(body))
	require.NoError(t, err)
	return doc
}

func extractArticleHTML(t *testing.T, inner string) *importer.ExtractedPage {
	t.Helper()
	doc := parseHTML(t, `<html><body><main><article>`+inner+`</article></main></body></html>`)
	return extractPage(doc, "https://example.com/page", defaultContentMaxRunes)
}

func extractTestdataHTML(t *testing.T, relPath, rawURL string) *importer.ExtractedPage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", relPath))
	require.NoError(t, err)
	doc, err := html.Parse(decodeHTMLBody(data, ""))
	require.NoError(t, err)
	return extractPage(doc, rawURL, defaultContentMaxRunes)
}

func TestInlineWhitespaceBoundaries(t *testing.T) {
	tests := []struct {
		name string
		html string
		want string
	}{
		{
			"coursera adjacent stat spans",
			`<p><span>9 videos</span><span>8 readings</span><span>1 assignment</span><span>2 peer reviews</span></p>`,
			"9 videos 8 readings 1 assignment 2 peer reviews",
		},
		{
			"englex author role spans",
			`<p><span>Ирина Дяченко</span><span>Автор</span></p>`,
			"Ирина Дяченко Автор",
		},
		{
			"manning infinitive split across link boundary",
			`<p><span>to</span><a href="/x">look</a></p>`,
			"to look",
		},
		{
			"manning brand preposition split across link boundary",
			`<p><span>in</span><a href="/x">Manning's</a></p>`,
			"in Manning's",
		},
		{
			"ratings punctuation group",
			`<p><span>Instructor ratings</span><span>(</span><span>230 ratings</span><span>)</span></p>`,
			"Instructor ratings (230 ratings)",
		},
		{
			"existing newline whitespace is not duplicated",
			"<p><span>9 videos</span>\n  <span>8 readings</span></p>",
			"9 videos 8 readings",
		},
		{
			"closing and opening punctuation matrix",
			`<p><span>foo</span><span>(</span><span>bar</span><span>)</span><span>next</span><span>,</span><span>end</span><span>.</span></p>`,
			"foo (bar) next, end.",
		},
		{
			"nested span link strong em sequence",
			`<p><span>use</span><a href="/x">the</a><strong>code</strong><em>now</em></p>`,
			"use the **code** *now*",
		},
		{
			"formatting tag does not split a word",
			`<p>un<strong>believ</strong>able</p>`,
			"un**believ**able",
		},
		{
			"formatting tag does not split a widget-cluster word",
			`<div>un<strong>believ</strong>able</div>`,
			"unbelievable",
		},
		{
			"square bracket punctuation group",
			`<p><span>foo</span><span>[</span><span>bar</span><span>]</span></p>`,
			"foo [bar]",
		},
		{
			"inline code keeps internal spaces and gets fragment boundaries",
			`<p><span>run</span><code>x  y</code><span>now</span></p>`,
			"run `x  y` now",
		},
		{
			"inline code does not split a compound identifier",
			`<p>get<code>Foo</code>Bar</p>`,
			"get`Foo`Bar",
		},
		{
			"adjacent numeric fragments",
			`<p><span>12</span><span>34</span></p>`,
			"12 34",
		},
		{
			"decimal dot is not split across numeric fragments",
			`<p><span>1</span><span>.</span><span>5</span></p>`,
			"1.5",
		},
		{
			"decimal comma is not split across numeric fragments",
			`<p><span>1</span><span>,</span><span>5</span></p>`,
			"1,5",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := extractArticleHTML(t, tt.html)
			assert.Equal(t, tt.want, page.Text)
		})
	}
}

func TestNestedInlineWrappersDoNotSplitWords(t *testing.T) {
	// Review 86, Б1: a transparent span/a wrapper around strong/em/code must
	// not reset the intra-word boundary — nested cases behave exactly like
	// the direct `un<strong>believ</strong>able` ones.
	tests := []struct {
		name string
		html string
		want string
	}{
		{
			"span wrapper around strong inside a word",
			`<p>un<span><strong>believ</strong></span>able</p>`,
			"un**believ**able",
		},
		{
			"link wrapper around strong inside a word",
			`<p>un<a href="/x"><strong>believ</strong></a>able</p>`,
			"un**believ**able",
		},
		{
			"span wrapper around code inside an identifier",
			`<p>get<span><code>Foo</code></span>Bar</p>`,
			"get`Foo`Bar",
		},
		{
			"span wrapper around strong inside a widget-cluster word",
			`<div>un<span><strong>believ</strong></span>able</div>`,
			"unbelievable",
		},
		{
			"span wrapper around em inside a word",
			`<p>un<span><em>believ</em></span>able</p>`,
			"un*believ*able",
		},
		{
			"link wrapper around code inside an identifier",
			`<p>get<a href="/x"><code>Foo</code></a>Bar</p>`,
			"get`Foo`Bar",
		},
		{
			"nested wrappers do not merge separate words",
			`<p><span><strong>one</strong></span> <span><em>two</em></span></p>`,
			"**one** *two*",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := extractArticleHTML(t, tt.html)
			assert.Equal(t, tt.want, page.Text)
		})
	}
}

func TestInlineCodeInMixedFlowDoesNotBecomeBlock(t *testing.T) {
	// Review 86, Б2: <code> nested in an inline-only generic wrapper inside
	// mixed inline flow is inline content, not a legacy block — the whole
	// container is one widget cluster without a fenced block.
	page := extractArticleHTML(t, `<div>get<span><code>Foo</code></span>Bar</div>`)
	assert.Equal(t, "get`Foo`Bar", page.Text)
	assert.NotContains(t, page.Text, "```")
}

func TestSoleContentCodeStaysLegacyBlock(t *testing.T) {
	// The counterweight: a <code> that constitutes the entire content of its
	// wrapper chain is the legacy block-code case — no inline mixing around it,
	// so the fenced rendering is preserved.
	page := extractArticleHTML(t, `<div><code>whole chunk</code></div><p>after</p>`)
	assert.Contains(t, page.Text, "```")
	assert.Contains(t, page.Text, "whole chunk")
}

func TestInlineOnlyWidgetFormsOneCluster(t *testing.T) {
	page := extractArticleHTML(t, `<div class="instructor-card"><div><span>Instructor ratings</span><span>(</span></div><div><span>230 ratings</span><span>)</span></div></div><p>Next section</p>`)
	assert.Equal(t, "Instructor ratings (230 ratings)\n\nNext section", page.Text)
}

func TestAdjacentInlineOnlyWrappersFormOneCluster(t *testing.T) {
	page := extractArticleHTML(t, `<div><span>Alpha</span></div><div><span>Beta</span></div><p>Next section</p>`)
	assert.Equal(t, "Alpha Beta\n\nNext section", page.Text)
}

func TestInlineCodeInsideBlockquoteKeepsSpacesAndLines(t *testing.T) {
	page := extractArticleHTML(t, `<blockquote><span>run</span><code>x  y</code><span>now</span></blockquote><blockquote>first
second</blockquote>`)
	assert.Contains(t, page.Text, "> run `x  y` now")
	assert.Contains(t, page.Text, "> first\n> second")
}

func TestWidgetClusterDoesNotCrossRealBlocks(t *testing.T) {
	page := extractArticleHTML(t, `<div><span>lead</span></div><p>paragraph</p><div><span>tail</span></div><ul><li>item</li></ul><div><span>after</span></div>`)
	assert.Equal(t, "lead\n\nparagraph\n\ntail\n\n- item\n\nafter", page.Text)
}

func TestWidgetClusterDoesNotCrossNestedRealBlocks(t *testing.T) {
	page := extractArticleHTML(t, `<div><span>lead</span><div><section><p>nested</p></section></div><span>tail</span></div>`)
	assert.Equal(t, "lead\n\nnested\n\ntail", page.Text)
}

func TestWidgetClusterDoesNotAbsorbHeadings(t *testing.T) {
	page := extractArticleHTML(t, `<div><span>lead</span><h2>Head</h2><span>tail</span></div>`)
	assert.Equal(t, "lead\n\n## Head\n\ntail", page.Text)
	require.Len(t, page.Outline, 1)
	assert.Equal(t, importer.OutlineEntry{Level: 2, Text: "Head"}, page.Outline[0])
}

func TestInlineBoundariesInsideListTableAndQuote(t *testing.T) {
	page := extractArticleHTML(t, `<ul><li><span>foo</span><span>bar</span></li></ul><table><tr><td><span>left</span><span>right</span></td></tr></table><blockquote><span>quote</span><span>tail</span></blockquote>`)
	assert.Contains(t, page.Text, "- foo bar")
	assert.Contains(t, page.Text, "| left right |")
	assert.Contains(t, page.Text, "> quote tail")
}

func TestFB43HTMLFixtures(t *testing.T) {
	tests := []struct {
		file string
		want string
	}{
		{"fb43/inline-glue.html", "9 videos 8 readings 1 assignment 2 peer reviews"},
		{"fb43/widget-cluster.html", "Instructor ratings (230 ratings)"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			page := extractTestdataHTML(t, tt.file, "https://coursera.example/course")
			assert.Equal(t, tt.want, page.Text)
		})
	}
}

func TestPromoHeadingsExcludedFromOutline(t *testing.T) {
	// Criterion 2: dropping "promo|subscribe" from noiseIDClass lets a
	// promo/subscribe h2 leak into the outline. Synthetic fixture: on the
	// real Skillbox snapshot (12) the subscribe blocks sit OUTSIDE the
	// selected container, so fixture alone cannot catch this mutation.
	doc := parseHTML(t, `<html><body><article><h1>Art</h1><div class="subscribe-widget"><h2>Спасибо за подписку</h2></div><h2>Real</h2></article></body></html>`)
	page := extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	texts := []string{}
	for _, h := range page.Outline {
		texts = append(texts, h.Text)
		assert.NotContains(t, h.Text, "подписку", "promo h2 leaked into outline")
	}
	assert.Equal(t, []string{"Art", "Real"}, texts)

	// Fixture check stays as a guard that real Skillbox promo never leaks.
	exp := loadGolden(t)["12"]
	for _, h := range extractSnapshot(t, "12", exp.URL).Outline {
		assert.NotContains(t, h.Text, "подписку")
	}
}

func TestArticleHeaderKeepsH1(t *testing.T) {
	// Criterion 2: mutating the <header> rule to drop every header loses the
	// h1 that article containers keep inside a header (fixture 15: babok).
	doc := parseHTML(t, `<html><body><div class="content"><header><h1>Статья в шапке</h1></header><p>text</p></div></body></html>`)
	page := extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	assert.Equal(t, "Статья в шапке", page.Title)

	// A top-level <header> under a <body> fallback IS chrome.
	doc = parseHTML(t, `<html><body><header><h1>Site Logo</h1><nav><a href="/x">x</a></nav></header><div class="content"><h1>Real Title</h1><p>text</p></div></body></html>`)
	page = extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	assert.Equal(t, "Real Title", page.Title)
}

func TestBudgetCutKeepsFittingWidgetClusterAssembled(t *testing.T) {
	longTail := strings.Repeat("tail ", 20)
	sections := []*section{{blocks: []block{
		{kind: blockKindWidgetCluster, text: "alpha beta", legacyUnits: []string{"alpha", "beta"}},
		{kind: blockKindParagraph, text: longTail, legacyUnits: []string{longTail}},
	}}}
	text, dropped := renderWithBudget(sections, 13)
	assert.Equal(t, 1, dropped)
	assert.Contains(t, text, "alpha beta")
	assert.NotContains(t, text, "alpha\n\nbeta")
	assert.NotContains(t, text, "tail")
}

func TestCodeFenceParityOnBudgetCut(t *testing.T) {
	// Criterion 2: a budget cut must never split a fenced code block —
	// the ``` count stays even and the dropped-sections trailer is
	// appended. Single kept fence + one dropped section: dropping the
	// closing fence (or cutting mid-block) makes the count odd.
	doc := parseHTML(t, `<html><body><article>
		<h1>T</h1><pre>`+strings.Repeat("x", 80)+`</pre>
		<h2>Second</h2><pre>`+strings.Repeat("y", 800)+`</pre><p>tail</p>
		</article></body></html>`)
	page := extractPage(doc, "https://example.com/a", 150)
	assert.Equal(t, 1, page.SectionsDropped)
	assert.Contains(t, page.Text, "обрезано")
	fences := strings.Count(page.Text, "```")
	assert.Equal(t, 2, fences, "expected exactly one balanced code block")
}

func TestSectionBudgetReplacesOld5000Cap(t *testing.T) {
	// Criterion 2 mutation detector: pinning the budget back to the old
	// 5000-rune text cap must fail — the Habr snapshot keeps far more.
	exp := loadGolden(t)["10"]
	page := extractSnapshot(t, "10", exp.URL)
	assert.Greater(t, utf8.RuneCountInString(page.Text), 5000,
		"IMPORT_CONTENT_MAX_RUNES budget regressed to the old 5000 cap")
	assert.Zero(t, page.SectionsDropped)
}

func TestRelatedLinksCapAndSchemeFilter(t *testing.T) {
	// Criterion 4: ≤20 links, http(s) only; the 21st link and non-http(s)
	// schemes (javascript:, mailto:, ftp:, relative) never reach metadata.
	var b strings.Builder
	b.WriteString(`<html><body><nav>`)
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&b, `<a href="https://x.example/%d">l%d</a>`, i, i)
	}
	b.WriteString(`<a href="javascript:void(0)">js</a><a href="mailto:a@b.c">mail</a>` +
		`<a href="ftp://x/f">ftp</a><a href="/relative">rel</a>`)
	b.WriteString(`</nav><article><h1>T</h1><p>text</p></article></body></html>`)
	page := extractPage(parseHTML(t, b.String()), "https://example.com/", defaultContentMaxRunes)
	assert.Len(t, page.RelatedLinks, 20, "spec: related_links is capped at 20")
	for _, l := range page.RelatedLinks {
		assert.True(t, strings.HasPrefix(l.URL, "https://"), "non-http link leaked: %s", l.URL)
	}
}

func TestHasSidebarModifierIsNotNoise(t *testing.T) {
	// Habr regression: tm-page__main_has-sidebar wraps the whole article —
	// a BEM modifier is not a sidebar (noiseIDClassAllowed).
	doc := parseHTML(t, `<html><body><div class="tm-page__main_has-sidebar"><article><h1>Habr Post</h1><p>body</p></article></div></body></html>`)
	page := extractPage(doc, "https://habr.com/x", defaultContentMaxRunes)
	assert.Equal(t, "Habr Post", page.Title)
	assert.Contains(t, page.Text, "body")
}

func TestModalContentIsNotAContainer(t *testing.T) {
	// jsonformatter regression: .modal-content must lose to the real
	// content block (chromeIDClass skips chrome-looking candidates).
	doc := parseHTML(t, `<html><body><div class="modal-content"><h2>Sign in</h2></div><div class="page-content"><h1>JSON Formatter</h1><p>real</p></div></body></html>`)
	page := extractPage(doc, "https://jsonformatter.org/", defaultContentMaxRunes)
	assert.Equal(t, "JSON Formatter", page.Title)
}

func TestOutlineNormalizesWithoutH1(t *testing.T) {
	// Adversarial: a page whose first heading is h3 must still start the
	// outline at level 2.
	doc := parseHTML(t, `<html><body><article><h3>Deep</h3><h4>Deeper</h4><p>x</p></article></body></html>`)
	page := extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	require.Len(t, page.Outline, 2)
	assert.Equal(t, 2, page.Outline[0].Level)
	assert.Equal(t, 3, page.Outline[1].Level)
}

func TestWideTableFallsBackToParagraphs(t *testing.T) {
	// Adversarial: a >6-column table renders as paragraphs, not Markdown.
	doc := parseHTML(t, `<html><body><article><h1>T</h1><table><tr><td>a</td><td>b</td><td>c</td><td>d</td><td>e</td><td>f</td><td>g</td></tr></table></article></body></html>`)
	page := extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	assert.NotContains(t, page.Text, "| --- |")
	assert.Contains(t, page.Text, "a b c d e f g")
}

func TestEmptyDocumentDoesNotPanic(t *testing.T) {
	page := extractPage(parseHTML(t, `<html><body></body></html>`), "https://example.com/", defaultContentMaxRunes)
	assert.Equal(t, "https://example.com/", page.Title)
	assert.Empty(t, page.Outline)
}

func TestNestedListRendering(t *testing.T) {
	doc := parseHTML(t, `<html><body><article><h1>T</h1><ul><li>one<ul><li>nested</li></ul></li><li>two</li></ul></article></body></html>`)
	page := extractPage(doc, "https://example.com/a", defaultContentMaxRunes)
	assert.Contains(t, page.Text, "- one")
	assert.Contains(t, page.Text, "  - nested")
	assert.Contains(t, page.Text, "- two")
}

func TestTitleSuffixStripping(t *testing.T) {
	// Criterion 2 mutation detector: without suffix stripping the <title>
	// candidate keeps " - jwt.io" and wins over the URL segment.
	doc := parseHTML(t, `<html><head><title>JSON Web Tokens - jwt.io</title></head><body><p>x</p></body></html>`)
	page := extractPage(doc, "https://jwt.io/", defaultContentMaxRunes)
	assert.Equal(t, "JSON Web Tokens", page.Title)
	assert.Contains(t, page.TitleCandidates, "JSON Web Tokens")
}
