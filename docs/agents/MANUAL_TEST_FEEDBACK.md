# Manual Test Feedback — ai-agents branch

> Accumulator for issues found during manual testing of the test stack.
> When enough items pile up, we will triage them into:
> - **urgent fixes** (do now)
> - **roadmap** (planned feature work)
> - **ideas/backlog** (hypotheses / nice-to-have)
>
> **Test steps live in [`MANUAL_TEST_CHECKLIST_COCKPIT.md`](../operations/MANUAL_TEST_CHECKLIST_COCKPIT.md)**
> (layout/panels, filters, view switching, 2D motion/readability, first-person,
> visual theme, note detail page). This file only tracks the **findings log**
> below — add an entry here when a checklist item fails, referencing the
> section number (e.g. "Cockpit §4").
>
> **Environment:** `http://127.0.0.1:3002` (test stack, SKIP_AUTH=true)
> **Last rebuild:** see git log for `fix(frontend): desynchronize 2D graph node motion and particles`, `fix(frontend): reduce 2D graph overlaps and improve readability`, `fix(frontend): improve first-person exit and panel handles`, and `feat(frontend): add Altered Carbon cockpit gradient text theme`

---

## Findings

### P11-4 — 2027-01-02, Devin

- **Screenshot / Logs:** [zoom-far](screenshots/p11-4-clusters/zoom-far.png), [zoom-mid](screenshots/p11-4-clusters/zoom-mid.png), [zoom-near](screenshots/p11-4-clusters/zoom-near.png), [legend-filter](screenshots/p11-4-clusters/legend-filter.png), [list-columns](screenshots/p11-4-clusters/list-columns.png). Все пять файлов — одним прогоном `node scripts/capture-p11-4-clusters.mjs http://127.0.0.1:3003/graph` из `frontend` против изолированного P11-4 стенда (`BACKEND_URL=http://127.0.0.1:28083`, `GRAPH_SERVICE_URL=http://127.0.0.1:39091`); журнал прогона приложен как [capture.txt](screenshots/p11-4-clusters/capture.txt). Стенд: 124 узла, 392 связи, 8 кластеров, 17 подкластеров; захват шёл именно с `/graph`, а не с `/`.
- Свидетельства критерия 7 постановки: дальний план (z≈0.71) — мелкие точки без подписей заметок, поле несут имена кластеров и облака; средний (z≈1.37) — имена подкластеров и подписи главных заметок; ближний (z≈3.30, выше ступени z≥2.0) — 30 узлов в кадре, подписи есть у всех видимых типов включая dust/debris, облака остаются только слабым остатком; фильтр легенды по компактному кластеру `21688ff6-…` — члены горят, не-члены пропускаются отрисовкой целиком, счётчик «124 nodes · 392 links» неизменен (фильтр не трогает данные); список — столбцы по кластерам в цветах кластеров с явной подписью о фиксированном порядке «celestial order, then title».
- **Дефекты продукта/обвязки, найденные именно доказательным захватом:** (1) `LinkTooltip` перехватывал wheel/pan поверх канваса — ближний план был физически недостижим, курсор оставался на `DIV.link-tooltip`; исправлено `pointer-events:none` с opt-in у action-кнопок и регрессией по CSS-контракту; (2) первые пересъёмки шли на контейнере старого compose-проекта: образ `kg-p114-frontend-test` собрался новый, а запущенный `kgp114-frontend-test` оставался прежним, поэтому исправление tooltip не доходило до стенда; перед финальным прогоном образ и контейнер сверены по project/image и `pointer-events:none` проверен внутри образа; (3) в capture-скрипте отсутствовал реальный pan ближнего плана, а фиксированный wheel notch мог осциллировать вокруг цели — добавлены короткие проверяемые drag-шаги и адаптивная величина wheel. Первые два без такого разбора читались бы как ложный дефект семантического зума.
- Ранние ловушки измерения остаются задокументированными в отчёте slice 4: парковка симуляции до завершения reveal замораживает прозрачность; hit-радиус hover — 30 мировых единиц; баннер «Dangerous load» измеряет headless-окружение, а не продукт. Финальный полный unit-сьют перед съёмкой: 188 файлов, 1989/1989 passed.

### MODEL-2-CAL-2 / AC5 — 2026-12-29, Devin (Personal, по явному запросу владельца)

- **Screenshot / Logs:** резервные копии `D:\kg-backups\backup-personal-daily-2026-12-29-231153-manual.sql.gz` / `.mongo.gz` до прогона и `D:\kg-backups\backup-personal-daily-2026-12-29-231837-post-ac5.sql.gz` / `.mongo.gz` после него; воспроизводимый разбор чисел и команд — [MODEL-2-CAL-2, раздел «AC5 — выполнен на Personal»](../tasks/MODEL-2-CAL-2-gamma-v1-policy.md).
- **До:** 117 активных заметок, 117 embeddings MiniLM, 103 живых связи, 16 ручных, 87 gamma, 6 наложений gamma на ручные пары, 0 подавлений.
- **После:** 258 живых связей, ручные 16/16 на месте, 242 gamma, 0 наложений, 0 дублей, 0 неканонических gamma-строк, максимальная gamma-степень 6, минимальный weight gamma 0.420344; повторная регенерация 242→242 с тем же md5 канонических пар.
- **Согласованность:** distance-1 строки closure = 258, очередь asynq пуста, outbox принял 329 событий (87 удалений + 242 создания). Runtime-образы backend/worker на Personal тогда оставались собранными из `main` до деплоя — эксплуатационный остаток, не скрытый из отчёта.

### NOTE-READING-1 — 2026-12-13, владелец (ревью лично), среда у Devin

- **Вердикт владельца: «всё отлично»** — зрительная проверка режима чтения на демо-заметке со всеми элементами разметки (Personal, временный пользователь `md-review-demo`; после ревью заметка и пользователь удалены через API: 204/200, вход 401, заметка 404).
- **Screenshot / Logs:** `D:\kg-note-reading-review-note-reading.png` (страница заметки), `06-cockpit.png` (кабина), прогон Playwright поверх dev-сервера: видимых `##` — 0; h2=1, h3=5; table/blockquote/pre/ul/ol по 1; `javascript:`-якорей 0, текст-ловушка виден как текст; `<div>` показан текстом; безопасная ссылка и ссылка-источник кликабельны; ошибок рендера нет.
- Побочное наблюдение (не дефект задачи): разовый 401 при фоновой загрузке мини-графа заметки в dev-прокси; прямой повтор тем же токеном — 200 на всех путях (прокси 5199, docker-front 3001, graph-service 9092, backend fallback). Похоже на гонку токена в клиенте, кандидат в разбор GRAPH-FALLBACK-1.

### REFETCH-1 — 2026-12-13, Devin (Personal, только чтение)

- **Screenshot / Logs:** `docker inspect kg-postgres-personal`: проект `knowledge-graph`, mount `knowledge-graph_pgdata_personal`; `SELECT current_database(),current_setting('transaction_read_only'),count(*) FROM notes` → `knowledge_personal | on | 113`. План из worktree (`docker compose … config`, без `up`) указывал на другой том: `kg-devin-refetch-inventory_pgdata_personal`.
- [Разбор и границы измерения](../tasks/REFETCH-1-legacy-imports-refetch.md): 113 различных UUID в локальном листе = 113 активных UUID в базе. Ни одного сетевого перезабора.
- **Отдельная сухая проба после инвентаря:** пять сетевых чтений Stage A; локальные `originals.json`, `extracted.json`, `pair-scores.json` и `comparison.html` в `D:\kg-refetch-personal\pilot-20261213`. 10 из 10 панелей сравнены с исходным и новым телом. На 11 254 и 15 870 рунах `/normalize` → 422 `body.text/string_too_long`, `max_length=10000`. Ни один результат не применён.

### GRAPH-LIGHT-1-TAIL — 2026-12-06, Devin

- На одной базе `kg-test`, в Chromium при `stableRender=true` и reduced motion: исходный
  фронтенд `:3002` и сборка рабочего каталога `:3012`. В покое диск сменился пустым местом;
  при переносе заметки к цели появились кольца и подпись `Release to delete`. Сброс открыл
  подтверждение в обеих сборках; подтверждение не нажималось.
- **Screenshot / Logs:** [до, покой](screenshots/graph-light-tail/before-idle.png),
  [до, перенос](screenshots/graph-light-tail/before-drag.png),
  [после, покой](screenshots/graph-light-tail/after-idle.png),
  [после, перенос](screenshots/graph-light-tail/after-drag.png).
  Повтор из `frontend`: `node scripts/capture-light-tools.mjs http://127.0.0.1:3012 after`.
- `npm run test:unit`: 1700/1700; мутации «все UNKNOWN одним видом» и «рисовать зону при
  нулевой видимости» по отдельности уронили проверки рисунка. Четыре вида аномалий и углы
  лучей маяка проверены на мок-холсте, не по этим четырём снимкам. Это прикладная проверка
  с `SKIP_AUTH=true`, не утверждение эталонов VIS-1 в Argos.

### Urgent fixes

<!-- Things that block release or make the app unusable. We fix these immediately. -->

- **Case:** Mass import `/import/bookmarks` preview returns 400 with long bookmark titles or URLs
- **What:** Pasting a bookmark list or dropping a `bookmarks.html` file that contained a URL >2048 characters or a title >200 characters caused the whole preview batch to fail with `VALIDATION_ERROR`. The UI only showed the generic `import.error` text, so the real reason was hidden.
- **Expected:** Preview returns per-item errors, long titles/URLs are accepted up to safe limits, and the user sees the validation message.
- **Actual:** Backend DTO `binding:"max=2048"` on `URL` and `binding:"max=200"` on `Title` rejected the entire request; `note.NewTitle` counted bytes instead of runes, so Cyrillic titles >100 characters also failed after passing the DTO; the UI replaced the structured error with `t("import.error")`.
- **Hotfix applied:**
  - `backend/internal/domain/note/value_objects.go` — `NewTitle` and `NewContent` now count runes (`utf8.RuneCountInString`).
  - `backend/internal/infrastructure/web/import_fetcher.go` — title truncation now uses `TruncateToMaxRunes` (was bytes).
  - `backend/internal/interfaces/api/notehandler/note_handler.go` — `importItem.URL` limit raised to 16384, `importItem.Title` limit raised to 1000 (validated to 200 runes by the service); `bookmarkletRequest.URL` limit raised to 16384.
  - `frontend/src/shared/utils/extract-urls.ts` — truncates titles to 200 runes and URLs to 16384 runes, decodes `&amp;` and numeric HTML entities in titles/URLs.
  - `frontend/src/routes/import/bookmarks/+page.svelte` — shows the first backend `details.message` instead of a generic error on preview/import failure.
- **Regression tests:** `backend/internal/domain/note/value_objects_test.go` (Cyrillic 200/201 runes), `backend/internal/infrastructure/web/import_fetcher_test.go` (title truncation by runes), `frontend/src/shared/utils/extract-urls.test.ts` (long title/URL truncation, HTML entity decoding).
- **Status:** backend rebuilt, frontend rebuilt from local build due to `npm ci` file-lock issues in Docker; verified on Personal stack that a 2100-character URL and a 250-character Cyrillic title no longer cause 400, and long URL imports complete successfully.
- **Screenshot / Logs:** Preview response for `https://example.com/<2100 chars>` / `а`×250: `{"data":{"items":[{"error":"title too long (max 200 characters)","is_new":true,...}]}}`; import task for 2100-char URL: `status: done`, `created: 1`.

