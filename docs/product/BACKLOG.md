# Product Backlog

Detailed plans behind the short [roadmap](../../ROADMAP.md): what each item means, what it depends
on, and what is considered done. The roadmap says *where the project is going*; this file says
*what exactly is planned*.

Shipped work is not tracked here — it lives in [CHANGELOG.md](../../CHANGELOG.md). Untested
hypotheses live in [IDEAS.md](IDEAS.md).

## 🎯 NOW: Current Focus

> Manual testing/stabilization and the Cosmic Cockpit UI are shipped — see
> [CHANGELOG.md](../../CHANGELOG.md). The cockpit design itself is captured in
> [UI Duplication and Note Creation Analysis](UI_DUPLICATION_AND_NOTE_CREATION_ANALYSIS.md)
> and the running code under `frontend/src/widgets/cosmic-cockpit/`.

### ⚡ Performance & Resource Optimization

| Task                                                             | Status     | Priority |
| ---------------------------------------------------------------- | ---------- | -------- |
| Resource usage audit and optimization (memory, CPU, bundle size) | ⏳ Planned | 🟠 High  |

**Audit findings:**

- **Frontend bundle:** `three` is imported as `import * as THREE from "three"` in 7+ files — full library may end up in the bundle. Bundle analyzer is not configured.
- **Frontend runtime:** `frontend/src/features/home-page/home-page.svelte.ts` uses `setInterval` for delta polling; the graph animation loop is implemented in `frontend/src/entities/graph-canvas/lib/animation.ts` and consumed by `GraphCanvas.svelte` — both need lifecycle cleanup checks.
- **Frontend limits:** `max_nodes: 500` on the client and `graph_service.full_limit: 500` on the backend — aligned since DOC-AUDIT-2 (the doc previously claimed a 500 vs 1000 mismatch; verified against `knowledge-graph.config.json`).
- **Backend search:** `note_repo.go` uses `plainto_tsquery` + `ts_rank` full-text search — indexes and query cost need verification.
- **Backend cache:** `graph_service` caches full layout with 300s TTL; large graphs may pressure Redis memory.
- **Docker stacks:** dev compose now carries `deploy.resources.limits.memory` (512M–2G per service) — the earlier "no limits" finding is resolved; test stack has the same.
- **Testing:** performance and memory-usage tests are marked as `⏳` in `docs/archive/API_TEST_COVERAGE_PLAN.md`; no CI bundle-size check.

**Action plan:**

1. Add `rollup-plugin-visualizer` or `vite-bundle-analyzer` to `frontend/package.json`.
2. Profile 3D graph load with 500+ nodes and measure FPS against `knowledge-graph.config.json` thresholds.
3. Audit and add `GIN`/`tsvector` indexes for full-text search.
4. Set memory limits for dev stack backend/frontend in `docker-compose.yml`.
5. Add baseline performance smoke tests (large graph load, bundle size budget).

---

## 🧩 Graph Service: Stabilization & Evolution Plan

> **Context:** per ADR 013, the main backend should publish `Note*`/`Link*` events and stop being the primary graph source. `graph-service` owns layout computation, caching, and analytics. The main backend remains a **fallback** when `graph-service` is unavailable.

| Task                                                                     | Status         | Priority    |
| ------------------------------------------------------------------------ | -------------- | ----------- |
| gRPC-web / SSE full-graph streaming                                      | ⏳ Planned     | 🟡 Medium   |
| Improved layout algorithms (Honeycomb, force-directed, Cosmic Navigator) | 🔄 In Progress | 🟠 High     |

Items 1–5 (event-driven invalidation, auth/user-scoped filtering, API
unification, analytics API, `note_links_closure` view) are shipped — see
[CHANGELOG.md](../../CHANGELOG.md) and ADR-013/014. Current-state notes:

- Graph events are **transactional** (SYNC-1 stage A2): `infrastructure/outbox`
  decorators write a `graph_outbox` row in the same transaction as the data
  write, and a worker relayer drains it to `graph:events` with at-least-once
  delivery. Manual `Publish*` calls outside the relay are forbidden and guarded
  by `check-graph-write-paths.mjs`.
- Deltas are computed against the client's layout snapshot
  (`graph-service:snapshot:*`, TTL 900 s); an unknown `last_hash` answers
  `resync`, not an all-added delta.
- `note_links_closure` exists via migrations 027/032/033.

