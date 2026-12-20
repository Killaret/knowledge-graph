package main

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"knowledge-graph/internal/application/refetch"
)

func esc(s string) string { return html.EscapeString(s) }

func urlHTML(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "<code>" + esc(raw) + "</code>"
	}
	return "<a href=\"" + esc(raw) + "\">" + esc(raw) + "</a>"
}

func sortedCounts(counts map[refetch.BatchStatus]int) string {
	keys := make([]string, 0, len(counts))
	for status := range counts {
		keys = append(keys, string(status))
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, counts[refetch.BatchStatus(key)]))
	}
	return strings.Join(parts, ", ")
}

func renderPreviewHTML(manifest refetch.Manifest) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>REFETCH-1 preview</title>
<style>
body{font-family:system-ui,-apple-system,Segoe UI,sans-serif;margin:24px;line-height:1.45;color:#17202a} table{border-collapse:collapse;width:100%;margin:12px 0}td,th{border:1px solid #ccd;padding:6px;vertical-align:top}th{background:#f2f4f8;text-align:left}.ready{background:#eefbee}.skip{background:#faf3e8}.bad{background:#fdeeee}pre{white-space:pre-wrap;word-break:break-word;max-height:520px;overflow:auto;background:#f7f7f9;padding:10px;border:1px solid #ddd}.cols{display:grid;grid-template-columns:1fr 1fr;gap:16px}code{background:#f3f3f3;padding:1px 4px}.meta{color:#4d5656;font-size:0.93em}
</style></head><body>`)
	b.WriteString("<h1>REFETCH-1 — preview без записи</h1>")
	fmt.Fprintf(&b, "<p class=\"meta\">Сформирован: %s UTC<br>Источник: <code>%s</code><br>Секция: <code>%s</code><br>Manifest hash: <code>%s</code><br>NLP validation: <code>%t</code></p>",
		manifest.GeneratedAt.Format(time.RFC3339), esc(manifest.Source), esc(manifest.Section), manifest.ManifestHash, manifest.NLPValidated)
	fmt.Fprintf(&b, "<p><strong>Счётчики:</strong> %s</p>", esc(sortedCounts(manifest.Counts)))
	b.WriteString("<p>Запись возможна только командой apply с этим hash. Строки не в статусе <code>ready</code> не применяются. Перед каждой записью драйвер заново читает заметку и источник: при расхождении hash запись пропускается.</p>")
	b.WriteString("<table><tr><th>Статус</th><th>Заметка</th><th>Было → станет</th><th>Метрики</th><th>Причина/ошибка</th></tr>")
	for _, item := range manifest.Items {
		class := "skip"
		switch item.Status {
		case refetch.StatusReady:
			class = "ready"
		case refetch.StatusAuthwallSuspected, refetch.StatusInvalidResult, refetch.StatusNLPValidationFailed:
			class = "bad"
		}
		fmt.Fprintf(&b, "<tr class=\"%s\"><td><code>%s</code></td><td><code>%s</code><br>%s</td><td><strong>%s</strong><br>→<br><strong>%s</strong></td><td>runes %d → %d<br>extracted %d<br>noise %d / sections %d<br>title changed: %t<br>NLP: %s</td><td>%s<br>%s</td></tr>",
			class, esc(string(item.Status)), item.NoteID, urlHTML(item.SourceURL), esc(item.CurrentTitle), esc(item.ProposedTitle), item.CurrentRunes, item.ProposedRunes, item.ExtractedRunes, item.NoiseDropped, item.SectionsDropped, item.TitleChanged, esc(item.NLPValidation), esc(item.Reason), esc(item.Error))
	}
	b.WriteString("</table>")
	for _, item := range manifest.Items {
		if item.Status != refetch.StatusReady {
			continue
		}
		fmt.Fprintf(&b, "<h2>%s — %s</h2>", item.NoteID, esc(item.ProposedTitle))
		fmt.Fprintf(&b, "<p class=\"meta\">current hash <code>%s</code>; proposed hash <code>%s</code>; url <code>%s</code></p>", item.CurrentHash, item.ProposedHash, esc(item.SourceURL))
		b.WriteString("<div class=\"cols\"><div><h3>Текущая версия</h3><pre>")
		b.WriteString(esc(item.CurrentContent))
		b.WriteString("</pre></div><div><h3>Предлагаемая версия</h3><pre>")
		b.WriteString(esc(item.ProposedContent))
		b.WriteString("</pre></div></div>")
	}
	b.WriteString("</body></html>")
	return b.String()
}

func renderApplyHTML(items []refetch.BatchItem, enqueued []string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>REFETCH-1 apply report</title><style>body{font-family:system-ui;margin:24px}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccc;padding:6px}.applied{background:#eefbee}.skip{background:#faf3e8}pre{white-space:pre-wrap}</style></head><body>`)
	b.WriteString("<h1>REFETCH-1 — отчёт apply</h1>")
	fmt.Fprintf(&b, "<p>Применено: %d; производные normalize поставлены: %d</p>", len(filterStatus(items, refetch.StatusApplied)), len(enqueued))
	b.WriteString("<table><tr><th>Статус</th><th>Заметка</th><th>Причина</th><th>Ошибка</th></tr>")
	for _, item := range items {
		class := "skip"
		if item.Status == refetch.StatusApplied {
			class = "applied"
		}
		fmt.Fprintf(&b, "<tr class=\"%s\"><td><code>%s</code></td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>", class, esc(string(item.Status)), item.NoteID, esc(item.Reason), esc(item.Error))
	}
	b.WriteString("</table></body></html>")
	return b.String()
}

func filterStatus(items []refetch.BatchItem, status refetch.BatchStatus) []refetch.BatchItem {
	out := make([]refetch.BatchItem, 0)
	for _, item := range items {
		if item.Status == status {
			out = append(out, item)
		}
	}
	return out
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func writePreviewOutputs(dir string, manifest refetch.Manifest) error {
	if err := writeJSON(filepath.Join(dir, "manifest.json"), manifest); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.html"), []byte(renderPreviewHTML(manifest)), 0o600)
}

func writeApplyOutputs(dir string, items []refetch.BatchItem, enqueued []string) error {
	report := struct {
		GeneratedAt time.Time                   `json:"generated_at"`
		Items       []refetch.BatchItem         `json:"items"`
		Counts      map[refetch.BatchStatus]int `json:"counts"`
		Enqueued    []string                    `json:"derivatives_enqueued"`
	}{GeneratedAt: time.Now().UTC(), Items: items, Counts: refetch.Counts(items), Enqueued: enqueued}
	if err := writeJSON(filepath.Join(dir, "apply-report.json"), report); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "apply-report.html"), []byte(renderApplyHTML(items, enqueued)), 0o600)
}