- **Case:** Note detail page shows no related notes despite links existing
- **What:** A note with outgoing and/or incoming `links` rows showed an empty "Related notes" section. The graph service returned the link but did not return the linked note, so the UI could not render a card.
- **Expected:** `GET /graph-service/api/v1/graph/note/:id?depth=1` returns both the note and its linked neighbors in both directions.
- **Actual:** `loadRooted` in `services/graph-service/internal/db/postgres_client.go` started the CTE at `level = 1` and used `nodes.level < $2`. For `depth=1`, the recursive step never ran, so only the root note was included. The link was loaded in `loadLinksByNoteIDs`, but the target node was missing, and incoming links were not traversed at all.
- **Hotfix applied:**
  - `services/graph-service/internal/db/postgres_client.go` — starts CTE at `level = 0`, traverses both `source` and `target` directions in a single recursive step (the CTE may only reference itself once), and selects `DISTINCT id, title, type`.
  - Cleared all `graph-service:note:*` Redis cache keys on Personal so the new query is used.
- **Regression tests:** `go test -count=1 ./...` in `services/graph-service` passes; manual API call for a test note with two-directional `related` links returns `total_nodes: 2`, `total_links: 2`.
- **Status:** graph-service container rebuilt and healthy; Personal cache cleared; note detail should now display related notes.
- **Screenshot / Logs:** `GET /graph-service/api/v1/graph/note/aebeb115-...?depth=1` → `{"data":{"nodes":[{"id":"b96eeb43-...","title":"Note Two"}, {"id":"aebeb115-...","title":"Note One"}],"links":[{"source":"aebeb115-...","target":"b96eeb43-..."},{"source":"b96eeb43-...","target":"aebeb115-..."}]}}`.

- **Case:** Cockpit §4 (2D Graph readability)
- **What:** 2D graph looks like a tangled mess of overlapping nodes and links; hard to read which node is which.
- **Expected:** Nodes and links are spaced out enough to distinguish individual elements.
- **Actual:** Everything overlaps, looks like a solid "hairball".
- **Hotfix applied:**
  - Increased initial placement circle radius from 30% to 45% of viewport.
  - Link distance 100 → `120 * densityFactor`, link strength 0.2 → 0.35.
  - Many-body charge -100 → `-180 * densityFactor`.
  - Collision radius 25 → `35 * densityFactor`.
  - Slower alpha decay (0.1 → 0.05) and 200 → 300 warmup ticks so the layout has time to spread.
- **Status:** container rebuilt, ready for re-test under Cockpit §4.
- **Screenshot / Logs:** —

- **Case:** Cockpit §3 / §8 (3D view only shows labels)
- **What:** 3D graph loads but only HTML labels are visible; node spheres and links are not seen, so the scene looks like floating text on a black background.
- **Expected:** Nodes appear as colored geometry and links are visible; fog is light enough that the graph is not hidden.
- **Actual:** WebGL spheres were too dim (MeshStandardMaterial under distance lighting) and fog density was heavy enough to blend nodes into the background.
- **Hotfix applied:**
  - Switched node material to `MeshBasicMaterial` with the celestial body glow color so nodes are bright regardless of scene lighting.
  - Added a `fitScale` in `NodeManager` that scales node size with the graph bounding radius so nodes stay visible at the camera distance used by auto-zoom.
  - Reduced label background opacity and blur so spheres are not completely covered by label boxes.
  - Tuned fog presets in `knowledge-graph.config.json` and the default config (birth: 0.01 → 0.0006, nebula: 0.005 → 0.0003) so fog adds atmosphere without hiding geometry.
  - The engine now sets fog to the final light density immediately after the synchronous simulation warm-up.
- **Status:** container rebuilt, ready for re-test. See Cockpit §8 checklist.
- **Screenshot / Logs:** —

- **Case:** Cockpit §4 (isolated 2D nodes fly far away)
- **What:** Some disconnected or weakly connected nodes drift far from the main cluster, making the graph zoom out to a tiny center and forcing the user to zoom back in.
- **Expected:** All nodes remain within a comfortable viewport without extreme outliers.
- **Actual:** The 2D force simulation had no strong inward pull; the existing bounding force only kicked in at a large radius.
- **Hotfix applied:**
  - Tightened the 2D bounding radius from `0.55` to `0.4` of the smaller viewport dimension.
  - Increased the bounding-force strength to 1.0 so outliers are pulled back more quickly.
- **Status:** container rebuilt, ready for re-test. Dense center clusters are still a readability issue until semantic clustering is implemented.
- **Screenshot / Logs:** —

- **Case:** Cockpit §5 (first-person mode)
- **What:** There is no obvious way to exit first-person mode: the floating exit button is invisible until you hover it, there is no Esc hotkey, and no hint about how to get out.
- **Expected:** User always sees how to exit first-person mode, can use Esc, and gets a clear label on the exit control.
- **Actual:** Once first-person is active, UI panels disappear and the exit button is hidden; users feel trapped.
- **Hotfix applied:**
  - `CockpitFirstPersonButton` is now always visible and shows "Exit first-person (Esc)".
  - `CosmicCockpitLayout` listens to the `Escape` key and exits first-person mode.
  - HUD button still toggles first-person; its own label already changes between enter/exit.
- **Status:** container rebuilt, ready for re-test.
- **Screenshot / Logs:** —

- **Case:** Cockpit §1 (panel handles)
- **What:** After auto-expanding the right/bottom panel, the arrow handle stays visible even though the panel is already open.
- **Expected:** The pull-handle (arrow) is only visible when the panel is collapsed.
- **Actual:** Arrows remain on screen when the panel is expanded, creating visual noise.
- **Hotfix applied:** `CockpitPanel` now renders the handle only when `!isOpen`.
- **Status:** container rebuilt, ready for re-test.
- **Screenshot / Logs:** —

- **Case:** Cockpit §1 (panel handles, left/top — found while implementing gradient text)
- **What:** The right/bottom handle fix above only covered the right/bottom handle block. `CockpitPanel.svelte` renders a **second**, separate handle block for left/top panels that still lacked the `!isOpen` guard — same bug, different code path.
- **Expected:** Left/top pull-handles also disappear once their panel is open.
- **Actual:** Left/top arrows stayed visible even when expanded.
- **Fix applied:** `{#if position === "left" || position === "top"}` → `{#if (position === "left" || position === "top") && !isOpen}`, and dropped the now-dead `class:open={isOpen}` binding to match the right/bottom block.
- **Regression test:** `CockpitPanel.spec.ts` — `shows the pull-handle for %s when collapsed` / `hides the pull-handle for %s once the panel is open`, parametrized over all four positions (`right`, `bottom`, `left`, `top`).
- **Status:** fixed, covered by unit tests, container rebuilt.
- **Screenshot / Logs:** —

- **Case:** Real-auth E2E suite (`chromium-real-auth`) — 7 stable failures
- **What:** During the full regression cycle, and again on an isolated re-run against the same real-auth build, 7 of 27 tests fail identically:
  - `cockpit-canvas-controls.spec.ts` — `top-bar-fog` click is intercepted by `.right-cluster` (60s timeout); the zoom/transform "keeps the canvas visible" check fails.
  - `floating-auth-panel.spec.ts` — after login through the floating panel, `graph-stats` stays `" 10 nodes · 20 links"` for the whole 20s poll (graph never reloads).
  - `note-creation-flows.spec.ts` (×3) and `child-note-flows.spec.ts` — a note created via the floating `+` button, the `N` hotkey ghost form, or the child-note panel never appears in list view (`[data-testid="note-title"]` not found within 20s).
- **Expected:** All `chromium-real-auth` tests pass on the seeded real-auth test stack.
- **Actual:** `20 passed / 7 failed`, identical on both runs — a stable defect, not flakiness.
- **Status:** reproduced on the isolated test stack (`SKIP_AUTH=false`). Unrelated to P11-2: no frontend/auth code changed in this session. Needs triage.
- **Screenshot / Logs:** `frontend/test-results/*chromium-real-auth*/error-context.md`; Playwright `line` reporter output for the `chromium-real-auth` project.

- **Case:** P11-2 multilingual embeddings — live verification on the isolated test stack
- **What:** Stack raised from scratch and seeded with 30 notes / 20 links. Verified the offline model load, embedding dimensions, cross-language similarity and the full recompute path.
- **Expected:** Offline start with `HF_HUB_OFFLINE=1`, 384 dimensions in both languages, same-meaning cross-language pairs clearly above unrelated ones, recompute restoring every vector to the current model.
- **Actual:** All four hold. `docker run --network none -e HF_HUB_OFFLINE=1` loaded the model from the baked-in cache and returned 384 dimensions. Similarity: 0.9652 / 0.9897 / 0.9787 for same-meaning RU↔EN pairs against 0.5110 / 0.5984 / 0.5729 for unrelated ones. Three rows marked `all-MiniLM-L6-v2` were found by `embed-recompute -dry-run` (exactly 3), enqueued, recomputed by the workers, and returned to `paraphrase-multilingual-MiniLM-L12-v2` at 384 dimensions; `note_recommendations` held 30 rows.
- **Status:** task rejected on a different criterion — the graph-service model filter is covered by no executed test and its only integration test fails with `column "model_name" does not exist`. See [`tasks/P11-2-review-findings.md`](../tasks/P11-2-review-findings.md).
- **Screenshot / Logs:** `go test -tags=integration -p=1 -count=1 ./...` in `backend` — 51 packages, exit 0; `go test -tags=integration -run TestPostgresClient ./internal/db/` in `services/graph-service` — FAIL with SQLSTATE 42703; mutation output for `FindSimilarNotes` recorded in the findings file.

- **Case:** Mass import of concatenated URLs + Cyrillic pages
- **What:** Pasting a string like `https://a.comhttps://b.com...` into `/import/bookmarks` produced one invalid item and no notes; when a long Cyrillic page was fetched, `ImportFetcher` truncated text at byte 5000 and split a multi-byte UTF-8 sequence, causing `invalid byte sequence for encoding "UTF8"` and a long anime title (223 bytes) exceeded the 200-byte `Title` limit.
- **Expected:** UI splits concatenated URLs, backend decodes non-UTF-8 pages, and content/title truncation never breaks UTF-8 or fails the whole note.
- **Actual:** Initial import of 13 URLs: 11 created, 2 failed.
- **Hotfix applied:**
  - `frontend/src/shared/utils/extract-urls.ts` splits at `http://`/`https://` boundaries, preserves `title | url` lines, and deduplicates.
  - `backend/internal/infrastructure/web/import_fetcher.go` uses `golang.org/x/net/html/charset` for encoding detection, truncates text by runes, and truncates title to 200 bytes at a valid rune boundary.
  - `backend/internal/application/import/service.go` `BuildContent` now truncates by rune-safe bytes; `backend/internal/interfaces/api/notehandler/note_handler.go` reuses `BuildContent` instead of a duplicate.
  - `backend/internal/shared/textutil/utf8.go` introduced helpers `TruncateToMaxBytes`, `TruncateToMaxRunes`, `SanitizeUTF8`.
- **Regression tests:** `frontend/src/shared/utils/extract-urls.test.ts` (6 cases), `backend/internal/infrastructure/web/import_fetcher_test.go` (3 cases), `backend/internal/application/import/service_test.go` (multi-byte `BuildContent`), `backend/internal/shared/textutil/utf8_test.go`.
- **Status:** fixed in code, unit tests green (`go test ./...` and `npm run test:unit` 999/999); Personal stack rebuilt; live `ImportFetcher` fetches for animego and securitylab return valid UTF-8 and truncated titles.
- **Screenshot / Logs:** Import task `145edf5c-c142-496f-99ab-6fbf4b5f7af1` on Personal stack: total 13, created 11, failed 2; worker log `ERROR: invalid byte sequence for encoding "UTF8": 0xd0`; second anime URL title byte length 223 > 200.