### 6. gRPC-web / SSE full-graph streaming

- For graphs >500 nodes, stream `GetFullLayout` in chunks via gRPC streaming or Server-Sent Events.
- Frontend progressively renders nodes and links.
- Alternative for JSON API: NDJSON streaming.

### 7. Improved layout algorithms

- **Honeycomb View:** radial layout centered at the node with maximum `sum(weight)`, with concentric circles by weight thresholds.
- **Force-directed 2D/3D:** replace/augment current circle/helix with server-side physical simulation.
- **Cosmic Navigator:** hybrid server-side 3D layout (`layout=3d`) plus client-side `d3-force-3d` relaxation.

---

## 🚀 NEXT: Immediate Goals

### MCP-1. Инженерный граф Knowledge Graph и доступ агентов через MCP

**Постановка от владельца, 2026-12-20. Кандидат № 1 после выпуска 1.0.**
Сейчас только фиксируем замысел. Не входит в 1.0 и не меняет порядок её приёмки.
См. [позиционирование, аналоги и сигналы спроса](IDEAS.md#mcp-1) — материал для
размышления, не коммерческий план и не дополнительные требования.

Вести знания о разработке Knowledge Graph в самом приложении, в личном графе владельца.
Человек видит и редактирует связи, а агент через Model Context Protocol (MCP) находит
контекст задачи. Проверочный вопрос для обоих: «Почему автосвязь должна появиться без
перезагрузки, где это реализовано, чем проверено и когда изменение попало в `main`?»

#### Что связываем

- Требования: **общие, уточнённые, точные**. Это степень конкретизации, а не обязательные
  ступени: можно сразу записать точное требование или уточнять мысль несколько раз.
  Независимо от уровня различаем функциональные и нефункциональные требования, правила
  и ограничения. Не навязываем верхним уровням форму критериев приёмки.
- Начинаем с исходных формулировок владельца, постановок, решений, ADR и схем. Устанавливаем
  источник и актуальность. Если известна только реализация, фиксируем наблюдение или вопрос,
  а не придумываем требование задним числом.
- Из критерия приёмки агенты выводят одно или несколько проверяемых утверждений по
  [verify-by-spec](../operations/VERIFY_BY_SPEC.md). Связываем их с архитектурой,
  [точками реализации](../verify/decision-inventory.md), тестами и свидетельствами прогонов.
  Ссылка на тест не доказывает выполнение критерия. Используем существующие
  [якоря требований](../tasks/VERIFY-ANCHORS-1-requirements-anchors.md) по мере их появления,
  не заводим параллельную нумерацию. [Аудит тестов](../tasks/TEST-AUDIT-1-tests-that-matter.md)
  остаётся отдельной работой: отсутствие ссылки не повод удалить тест.
- История продукта: предпочтительная единица — обновление `main` с диапазоном коммитов
  и человеческим описанием «что изменилось и почему». Явно связываем его с исходными
  решениями, требованиями и затронутыми компонентами. Отдельный коммит раскрываем по
  необходимости. Попадание в ветку не равно выпуску или доказательству приёмки.

#### Границы Git и графа

Git хранит точные версии кода, тестов и принятых артефактов проверки. Граф хранит смысл,
происхождение, отношения и историю изменений для человека. Это разные уровни детализации,
не две вручную поддерживаемые копии. Допустима согласованность с задержкой (eventual
consistency): должно быть видно, до какого коммита граф обновлён. После перерыва можно
догнать пропущенные изменения без дублей. Разработка и CI не зависят от доступности Personal.

#### Что решить после 1.0

1. Начать с одного сквозного сценария, например [P-03](USER_PROMISES.md). Сопоставить путь
   человека в графе и путь агента через MCP: оба должны выйти на те же первичные источники
   и видеть пробелы. Первый вариант MCP — чтение, поиск, трассировка и анализ влияния,
   а не копия всех REST-методов.
2. Исследовать **Spaces** — подпространства для разделения инженерных и личных знаний.
   До подключения агентов определить границы доступа: за пределы разрешённой области
   не должны вести ни поиск, ни обход связей, ни семантические рекомендации.
3. Сравнить иерархию отношений с плоским списком. Например, общее «связано» и более
   точные роли. Не приравнивать происхождение, зависимость и вложенность без проверки
   на примерах. Семантическая близость предлагает связь, но не устанавливает её смысл.
4. Отдельная перспектива для команд: восстановление истории требований и изменений
   из Git, Confluence и Jira с сохранением ссылок на оригиналы. Это не обязательный
   объём первого пилота.

### 📝 Self-Hosted Deployment Documentation

| Task                                  | Status     | Priority |
| ------------------------------------- | ---------- | -------- |
| Create comprehensive deployment guide | ⏳ Planned | 🟠 High  |

**Scope:**

- Docker deployment instructions
- Environment configuration
- Database setup and migrations
- NLP service setup
- SSL/TLS configuration
- Backup procedures
- Monitoring setup

**Related docs:**

- [Docker Deployment Guide](../operations/DOCKER.md)

### 🌐 Public Note Pool (Publish/Unpublish)

Shipped: `POST /api/v1/notes/{id}/publish` + `unpublish`, public-graph filtering
and share links are implemented — see [CHANGELOG.md](../../CHANGELOG.md) and
`docs/api/API_EN.md` §8.

---

## 🔜 SOON: Medium-Term Goals

### Phase 4: Cosmic Navigator (Spaceship) 🔴 Critical

Status: ⏳ Planned
Description: 3D-визуализация графа знаний в виде космоса.

☑ Базовый 3D-рендеринг (Three.js) — разморожен и отрефакторен в features/graph-3d.
□ Orbital / Solar System 3D-режим — узлы распределены по орбитам, удалённым от центральной заметки или центра кластера. Орбиты = смысловые слои. Связи опциональны.
□ Honeycomb Stellaris 3D-режим — гексагональная сетка в 3D с изогнутыми светящимися трубками (гиперпространственные маршруты), как в Stellaris.
□ Динамическое переключение между режимами (2D/3D).
□ Серверная кластеризация (Louvain) для автоматического выделения смысловых слоёв и центров.
□ Кэширование кластеров в Redis, инвалидация по событиям.
□ Knowledge Voyager (Полёт по знаниям) — автопилотный полёт по кластерам по сплайн-траектории (планируемый модуль `features/graph-3d/lib/autopilot.ts` — не существует, DOC-AUDIT-2), с подсветкой узлов, не открывавшихся N дней. Вау-эффект, требует 3D-режимов и кластеризации.
□ Ghost Notes (Призрачные заметки) — публичные заметки с похожими эмбеддингами появляются как полупрозрачные узлы в пространстве между кластерами (`GET /api/v1/graph/ghost-notes?context=clusterId`); пользователь может «захватить» узел в свой граф. Зависит от Knowledge Voyager и публичных заметок.

### 🔗 Link Improvements

| Task                                     | Status     | Priority  |
| ---------------------------------------- | ---------- | --------- |
| Add tooltips for links                   | ⏳ Planned | 🟡 Medium |
| Improve link animations                  | ⏳ Planned | 🟡 Medium |
| Implement gamma-coding for link strength | ⏳ Planned | 🟡 Medium |
| Auto-link creation based on NLP          | ⏳ Planned | 🟡 Medium |

**Scope:**

- Hover tooltips showing link metadata
- Animated link creation/deletion
- Visual strength indicators (gamma-coding)
- Link type differentiation
- Bidirectional link visualization
- Auto-create links on note creation when recommendation score is above threshold

**Related docs:**

- [Auto Link Creation Plan](../archive/AUTO_LINK_CREATION_PLAN.md)

### 🧹 Dust Processor (Quick Notes Handler)

| Task                           | Status     | Priority  |
| ------------------------------ | ---------- | --------- |
| Implement dust note processing | ⏳ Planned | 🟡 Medium |

**Scope:**

- Automatic dust note categorization
- Smart dust note suggestions
- Dust note to regular note conversion
- Batch dust note processing
- Dust note analytics
- Dust inbox panel and dust → note enrichment

**Related docs:**

- [Note Error Correction Plan](NOTE_ERROR_CORRECTION_PLAN.md) (Quick Edit, autocompletion, dust inbox)

### 📝 Quick Edit & Note Autocompletion

| Task                               | Status     | Priority  |
| ---------------------------------- | ---------- | --------- |
| Quick inline note editing (Ctrl+E) | ⏳ Planned | 🟡 Medium |
| Note title/content autocompletion  | ⏳ Planned | 🟡 Medium |
| NLP keyword/embedding correction   | ⏳ Planned | 🟡 Medium |

**Scope:**

- Inline editing of title and content without opening full note page
- Autosave on blur with optimistic update and rollback on error
- Autocomplete suggestions for title, type, tags, and related notes
- User correction of NLP keywords and manual recomputation of embeddings

**Related docs:**

- [Note Error Correction Plan](NOTE_ERROR_CORRECTION_PLAN.md)

---

### Phase 10: Honeycomb View 🟡 Medium

Status: ⏳ Planned
Description: Представление графа в виде сот (гексагональной сетки).

□ 2D Honeycomb — узлы привязаны к ячейкам сетки, связи — прямые линии. Веса связей влияют на близость ячеек.
□ 3D Honeycomb (Stellaris) — плоская гексагональная сетка в 3D-пространстве, связи — изогнутые трубки с неоновым свечением.
□ Переключение в режим сот из тулбара (2D и 3D).

### 🎤 Interactive Onboarding & Breadcrumbs

| Task                                  | Status     | Priority  |
| ------------------------------------- | ---------- | --------- |
| Scenario-based narrator (T1-T6)       | ⏳ Planned | 🟠 High   |
| Breadcrumb progress (scenario + step) | ⏳ Planned | 🟠 High   |
| Spotlight and element highlighting    | ⏳ Planned | 🟡 Medium |
| Tour state, skip, and localStorage    | ⏳ Planned | 🟡 Medium |

**Scope:**

- Guided tours for first graph, first note, first link, search, 3D exploration, public sharing
- Breadcrumbs showing scenario and current step
- Narrator panel with Next/Prev/Skip/Done
- Spotlight overlay highlighting UI elements
- Integration with collapsed cockpit panels
- i18n keys for all tour strings

**Related docs:**

- `.devin/plans/plan-18f8373d959afb70.md` — cockpit redesign plan with onboarding epic

---

## 📋 LATER: Backlog

### 🎓 Coach Marks System

| Task | Status | Priority |
|------|--------|----------|
| Coach Mark Manager (statuses, queue, localStorage) | ⏳ Planned | 🟢 Low |
| CoachMarkOverlay component (spotlight + tooltip) | ⏳ Planned | 🟢 Low |
| Feature definitions: welcome, createNote, createLink, clusters, cosmicCockpit, periodicNotes | ⏳ Planned | 🟢 Low |
| Integration with CosmicCockpitLayout and `?` restart button | ⏳ Planned | 🟢 Low |
| i18n keys and test coverage | ⏳ Planned | 🟢 Low |

**Scope:**
- Contextual hints shown on first use of a feature, not only at app start.
- Per-feature status: `seen`, `dismissed`, `postponed` (with timestamp and `postponeDays`).
- Manager API: `start`, `next`, `skip`, `postpone`, `dismiss`, `finish`, `isSeen`, `isDismissed`, `isPostponed`, `resetFeature`, `resetAll`.
- Queue: only one coach mark active at a time.
- Overlay: dark semi-transparent background, cyan neon border, gradient title, glow highlight.
- Buttons: Next, Done (last step), Skip, Postpone, Dismiss all.
- `localStorage` key: `kg_coach_marks_<variant>`.
- i18n keys: `coach.<featureId>.<stepIndex>.title` and `.text`.
- FSD placement: `entities/coach-mark/` for state/manager, `features/coach-mark/` for overlay and feature definitions.
- Tests: unit for `CoachMarkManager`, component for `CoachMarkOverlay`, E2E for first login and postpone/dismiss/restart.

**Related docs:**
- `docs/COACH_MARKS.md` (to be created)
- [SOON: Interactive Onboarding & Breadcrumbs](#interactive-onboarding--breadcrumbs)

### 📥 Import/Export Tools

| Task                   | Status     | Priority |
| ---------------------- | ---------- | -------- |
| JSON import/export     | ⏳ Planned | 🟢 Low   |
| Markdown import/export | ⏳ Planned | 🟢 Low   |
| CSV import/export      | ⏳ Planned | 🟢 Low   |
| Browser extension      | ⏳ Planned | 🟠 High  |

#### Browser capture options

| Option                | Pros                                                            | Cons                                                                                  | Status         |
| --------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------- | -------------- |
| **Bookmarklet**       | No installation, instant MVP                                    | URL length limit (~2000 chars), opens a new tab                                       | Shipped — CHANGELOG |
| **Mass URL import**   | Bulk processing, async deduplication, preview editing, progress | Content extraction from URL implemented (`internal/infrastructure/web.ImportFetcher`) | Shipped — CHANGELOG |
| **Browser Extension** | Full text access, background capture, notifications             | Requires installation, needs token setup                                              | ⏳ Planned     |

**Скоуп первой версии (слово владельца 2026-12-27):** лёгкое расширение — как и с мобильным
приложением, сначала только добавление. Минимум: кнопка/действие «сохранить в Knowledge Graph»
с текущей страницы (URL + выделенный текст или страница целиком через существующий конвейер
извлечения). Полный доступ к тексту, фоновый захват и уведомления из таблицы выше — следующие
этапы, не первая версия. Связано: внешние входы EXTERNAL-INGRESS-1 (`docs/tasks/`), синк внешних
коллекций — идея Steam Wishlist Import в [IDEAS.md](IDEAS.md).

**Scope:**

- Bulk import/export functionality
- Format validation
- Data mapping
- Conflict resolution
- Import history
- Browser capture (bookmarklet, mass URL import, extension)

### 🎮 Gamification (Customization & Points)

| Task                    | Status     | Priority |
| ----------------------- | ---------- | -------- |
| Customization system    | ⏳ Planned | 🟢 Low   |
| Points and achievements | ⏳ Planned | 🟢 Low   |

**Scope:**

- User profile customization
- Point system for activities
- Achievement badges
- Leaderboards
- Progress tracking

### 🔌 Obsidian Integration

| Task            | Status     | Priority |
| --------------- | ---------- | -------- |
| Obsidian import | ⏳ Planned | 🟢 Low   |
| Obsidian sync   | ⏳ Planned | 🟢 Low   |

**Scope:**

- Markdown file import
- Wiki-link conversion
- Tag mapping
- Metadata preservation
- Two-way sync

**Related docs:**

- [Obsidian Import Spec](OBSIDIAN_IMPORT_SPEC.md)

### 📱 PWA Capture (Mobile Quick Notes)

| Task                    | Status     | Priority |
| ----------------------- | ---------- | -------- |
| PWA development         | ⏳ Planned | 🟢 Low   |
| Quick capture interface | ⏳ Planned | 🟢 Low   |

**Scope:**

- Progressive Web App
- Offline support
- Quick note capture
- Mobile-optimized UI
- Push notifications

### 🌐 External API Integrations

| Task                 | Status     | Priority |
| -------------------- | ---------- | -------- |
| Pocket integration   | ⏳ Planned | 🟢 Low   |
| Readwise integration | ⏳ Planned | 🟢 Low   |
| Twitter integration  | ⏳ Planned | 🟢 Low   |

**Scope:**

- OAuth authentication
- Content import
- Automatic syncing
- API rate limiting
- Error handling

---

### Phase 11: Galactic Clusters 🟢 Low

Status: ⏳ Backlog
Description: Кластеризация графа и визуализация галактических скоплений.

□ Серверная кластеризация (graph-service) — алгоритм Louvain, API /clusters, поле cluster_id в /full.
□ 3D Orbital-режим с кластерами — каждый кластер образует свою «солнечную систему», центральная заметка кластера — звезда, остальные — планеты на орбитах.
□ LOD для дальних кластеров (отображение как единое тело).
□ Цветовое кодирование и размер кластеров в зависимости от числа заметок и суммарного веса.
□ Zoomable User Interface (ZUI) — двойной тап/клик по кластеру погружает внутрь (3D: планируемые `engine.diveIntoCluster()` / `surfaceToGalacticView()` — не существуют, DOC-AUDIT-2; 2D: D3 zoom + фильтрация узлов по `cluster_id`), отображая только заметки этого кластера. Зависит от серверной кластеризации.

---

## 🎛️ Visualization Mode Switcher

| Mode      | Name                           | Status                      |
| --------- | ------------------------------ | --------------------------- |
| Free      | Free Flight (current D3-force) | ✅ Working                  |
| Honeycomb | Honeycomb View                 | ⏳ Ready for implementation |
| Clusters  | Galactic Clusters              | 🌙 Backlog                  |

---

## 🧭 Visualization Approach Comparison

| Aspect                    | Galactic Clusters                 | Honeycomb View                            |
| ------------------------- | --------------------------------- | ----------------------------------------- |
| Implementation complexity | High (backend + frontend + ASYNQ) | Low (frontend only)                       |
| Requires backend?         | Yes                               | No                                        |
| Chaos reduction           | Full (grouping + hidden lines)    | Partial (radial layout + visual encoding) |
| When to use               | When semantic grouping is needed  | When fast visual order is needed          |

---

**Last Updated:** September 26, 2026 (DOC-AUDIT-2)
**Next Review:** After the next roadmap milestone

---
## ⚠️ Technical Debt & Research

### TD-CSP-STYLES: remove the inline-style concession from the CSP

**Priority:** 🟢 Low
**Status:** ⏸️ Deferred by owner (2026-09-08)
**Description:** The Content-Security-Policy introduced by CSP-1 carries one concession: `'unsafe-inline'` on `style-src` as a whole (report-only measurement showed Chromium attributes inline styles to `style-src`, not only `style-src-attr` — see `frontend/svelte.config.js`), needed by 68 `style="..."` attributes in Svelte markup, 8 `style:` directives that compile to the same, and one in `src/app.html`. Attribute-level styles cannot be covered by a nonce, so the alternative was rewriting 76 places inside a security task.

The concession is narrow. A style injection can distort the page and leak through background selectors, but it cannot execute code — `script-src` stays strict and is what the policy is really for.

Revisit when the markup is touched for other reasons: move the values into component styles or classes, then drop the directive and confirm the CSP check still passes.

### TD-TLS: TLS termination for nginx

**Priority:** 🟢 Low
**Status:** ⏸️ Deferred by owner (2026-09-07)
**Description:** The gateway serves plain HTTP. The public perimeter itself was separated in AUD-5 — nginx strips client-supplied internal headers and graph-service gates `X-User-Id` behind an off-by-default flag — but transport is unencrypted.

Deferred because the project has no domain and no public hosting, so TLS would buy nothing today. Revisit if the stack is ever exposed beyond localhost; at that point Let's Encrypt with a real domain is the option worth taking, not self-signed certificates, which only teach the browser to ignore warnings and break the E2E suite.

### TD-1: CelestialBody Auto-Assignment (MVP)

**Priority:** 🟡 Medium
**Status:** ⏳ Planned
**Description:** Temporary automatic assignment of celestial body type based on note size and connection count. Problem: currently CelestialBody types are assigned manually and lack semantic binding. Automatic determination via clustering and NLP is complex, requiring real usage data. Need temporary rule so types have at least basic meaning.

- **Character count grading:**
  - 0–100 → Fragment (asteroid)
  - 100–500 → Comet
  - 500–2000 → Planet
  - 2000–10000 → Star
  - 10000+ → Galaxy
- **Modifiers:**
  - > 5 connections → raise type one level (Planet → Star)
  - No connections → lower type (Star → Comet)
  - Orphan and <100 characters → Cosmic dust (barely visible)
- Type recalculated on each note save.
- **Important:** this is temporary solution. After clustering implementation and user behavior data accumulation, logic will be revised.
- **Dependencies:** none (uses existing size and connections fields).

### TD-2: CelestialBody Semantics Research

**Priority:** 🟢 Low
**Status:** ⚠️ Requires Research
**Description:** Research of semantic binding of CelestialBody types to cluster context.

- How do users manually assign types?
- Can a note be a "Star" in one cluster and a "Planet" in another?
- Is batch edit tool needed for type reassignment?
- Defer until real usage data available.
- **MVP for a semantic model (once research above is validated):** descriptions and usage examples for each celestial body type, surfaced as UI hints when choosing a type.
- **Implementation sketch:** update `celestial-body.ts` (per-type description/example fields), extend i18n keys, add hints to `TypeSelector.svelte`; document the final mapping in `docs/product/CELESTIAL_BODY_SEMANTICS.md`.

### TD-3: Full SSE Implementation to Replace HTTP Polling

**Priority:** 🟡 Medium (fixes a real performance/load problem)
**Status:** ⏳ Planned
**Context:** The application currently has **no** push channel to the browser at all. What
looks like "events" is actually plain HTTP polling:

- `GET /graph-service/api/v1/graph/delta?last_hash=...` — polled by the frontend every 30s
  plus on window focus (`frontend/src/features/home-page/home-page.svelte.ts`).
- `GET /api/v1/users/me/achievements` — still uses guarded interval polling in
  `frontend/src/entities/achievement/model/store.svelte.ts`; a configured interval of `0`
  disables the timer, preventing the former tight-loop behavior.
- The only real pub/sub in the project is the Redis Pub/Sub between backend and graph-service
  (`backend/internal/infrastructure/events/publisher.go` → `services/graph-service/internal/subscriber/pubsub.go`),
  used solely for graph-service cache invalidation — it never reaches the browser.
- ADR-015 already flagged SSE for achievements as TODO at decision time, but it was never
  implemented — polling stuck around instead.

**Description:** Design and implement a unified SSE layer (`text/event-stream`,
`EventSource` on the frontend) for every scenario that currently relies on polling or that
needs real-time notifications, reusing the existing Redis Pub/Sub infrastructure as the
transport between service instances.

**Candidates to migrate from polling/refresh-after-action to SSE:**

1. **Achievements** (`/api/v1/users/me/achievements`) — push an `AchievementUnlocked` event
   right after `achievement.Service.CheckTrigger` saves a `UserAchievement` (currently run in
   a background goroutine after the create note/link response — an ideal place to publish from).
2. **Graph delta** (`graph-service/api/v1/graph/delta`) — a `GraphChanged` event on
   NoteCreated/NoteUpdated/NoteDeleted/LinkCreated/LinkDeleted instead of polling every 30s;
   removes both the polling itself and the related "graph flicker" from failed deltas.
3. **Login streak progress** (`GetStreak`, which doesn't even have its own backend route yet —
   see the missing `GET /api/v1/users/me/streak` found during the OpenAPI audit) — can be
   designed push-first from the start.
4. **Sharing notifications** — when a note is shared with a user (`ShareNote`), the recipient
   could get an instant notification instead of discovering it on the next list load.
5. **Draft conflicts** (`draft.SyncDraft` / `ResolveConflict`) — the client currently has to
   discover sync conflicts itself; SSE could proactively notify about draft state changes from
   another client/tab.
6. **Cross-tab achievement/streak toasts in real time** — each tab currently runs its own
   independent polling; a single SSE connection per user removes the duplication.

**Architecture (plan):**

- Backend: a single SSE hub (e.g. `internal/infrastructure/sse`) — a registry of active
  connections keyed by `user_id`, with graceful disconnect/reconnect handling.
- Cross-instance transport: the same Redis Pub/Sub (`internal/infrastructure/events`),
  extended with new event types (`AchievementUnlocked`, `GraphChanged`, `ShareCreated`,
  `DraftConflict`) published from the relevant application services.
- Endpoint: `GET /api/v1/events/stream` (a single multiplexed stream for all event types for
  one user, using the SSE `event:` field for client-side routing) — preferred over one stream
  per feature.
- Frontend: a single `EventSource` client in `shared/services` with auto-reconnect
  (retry/backoff) that components subscribe to for the event types they need; on disconnect,
  temporarily fall back to the existing polling/refresh-after-action logic so functionality
  isn't lost when SSE is unavailable (proxy/firewall/old browser).
- Both nginx gateways (dev/personal) need to support long-lived HTTP connections without
  buffering (`proxy_buffering off`, increased `proxy_read_timeout`) — verify the root
  `nginx.conf` / `nginx.personal.conf` (there is no `docker/nginx/` directory — DOC-AUDIT-2).

**MVP:** a single SSE endpoint (`/api/v1/events/stream`) for achievements only
(`AchievementUnlocked`), reusing the existing Redis Pub/Sub channel; expand to `GraphChanged`
and the remaining candidates above after it stabilizes.

**Dependencies:** no new external services (reuses existing Redis); needs sign-off from
`knowledge-graph-security` on authenticating long-lived SSE connections (JWT via query
parameter or a separate short-lived token, since `EventSource` doesn't support custom headers).
## 🎯 Priority Legend

- 🔴 **Critical:** Must complete before production deployment
- 🟠 **High:** Important for user experience, complete soon
- 🟡 **Medium:** Nice to have, complete when time permits
- 🟢 **Low:** Future enhancements, backlog items

---

## 📝 Status Legend

- ✅ **Done:** Completed and tested
- 🔄 **In Progress:** Currently being worked on
- ⏳ **Planned:** Scheduled for implementation
- 🌙 **Backlog:** Future consideration

---