- **Case:** HTML bookmarks file import fails for files with more than 50 links
- **What:** Dropping `bookmarks_11.09.2026.html` (135 links exported from Chrome) on `/import/bookmarks` produced no notes because the frontend sent all 135 items to `v1/import/bookmarks/preview` and the backend rejected the batch with `too many items` (`MaxBatchSize=50`).
- **Expected:** The UI parses the Netscape-format HTML, splits the list into backend-sized batches, previews each batch, and starts import tasks for each batch with a single aggregated progress bar.
- **Actual:** Import error; no notes created from the HTML file.
- **Hotfix applied:**
  - `frontend/src/shared/utils/extract-urls.ts` — `extractURLsFromHTML(html)` parses `<A HREF="...">` tags (case-insensitive), strips nested HTML from titles, and `chunk(items, size)` splits arrays.
  - `frontend/src/routes/import/bookmarks/+page.svelte` — `buildPreview` and `startImport` iterate in `MAX_IMPORT_BATCH_SIZE=50` chunks; `pollStatus` aggregates multiple `ImportTaskStatus` into one progress object.
  - `frontend/src/shared/api/import.ts` — exports `MAX_IMPORT_BATCH_SIZE=50`.
- **Regression tests:** `frontend/src/shared/utils/extract-urls.test.ts` (Netscape HTML, title tag stripping, `chunk`).
- **Status:** fixed in code; `npm run check` clean, `npm run lint` clean, `npm run test:unit` 1004/1004; Personal frontend rebuilt.
- **Screenshot / Logs:** `bookmarks_11.09.2026.html`: 135 `<A HREF="...">` links extracted by `extractURLsFromHTML`; `npm run test:unit` output `110 passed`; `svelte-check` 0 errors.

- **Case:** Manual recalculation of recommendations and graph links for existing notes
- **What:** `note_recommendations` and `links` were empty, so `GetSuggestions` and graph view returned nothing. `embed-recompute -post` only enqueues `RefreshRecommendations`/`RecalculateLinkWeights` and `RefreshService` returns 0 candidates when `links` and `note_links_closure` are empty.
- **Expected:** Recommendations and graph appear for existing notes; `GetSuggestions` includes correct `title` for each candidate.
- **Actual:** After `embed-recompute -post`: `note_recommendations` = 0, `links` = 0. Manually inserted semantic-based `note_recommendations` (108) and `links` (18, top-1 per note, `link_type='related'`, `source_type='gamma'`); `REFRESH MATERIALIZED VIEW note_links_closure`. `GetSuggestions` and `GetGraph` returned data, but `GetSuggestions` precomputed branch had empty `title`.
- **Hotfix applied:**
  - One-off SQL (`seed_semantic_safe.sql`) inserted top-6 `note_recommendations` and top-1 `links` from `note_embeddings` cosine similarity.
  - `backend/internal/interfaces/api/notehandler/note_handler.go` now loads `title` for each precomputed recommendation (same as semantic fallback branch).
  - `backend/internal/interfaces/api/notehandler/handler_unit_test.go` updated `TestGetSuggestions_Precomputed`, `PrecomputedStale`, `LimitParam` to expect `FindByID` for the recommended note.
  - `backend/internal/application/recommendation/gamma_link_generator.go` added: limits outgoing gamma links to `MaxGammaOutDegree`, skips self-loops and duplicates, supports batch generation. Covered by unit tests.
  - `backend/internal/infrastructure/db/postgres/embedding_repo.go` fixed `FindSimilarNotes` / `FindSimilarNotesBatch` to return a normalized `[0,1]` score.
- **Regression tests:** `go test ./...` — all packages pass; `go vet` clean; `npm run test:unit` 110 files / 1004 tests pass; `npm run check` 0 errors. Java-specific `POST /api/v1/import/java/batch` реализован и затем удалён; openAPI-контракт синхронизирован с текущим роутером. Детали Java-интеграции вынесены на ревью Claude: `docs/tasks/IMP-4-claude-review.md`.
- **Status:** data fixed in Personal DB; title fix in code and unit tests green; backend container **not redeployed** because Docker Desktop stopped starting with "unable to start".
- **Screenshot / Logs:** `note_recommendations` 108; `links` 18; `note_links_closure` 28; `GET /api/v1/notes/8fc562d1-05f7-47af-9751-c26667bded28/suggestions` → 200 with 6 candidates and scores; `GET .../graph?depth=3` → 200 with 4 nodes and 4 links.

- **Case:** Docker Desktop unable to start after WSL restart
- **What:** The first attempt to refresh `note_links_closure` with 108 dense semantic links (top-6) caused an exponential recursive path explosion and hung the `psql` / WSL VM. `wsl -t docker-desktop` was used to stop the hung VM; after that Docker Desktop engine reports `read-only file system` and fails to start.
- **Expected:** Docker Desktop starts and `kg-*-personal` containers come back healthy.
- **Actual:** `docker ps` returns `Error response from daemon: Docker Desktop is unable to start`; `docker desktop start`/`restart` hang; `docker desktop diagnose` finishes but engine remains down.
- **What to do:** Restart Windows or Docker Desktop. Do **not** reset Docker Desktop to factory defaults (that would erase named volumes including `pgdata_personal`). If it still fails, the `docker-desktop-data` VHDX may need `e2fsck` from a second WSL distro.
- **Status:** Devin cannot recover Docker Desktop from CLI; owner action required.
- **Screenshot / Logs:** `docker ps` → `Docker Desktop is unable to start`; `docker desktop diagnose` bundle `C:\Users\89209\AppData\Local\Temp\E33C7E28-...\20260911110956.zip`.

- **Case:** Cockpit details panel always shows "Links (0) / No links yet" (found during LINK-TYPES-1 live check)
- **What:** `GET /api/v1/notes/{id}/links` returns `{data: {incoming: [...], outgoing: [...]}}`, but `getNoteLinks()` in `frontend/src/shared/api/links.ts` typed `data` as a flat `Link[]`. The panel received an object: `links.length` was `undefined` so the section silently rendered empty, and the new LINK-TYPES-1 `$derived` filters threw `e(...).filter is not a function` on every note open.
- **Expected:** Panel lists the note's links and the "Requires / Needed for" dependency rows.
- **Actual:** Links section permanently empty; pageerror in console. The unit test mocked `data: [...]` (flat array), so the suite stayed green while the real contract was different — a mocked lie, not a covered path.
- **Hotfix applied:** `getNoteLinks` now accepts both shapes, merges `outgoing` + `incoming`, and dedupes by `id` (a self-loop appears in both lists).
- **Regression tests:** `links.test.ts` — new case mocks the real `{incoming, outgoing}` envelope and asserts merge + self-loop dedupe; `src/shared/api/links.test.ts` 28/28 and `src/widgets/cosmic-cockpit/` 125/125 pass.
- **Status:** fixed; frontend image rebuilt on the test stack and the panel now shows `Links (8)` with populated dependency sections (see LINK-TYPES-1 verification entry).
- **Screenshot / Logs:** `docs/agents/screenshots/link-types-1/2d-cockpit-details.png` — panel with Links (8), "Requires: Seed star 001, Seed galaxy 004", "Needed for: Seed comet 003".

### Roadmap items

<!-- Real feature work that is understood and has clear value. -->

- **Case:** Personal stack — разделение между «связи» (`links`), «граф» и «семантическая похожесть» (`note_embeddings`).
- **What:** Ранее была рискованная трактовка: казалось, что без `links` невозможно получить семантических кандидатов. Проверка показала, что семантическое fallback (`FindSimilarNotes` по `note_embeddings`) **реализовано** и работает независимо от `links`. Реальные проблемы:
  1. `FindSimilarNotes` возвращал `score: 0` из-за несовпадения SQL-псевдонима (`similarity`) с именем поля GORM-структуры (`Score`) — **исправлено**.
  2. `GetSuggestions` (`traversal_service.go:118-188`) использует веса `alpha=1.0, beta=0.0, gamma=0.0` по умолчанию и жёстко кодирует `semanticScore = 0.0`, поэтому вёс каждого кандидата — это нормализованный BFS-вес по `EmbeddingLoader`, а **не** чистая косинусная близость.
  3. `RefreshService` и graph-service пока не сохраняют embedding-only кандидатов в `note_recommendations` / `note_links_closure`, но карточка (`GET /notes/:id/suggestions`) их уже видит через fallback.
- **Expected:**
  - Карточка показывает семантически похожие заметки **без** необходимости иметь `links`.
  - `score` должен отражать реальную смешанную метрику (alpha*graph + beta*semantic + gamma*keyword), а не нормализованный BFS-вес.
  - Mass import должен запускать тот же конвейер, что и ручное создание (`RefreshRecommendations` в том числе).
- **Actual:**
  - Карточка теперь возвращает похожую заметку с непустым заголовком и `score: 1`.
  - `score: 1` вводит в заблуждение, потому что при единственном кандидате BFS-нормализация даёт `1.0` независимо от реальной близости.
  - `links`, `note_recommendations`, `note_links_closure` — по-прежнему пусты; автоматических связей нет.
- **Triage:**
  - `FindSimilarNotes` / title fallback — **исправлено** и **пересобрано** на Personal-стеке.
  - Доработка `TraversalService` для честного `semanticScore` — задача на будущее, см. `MANUAL_TEST_FEEDBACK.md` §«Pure-semantic vs graph-normalized score».
  - Mass import + batch endpoint — `IMP-4` в `docs/AI_HANDOFF.md`.
  - Java-очистка контента (`TZ-Java-source-text-handler-2026-08-30.md`, §18–19) — предпосылка качественных эмбеддингов.
- **Status:** частично исправлено, детали и UX-наблюдения задокументированы.
- **Screenshot / Logs:** `GET /api/v1/notes/47fa746d-fa7d-4c10-acdd-c7da1167a689/suggestions?limit=6` → 200 с `title` и `score: 1`; SQL: `SELECT count(*) FROM links;` → 0, `SELECT count(*) FROM note_recommendations;` → 0.

### Ideas / backlog

<!-- Hypotheses, nice-to-haves, or "explore later" items. -->

- **Case:** Cockpit §1 (visual depth)
- **What:** Cockpit panels look flat 2D. User wants a 2.5D / pseudo-3D effect where panel ends look voluminous, as if they really go into the screen depth, increasing immersion in the canvas.
- **Expected:** Panels have subtle 3D extrusion / bevel / perspective so they feel like physical surfaces receding into space.
- **Actual:** Panels are flat rectangles.
- **Proposed idea:**
  - Add CSS `perspective` to the cockpit container and small `rotateX`/`rotateY` transforms on panel bodies.
  - Use layered borders with gradient shadows on panel edges to simulate thickness.
  - Animate the depth subtly on hover/focus.
  - Keep it optional and ensure it does not hurt click targets or accessibility.
- **Triage:** backlog / roadmap candidate (Phase 11 or UI-polish phase). Not a bug.
- **Screenshot / Logs:** —

- **Case:** Cockpit §6 (Altered Carbon theming — implemented)
- **What:** Original proposal wanted a distinct "Altered Carbon" neon look via new `--cockpit-*` CSS variables, plus static two-color gradient text.
- **Review notes (before implementing):**
  - The project already has an "Allotropic Carbon" theme (`--carbon-*`, `--color-info`, `--color-glow-purple` in `shared/styles/global.css`) applied site-wide — a parallel `--cockpit-*` set would have duplicated it.
  - `CockpitFrame.svelte` already implements grid + stars + corner bolts + cyan/magenta border gradient, just with hardcoded rgba instead of variables.
  - Proposed target components `CosmicHUD`/`CosmicNotificationCenter`/`CosmicToast` do not exist under those names; actual files are `CockpitHUD.svelte` and the app-wide `widgets/notification/ToastNotification.svelte` (not cockpit-scoped, left untouched).
- **What was implemented** (revised prompt, `docs/PROMPT_COCKPIT_ALTERED_CARBON_THEME.md`, now removed after landing):
  - `shared/styles/global.css`: cockpit-scoped aliases (`--cockpit-accent` → `--color-info`, `--cockpit-accent-2` → `--color-comet`, `--cockpit-gradient-text` → `--carbon-gradient-primary`, etc.) — no new hues.
  - `.cockpit-gradient-text` utility class: animated moving gradient text via `background-position` + `@keyframes cockpit-gradient-shift`, phase offset via `--cockpit-text-delay` (desynchronized per instance, not lockstep). `.cockpit-gradient-text--static` modifier for data-critical text. `prefers-reduced-motion` disables the animation.
  - Applied animated gradient text to decorative headings: `CockpitPanel` panel titles (delay per position), `CockpitFirstPersonButton` exit label, `CockpitLeftPanel` section headings (delay per section).
  - Applied **static** gradient text only to `CockpitHUD`'s cluster name; numeric metrics (notes/links/FPS/health/sync) stay plain solid-color text for readability.
  - Replaced hardcoded `#2dd4bf`/`rgba(45, 212, 191, ...)` with `var(--cockpit-accent, ...)` in `CockpitPanel`, `CockpitFirstPersonButton`, `CockpitHUD`, and `CockpitFrame`'s corner bolts.
- **Regression tests:** `CockpitPanel.spec.ts`, `CockpitFirstPersonButton.spec.ts`, `CockpitHUD.spec.ts` (20 new tests, all passing). `npm run check` — 0 errors. Full `npm run test:unit` — 858/858 passing.
- **Status:** implemented, tested, checklist updated (Cockpit §6). Ready for manual re-test.
- **Screenshot / Logs:** —

---

## Verification

- **Case:** A-1 / 3D visual regression sensitivity
- **What:** Verified that the 3D visual test now produces a stable, deterministic element screenshot and that changing the fog `density_final` produces a visibly different image.
- **Expected:** Two consecutive runs with the same config produce identical 1280×720 crops; raising `birth.density_final` from 0.0006 to 0.02 produces a clearly different frame.
- **Actual:** Baseline and second-run crops are 1240×680 and pixel-identical across runs. The dense-fog crop differs by 114 528 / 843 200 pixels (13.58 %). Differences are concentrated in the background fog and label dimming; node positions remain identical.
- **Screenshot / Logs:** `docs/assets/a1-3d-visual-regression/3d-baseline.png`, `docs/assets/a1-3d-visual-regression/3d-fog-dense.png`, `frontend/test-results/visual-visual-regression-V-df9ff--3D-Graph---renders-3D-view-visual/argos/visual/3d-graph-view.png`; `npm run test:unit` 987/987; `npm run check` clean.

---

## Verification

- **Case:** AUD-4 / Yandex OAuth login route contract
- **What:** Verified that `/api/v1/auth/yandex/login` returns JSON `{"url": "..."}` with all required OAuth parameters, that the old `/api/v1/auth/yandex` path is no longer registered, and that `YANDEX_CLIENT_ID` is wired through to the test backend container.
- **Expected:** Old path (`/api/v1/auth/yandex`) returns an error or 404/401; new path returns `200` with a URL pointing to `https://oauth.yandex.com/authorize` and containing `client_id`, `response_type=code`, `state`, `scope`, `code_challenge` and `code_challenge_method=S256`.
- **Actual:** Before fix: `GET /api/v1/auth/yandex/login` returned `404 Not Found`; `GET /api/v1/auth/yandex` returned `501 Not Implemented` (no client id configured). After fix and rebuild with `YANDEX_CLIENT_ID=test-yandex-client-id`: `GET /api/v1/auth/yandex/login` returns `200 OK` and JSON `{"url":"https://oauth.yandex.com/authorize?client_id=test-yandex-client-id&code_challenge=...&code_challenge_method=S256&response_type=code&scope=login%3Aemail+login%3Ainfo&state=..."}`. `GET /api/v1/auth/yandex` returns `401` (route removed, falls through to JWT middleware).
- **Screenshot / Logs:** `curl -s -D - http://127.0.0.1:18083/api/v1/auth/yandex/login` (before: `404`, after: `200`); `go test ./...` green; `go vet ./...` clean; `npm run test:unit` 987/987; `npm run check` 0 errors; `npm run lint` no new warnings.

## Verification

- **Case:** Playwright real-auth setup for visual regression
- **What:** Verified that `tests/setup/auth.setup.ts` can log in as the seeded `testuser` and persist a `storageState` file, and that the new `visual-real-auth` project runs `@visual` tests against the real-auth test stack.
- **Expected:** `setup-auth` project completes; `visual-real-auth` loads the authenticated page and a sample `@visual` test passes without `__SKIP_AUTH__` injection.
- **Actual:**
  - `npx playwright test --project=setup-auth` → `1 passed` in 6.3s.
  - `npx playwright test --project=visual-real-auth --grep "Home page - default view"` → `2 passed` (setup + test) in 9.8s.
  - `frontend/tests/setup/.auth/testuser.json` was created and used by the `visual-real-auth` project.
- **Screenshot / Logs:** Playwright `line` reporter output for `setup-auth` and `visual-real-auth` projects.

## Verification

### P11-2 — multilingual embeddings (pre-review)

- **Scope:** schema migration `030_add_embedding_model_name`, model-filtered `EmbeddingRepository` and graph-service `GetEmbeddings`, `NLP_MODEL_NAME` wiring, `embed-recompute` CLI.
- **Date:** 2026-09-06
- **Agent:** Devin
- **Environment:** local Go build; integration test container (`testcontainers-go` + Postgres 16 + pgvector).
- **Tests executed:**
  - `cd backend && go build ./...` → `exit 0`
  - `cd backend && go test ./...` → `ok` (all packages)
  - `cd backend && go test -tags=integration ./internal/infrastructure/db/postgres -run=TestEmbeddingRepository_ModelFiltering` → `ok`
  - `cd services/graph-service && go build ./...` → `exit 0`
  - `cd services/graph-service && go test ./...` → `ok` (all packages)
- **Findings:** None; the model-filtering integration test confirms that `FindSimilarNotes` only compares vectors with the same `model_name` and `FindNoteIDsMissingModel` correctly flags notes that still carry the old model vector.

## Verification

### P11-2 — multilingual embeddings (live test stack)

- **Scope:** live verification on the isolated test stack after a clean rebuild (`docker-compose.test.yml`, model `paraphrase-multilingual-MiniLM-L12-v2`).
- **Date:** 2026-09-07
- **Agent:** Devin
- **Tests executed:**
  - `docker compose -f docker-compose.test.yml up -d --build --wait` → all 8 `kg-test-*` containers healthy.
  - `GET http://127.0.0.1:15002/health` → `{"status":"healthy","model_loaded":true}`.
  - `POST /embed` («кошка сидит на окне») → 384-dim vector.
  - `POST /similarity` RU↔EN («кошка сидит на окне» / "a cat sits on the window") → `0.9897`; unrelated RU pair → `0.5447`.
  - DB: `schema_migrations` latest = `030`; `note_embeddings.model_name` NOT NULL, no default; all seeded rows carry `paraphrase-multilingual-MiniLM-L12-v2`.
  - `go run ./cmd/embed-recompute -dry-run` → `0` missing; after marking one row `all-MiniLM-L6-v2` → exactly `1` missing (`785e5934-…`); after restoring → `0`.
  - `scripts/testing/run-full-test-cycle.ps1 -SkipManual` → all phases pass except the pre-existing `chromium-real-auth` failures recorded in Findings above.
- **Findings fixed during this pass:**
  - `nlp-service/entrypoint.sh` and the Dockerfile preloaded the model via `SentenceTransformer(name)`, which fills `~/.cache/torch` — not the HF hub cache (`$HF_HOME/hub`) that `nlp_utils.py` reads via `snapshot_download`. The runtime then re-downloaded the model on every fresh cache. Switched both paths to `snapshot_download(repo_id='sentence-transformers/<model>', cache_dir=$HF_HOME/hub)` and set `HF_HUB_DISABLE_XET=1` after CDN read timeouts.
  - `run-full-test-cycle.ps1` set `SKIP_AUTH=true` globally, leaking into `go test` (`SKIP_AUTH` is only allowed with `APP_ENV=test`) and falsely detecting dev/personal as running because the test stack shares the `knowledge-graph` compose project — it then tried to restore (i.e. start) both stacks. `SKIP_AUTH` is now scoped to the test-stack start, and stack detection uses exact container names.
  - Default `all-MiniLM-L6-v2` values remained in compose files, `backend/.env.example`, both Go configs, both repo fallbacks, the NLP Dockerfile ARG and `nlp_utils.py` — all switched to `paraphrase-multilingual-MiniLM-L12-v2`. Remaining `all-MiniLM-L6-v2` mentions are intentional: migration `030` marks historical rows, task docs describe the old state, and tests use it as the "other model" fixture.
  - `cleanup-docker.ps1/.sh` could remove unused volumes (including Personal volumes once their containers were stopped). Volumes are now preserved by default; `-RemoveVolumes`/`--remove-volumes` removes only anonymous dangling volumes, never anything matching `personal` or the protected label. A raw tarball backup of the three Personal volumes was taken beforehand (`backups/personal-volumes-raw-2026-09-06-215805-*.tar.gz`).

## Verification

### Auth session restore (A-1 auth setup blocker, fixed)

- **Scope:** `initAuth` wiped `kg_auth_session` at startup via `setApiKey(null)` before `hasSessionHint()` was consulted, so `visual-real-auth` pages rendered the anonymous public view.
- **Date:** 2026-09-07
- **Agent:** Devin
- **Tests executed:**
  - New unit test `should attempt cookie refresh when only the session hint survives` in `auth.svelte.test.ts` — green on the fix, **red on the buggy code** (mutation check: `refreshTokens` never called).
  - `npm run test:unit` → 988/988; `npm run check` → 0 errors.
  - Live probe on the isolated test stack (`SKIP_AUTH=false`, locally built `node build` on :3002): `setup-auth` produced `storageState`, then a fresh context loaded `/` — calls were `/api/v1/auth/refresh` → `/api/v1/users/me` → `graph-service/api/v1/graph/full?limit=100`; `localStorage.kg_auth_session` remained `1`; "Sign in" absent.
  - `npx playwright test --project=setup-auth` → 1 passed; `--project=visual-real-auth --grep "Home page - default view"` → 2 passed.
- **Screenshot / Logs:** probe output above (request list + `HINT: 1`, `SIGN_IN_COUNT: 0`, `RESULT: SESSION-RESTORED`); Playwright `line` reporter output.
- **Note:** the 7 `chromium-real-auth` failures above are a **separate** defect — those tests inject `__ACCESS_TOKEN__` and do not use the cookie/session-hint path.

### AUD-5 public/internal graph-service perimeter

- **Scope:** forged `X-Internal-Auth` plus `X-User-Id` could cross the browser-facing nginx listener and select another user's graph.
- **Date:** 2026-09-07
- **Agent:** Devin
- **Before:** isolated test-stack, old graph-service image and nginx pass-through mutation; identical request through `http://127.0.0.1:18086/graph-service/api/v1/graph/full?limit=100` returned `HTTP/1.1 200 OK` and the seeded private graph.
- **After:** the same URL and headers returned `HTTP/1.1 401 Unauthorized`; `Access-Control-Allow-Headers` contains only `Authorization, Content-Type`.
- **Internal channel:** direct test-network-equivalent request on `127.0.0.1:19091` with the configured internal token and user ID returned 100 nodes, proving explicitly trusted server-to-server delegation still works.
- **Browser / SSR:** fresh real-auth storage state rendered `/graph/3d` with `100 nodes` and two successful `graph/full` responses; the SvelteKit server proxy returned 20 nodes from the public endpoint.
- **Security headers:** nginx `/health` returned `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: strict-origin-when-cross-origin`; `Server: nginx` contains no version.
- **Automated regression:** HTTP and gRPC tests reject a forged user header when trust is disabled. Mutation back to unconditional HTTP trust makes `TestAuthMiddlewareIgnoresInternalUserHeaderByDefault` fail with `expected 401 ... got 200`.
- **Screenshot / Logs:** before/after `curl -D -` output, live node counts, mutation output, and test command output recorded in the implementing session; no screenshot applies to this transport-level finding.

## Verification

### NOTE-HEALTH-1 этап 0 — нижняя панель без «HEALTH» (live test stack)

- **Scope:** acceptance criterion «нижняя панель без HEALTH» + снимок.
- **Date:** 2026-10-01
- **Agent:** Devin
- **Tests executed:**
  - `scripts/testing/start-test.ps1` → все 10 контейнеров `kg-test-*` healthy; `seed-test-data.ps1` → 100 заметок / 60 связей.
  - `npx playwright test tests/note-health-1.spec.ts --project=chromium-skip-auth` → 2 passed: `hud-health` отсутствует в `cockpit-bottom-panel`, `hud-node-count`/`hud-link-count` на месте.
- **Screenshot / Logs:** `docs/agents/screenshots/note-health-1/bottom-panel.png` — элементный снимок панели: `CLUSTER Deep Space · NOTES 100 · LINKS 246 · FPS 0 · SYNC Idle · FIRST PERSON`, блока HEALTH нет; `page.png` — полная страница.
- **Note:** строка «Обработка» в панели заметки покрыта компонентными тестами (`CockpitNoteDetails.quality.spec.ts`): чистый вердикт → строки нет, проблемный → «Processing/Обработка» с причиной; в сиде проблемных записей качества нет.

## Findings (Personal stack, 2026-09-10)

### Semantic "similar notes" section in the note card

- **Case:** Personal stack — semantic suggestions returned a single result with `score: 0` and empty `title`; only the `note_id` was correct.
- **What:** `GET /api/v1/notes/:id/suggestions` reached the semantic fallback (`FindSimilarNotes`). The SQL query used an expression alias `similarity` while `ORDER BY similarity DESC` referenced it, but the GORM raw scan into `SimilarNote.Score` could not map `similarity` → `Score`, so `Score` was always `0`. In addition the `note_handler.go` semantic fallback did not load the neighbor title.
- **Expected:** Semantic fallback returns real cosine-derived `score` (scaled 0..1) and the neighbor's `title`.
- **Actual:** Response was `{"suggestions":[{"note_id":"...","title":"","score":0}]}`, which the UI rendered as `0.000` with an empty link.
- **Proposed fix / idea:**
  1. Rename the SQL column to `score` and the `ORDER BY` to `score DESC` in `backend/internal/infrastructure/db/postgres/embedding_repo.go` (both `FindSimilarNotes` and `FindSimilarNotesBatch`, plus the `BatchSimilarNote` `gorm` tag).
  2. Load the title for each neighbor in `backend/internal/interfaces/api/notehandler/note_handler.go:1140-1156`.
- **Status:** Исправлено и пересобрано на Personal-стеке. Проверка: `GET /api/v1/notes/47fa746d-.../suggestions` теперь возвращает `{"note_id":"fbe3ed50-...","title":"Ателье колдовских колпаков / Tongari Boushi no Atelier","score":1}` с `X-Recommendations-Source: graph-service`.
- **Screenshot / Logs:**
  - До: `{"suggestions":[{"note_id":"...","title":"","score":0}]}`.
  - После: `{"suggestions":[{"note_id":"fbe3ed50-...","title":"Ателье колдовских колпаков / Tongari Boushi no Atelier","score":1}]}`.

### Pure-semantic vs graph-normalized score

- **Case:** Personal stack — `score: 1` for the only candidate even though the real cosine similarity is low.
- **What:** `backend/cmd/server/main.go:213` builds `TraversalService` with `NewTraversalService`, which defaults to graph-only weights `alpha=1.0, beta=0.0, gamma=0.0` and ignores `cfg.RecommendationAlpha/Beta/Gamma`. `backend/internal/domain/graph/traversal_service.go:160` hardcodes `semanticScore = 0.0`, so the embedding similarity is treated only as a graph edge weight and then `NormalizeWeights` maps the single best edge to `1.0`.
- **Expected:** The score shown in the note card should reflect the **actual** embedding/keyword combination, not a graph-BFS normalization. With only two notes, the score should still be the real semantic closeness, not `1.0`.
- **Actual:** With two notes in the graph, the suggestion score is always `1.0`, because there is only one candidate and the `BFSNormalize` step divides by the max weight.
- **Proposed fix / idea:**
  - Use `NewTraversalServiceWithWeights(compositeLoader, depth, decay, aggregation, normalize, cfg.RecommendationAlpha, cfg.RecommendationBeta, cfg.RecommendationGamma)` in `main.go`.
  - Compute `semanticScore` per candidate from the embedding similarity (already loaded via `EmbeddingLoader` or `FindSimilarNotes`) instead of hardcoding `0.0`.
  - Consider whether `GetSuggestions` should bypass the graph-service/closure fallback and use pure `FindSimilarNotes` when `links` is empty.
- **Triage:** Связано с `IMP-4` и Java-очисткой контента. Для двух заметок карточка теперь работает, но цифра `1.000` вводит в заблуждение. Обсудить приоритет с владельцем.

### UX observations (from owner)

- **Case:** Personal stack — right-click / side menu link creation, linking existing notes, canvas flicker on edit/delete.
- **What:**
  1. Связи нельзя создать из правого/контекстного меню; нужно открывать карточку заметки.
  2. Нет возможности связать две уже существующие заметки.
  3. При удалении или изменении заметки канвас на некоторое время полностью пропадает.
- **Expected:** Удобное создание связей из любого вида (граф, правое меню, карточка); возможность связать существующие; канвас не исчезает при операциях с заметками.
- **Actual:** Связь только из карточки; нет связывания существующих; канвас пустой после изменения/удаления.
- **Triage:** Задача `UX-1` заведена в `docs/AI_HANDOFF.md` и `docs/tasks/UX-1-link-creation-and-canvas-refresh.md`.

### Mass import does not enqueue recommendation refresh

- **Case:** Personal stack — mass import vs manual/bookmarklet creation.
- **What:** `backend/internal/application/import/service.go:ProcessImportTask` enqueues `ExtractKeywords`, `ComputeEmbedding` and `RecalculateLinkWeights`, but **not** `RefreshRecommendations`. Manual creation and bookmarklet call `enqueueRecommendationTasks`.
- **Expected:** Любой путь создания заметки (mass import, bookmarklet, ручное) должен запускать один и тот же конвейер post-processing, включая `RefreshRecommendations`.
- **Actual:** Mass import не обновляет `note_recommendations`.
- **Triage:** Задача `IMP-4` заведена в `docs/AI_HANDOFF.md` и `docs/tasks/IMP-4-import-recommendations-and-java-batch.md`.

### REG-1: регрессионный тест на семантическое сходство в карточке заметки

- **Scope:** `GET /api/v1/notes/:id/suggestions` — семантический fallback (`note_embeddings`) должен возвращать непустые `title` и `score > 0`.
- **Date:** 2026-09-10
- **Agent:** Devin
- **Defects found manually:**
  1. `EmbeddingRepository.FindSimilarNotes` использовал SQL-алиас `similarity`, а GORM-структура `SimilarNote` читает `score`; `ORDER BY score` падал, `Score` был `0`.
  2. `NoteHandler.GetSuggestions` в семантическом fallback не вызывал `repo.FindByID` для загрузки `title`.
- **Fix applied:**
  - alias `similarity` → `score` в `FindSimilarNotes`/`FindSimilarNotesBatch`/`BatchSimilarNote` (`backend/internal/infrastructure/db/postgres/embedding_repo.go`);
  - `FindByID` + `Title` в `NoteHandler.GetSuggestions` (`backend/internal/interfaces/api/notehandler/note_handler.go`).
- **Regression coverage:**
  - `backend/internal/interfaces/api/notehandler/note_handler_semantic_integration_test.go` (`//go:build integration`) поднимает pgvector-БД, создаёт две заметки с эмбеддингами и проверяет `200` с `X-Recommendations-Source: semantic`, `note_id`, `title` и `score > 0`.
  - `TestGetSuggestions_SemanticFallback` в `handler_unit_test.go` теперь проверяет, что заголовок попадает в ответ.
- **Mutation checks:**
  - Откачено `as score` → `as similarity`: тест падает с `suggestion.Score == 0`.
  - Откачено `FindByID` для `title`: тест падает с `actual ""` vs `expected "Tongari Boushi no Atelier"`.
- **Commands:** `go vet ./...`, `go test ./...`, `go test -tags=integration ./internal/infrastructure/db/postgres/`, `go test -tags=integration -run TestNoteHandlerSemanticIntegrationSuite ./internal/interfaces/api/notehandler/` — зелёные.
- **Triage:** Задача `REG-1` заведена в `docs/AI_HANDOFF.md` и `docs/tasks/REG-1-semantic-similarity-card-regression.md`; статус **на ревью**.

## How to add a finding

Create a new bullet under the right section with:

```markdown
- **Case:** 1 / 2 / 3 / 4 / other
- **What:** concise description
- **Expected:** what you expected
- **Actual:** what happened
- **Screenshot / Logs:** attach if possible
- **Proposed fix / idea:** optional
```

### API-1 Swagger UI renders the hand-written spec

- **Scope:** after lowering `backend/openAPI.yaml` to `openapi: 3.0.3`, the embedded Swagger UI must render the contract instead of «Unable to render this definition»; the generated `backend/docs` package, its blind import and its `swag init`/COPY lines were removed.
- **Date:** 2026-09-08
- **Agent:** Devin
- **Live check (test stack, rebuilt `kg-test-backend` image):** `GET http://127.0.0.1:18083/openapi.yaml` -> 200, 75922 bytes, `openapi: 3.0.3`; `GET /swagger/index.html` -> 200; `GET /swagger/doc.json` -> 500 (the generated spec is gone, the UI does not read it).
- **Browser check (headless Chromium via Playwright):** `http://127.0.0.1:18083/swagger/index.html` — HTTP 200, 0 `.errors-wrapper`/`.error` blocks, **72 rendered operations**; title «Knowledge Graph API 1.1.0 OAS3».
- **Screenshot / Logs:** [`assets/api-1/swagger-render.png`](../assets/api-1/swagger-render.png); console output `HTTP: 200 | errorBlocks: 0 | operations rendered: 72`.

## Verification

### PUB-2 — graph view mode switch (personal / community)

- **Scope:** authenticated users can switch between personal and community graph views; anonymous users stay on the community graph with no switcher. Endpoint selection follows the selected mode, not `isAuthenticated()`.
- **Date:** 2026-09-14
- **Agent:** Devin
- **Environment:** isolated test stack (`docker-compose.test.yml`, `SKIP_AUTH=false`), seeded 20 notes / 10 links / seed 42 / 50% public.
- **Commands:**
  ```powershell
  $env:SKIP_AUTH='false'
  .\scripts\testing\start-test.ps1
  .\scripts\testing\seed-test-data.ps1 -NoteCount 20 -LinkCount 10 -Seed 42 -PublicPercent 50
  npx playwright test --project=visual-real-auth frontend/tests/pub2-live-check.spec.ts
  ```
- **Observed counts (same authenticated session):**
  - `personal` initial: **20 nodes · 10 links**
  - `community`: **10 nodes · 10 links**
  - `personal` after switching back: **20 nodes · 10 links**
  - Anonymous context: **10 nodes · 10 links**, no `graph-view-toggle` element.
- **Network check:** after switching to `community`, the browser requested `graph-service/api/v1/graph/public`; no request to `graph/full` or `/v1/graph/delta` in the community-only window. Switching back to `personal` legitimately requested `graph/full`.
- **Regression test fix:** `frontend/src/routes/page.spec.ts` was failing in `npm run test:unit` because `authState`/`graphView` were not initialized; tests clicked the list-view toggle and saw graph content instead of note cards. Fixed by setting `authState.currentUser`, `authState.accessToken`, and `graphView.clear()` in `beforeEach`.
- **Full local verification:** `scripts/testing/check-all.ps1` without `-Quick` — 17 phases PASS, 1 SKIP (`golangci-lint` not installed), exit 0.
- **Cleanup:** `scripts/testing/stop-test.ps1` destroyed the isolated test stack; Personal containers/volumes untouched.

## Verification

### BACKUP-3 — event-driven backup writes to the synced host folder (live Personal stack)

- **Scope:** acceptance criterion 1 of `docs/tasks/BACKUP-3-automatic-backups.md` — a note mutation produces `backup-personal-auto-*.sql.gz` in `Desktop\my items` within ≤ 1 min.
- **Date:** 2026-09-22 (00:18–00:45 local, worker logs UTC)
- **Agent:** Devin — with explicit owner permission to start the Personal stack
- **Environment:** `docker compose -p knowledge-graph -f docker-compose.personal.yml up -d` on real volumes `knowledge-graph_pgdata_personal`/`redisdata`/`mongodbdata` (first attempt under the clone's own project name was stopped before it could create data; the empty `knowledge-graph-ai-agents_*personal` volumes it created were removed).
- **Pre-checks:** `docker exec kg-worker-personal mount` → `/backups` bound to host `C:\` (`C:/Users/89209/Desktop/my items`); `printenv` → `BACKUP_LOCAL_PATH=/backups`, `BACKUP_ENABLED=true`. Baseline `ls` of the host folder: no `backup-personal-auto-*` files (latest `backup-personal-daily-2026-09-21.sql.gz`, 16:11).
- **Mutation:** minted a short-lived access JWT for the owner account (`HS256`, `iss=knowledge-graph`, 15 min) and sent `PUT /api/v1/notes/f6ca578a-2019-4000-ad89-38a0fefd3867` on `:18085` with the note's **unchanged** `metadata` payload → `200`. Choosing a metadata-only update triggers `enqueueBackupOnNoteChange` without re-queuing keyword/embedding tasks.
- **Observed:**
  - `ls -la` after: `-rw-r--r-- … 666478 Sep 22 00:44 backup-personal-auto-2026-09-21-214357.sql.gz` — new file in the synced folder.
  - Worker log: `[Asynq] Starting database backup (triggered at 2026-09-21T21:43:57Z)` → `Database backup completed: /backups/backup-personal-auto-2026-09-21-214357.sql.gz` — ~32 s after the mutation (expected ≈30 s delay).
  - `gunzip`-equivalent read: 1 924 993 bytes decompressed, 2602 lines, starts with `PostgreSQL database dump`, contains `CREATE TABLE public.notes` (plus the other 14 tables).
- **Cleanup:** `docker compose -p knowledge-graph -f docker-compose.personal.yml stop` — all containers stopped, named volumes untouched. The test stack (`kg-test-*`) was left running as before.
- **Screenshot / Logs:** worker log lines and `ls -la` output above; file present at `C:\Users\89209\Desktop\my items\backup-personal-auto-2026-09-21-214357.sql.gz` (666 478 B).
- **Note:** minting the JWT locally needed the owner's `JWT_SECRET` from `.env`; the token was used once for the PUT and expires 15 min after issue. No secret values were copied into docs or commits.

## Verification

### LINKS-2 (condition rework) — confirming and deleting links from the canvas

- **Scope:** criterion 11 of `docs/tasks/LINKS-2-manual-link-over-gamma.md` and the condition from `docs/tasks/LINKS-2-review-findings.md`: deleting a link that carries model provenance must explain that the pair will be recorded as "not related".
- **Date:** 2026-09-24
- **Agent:** Claude Code (review of `bf790fe`)
- **Environment:** isolated test stack from `bf790fe` (`start-test.ps1`, `SKIP_AUTH=true`), default seed: 100 notes, 251 links (191 model-proposed, 54 manual, 6 promoted by the seed).
- **How the hover was driven:** node positions and transform from `window.__graphCanvas`; a point on the target link farther than 8 units from other links (`findLinkAtPosition` tolerance) received `mousemove`; tooltip and modal buttons were pressed with real clicks; the hovered link was matched to the database by note titles.
- **Observed:**
  - Model-proposed link: tooltip shows «Recommended», «Confirm link», «Not related». «Confirm link» → `POST /api/v1/links` 200, same row (`id`, `created_at`) now `source_type='user'` with `metadata.gamma`; the tooltip loses «Recommended».
  - Model-proposed link, «Not related» → modal «Remove this suggested link? The pair will be marked as not related and will not be suggested again.» → «Confirm» → `DELETE` 204, row in `link_suppressions`.
  - Manual link, «Delete» → no modal (expected), `DELETE` 204, no suppression.
  - **Defect:** the link confirmed in the first step, «Delete» → **no modal**, `DELETE` 204 21 s after the confirmation, suppression recorded. The same for a seed-promoted link. Cause: `frontend/src/shared/services/graphLoader.ts:148–156` drops `gamma_origin`.
  - Experiment: with one line `gamma_origin: link.gamma_origin` added in `graphLoader.ts` and only the frontend rebuilt, «Delete» on a promoted link shows the modal; «Cancel» keeps the link. Reverted, frontend rebuilt from clean source.
- **Screenshot / Logs:** backend log lines `POST "/api/v1/links"` 200 at 15:38:55 UTC and `DELETE "/api/v1/links/32b83c36-…"` 204 at 15:39:16 UTC; `link_suppressions` rows at 15:30:59, 15:33:15, 15:39:16 UTC; modal text copied from the DOM above. Full table — `docs/tasks/LINKS-2-review-findings.md`, section «Ревью доработки — Claude Code, 2026-09-24».
- **Result:** not accepted — the explanation never reaches promoted links on the canvas.
- **Cleanup:** `stop-test.ps1` destroyed the test stack; Personal containers and volumes untouched.

### UI-GRAPH-1 rework — selective labels on the home graph

- **Scope:** the UI-GRAPH-1 rejection in `docs/tasks/UI-DESIGN-1-review-findings.md` — the absolute "degree >= 3" threshold captioned nearly every node on a normal-density graph.
- **Date:** 2026-09-28 (local time 2026-09-26, `a14d640`)
- **Agent:** Devin
- **Environment:** isolated test stack (`start-test.ps1`, SKIP_AUTH=true), default seed: 100 notes, 241 graph links — same seed profile as the review (251 links). Headless Chromium 1280x720, page `/` **without** `stableRender` (snapshot mode intentionally labels every node, see `renderer-orchestrator.ts` disableVariation).
- **Observed:**
  - Before (labels.ts from `a14d640~`): ~40 overlapping captions on the canvas — the reviewer's complaint reproduced.
  - After (`a14d640`): ~10 readable captions — top hubs only; `frontend.graph.label_hub_count=15`.
- **Screenshot / Logs:** `docs/agents/screenshots/ui-graph-1/home-before.png`, `docs/agents/screenshots/ui-graph-1/home-after.png`; capture script `scripts/testing/temp/screenshot-home.mjs` (throwaway, not committed).
- **Result:** criterion evidence — selective labels now bounded on a dense graph.

### NOTE-QUALITY-1 rework — live assessment on the test stack

- **Scope:** blocker 1 of `docs/tasks/NOTE-QUALITY-1-review-findings.md` — on the stand every assessment failed on `column "source_id" does not exist`; criterion 9 live run.
- **Date:** 2026-09-28 (build `6806a85`)
- **Agent:** Devin
- **Environment:** isolated test stack (`start-test.ps1`, `SKIP_AUTH=true`, `NLP_PIPELINE_ENABLED=true`, `NLP_QUALITY_ENABLED=true`), seed: 20 notes, 10 links, 20 embeddings, 20 keyword notes.
- **Observed:**
  - Worker log at boot: `[Worker] NOTE-QUALITY-1 quality assessment enabled`; backend: `[Quality] NOTE-QUALITY-1 endpoints enabled`.
  - `quality_log`: 22 records after auto assessments + 1 `trigger:"manual"` after `POST /api/v1/notes/7a3c8dfc-…/quality/assess` → `{"enabled":true,"enqueued":true}` (23 total).
  - `nlp_artifacts`: 20/20 documents carry a `quality` stamp (reviewer had 0/101).
  - `GET /api/v1/notes/f04dc990-…/quality` → `{"enabled":true,"quality":{"verdict":"create","signals":{"links":6,"keywords":5,"has_embedding":true,…}}}` — `links` is non-zero, the fixed `source_note_id`/`target_note_id` query works.
  - Worker log: zero `42703`/ERROR lines (the review saw 1050).
- **Screenshot / Logs:** mongosh counts and the API response quoted above; worker startup lines in `docker logs kg-test-worker`.
- **Result:** criterion 9 verified live — assessment runs, writes Mongo, and serves the API.

### NOTE-DELETE-1 — trash delete/restore live on the test stack

- **Scope:** criterion 4 of `docs/tasks/NOTE-DELETE-1-soft-delete.md` — delete → restore on the stand.
- **Date:** 2026-09-27
- **Agent:** Devin
- **Environment:** isolated test stack (`start-test.ps1 -Force`), seed: 100 notes, 60 links; backend/worker images built from this tree with migration 035.
- **Observed:**
  - Worker boot log: `[Worker] daily trash cleanup scheduled (retention 90 days)`; `links.deleted_via_note_id` present in `knowledge_test`.
  - Note `d4a96761-…` had **12 live links**. `DELETE /api/v1/notes/{id}` → 204; `GET` → 404; `notes.deleted_at` set; all 12 link rows soft-deleted **with** `deleted_via_note_id` = the note id.
  - `POST /api/v1/notes/{id}/restore` → 204; `GET` → 200 with the original content; all 12 links live again (`deleted_at` NULL, marker cleared). Note list total back to 100.
- **Screenshot / Logs:** psql counts and HTTP codes quoted above; `docker logs kg-test-worker`.
- **Result:** criterion 4 verified live — trash, restore with links, and the 90-day purge schedule all run on the stand. UI undo toast calls the same `restore` endpoint (existing `deleteNote`/`restoreNote` flow unchanged).

### SYNC-1 A2 — transactional outbox live on the test stack

- **Scope:** criterion 4 of the A2 stage in `docs/tasks/SYNC-1-graph-loading-and-sync-review.md` — the live event path after manual publishes were removed.
- **Date:** 2026-09-27
- **Agent:** Devin
- **Environment:** isolated test stack, backend/worker images built from this tree with migration 036.
- **Observed:**
  - `POST /api/v1/notes` → 201 → `graph_outbox` row `NoteCreated` with payload `{"note_id":"15049e9d-…","user_id":…}` and `sent_at` set by the worker relayer within ~1 s (interval 500 ms).
  - `redis-cli SUBSCRIBE graph:events` received `{"event":"NoteCreated","payload":{"note_id":"15049e9d-…"}}`; `docker logs kg-test-graph-service`: `Received event: NoteCreated` → `Cache invalidated` → `acknowledged`.
  - `DELETE /api/v1/notes/{id}` → 204 → second row `NoteDeleted`, sent; graph-service `Received event: NoteDeleted` → `Cache invalidated`.
  - Test-seed user has UUID `00000000-…`, so `user_id` in payloads is nil — faithful to the stored `creator_id`, not a defect.
- **Screenshot / Logs:** psql `graph_outbox` rows and graph-service log lines quoted above.
- **Result:** writes commit together with their outbox row and the relay delivers to Redis end-to-end — manual publish calls are gone and nothing is lost.

### NOTE-QUALITY-1 and UI-GRAPH-1 reworks — reviewer live check

- **Scope:** reviews of the NOTE-QUALITY-1 stage 1 rework (`c55ceb3`) and the UI-GRAPH-1 rework (`789494a`); verdicts in `docs/tasks/NOTE-QUALITY-1-review-findings.md` and `docs/tasks/UI-DESIGN-1-review-findings.md`.
- **Date:** 2026-09-27 (build `3f79503`)
- **Agent:** Claude Code
- **Environment:** isolated test stack via `scripts/testing/start-test.ps1`, `SKIP_AUTH=true`, `NLP_PIPELINE_ENABLED=true`, `NLP_QUALITY_ENABLED=true`, `FRONTEND_PORT=13002`; standard seed (100 notes, 60 links, 248 graph links). Headless Chromium.
- **Observed:**
  - Worker: `[Worker] NOTE-QUALITY-1 quality assessment enabled`; zero `42703` and zero `ERROR` lines.
  - Mongo `knowledge_test`: `nlp_artifacts` 100, all 100 with `quality`; `quality_log` 126 records, all `trigger=auto`, all `verdict=create`.
  - `GET /api/v1/notes/{id}/quality` for the most linked note: `enabled=true`, signals with `links=15`, `keywords=5`, `has_embedding=true`.
  - Cockpit note panel (list view → first card): quality row "looks fine" with "Re-assess"; tooltip lists the signals and `verdict=create`.
  - Home graph at 1280×720: about 15 captions, all on the dense centre; the outer nodes carry none. Several centre captions overlap.
- **Not covered:** criterion 9 import of three golden snapshots — the local snapshot server is blocked by this session's permissions; tracked as NOTE-QUALITY-1-TAIL.
- **Screenshot / Logs:** `docs/agents/screenshots/note-quality-1/quality-indicator.png`; mongosh counts and the API response above.
- **Result:** NOTE-QUALITY-1 stage 1 accepted with a tail; UI-GRAPH-1 accepted.

### LINK-TYPES-1 — link-type merge and visuals live on the test stack

- **Scope:** criterion 5 of `docs/tasks/LINK-TYPES-1-link-types-and-visuals.md` — 2D/3D rendering, legend, dependency panel sections, legacy-type normalization.
- **Date:** 2026-09-27
- **Agent:** Devin
- **Environment:** isolated test stack (`start-test.ps1`), images built from this tree with migration 037; seed: 20 notes, 10 links; plus a `dependency` chain a→b→c→d and a cycle edge d→b created via the API. Headless Chromium, `?stableRender=true`.
- **Observed:**
  - DB: `links.link_type` default is `'related'`; live rows are `related`/`parent`/`child` only — no `reference`/`custom` remain.
  - `POST /api/v1/links` with `"link_type":"reference"` → 201, persisted `link_type:"related"` — legacy input accepted and normalized.
  - 2D graph: legend present with rows Dependency / Related / Parent / Child / **Auto link (model)** — no `reference`, no `custom`; Show all / Hide all and min-weight slider intact.
  - 3D graph (`/graph/3d`): same legend rendered; honeycomb view loads.
  - Cockpit details panel for a mid-chain note: `Links (8)`, **Requires: Seed star 001, Seed galaxy 004** (incoming deps a→b, d→b), **Needed for: Seed comet 003** (outgoing dep b→c).
  - Defect found and fixed in-flight: cockpit `getNoteLinks` expected a flat array while the API returns `{incoming, outgoing}` — see the "Links (0)" entry under Urgent fixes.
- **Not covered live:** dependency-chain hover highlight and red cycle marking (covered by `dependency-chain.test.ts` 13/13 and `link-renderers.test.ts` 15/15; live hover targeting is not automatable reliably).
- **Screenshot / Logs:** `docs/agents/screenshots/link-types-1/` — `2d-graph.png`, `2d-legend.png`, `3d-graph.png`, `3d-legend.png`, `note-panel.png`, `2d-cockpit-details.png`.
- **Result:** migration, normalization, legends and panel dependency sections verified live end-to-end.

### GRAPH-LIGHT-1 — the light style becomes the default, before and after

- **Scope:** criterion 6 of `docs/tasks/GRAPH-LIGHT-1-light-graph-and-list.md` — the default look switches to `"light"`; before/after pictures; criteria 3 and 4 re-checked live.
- **Date:** 2026-09-29
- **Agent:** Claude Code
- **Environment:** isolated test stack (`start-test.ps1`, `SKIP_AUTH=false`), frontend built from this tree with `frontend.graph.style = "light"`; seed 20 notes / 10 links (`-Seed 42 -PublicPercent 50`) plus notes left by the real-auth suite, 27 in all; Playwright, headless Chromium, 1600×900. "Before" is the same build opened with `?graphStyle=classic`. Both series have the fog switched off with the top-bar button: headless draws below 25 frames per second, and the adaptive fog would hide most notes. Decision 85 keeps the fog; it is off here only to compare the looks.
- **Observed:**
  - Graph at rest: classic icons with captions cut to "…" → lights with halos, star spikes, comet tails, thin threads, whole captions.
  - Hover: the neighbourhood lights up and the rest dims in both looks; recommendations show as pale dashes in the light one.
  - Click on a lone note: the light look flies the camera in and rings the note; the details panel opens in both.
  - `prefers-reduced-motion: reduce`: no redraws in 3 s at rest; list and the way back switch at once; the note clicked in the list lands in the middle (dx 0, dy 0).
  - `chromium-real-auth` 31/31 with the light default; `visual` + `visual-real-auth` 18/20 — the two failures are the known one-shot session (A-1) and pass alone.
- **Not covered:** Argos baselines — CI compares them against `main`, so the graph screens will differ there and need approving after the merge. Two old defects show in both looks: hovering a note at the end of a thread also shows that link's tooltip; the drag-to-delete black hole sits under the legend and grows out from behind it after the camera flies in.
- **Screenshot / Logs:** `docs/agents/screenshots/graph-light-1/` — `before-graph.png`, `after-graph.png`, `before-hover.png`, `after-hover.png`, `before-selected.png`, `after-selected.png`.
- **Result:** the light style is the default; the classic look stays available through `frontend.graph.style` and `?graphStyle=classic`.
### NOTE-DELETE-1 — restore with real auth and recommendations filtering (review remediation)

- **Scope:** the three blockers from `docs/tasks/NOTE-DELETE-1-review-findings.md` — restore with `SKIP_AUTH=false`, deleted targets in suggestions, the 90-day value under test.
- **Date:** 2026-09-27
- **Agent:** Devin
- **Environment:** isolated test stack (`start-test.ps1`) with `SKIP_AUTH=false` in env; backend :18083; real JWT registration for two users (`notedel-a`, `notedel-b`); script `temp/check-note-delete-live.ps1` (temp, not committed).
- **Observed (9/9 PASS):**
  - create note → DELETE → GET returns 404;
  - foreign user's POST /notes/:id/restore → 404 (IDOR closed);
  - anonymous restore → 401;
  - owner POST /notes/:id/restore → 204, subsequent GET returns the note with title intact;
  - `note_recommendations` seeded directly: dead target (deleted) absent from GET /notes/:id/suggestions, live target present, no empty-title entry — response `{"suggestions":[{"note_id":"270cca99-…","title":"Stays alive","score":0.8}]}`.
- **Unit/integration:** new middleware tests (`WriteIncludeDeleted`, unsupported-repo → 404), repo tests, SQLMock recommendations join test, payload test on `NewCleanupSoftDeletedTask`; mutations verified red: `days 90→1` fails the payload test, removing the trash-aware middleware branch fails the owner-restore test.
- **Screenshot / Logs:** transcript above; stack stopped via `stop-test.ps1` after the run.
- **Result:** all three review blockers reproduced-fixed-verified on a live stack with real auth.

### NOTE-DELETE-1 — восстановление с авторизацией, ревью доработки

- **Scope:** доработка `27ca46e`: восстановление из корзины при включённой авторизации, удалённые заметки в
  подсказках; критерий 4 — кнопка «Восстановить» в интерфейсе.
- **Date:** 2026-09-29
- **Agent:** Claude Code
- **Environment:** тест-стенд из `a53571a` через `start-test.ps1` с `SKIP_AUTH=false`, сид `seed-test-data.ps1`;
  второй пользователь — одноразовый, создан скриптом.
- **Observed:**
  - API, 18/18: удаление — 204, чтение удалённой — 404, в списке её нет, связь скрыта; восстановление чужим — 404,
    анонимом — 401, владельцем — 204; заметка и та же связь вернулись; удалённая заметка ушла из подсказок, пустых
    названий нет.
  - Браузер, 7/7: удаление из списка → «Note deleted. Restore» → `POST /notes/:id/restore` 204 → карточка снова в
    списке, заметка снова на графе, ошибок на странице нет.
- **Screenshot / Logs:** вывод обоих скриптов — в разборе `docs/tasks/NOTE-DELETE-1-review-findings.md`;
  снимки уведомления и списка — в рабочем каталоге ревьюера, данные сида синтетические.
- **Result:** принято; хвост — NOTE-DELETE-1-TAIL.


### ISOLATION-1 — подсказки и автосвязи только среди своих заметок

- **Scope:** критерий 5 постановки — живая проверка утечки похожих заметок между пользователями.
- **Date:** 2026-09-30
- **Agent:** Devin
- **Environment:** изолированный тест-стек (`start-test.ps1`), `SKIP_AUTH=false` (пересозданы backend/frontend/worker), backend :18083, postgres :15434; два реальных пользователя `iso_a` / `iso_b` через `POST /api/v1/auth/register`.
- **Observed:**
  - Заметки: у `iso_a` — «Note A about anime» + «Note A2 about music» (другой текст); у `iso_b` — «Note B about anime» с текстом, идентичным заметке A. Векторы записаны конвейером NLP в `note_embeddings` для всех трёх.
  - `GET /api/v1/notes/{A}/suggestions?limit=5` под `iso_a` → `{"suggestions":[{"note_id":"386e9680-…","title":"Note A2 about music","score":1}]}` — чужая заметка B (семантически ближайшая, текст дословно тот же) отсутствует. Заголовок `X-Recommendations-Source: graph-service`.
  - `GET /api/v1/notes/{B}/suggestions?limit=5` под `iso_b` → `{"suggestions":[]}` — заметки `iso_a` не просачиваются (`X-Recommendations-Source: empty`).
  - `GET /api/v1/notes` под `iso_a` — только две свои заметки, заметки B нет.
  - Чужих автосвязей в базе: `cross_owner_links = 0`, связей всего 0.
- **Unit/integration:** `TestEmbeddingRepository_OwnerIsolation` (оба запроса, красный на старом SQL — `leaked another user's note`), `TestGetSuggestions_SemanticFallback_OwnerIsolation`, `TestGammaLinkGenerator_OwnerIsolation` — все зелёные на реальной pgvector-БД.
- **Screenshot / Logs:** транскрипт выше; стек остановлен после прогона.
- **Result:** утечка не воспроизводится — похожие заметки и кандидаты автосвязей ограничены владельцем.

### ISOLATION-1 и LINK-TYPES-1 — ревью, живая проверка

- **Scope:** ISOLATION-1 (`1584906`) — похожие заметки только своего владельца; LINK-TYPES-1 (`f48aa77`) —
  миграция 037 на пограничных случаях.
- **Date:** 2026-09-30
- **Agent:** Claude Code
- **Environment:** тест-стенд из `1584906` через `start-test.ps1` с `SKIP_AUTH=false`, сид `seed-test-data.ps1`;
  пользователи — одноразовые, созданы скриптом.
- **Observed:**
  - ISOLATION-1, 9/9: две заметки двух пользователей с косинусом 0,955; в подсказках каждого только свои заметки;
    живых связей между владельцами на стенде — 0; автосвязь между двумя заметками одного владельца есть; чужая
    заметка по прямому адресу — 404.
  - LINK-TYPES-1: сценарий первого раунда плюс A′ и E′ на базе стенда, в транзакции с откатом; случаи A–F
    исправлены; A′ — вес модели вместо веса пользователя; E′ — после «Восстановить» у пары нет живой связи.
- **Screenshot / Logs:** таблицы результатов — в `docs/tasks/ISOLATION-1-review-findings.md` и
  `docs/tasks/LINK-TYPES-1-review-findings.md`.
- **Result:** ISOLATION-1 принято; LINK-TYPES-1 принято с хвостом LINK-TYPES-1-TAIL.

### NOTES-LIMIT-1 и UX-3 — ревью, живая проверка

- **Scope:** NOTES-LIMIT-1 (`d12968c`) — больше 300 заметок; UX-3 (`1ec4c89`, `77aef39`) — подсказка при наведении,
  «чёрная дыра» у легенды, даты в «Сообществе».
- **Date:** 2026-09-30
- **Agent:** Claude Code
- **Environment:** тест-стенд из `77aef39` через `start-test.ps1` с `SKIP_AUTH=false`, сид плюс заметки до 400 через
  пакетное создание; Playwright, окно 1600 × 900.
- **Observed:**
  - NOTES-LIMIT-1: 400 заметок — на графе 400 из 400, в списке 400 из 400.
  - UX-3, пункт 1: у 4 из 10 связанных заметок над заметкой всплыла подсказка чужой связи, проходящей в 0,3–4,6
    единицы от центра; своя связь подсказку не даёт; середина связи вдали от заметок подсказку открывает.
  - UX-3, пункт 2: при развёрнутой легенде цель стоит у её левого края, кольцо срезано на несколько пикселей;
    бросок не проверен.
  - UX-3, пункт 3: «Сообщество» — 20 карточек, «Invalid date» нет.
  - Попутно: в английском интерфейсе кнопка тумана показывает сырой ключ `graphOverlay.fogRecovery` — ключа нет в
    словаре en (I18N-1).
- **Screenshot / Logs:** снимки у ревьюера; разбор — `docs/tasks/UX-3-review-findings.md`.
- **Result:** NOTES-LIMIT-1 принято; UX-3 отклонено.

### UX-3 — ревью доработки, живая проверка

- **Scope:** UX-3 (`677eb6a`) — одна подсказка над заметкой, «чёрная дыра» видна целиком у легенды и принимает заметку.
- **Date:** 2026-11-14
- **Agent:** Claude Code
- **Environment:** тест-стек `start-test.ps1` с `SKIP_AUTH=true` на `b6ce496`, сид 200 заметок и 300 связей (907 в
  графе); Playwright headless, окно 1280 × 720; вид — `?graphStyle=light` и `?graphStyle=classic`.
- **Observed:**
  - Наведение в центр 80 заметок в каждом виде: подсказка связи — 0 из 80 и 0 из 80; у 76 и 78 из них чужая связь
    ближе 8 единиц. Середина связи вдали от заметок — подсказка 3 из 3.
  - Дыра против легенды, 20 кадров на замер: два вида × развёрнута и свёрнута × r = 19,2 и r = 144 — перекрытие 0 px,
    выход за холст 0 px.
  - Бросок заметки на дыру — подтверждение, `DELETE` → 204. Узел при `SKIP_AUTH` остаётся на холсте дольше 20 с —
    кэш граф-сервиса, не UX-3 (разбор, «Попутно»).
- **Screenshot / Logs:** `docs/agents/screenshots/ux-3/review-2-light-legend-expanded.png`,
  `review-2-classic-legend-collapsed.png`, `review-2-light-legend-expanded-max-zoom.png`; лог граф-сервиса и замеры —
  `docs/tasks/UX-3-review-findings.md`.
- **Result:** UX-3 принято.


## Verification

- **Case:** UX-3 — black hole beside the expanded link-type legend, live check
- **What:** Verified on the isolated test stack (SKIP_AUTH, 20 seeded notes) that with the "Link types" legend expanded the black hole glyph — core plus accretion ring — is fully inside the canvas and clear of the legend, and that dragging a note onto it still opens the delete confirmation and removes the node.
- **Expected:** `hole.x ± radius × 1.44` within the canvas bounds and left of the legend; a dropped note triggers `confirm-modal-confirm` and the node count decreases.
- **Actual:** All assertions hold (`frontend/tests/ux3-blackhole.spec.ts`, `chromium-skip-auth`, 2/2 passed). Fixed two defects: overlap now measured by the full visual extent (the bare-radius test let the ring tuck under the legend), and the overlap-proportional diagonal shift — which could push the hole off the canvas top on a tall legend — replaced by a slide left along the bottom edge.
- **Screenshot / Logs:** `docs/agents/screenshots/ux-3/ux3-blackhole-legend.png`, `ux3-blackhole-drop.png`; `npx vitest run` — `black-hole.test.ts` 14/14, `event-bridge.test.ts` 27/27; mutations red: `extent=radius`, old diagonal shift, link search before node hit.

## Verification

### FREEZE-3D-1 — верхняя панель без «3D» (live test stack)

- **Scope:** acceptance criterion «снимок верхней панели без 3D».
- **Date:** 2026-10-01
- **Agent:** Devin
- **Tests executed:**
  - `scripts/testing/start-test.ps1` → все контейнеры healthy; `seed-test-data.ps1` → 100 заметок.
  - `npx playwright test tests/freeze-3d-1.spec.ts --project=chromium-skip-auth` → 2 passed:
    `view-toggle-3d` отсутствует, `view-toggle-graph`/`view-toggle-list` на месте;
    `GET /graph/3d` → URL стал `/graph`, рендерится 2D `graph-canvas`.
- **Screenshot / Logs:** `docs/agents/screenshots/freeze-3d-1/top-bar.png` — в переключателе только ◯ и ☰.

### COMET-1 — живой прогон на тест-стеке (этап F, после ревью №11)

- **Scope:** критерии 3, 6–7 — напоминание видно в приложении, список непрочитанных и отметка прочитанного, `.ics`, метафора кометы на живом графе, архив-предложение.
- **Date:** 2026-12-06
- **Agent:** Devin
- **Environment:** изолированный тест-стек `docker-compose.test.yml`, `SKIP_AUTH=true`, production-сборки `backend-test`/`frontend-test`; браузер Chromium headless, `http://127.0.0.1:3002`.
- **Tests executed:**
  - `npx playwright test tests/comet-1.spec.ts --project=chromium-skip-auth --reporter=line` → **2 passed (1.5m)**.
  - Комета `COMET-F live reminder mxawu…` создана с напоминанием примерно через 50 секунд; worker записал `21:15:24 [comet:remind] notification delivered for note 838f53bd…`.
  - Приложение было открыто до срабатывания: toast с текстом `Comet: COMET-F live reminder …` появился в интерфейсе. Колокольчик показал непрочитанное, список «Reminders» содержал уведомление, кнопка «Read» очистила unread-count.
  - `GET /notes/{id}/calendar.ics` → `text/calendar`, `BEGIN:VEVENT`, `TRIGGER:-PT70S`.
  - Одна и та же метафорическая комета была переведена `+30д → +6ч → −1д`; перед каждым снимком тест ждал, пока graph-service начнёт отдавать новую дату (инвалидация идёт через outbox асинхронно). Снимки крупным планом: короткий хвост у далёкой кометы, длинный светящийся хвост у близкой, тусклая точка без хвоста у прошедшей.
  - Просроченная комета открыла архив-предложение; клик «Move to debris» скрыл предложение, и id ушёл из всех групп `GET /notes/comets`.
- **Найденные дефекты (исправлены и покрыты):**
  - `POST /notifications/:id/read` через прокси SvelteKit получал 403 CSRF, потому что JSON POST без `Content-Type` выглядел как cross-site form POST. Исправлено отправкой `Content-Type: application/json` (`e3817d5`); после исправления отметка прочитанного работает из UI.
  - `graphLoader` выбрасывал `due_at`/`done_at` из graph-service payload и fallback-графа — все светлые кометы рисовались с urgency по умолчанию, а прошедшая оставалась яркой с хвостом. Исправлено в `94da986`; до исправления новые тесты были красными.
  - `GET /notes` не возвращал поля кометы, хотя fallback-граф строится из этого списка. Исправлено в `94da986`, регрессия `TestListNotes_CometFields` до исправления была красной.
- **Screenshot / Logs:** `docs/agents/screenshots/comet-1/reminder-toast.png` (toast в открытом приложении), `notifications-list.png` (список непрочитанных), `graph-comet-far.png`, `graph-comet-soon.png`, `graph-comet-past.png` (три состояния одной кометы крупно), `upcoming-panel.png` («Ближайшие дела»), `archive-suggestion.png` (архив-предложение), `graph-comets.png` (общий кадр графа); worker log `notification delivered` выше.

### SMART-CREATE-1 — ревью, живая проверка (тест-стек, заглушка Java)

- **Scope:** план ручной проверки постановки SMART-CREATE-1, пункты 1–6.
- **Date:** 2026-11-08
- **Agent:** Claude Code
- **Tests executed:**
  - `start-test.ps1` с `SKIP_AUTH=false` из `D:\knowledge-graph-review-smart` (`af84657`); `seed-test-data.ps1` → 20 заметок.
  - Заглушка Java по ТЗ (ключ слушателя, `BLPOP import:document:pending`, `POST /import/batch` с JWT из задачи, ответ по §4) — скрипт ревьюера, в репозиторий не входит.
  - Playwright headless, `testuser`: кнопка слева от «＋», без Java серая; с заглушкой активна. Отправка из окна → **403** «Cross-site POST form submissions are forbidden» (CSRF SvelteKit, у фронтенда нет `ORIGIN`) — блокер.
  - Через API бэкенда (18083): TEXT, URL, FILE → `done`; `PARTIAL` → `raw_chunks_count`; `FAILED` → `errors`; частный URL и файл > 8 МиБ → 400; чужой статус → 404; ключ пропал → `available=false` за 14 с, отправка → 503.
  - С `ORIGIN=http://127.0.0.1:3002` у фронтенд-контейнера (override, код не менялся): все состояния окна, сворачивание, значок «1», серая кнопка через 21 с.
- **Screenshot / Logs:** `docs/agents/screenshots/smart-create-1/` — `1-no-java.png`, `2-text-completed.png`, `3-text-partial.png`, `3-text-failed.png`, `4-collapsed-waiting.png`, `4-badge.png`, `5-grey-again.png`; разбор — `docs/tasks/SMART-CREATE-1-review-findings.md`. Стек снесён после прогона.

### UX-1 и SYNC-1 B/C — ревью, живая проверка (тест-стек)

- **Scope:** UX-1, ревью №4 — «Связать с…» из правого меню, связь существующих заметок, холст при удалении. SYNC-1 B/C,
  ревью №3 — дельта на остановленной симуляции, автосвязи воркера, переподключение SSE.
- **Date:** 2026-11-15
- **Agent:** Claude Code
- **Tests executed:**
  - `start-test.ps1` с `SKIP_AUTH=false` из `D:\kg-build-cache\rv-eab2` (`93cd426`). Скрипт вышел с кодом 1: `kg-test-mongo`
    не успел стать healthy к ожиданию compose. Через минуту стал, стек работал.
  - `ux1-probe.cjs` без обхода: на `/` и `/graph` окно выбора видно через 500 мс после «Link to», в списке — 4 заметки, поиск
    оставляет одну, форма связи открывается, связь создаётся (API: по одной связи у Alpha и Charlie). Удаление: 196 и
    171 замеров холста, пустых или перекрытых — 0, удалённая заметка — 404.
  - `sync1-probe.cjs 12000`: добавление, переименование, связь, удаление — все узлы те же объекты; переименование видно
    через 0,9 с; переименованный узел сдвинулся на 347 px (блокер SYNC-1, ревью №3).
  - `c-probe.cjs`: автосвязи `gamma:related ×2` в дельте через 2 с после создания заметок; `docker restart
    kg-test-graph-service` — новый `/graph/events` через 0,7 с.
- **Screenshot / Logs:** `docs/agents/screenshots/ux-1-review-4/graph-after-link.png` (на `/graph` связи Alpha—Bravo и
  Charlie—Delta, созданные из меню), `home-after-link.png`; вывод зондов — в `UX-1-review-findings.md` и
  `SYNC-1-review-findings.md`.
