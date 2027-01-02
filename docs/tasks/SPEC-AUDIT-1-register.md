# SPEC-AUDIT-1. Реестр: постановки против кода

Этап 0 (полнота + распределение) и этап A (вердикты по требованиям), Devin, 2026-09-28;
доработан после отклонения 27.09: добавлены 11 пропущенных файлов и повторяемая проверка полноты;
доработан после второго отклонения 27.09: каждая строка «есть+тест» называет тест файлом и именем,
требования без теста по природе получили вердикт «есть, проверяется конфигурацией».
Распределение всех файлов `docs/tasks/` по этапам постановки.
Полнота сверяется с [`README.md`](README.md) (генерируемый индекс, в реестр не входит).
Файлы разборов (`*-review-findings.md`, `*-findings.md`) едут в этап своей постановки; у каждого проверяется,
разобраны ли незакрытые хвосты.

**Повторяемая проверка полноты** (сторож, добавлен 2026-09-27 после блокера 2 ревью):

```bash
node scripts/testing/check-spec-audit-1-register.mjs .
```

Скрипт сравнивает `docs/tasks/*.md` (минус `README.md` и сам реестр) с первой колонкой таблиц
этапов и краснит при расхождении в любую сторону.

Вердикты: `есть+тест` / `есть, без теста` / `есть, проверяется конфигурацией` / `сделано иначе` / `потеряно` / `не сделано`.
«есть+тест» обязан называть тест: файл и имя — ревьюер ломает код и смотрит, краснеет ли названный
тест (метод постановки, критерий 3). «есть, проверяется конфигурацией» — для требований без теста
по природе (версия зависимости, строка CI, порог): доказательство — место в конфиге.

---

## Этап A. Граф и интерфейс

| Файл | Статус разбора |
|---|---|
| A-1-3d-readiness-signal.md | разобран 2026-09-28 — принято; 5 есть+тест, 1 есть без теста (A-1.6), 1 конфигурация (A-1.7) |
| E2E-CANVAS-1-cockpit-canvas-controls-real-auth.md | разобран — принято |
| FE-COVERAGE-1-frontend-vitest5.md | разобран — принято |
| FE-DEPS-106-frontend-toolchain-update.md | разобран — принято |
| PUB-2-graph-view-mode.md | разобран — принято |
| PUB-2-review-findings.md | разобран — хвостов нет |
| SYNC-1-graph-loading-and-sync-review.md | разобран — A и A2 есть+тест; B/C бэклог по решению 69 |
| SYNC-1-review-findings.md | разобран — хвосты закрыты A2 |
| UI-DESIGN-1-app-design-review.md | разобран — хвост UI-LOAD-1 3D (бэклог, решение 69) |
| UI-DESIGN-1-review-findings.md | разобран — тот же хвост |
| UX-1-link-creation-and-canvas-refresh.md | разобран — принято ревью №4 |
| UX-1-review-findings.md | разобран — живой прогон и мутация click приняты |
| UX-2-500-error-page.md | разобран — принято; новая находка F-2 |
| UX-2-review-findings.md | разобран — хвостов нет |
| UX-3-canvas-hover-and-black-hole.md | разобран — принято; поздний CSRF-дефект закрыт MAIN-CI-1 |
| UX-3-review-findings.md | разобран — 5/5 мутаций красные, live-проверки чистые |
| FREEZE-3D-1-hide-3d-view.md | разобран — принято ревью №45 |
| GRAPH-LIGHT-1-light-graph-and-list.md | разобран — принято; TAIL принято ревью №52 |
| GRAPH-LIGHT-1-TAIL-review-findings.md | разобран — 97/97, обе мутации красные |
| PERF-3D-1-3d-rendering-cost.md | разобран — осознанно не сделано до возвращения 3D после 1.0 |
| VIS-1-split-visual-baselines.md | разобран — разделение есть; открыт дефект F-1 |
| VIS-1-review-findings.md | разобран — находки закрыты в `2eb3216` |
| VIS-1-round2-review-findings.md | разобран — блокеры 1 и 3 устранены, блокер 2 жив (F-1) |

Вердикты: `есть+тест` — код и охраняющий тест на месте; `есть, без теста` — код есть,
охраны нет; `сделано иначе`; `не сделано` — в т.ч. осознанно отложено решением владельца.
«Принято» в колонке статуса = запись ревью в `AI_LOG.md` / архиве доски — это доказательство
живого прогона ревьюером, а не моё.

### A-1-3d-readiness-signal.md — принято (AI_LOG 2026-09-06, живой прогон ревьюера, `fc077f0`)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| A-1.1 | Одиночный рендер без запроса кадра | есть+тест | `features/graph-3d/lib/engine.ts:244` `renderOnce()`; тест `renders exactly once when animation is disabled, before onReady fires` в `features/graph-3d/lib/engine.performance.test.ts:166` |
| A-1.2 | В `disableAnimation`-ветке рендер после `simulateToStable`, затем `finishLoading` | есть+тест | `engine.ts:150-156`; тот же тест `renders exactly once when animation is disabled…` (`engine.performance.test.ts:166`) — onReady вызывается один раз после покраски |
| A-1.3 | `finishLoading` после рендера кадра, а не до | есть+тест | `engine.ts:212-228` (renderOnce :223 → finishLoading :228); тот же тест `engine.performance.test.ts:166` — комментарий :178 фиксирует контракт «onReady = кадр покрашен» |
| A-1.4 | Признак теста — URL-параметр `stableRender`, не `process.env.VITEST` | есть+тест | `widgets/graph-3d-viewer/Graph3DViewer.svelte:49`; спек `3D Graph - renders 3D view` (`tests/visual/visual-authenticated.spec.ts:144`) ходит по `?stableRender=true`. Оговорка: склейка параметра с query сломана в трёх сценариях — дефект F-1 |
| A-1.5 | Маркер `data-test-stable` | есть+тест | `Graph3DViewer.svelte:89`; тест `3D Graph - renders 3D view` (`tests/visual/visual-authenticated.spec.ts:144`) открывает `/graph/3d?stableRender=true` и ждёт `data-testid="graph-3d-viewer"` + `data-test-stable="true"`; 2D-спеки ждут свой маркер на `graph-canvas` (`visual-anonymous.spec.ts:40`) |
| A-1.6 | `OrbitControls.enableDamping` off при stableRender | есть, без теста | `features/graph-3d/lib/scene.ts:56` — строка есть, именованного теста на неё нет; косвенно держится визуальными спеками |
| A-1.7 | Детерминизм: сид `Math.random`, reducedMotion, связи в публичном сидере | есть, проверяется конфигурацией | `tests/visual/visual-anonymous.spec.ts:25-31` (seeded `Math.random` в `beforeEach`), `scripts/testing/seed-test-data.*` — 20% публичных |

### E2E-CANVAS-1-cockpit-canvas-controls-real-auth.md — принято (архив доски 2026-09-21)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| E2E-C.1 | readonly = интерактивен: pan/zoom/dblclick не отсекаются | есть+тест | `features/graph-interaction/event-bridge.ts`, `drag-and-drop.ts` (параметр readonly); юнит `zooms on wheel in readonly mode` в `features/graph-interaction/event-bridge.test.ts` + e2e `readonly public graph allows zoom and pan but not node drag` (`tests/cockpit-canvas-controls.spec.ts:267`) — мутация красная (разбор в архиве доски) |
| E2E-C.2 | `GraphTopBar` вариант `floating` с canvas-контролами анониму | есть+тест | `features/graph-ui/GraphTopBar.svelte`; e2e `public graph top bar exposes canvas controls and fog toggle` (`tests/cockpit-canvas-controls.spec.ts:72`); 7/7 real-auth на живом стеке |
| E2E-C.3 | Гард `dataKey === lastDataKey` без `simState.isRunning` | есть, без теста | `widgets/graph-canvas/GraphCanvas.svelte:548-553` — гард на месте, именованного теста на него нет |
| E2E-C.4 | `data-testid="graph-empty-state"` | есть+тест | `frontend/src/routes/graph/+page.svelte:444`; e2e `empty public graph shows empty state and no canvas controls` (`tests/cockpit-canvas-controls.spec.ts:211`) |

### FE-COVERAGE-1-frontend-vitest5.md — принято (AI_LOG 2026-09-12)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| FE-C.1 | Vitest 5 | есть, проверяется конфигурацией | `frontend/package.json`: `vitest ^5.0.0`, `@vitest/coverage-v8 ^5.0.0` — версия зависимости, теста нет по природе |
| FE-C.2 | Порог 70% по всем четырём метрикам | есть, проверяется конфигурацией | `vitest.config.ts:92-96` (lines/functions/branches/statements = 70); сторож `backend-coverage-total.py`/CI-шаг падает ниже порога; прогон 1381/1381 в журнале |

### FE-DEPS-106-frontend-toolchain-update.md — принято (AI_LOG, PR #110 смержен)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| FE-D.1 | Совместимое обновление тулчейна | есть, проверяется конфигурацией | `package.json`: `vite ^8.3.0`, `kit ^2.70.3`; CI зелёный на PR #110 |
| FE-D.2 | TS 7 / ESLint 10 отложены осознанно | сделано иначе | `typescript ^5.9.3`, `eslint ^9.39.5` — отложено по peer-конфликтам, зафиксировано в постановке |

### PUB-2-graph-view-mode.md — принято (AI_LOG 2026-09-14, живой прогон 5 своих / 2 публичных)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| PUB-2.1-7 | Семь критериев: переключатель personal/community, умолчание по сессии, localStorage, запрос по режиму, мутация | есть+тест | `shared/stores/graph-view.svelte.ts:4-25`; тесты `shared/stores/graph-view.svelte.test.ts`: `default is community when anonymous` :52, `setter has no effect while anonymous` :57, `authenticated switch persists only selected mode` :69, `stored personal is ignored while anonymous` :99; живой прогон — `PUB-2-review-findings.md` |

### SYNC-1-graph-loading-and-sync-review.md — этап A принят, A2 на ревью, B/C в бэклоге

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| SYNC-A.1 | Дельта от снимка клиента, `resync` без снимка | есть+тест | `graph-service` snapshot-ключи `snapshot:{user}:{hash}`; тесты `internal/api/http_server_test.go`: `TestGetDeltaHandler_UsesClientSnapshotNotCurrentCache` :261, `TestGetDeltaHandler_UnknownSnapshotAnswersResync` :368; живой прогон ревьюера — `SYNC-1-review-findings.md` |
| SYNC-A.2 | `removed_links` в дельте | есть+тест | `ComputeDelta`; тест `TestGetDeltaHandler_RemovedLinkReachesClient` (`http_server_test.go:315`); мутация красная (findings) |
| SYNC-A.3 | События на всех путях записи + сторож | есть+тест | этап A: ручные `Publish*` + сторож `scripts/testing/check-graph-write-paths.mjs` с тестами `check-graph-write-paths.test.mjs`; этап A2 заменил механизм на outbox |
| SYNC-A.4 | resync заменяет граф | есть+тест | `PreloadService` `seedGraph`; тест `PUB-2 discards a private delta after public cache replaces its source` (`shared/services/PreloadService.real.test.ts:439`) — мутация ревью на нём красная |
| SYNC-A2.1-5 | outbox-таблица, декораторы, ретранслятор, запрет ручной публикации, манифест+CI | есть+тест | миграция `036_graph_outbox`, `infrastructure/outbox/`; интеграционные `outbox_integration_test.go`: `TestOutbox_NoteWritesRecordEvents`, `TestOutbox_LinkWritesRecordEvents`, `TestOutbox_SaveUserLinkRecordsEvent`, `TestOutbox_DeleteAndSuppressRecordsEvent`, `TestOutbox_DeleteBySourceRecordsEvents`, `TestOutbox_DeleteBySourceTypeRecordsEvents`, `TestOutbox_PurgeDeletedBeforeRecordsEvents`, `TestOutbox_RollbackRemovesWriteAndEvent`, `TestOutbox_RelayDeliversAfterCrash`, `TestOutbox_RelayRetriesAfterPublishFailure` — все мутации красные; **на ревью — приёмка не состоялась** |
| SYNC-B | Применение дельты по месту 2D/3D без перезапуска | не сделано | бэклог (решение 69 — в 1.0 вместе с SSE) |
| SYNC-C | SSE-доставка + переподключение | не сделано | бэклог (решение 69) |

### SYNC-1-review-findings.md — разбор закрыт

Оба хвоста этапа A (сторож не в CI; синхронизация черновика без события) перенесены в A2 и там закрыты:
сторож инвертирован и в `core-checks.tsv`+CI; синк черновика идёт через `noteRepo.Save` под обёрткой.
Незакрытых находок в файле нет.

### UI-DESIGN-1-app-design-review.md — принято как разбор (решения 64, 65)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| UI-D.1 | UI-PANELS-1 | есть+тест | принято 09-26, три мутации красные (`UI-DESIGN-1-review-findings.md`); тесты геометрии кромок `features/cosmic-cockpit/lib/panel-geometry.test.ts`: `detects pointer inside the top edge` :8, `rejects pointer outside the top edge band` :12 и др. |
| UI-D.2 | UI-QUICK-1 | есть, без теста | принято 09-26, контраст 4,67:1 измерен ревьюером вручную — именованного теста контраста нет |
| UI-D.3 | UI-GRAPH-1 | есть+тест | принято 09-27 (подписи у топ-15 по связности, одно правило 2D/3D); тесты `caps labels at the configured hub count on a dense graph` — `entities/graph-canvas/lib/labels.test.ts:47` и `features/graph-3d/lib/labels.test.ts:84` (мутация «без ограничения» красная оба) |
| UI-D.4 | UI-LOAD-1 | есть+тест (2D) / не сделано (3D) | 2D принято 09-26; тесты `entities/graph-canvas/lib/incremental.test.ts`: `appends nodes and links to the live simulation without rebuilding it` :43, `reheats instead of restarting: alpha is lowered, simulation kept running` :75; 3D-часть — бэклог после SYNC-1 (решение 69) — **открытый хвост** |

### UI-DESIGN-1-review-findings.md — разбор; хвост = UI-LOAD-1 3D (выше)

### UX-1/UX-3/FREEZE-3D/GRAPH-LIGHT/PERF-3D — поздние интерфейсные работы

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| UX-1.1 | Связь из правого меню открывается и остаётся открытой | есть+тест/живое | ревью №4 принято: `mousedown` вместо `click`, живой probe на `/` и `/graph`, мутация «вернуть click» красная |
| UX-1.2 | Связь существующих заметок создаётся из пикера | есть+тест/живое | `GraphCanvas.interactions.spec.ts`; живой API показал созданную связь у Alpha/Charlie |
| UX-1.3 | Канвас не пропадает после удаления/перезагрузки | есть+тест/живое | ревью №4: 0 пустых замеров из 367; связано с SYNC-1/MAIN-CI-1 |
| UX-3.1 | Подсказка связи не всплывает над заметкой | есть+тест/живое | ревью №49/разбор UX-3: 0 подсказок связи над 160 заметками; мутации 5/5 красные |
| UX-3.2 | «Чёрная дыра» не уходит под легенду | есть+тест | `black-hole` расчёт footprint/клэмп; живьём дыра целиком на холсте |
| UX-3.3 | Удаление через black-hole действительно отправляет DELETE | есть+тест | поздний дефект закрыт MAIN-CI-1: SvelteKit CSRF/bodyless DELETE исправлен центральным ky client, e2e UX-3 2/2 |
| FREEZE-3D.1 | 3D скрыт настройкой, сохранённый вид нормализуется в 2D | есть+тест | ревью №45 принято: unit 1691/1691, мутация нормализации красная |
| GRAPH-LIGHT.1 | Светлый 2D вид и превращение в список | есть+тест | 43 светлых теста, мутации рекомендаций/затухания красные, `?graphStyle=classic` работает |
| GRAPH-LIGHT-TAIL.1 | Спецэлементы светлого графа | есть+тест | ревью №52 принято: 97/97, мутации вида unknown и visibility зоны красные |
| PERF-3D.1 | Instancing/shader/partial update в 3D | не сделано | осознанно после 1.0 и после возвращения 3D; 2D-оптимизации уже в GRAPH-LIGHT, но 3D-код заморожен |


### UX-2-500-error-page.md — принято (AI_LOG 2026-09-13)

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| UX-2.1 | `+error.svelte` full-viewport, i18n, иллюстрация 5xx | есть+тест | `routes/+error.svelte`; e2e `500 error page covers the full viewport` (`tests/error-500-page.spec.ts:8`) — разбор `UX-2-review-findings.md` |
| UX-2.2 | Баг `startsWith("/")` — все маршруты публичны | есть+тест | `shared/utils/route-match.ts`; тест `does NOT treat every path as public because of '/'` (`shared/utils/route-match.test.ts:19`) + `does NOT match partial path segments` :27 — мутация красная (findings) |
| UX-2.3 | Playwright-регрессия на 500 | есть+тест | тест `500 error page covers the full viewport` (`tests/error-500-page.spec.ts:8`) + `routes/test/500/+page.server.ts` — **но см. F-2**: тестовый маршрут без гейта окружения |

### UX-2-review-findings.md — разбор закрыт, хвостов нет (F-2 — новая находка, не из этого разбора)

### VIS-1-split-visual-baselines.md — отклонено в раунде 2 (09-07); повторной сдачи нет

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| VIS-1.1 | Разделение спек на anonymous/authenticated проекты | есть, проверяется конфигурацией | `playwright.config.ts:111-130` (`visual`, `visual-real-auth`); файлы `tests/visual/visual-anonymous.spec.ts`, `tests/visual/visual-authenticated.spec.ts` |
| VIS-1.2 | `SKIP_AUTH: "false"` в джобе visual-regression | есть, проверяется конфигурацией | `.github/workflows/main.yml:349` — строка CI, теста нет по природе |
| VIS-1.3 | Оба проекта в прогоне | есть, проверяется конфигурацией | `main.yml:382` `--project=visual --project=visual-real-auth` — строка CI |
| VIS-1.4 | Фикстура `PUBLIC_PERCENT` | есть, проверяется конфигурацией | `main.yml` seed-шаг; `scripts/testing/seed-test-data.*` |
| VIS-1.5 | Блокер round2 «авторизованный проект без сессии» | есть, проверяется конфигурацией (структура) | `visual-real-auth`: `storageState` + dependency `setup-auth` (`playwright.config.ts:122-130`); живой прогон после round2 не зафиксирован |
| VIS-1.6 | Блокер round2 «`stableRender` портит query» | **не сделано** | `visual-anonymous.spec.ts:75`, `visual-authenticated.spec.ts:128,139` — дефект F-1 жив |
| VIS-1.7 | Блокер round2 «anon search 401 в эталоне» | есть+тест (устранён PUB-1) | `/api/v1/notes/search` в `SkipGETPaths` (`middleware/jwt.go:66`); `Handler.Search` — `uuid.Nil` → поиск по публичным (`note_handler.go:1713`); тест `TestJWTAuthSkipGETPaths` (`middleware/jwt_test.go:329`); эталон надо переснять — старый содержит плашку ошибки |

Итог по файлу: разделение сделано и держится; открытый дефект один — F-1 (`stableRender` мёртв в трёх сценариях), эталоны после его починки переснять. Повторной сдачи этапа не было.

### VIS-1-review-findings.md (мой разбор `11cab1f`) — находки закрыты

Все три блокера отработаны Клодом в `2eb3216`: CI-2 восстановлена на доске (AI_LOG 09-07, ревью принято).

### VIS-1-round2-review-findings.md — разбор; блокеры 1–3 — статус в таблице VIS-1.5–1.7

## Этап B. Сбор и заметки

Разобран Devin 2026-12-06 на HEAD `7d0601e`; финальная сверка полноты — после добавления AGMEM-1 на `26ecf78`. «Принято» — исторический вердикт ревью; текущее присутствие проверено по коду и точечными прогонами. `COMET-1-review-findings.md` и `PROMISES-1-review-findings.md` относятся к этому этапу и перенесены сюда из этапа E.

| Файл | Статус разбора |
|---|---|
| API-1-openapi-contract-and-handover.md | разобран — принято |
| API-1-review-findings.md | разобран — хвостов нет |
| AUTHWALL-1-login-wall-stub-notes.md | разобран — урезанный объём 1.0 не сделан; полный объём после 1.0 |
| AUTHWALL-2-classifier-scope-and-mark-guard.md | не разобран — новая постановка 2026-12-31, бэклог 1.0 |
| BATCH-1-api-design.md | разобран — реализация принята; дизайн Java-контракта после 1.0 |
| BATCH-1-review-findings.md | разобран — два открытых хвоста |
| BATCH-DDD-1-validation.md | разобран — принято |
| BATCH-TEST-1-strategy.md | разобран — принято как процессная норма |
| COMET-1-event-reminder-fields.md | разобран — принято ревью №43 |
| COMET-1-review-findings.md | разобран — хвостов нет после №43 |
| EXTRACT-1-site-template-noise-cleanup.md | разобран — обследование начато, корпусно-статистическая очистка не реализована |
| IMP-1-import-type-restrictions.md | разобран — UI принято; backend-гвард отложен решением 96 |
| IMP-1-review-findings.md | разобран — открытый хвост backend-гварда |
| IMP-3-import-ghost-type-ux.md | разобран — принято после `5adf09f` |
| IMP-3-review-findings.md | разобран — хвостов нет |
| IMP-4-import-recommendations-and-java-batch.md | разобран — ключевое требование не сделано (F-3) |
| IMP-4-claude-review.md | разобран — вопросы ушли в BATCH-DESIGN-1/SMART-CREATE-1 |
| IMP-4-review-findings.md | разобран — блокер актуален |
| IMP-5-import-url-splitting-and-utf8.md | разобран — принято |
| IMP-5-review-findings.md | разобран — хвостов нет |
| IMP-6-import-nonhttp-scheme-batch-rejection.md | разобран — принято после `5adf09f` |
| IMP-6-review-findings.md | разобран — хвостов нет |
| IMP-7-import-title-only-fallback.md | разобран — принято |
| IMP-8-import-failed-item-description.md | разобран — бэклог, не сделано |
| NOTE-DELETE-1-soft-delete.md | разобран — принято вместе с TAIL ревью №27 |
| NOTE-DELETE-1-review-findings.md | разобран — хвост закрыт №27 |
| NOTE-HEALTH-1-technical-and-user-health.md | разобран — этап 0 принят №12, этапы 1–2 после зависимостей |
| NOTE-QUALITY-1-quality-loop.md | разобран — этап 1 принят; TAIL и этап 1б открыты |
| NOTE-QUALITY-1-review-findings.md | разобран — TAIL зафиксирован на доске |
| NOTES-LIMIT-1-notes-list-cap.md | разобран — принято |
| NOTES-LIMIT-1-review-findings.md | разобран — хвостов нет |
| NOTE-TYPES-1-type-taxonomy-review.md | разобран — осознанно после 1.0, решение 100 |
| NOTE-TYPE-TAXONOMY.md | разобран — принято |
| PROMISES-1-user-promises.md | разобран — принято ревью №44 |
| PROMISES-1-review-findings.md | разобран — хвостов нет после №44 |
| REFETCH-1-legacy-imports-refetch.md | разобран — одиночный refetch есть, массовый драйвер и операция не сделаны |
| SMART-CREATE-1-document-button-via-source-text-handler.md | разобран — отклонено, откачено и отложено до Java (решение 115) |
| SMART-CREATE-1-review-findings.md | разобран — блокеры актуальны для будущей доработки |
| URL-HEADING-1-heading-extraction.md | разобран — этап A принят; этап B не сделан |
| URL-HEADING-1-review-findings.md | разобран — блокеры этапа A закрыты |
| URL-HEADING-1-findings-probe.md | разобран — исходные наблюдения; ошибки зонда закрыты этапом A |

### AUTHWALL/EXTRACT/REFETCH — качество корпуса после разметки MODEL-2

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| AUTHWALL-1.1 | Инвентарь заметок-стабов за авторизацией | не сделано | постановка есть, отдельного инвентаря/отчёта в репозитории нет |
| AUTHWALL-1.2 | Стабовые векторы исключены из gamma/автосвязей | не доказано/не сделано | generic quality/no-content механизмы есть (`quality`, `no_content` в NLP), но authwall-классификации и явного фильтра gamma по ней не найдено |
| AUTHWALL-1.3 | Минимальный технический статус стаба в API/UI | частично как общая инфраструктура | quality API уже умеет `kind=stub` и `can_refetch`, UI показывает «link only»; специального статуса authwall нет |
| AUTHWALL-1.4 | Захват авторизованного контента и полная индикация | не сделано | осознанно после 1.0 |
| EXTRACT-1.1 | Обследование пути извлечения и корпуса | частично сделано | live probe 2026-12-12 записан: legacy-корпус, текущее stage-A чище, но доменный boilerplate внутри контента остаётся |
| EXTRACT-1.2 | Корпусно-статистическое вычитание шаблона домена | не сделано | deterministic normalization/stage-A noise rules существуют, но corpus-statistical domain-template вычитания в коде не найдено |
| EXTRACT-1.3 | Регрессии «шаблон удаляется, содержимое нет» | не сделано | отдельных тестов доменного вычитания нет |
| REFETCH-1.1 | Одиночный refetch-путь как основа | есть+тест | `POST /notes/:id/refetch/preview|refetch|restore`, `notehandler/refetch_test.go` покрывает preview/apply/restore/error paths |
| REFETCH-1.2 | Инвентарь legacy-кандидатов и защита ручных правок | не сделано | массового инвентаря и списка пропусков нет |
| REFETCH-1.3 | Пакетный драйвер с dry-run/preview/confirm | не сделано | отдельного bulk refetch driver/script в коде не найдено |
| REFETCH-1.4 | Операция на Personal и пересчёт производных | не сделано | operational run не выполнялся; задача активна в 1.0 |

### API-1 — контракт OpenAPI и handover

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| API-1.1 | OpenAPI 3.0.3; union заменены nullable | есть, проверяется конфигурацией | `backend/openAPI.yaml:3`; ревью — 0 union, 8 nullable |
| API-1.2 | Swagger UI отрисовывает операции без ошибки | есть+тест/живое свидетельство | ревью API-1: `ops:72 errors:0`, снимок `docs/assets/api-1/swagger-render.png` |
| API-1.3 | `GET /graph/analytics`, `PUT /links/{id}` задокументированы | есть+тест | `TestRouterMatchesOpenAPISpec` (`backend/cmd/server/router_contract_test.go:58`) |
| API-1.4 | Контрактный тест ловит расхождения в обе стороны и называет маршрут | есть+тест | тот же тест; ревью проверило router-only/spec-only мутации |
| API-1.5 | Полная комплектация роутера и нижняя граница числа маршрутов | есть+тест | `router_contract_test.go:53,:73` |
| API-1.6 | `backend/docs`, blind import и Docker COPY удалены | есть, проверяется конфигурацией | ревью API-1 §5; каталога нет |
| API-1.7 | `docs/api/API_EN.md` есть и проиндексирован | есть, проверяется конфигурацией | `docs/api/API_EN.md`; ссылки в `docs/README.md` и корневом README |

### BATCH-1/BATCH-DDD-1/NOTE-TYPE-TAXONOMY/BATCH-TEST-1

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| BATCH-1.1 | `POST /notes/batch/create` до 50 заметок, best-effort | есть+тест | маршрут `backend/cmd/server/router.go:180`; `TestCreateBatchNotes` (`note_handler_test.go:819`) |
| BATCH-1.2 | title/content/type валидируются; пустой массив — 400 | есть+тест | `note_handler.go:213-221`; validation-тесты в `note_handler_test.go` |
| BATCH-1.3 | Постобработка созданной batch-заметки совпадает с одиночной | есть+тест | `postprocessCreatedNote` в `note_handler.go`; mock-ожидания `handler_unit_test.go` |
| BATCH-1.4 | `POST /notes/batch/delete` проверяет UUID и владение | есть+тест | мутация снятия `IsOwnedBy` красная: `TestDeleteBatchNotes_ForeignNote` |
| BATCH-1.5 | Старый `POST /notes/batch` удалён | есть, проверяется конфигурацией | маршрута нет; фронт использует `/batch/delete` |
| BATCH-1.6 | `POST /import/batch` создаёт notes затем links; клиентские id разрешены внутри пачки | есть+тест | `TestImportBatch_NotesOnly` (`note_handler_import_test.go:291`), `TestImportBatch_NotesAndLinks` `:316` |
| BATCH-1.7 | Связь на несуществующую заметку не создаётся | есть+тест | проверка `FindByID` в import-links ветке `note_handler.go`; adversarial-дефект закрыт |
| BATCH-1.8 | `source_url` сохраняется в metadata | есть+тест | `TestImportBatch_PreservesSourceURL` |
| BATCH-1.9 | `metadata.type` проходит доменную валидацию | есть+тест | мутация `NewType` роняет три handler-теста (BATCH-1-review) |
| BATCH-1.10 | Контракт ссылок для Java без UUID | не сделано | BATCH-DESIGN-1 после 1.0, решение 100 |
| BATCH-1.11 | Отдельные лимиты/авторизация import batch | не сделано | тоже BATCH-DESIGN-1 |
| BATCH-R.1 | import batch не должен подтверждать существование чужого id | есть, без теста — открытый риск | `note_handler.go:718` всё ещё отвечает `note with this id already exists` по `FindByID` без owner-scope |
| BATCH-R.2 | batch-delete ограничен `max=50` | не сделано | `deleteBatchRequest.IDs` (`note_handler.go:210`) без `max` |
| DDD-1.1 | `NoteType` value object и валидация | есть+тест | `backend/internal/domain/note/type.go:42`; `TestNewType` (`type_test.go:11`) |
| DDD-1.2 | Interface layer делегирует домену | есть+тест | `IsValidCelestialBodyType` делегирует `note.NewType`; мутации домена красные |
| TYPE-1.1 | UI-порядок 11 типов, `moon` включён, дефолт `star` | есть+тест | `CelestialBody.UI_TYPES` (`celestial-body.ts:543`); `celestial-body.test.ts:40` |
| TYPE-1.2 | OpenAPI синхронизирован | есть, проверяется конфигурацией | enum-списки в `backend/openAPI.yaml`; reflect/OpenAPI guard не сделан — хвост синхронизации |
| NOTE-TYPES-1.1 | Развести тип и стадию (`dust/debris` и др.) | не сделано | осознанно после 1.0, решение 100 |
| BATCH-T.1 | Двухфазная adversarial-модель и «практическое исчерпание» | есть, проверяется конфигурацией | `.windsurfrules`, BATCH-TEST-1, решение 100; кода не требует |

### IMP-1/IMP-3/IMP-4/IMP-5/IMP-6/IMP-7/IMP-8

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| IMP-1.1 | `/import/bookmarks` использует только `UI_TYPES` | есть+тест | `+page.svelte:409`; `import-bookmarks.spec.ts:39,69` |
| IMP-1.2 | Все 11 UI-типов и i18n доступны | есть+тест | тот же spec; живое дерево доступности в IMP-1-review |
| IMP-1.3 | Прямой API импорта отклоняет `technical`/anomaly | не сделано | воспроизведено curl в IMP-1-review; отложено решением 96 |
| IMP-1.4 | Одиночный `/import` не получает селектор без запроса | есть, проверяется конфигурацией | IMP-1-review, «принято без замечаний» |
| IMP-3.1 | В импорте у каждого типа есть подсказка description/example | есть+тест | `TypeSelector.spec.ts:20`; доработка `5adf09f` принята |
| IMP-3.2 | Ghost-форма вмещает/прокручивает все типы при 720 px | есть+тест | `frontend/tests/ghost-form-types.spec.ts:13` — debris кликабелен |
| IMP-3.3 | В ghost-форме emoji и описание у типов | есть+тест | `TypeSelector.spec.ts:20`; review доработки |
| IMP-4.1 | Все пути создания ставят `RefreshRecommendations` | не сделано | `application/import/service.go` не вызывает `EnqueueRefreshRecommendations`; подтверждённый дефект F-3 |
| IMP-4.2 | Batch endpoint для Java | сделано иначе | generic `POST /notes/batch/create` и `POST /import/batch`; Java-specific endpoint удалён решением владельца |
| IMP-4.3 | Java может проверить постановку рекомендаций | не сделано | открытый Java-контракт, BATCH-DESIGN-1/SMART-CREATE-1 |
| IMP-4.4 | Регрессия рекомендаций после массового импорта | не сделано | теста на `RefreshRecommendations` в import нет |
| IMP-4.5 | GammaLinkGenerator и normalized score | есть+тест | `TestGammaLinkGenerator_RespectsMaxOutDegree`; score [0,1] подтверждён REG-1 |
| IMP-5.1 | Склеенные URL делятся и дедуплицируются | есть+тест | `extractURLs` (`extract-urls.ts:106`); `extract-urls.test.ts:5`; мутация красная |
| IMP-5.2 | windows-1251 и рунная обрезка UTF-8 | есть+тест | `textutil/utf8.go:7`; `utf8_test.go:11`; `import_fetcher_test.go:121` |
| IMP-5.3 | HTML-файл закладок разбирается и чанкуется по 50 | есть+тест | `extractURLsFromHTML` (`extract-urls.ts:125`); живой контракт 50/51 в IMP-5-review |
| IMP-5.4 | `BuildContent`/bookmarklet используют общий безопасный путь | есть+тест | `service_test.go`, `utf8_test.go` |
| IMP-6.1 | JSON body ≥10 КБ восстанавливается после logging middleware | есть+тест | `TestLoggingMiddlewareRestoresLargeRequestBody` (`logging_test.go:83`) |
| IMP-6.2 | Безсхемный URL даёт per-item error, не 400 всей пачки | есть+тест | `TestImportBookmarksPreview_SchemelessURL` (`note_handler_import_test.go:183`); мутация красная |
| IMP-6.3 | Preview фетчит параллельно, frontend timeout 120с | есть+тест/конфигурация | `previewConcurrency=10`; живой прогон файла владельца 200/200/200 |
| IMP-7.1 | Error-строка может быть импортирована title-only по opt-in | есть+тест | `isImportable` (`import-preview-items.ts:8`); 7 тестов `import-preview-items.test.ts` |
| IMP-7.2 | Дубликаты/обычные ошибки не становятся importable случайно | есть+тест | те же тесты предиката |
| IMP-8.1 | Поле «что это», подсветка stub, автоподсказка | не сделано | статус бэклог; сознательная отсрочка владельца |

### NOTE-DELETE-1/NOTE-HEALTH-1/NOTE-QUALITY-1/NOTES-LIMIT-1

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| DEL-1.1 | Одиночное/пакетное удаление мягкое, связи помечаются | есть+тест | `note_repo.go:166-168`; `TestNoteSoftDelete_DeleteKeepsRowAndMarksLinks` (`note_soft_delete_integration_test.go:56`) |
| DEL-1.2 | Удалённые невидимы во всех путях чтения | есть+тест | search/link reads `:155,:179`; `TestEmbeddingRepository_FindSimilarNotesBatch_SkipsDeleted` (`embedding_repo_test.go:265`); graph/keywords mutations — ревью №27 |
| DEL-1.3 | Restore возвращает заметку и связанные с ней связи; standalone link не воскресает | есть+тест | `RestoreBringsNoteAndLinksBack` `:88`, `StandaloneDeletedLinkStaysDead` `:111`; `TestRestoreRouteSeesTrashedNote` (`router_test.go:244`) |
| DEL-1.4 | Через 89 дней строка есть, через 91 очищается | есть+тест | `TestNoteSoftDelete_PurgeHorizon` (`note_soft_delete_integration_test.go:225`) |
| DEL-1.5 | Живой UX удалить→восстановить→список/граф | есть+тест/живое свидетельство | браузер 7/7 и `MANUAL_TEST_FEEDBACK` в ревью 2026-09-29 |
| DEL-1.6 | ADR 004 и ARCHITECTURE_SUMMARY обновлены | есть, проверяется конфигурацией | отмечено выполненным в ревью |
| HEALTH-0.1 | Декоративный HEALTH скрыт до настоящей метрики | есть+тест | `CockpitHUD.spec.ts:54`; мутация красная в ревью №12 |
| HEALTH-0.2 | «Качество» → «Обработка», только при проблеме и с причиной | есть+тест | `CockpitNoteDetails.quality.spec.ts:97`; мутация красная |
| HEALTH-1/2 | Пользовательская оценка, раздельное API, библиотека/кластер | не сделано | этапы 1–2 зависят от NOTE-QUALITY-1 и стоят после 1.0 |
| QUAL-1.1 | Сигналы качества считаются на фикстурах и корпусе | есть+тест | `application/quality`; `signals_test.go`, `TestCorpusSignals` — ревью доработки |
| QUAL-1.2 | Отсечки `stub/truncated/empty/mojibake` | есть+тест | `Evaluate` (`quality/gates.go:42`); `TestEvaluate_Gates` (`gates_test.go:17`); мутации красные |
| QUAL-1.3 | Этап 1 не меняет content, не ходит в сеть, не блокирует создание | есть+тест | `TestAssess_NeverFetchesSourceURL`, `TestWorker_HandleAssessQuality_NeverTouchesNoteWrites` |
| QUAL-1.4 | Правило остановки и кап 3 автооценки | есть+тест | `TestAssess_StopRule_UnchangedSignals`, `TestAssess_AttemptCapAndManualReview`; мутации красные |
| QUAL-1.5 | Выключатель `nlp.quality.enabled=false` | есть+тест | `TestAsynqClient_QualityGatedByFlag` (`asynq_client_quality_test.go:21`), `quality_test.go:174`, install tests в `cmd/server/quality_install_test.go` |
| QUAL-1.6 | API/индикатор качества и OpenAPI | есть+тест | `notehandler/quality.go`, `quality_test.go`; router contract |
| QUAL-1.7 | Перезабор: превью, подтверждение, откат байт в байт | есть+тест | `TestRefetchRestore_ByteExact` (`refetch_test.go:148`) |
| QUAL-1.8 | Живой стенд пишет artifacts/log и показывает UI | есть+тест/живое свидетельство | ревью 2026-09-27: 100/100 artifacts, 126 log rows, снимок панели |
| QUAL-TAIL | Старое правило обрезки ошибается в обе стороны | не сделано | NOTE-QUALITY-1-TAIL в бэклоге; review даёт числа 33/40 пропусков и ложные срабатывания |
| QUAL-1B | Выход из `enrich`, сырая заметка, первая версия, одна загрузка | не сделано | этап 1б после 1.0 |
| LIMIT-1.1 | Список читает все страницы до `total` | есть+тест | цикл `notes.ts:50`; `notes.test.ts:50`; мутация «одна страница» красная |
| LIMIT-1.2 | Цикл останавливается на пустой странице | есть+тест | `stop when a page comes back empty` |
| LIMIT-1.3 | Граф без фильтров не теряет узлы вне списка | есть+тест | `filter-state.ts:90`; `filter-state.test.ts:85`; живьём 400/400 |

### COMET-1/PROMISES-1/URL-HEADING-1/SMART-CREATE-1

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| COMET-1.1 | Поля `due_at/remind_before_seconds/done_at` в БД и API | есть+тест | миграция 038; `Note.SetCometFields` (`entity.go:207`); `TestCreateNote_CometFields` (`handler_unit_test.go:1295`) |
| COMET-1.2 | Комета без даты создаётся и не получает напоминания | есть+тест | `TestCreateNote_CometWithoutReminderNoEnqueue` |
| COMET-1.3 | Напоминание на `due_at - remind_before`; перенос/done/delete корректны | есть+тест | `TestCreateNote_CometEnqueuesReminder` (`handler_unit_test.go:1346`); мутации ревью №43 красные |
| COMET-1.4 | In-app уведомление и письмо через console sender; stale не доставляется | есть+тест | сервисные тесты `application/comet`; живой прогон 2026-12-06 |
| COMET-1.5 | API/UI списка уведомлений | есть+тест | `GET /api/v1/notifications`; frontend unit и живые свидетельства №43 |
| COMET-1.6 | `.ics` с VEVENT/VALARM и UTC | есть+тест | `comet/ics.go:13`; `ics_test.go:14`; `TestCalendarICS_DatedComet` (`handler_unit_test.go:1509`) |
| COMET-1.7 | «Ближайшие дела»: порядок и группы | есть+тест | `TestComets_GroupsOverdueUpcomingUndated`; `CockpitLeftPanel.comets.spec.ts` |
| COMET-1.8 | Метафора 2D: urgency, хвост, settled/archive | есть+тест | `shared/utils/comet.ts`; `comet.test.ts:52,61`; мутации classic/light красные |
| COMET-1.9 | Живой e2e напоминания и `.ics` | есть+тест/живое свидетельство | `frontend/tests/comet-1.spec.ts`; ревью №43 приняло живой прогон |
| COMET-1.10 | Цепочки дел dependency | не сделано | явно вне 1.0 в постановке |
| PROM-1.1 | Каталог обещаний P-01…P-11 | есть, проверяется конфигурацией | `docs/product/USER_PROMISES.md:13` |
| PROM-1.2 | У каждого обещания живой `@promise` тест | есть+тест | `frontend/tests/promises.spec.ts:72`; `check-promises` 11/11 зелёный на текущем HEAD |
| PROM-1.3 | Сторож видит отсутствие теста и skip/fixme | есть+тест | `scripts/testing/check-promises.mjs`; ревью №44 — фикстуры 4/4 |
| PROM-1.4 | `@promise` идёт в CI на PR | есть, проверяется конфигурацией | ревью №44 подтвердило PR-job |
| PROM-1.5 | RELEASE-TEST-1 ссылается на каталог | есть, проверяется конфигурацией | ревью №13/44 |
| URL-A.1 | Золотой набор ≥15/19 названий и оглавлений | есть+тест | `TestGoldenURLHeading` (`page_extract_test.go:61`); 18/18 оцениваемых в ревью |
| URL-A.2 | Контейнер, шум, outline→Markdown, бюджет 20k | есть+тест | `page_extract.go`; мутации suffix/noise/header/code fence/budget красные |
| URL-A.3 | Превью отдаёт `title_candidates/outline/noise_dropped/title_source`; OpenAPI/frontend обновлены | есть+тест | `application/import/fetcher.go:27-31`; `openAPI.yaml:1323,1332`; живой POST preview в ревью |
| URL-A.4 | `related_links` ≤20 и только http(s) | есть+тест | `maxRelatedLinks=20` (`page_extract.go:61`); `page_extract_test.go:240`; мутация красная |
| URL-A.5 | Кириллица windows-1251/utf-8 без кракозябр через рабочий загрузчик | есть+тест | `TestImportFetcher_Extract_CharsetConversion` (`import_fetcher_test.go:121`) |
| URL-A.6 | Adversarial phase и документация | есть, проверяется конфигурацией | раздел в постановке; `API_EN.md`, `MASS_IMPORT_TEST_PLAN.md`, `CHANGELOG.md` |
| URL-A.7 | `metadata.import_truncated` пишется | есть+тест | `TestProcessImportTask_ExtractionMetadata` (`service_test.go:492`) |
| URL-B.1 | `/rank_titles`, модельный выбор, калибровка λ/τ | не сделано | endpoint в `nlp-service` отсутствует; в OpenAPI/коде есть только stage-A `title_source="rule"` и кандидаты из правил |
| SMART-1.1 | Кнопка, listener, задача по ТЗ, статус, frontend | не сделано | реализация отклонена и revert `e1104af`; решение 115 — после Java-сервиса |
| SMART-1.2 | Контракт строго по ТЗ §3 | не сделано | ревью: тест не ловил отход (`intra_chunk_cohesion/overlap`) |
| SMART-1.3 | Отправка multipart из SvelteKit не даёт 403 | не сделано | блокер ревью — CSRF без `ORIGIN`; при возврате учесть |

### Сводка, доказательства и список владельцу

**Текущие прогоны аудита 2026-12-06.** Backend: `go test ./cmd/server ./internal/interfaces/api/notehandler ./internal/application/import ./internal/application/comet ./internal/application/quality ./internal/infrastructure/web ./internal/shared/textutil ./internal/interfaces/api/middleware ./internal/infrastructure/queue/... ./internal/domain/note` — зелёный. Frontend: 13 выбранных spec/test files — 145/145 зелёных. Сторожа: `check-promises` 11/11, `check-spec-audit-1-register` 260/260, `check-board-limits` зелёные. Это не полный регрессионный цикл, а воспроизводимая выборка для строк этапа B.

**Мутационная выборка для ревьюера (десять `есть+тест`).** В разборах уже записаны красные мутации: `UI_TYPES` в import spec; возврат hardcoded списка; `TruncateToMaxBytes`; расклейка URL; большой body middleware; возврат `url` validator; цикл одной страницы notes; граф по списку; restore route; `FindSimilarNotesBatch` deleted filter. Рецензент может выбрать эти строки и перепроверить по названным тестам.

**Открытые решения/риски этапа B:**

1. **IMP-4.1/F-3:** массовый импорт не ставит `RefreshRecommendations`. Предложение владельцу: включить в 1.0 как маленький defect-fix.
2. **BATCH-R.1:** import batch подтверждает существование чужого id сообщением `note with this id already exists`.
3. **BATCH-R.2:** batch delete не имеет `max=50`.
4. **IMP-1.3:** прямой API импорта принимает `technical` и anomaly-типы; осознанно после 1.0 (решение 96).
5. **QUAL-TAIL:** правило обрезки ошибается в обе стороны; уже отдельной строкой NOTE-QUALITY-1-TAIL.
6. **SMART-CREATE-1:** реализация не принята, откачена и отложена до Java (решение 115); блокеры 403/контракт §3 сохранить.
7. **URL-B:** `/rank_titles` и калибровка не сделаны, зависят от MODEL-1.
8. **NOTE-TYPES-1:** тип и стадия не разведены; осознанно после 1.0 (решение 100).
9. **NOTE-HEALTH 1–2 и NOTE-QUALITY 1б:** осознанно отложены за зависимостями/после 1.0.

Потерянных реализаций на этапе B не найдено: принятые области присутствуют в коде и названных тестах, а несделанные области имеют явное решение/бэклог. SMART-CREATE-1 — не потеря, а зафиксированный revert после отклонения.

## Этап C. NLP, связи, рекомендации

| Файл | Статус разбора |
|---|---|
| CHUNK-1-measurement-findings.md | разобран в группе CHUNK-1: эмпирический вход v1, не самостоятельная постановка |
| CHUNK-1-review-findings.md | разобран в группе CHUNK-1; хвост CHUNK-1-TAIL после 1.0 |
| CHUNK-1-structure-aware-chunker.md | разобран в группе CHUNK-1: есть с оговорками; умолчание изменено MODEL-2 |
| CHUNK-PERF-1-long-paragraph.md | разобран в группе CHUNK-PERF-1; perf-сторож нестабилен на текущей машине |
| CHUNK-PERF-1-review-findings.md | разобран в группе CHUNK-PERF-1; CHUNK-PACK-1 после 1.0 |
| JAVA-HANDOVER-1-chunking-and-text-know-how.md | разобран: не сделано, осознанно после 1.0 (решение 100) |
| LINK-NEXT-1-automatic-and-own-link-types.md | разобран: не сделано, рамка следующей версии после 1.0 |
| LINK-PAIR-1-bidirectional-gamma-links.md | разобран в группе LINK-PAIR-1: есть+тест, ревью №60 принято |
| LINK-PAIR-1-review-findings.md | разобран как доказательный пакет ревью №60 |
| LINK-TYPES-1-link-types-and-visuals.md | разобран в группе LINK-TYPES-1: основная часть есть+тест, рекомендации вынесены решением 83 |
| LINK-TYPES-1-review-findings.md | разобран как доказательный пакет LINK-TYPES-1 |
| LINKS-1-findings.md | разобран как эмпирический/операционный пакет LINKS-1 |
| LINKS-1-review-findings.md | разобран как доказательный пакет LINKS-1 |
| LINKS-1-wire-gamma-links.md | разобран в группе LINKS-1: есть+тест |
| LINKS-2-manual-link-over-gamma.md | разобран в группе LINKS-2: есть+тест |
| LINKS-2-review-findings.md | разобран как доказательный пакет LINKS-2/LINK-HIT/PANEL-LINKS |
| LINKS-3-batch-similarity-order.md | разобран в группе LINKS-3: есть+тест |
| LINKS-3-review-findings.md | разобран как доказательный пакет LINKS-3 |
| ORIGIN-1-born-from-relation.md | разобран: не сделано, осознанно после 1.0 (решение 94) |
| MATCH-1-interest-matching.md | разобран: не сделано, осознанно после 1.0 (решение 100) |
| MODEL-1-embedding-model-measurement.md | разобран в группе MODEL-1: замер выполнен; сырой корпус осознанно удалён решением 56 |
| MODEL-1-findings-raw.md | разобран как вход MODEL-1; не требование к коду |
| MODEL-1-review-findings.md | разобран как итоговый отчёт замера MODEL-1 |
| MODEL-1B-findings.md | разобран в группе MODEL-1B: дефолт признан годным, но с пустым хвостом корпуса |
| MODEL-1B-measurement-gaps.md | разобран в группе MODEL-1B: честный вход и ограничения замера |
| MODEL-1B-public-findings.md | разобран в группе MODEL-1B: публичный корпус проверен на приватность |
| MODEL-1B-review-findings.md | разобран в группе MODEL-1B: ревью принято, хвосты закрыты |
| MODEL-1B-separation-findings.md | разобран в группе MODEL-1B: дефолт не разделяет умышленно разные темы |
| MODEL-1B-separation-public.md | разобран в группе MODEL-1B: публичная копия вывода о разделении |
| MODEL-2-e5-base-migration.md | разобран в группе MODEL-2: миграция выполнена, калибровка/разметка ещё не закрыты |
| MODEL-2-final-findings.md | разобран в группе MODEL-2: операция Personal и вторая разметка зафиксированы, найдены открытые дефекты |
| MODEL-2-REGEN-1-canonical-regeneration.md | не разобран — новая постановка 2026-12-31, бэклог 1.0 |
| MODEL-3-model-choice-on-larger-corpus.md | разобран: не сделано, осознанно после 1.0 |
| NLP-2-review-findings.md | разобран в группе NLP-2: ревью принято, мутации красные |
| NLP-2-yake-replace-keybert-lemmatization.md | разобран в группе NLP-2: есть+тест |
| NLP-3-nlp-service-structure-review.md | разобран: разбор устройства не завершён отдельным вердиктом; строка остаётся в работе/бэклоге 1.0 |
| NLP-4-normalization-measurement.md | разобран в группе NLP-4: измерение и выбор порога выполнены |
| NLP-4-note-logical-form-normalization.md | разобран в группе NLP-4: есть+тест, pipeline включён |
| NLP-4-review-findings.md | разобран в группе NLP-4: ревью принято, живой стенд подтверждён |
| P11-1-clustering-design-notes.md | разобран как журнал проектирования: не постановка кода, вход P11-2/3/4 на месте |
| P11-2-live-verification.md | разобран в группе P11-2: живой замер модели зафиксирован |
| P11-2-multilingual-embeddings.md | разобран в группе P11-2: принято после второго раунда, интеграционный прогон graph-service подключён |
| P11-2-review-findings.md | разобран в группе P11-2: блокер первого раунда закрыт, хвостов нет |
| P11-3-keyword-normalization.md | разобран в группе P11-3: принято ревью №10, одна недостижимая ветка — мелочь |
| P11-4-graph-clustering.md | разобран: не сделано; активная задача 1.0, кластеров в коде нет |
| RECO-1-recommendation-formula.md | разобран: формула не сделана, осознанно после 1.0 |
| RECO-1-review-findings.md | разобран: разведка без вердикта; расхождение 81/92 принято до RECO-1 |
| W-1-eval-findings.md | разобран в группе W-1: eval-харнес и baseline выполнены |
| W-1-link-weight-formula-validation.md | разобран в группе W-1: частично сделано; финальные веса после 1.0 |

Разбор начат Devin 2026-12-13 на HEAD `973512c`; первая закрытая группа — CHUNK/JAVA-HANDOVER.
Прогоны этого разбора: `pytest tests/test_api.py::TestEmbedChunkingFlag
tests/test_api.py::TestDocVectorFlag tests/test_nlp_utils.py -q` — **52 passed** за 102,4 с;
`pytest tests/test_chunking.py -q` — **31 passed / 4 failed**, все четыре красных являются
временными лимитами `TestLongParagraphScaling`; отдельный запуск того же класса — **4 passed**
за 4,65 с. Код продукта не менялся.

### CHUNK-1 / CHUNK-PERF-1 — структурный чанкер и его масштабирование

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| CHUNK-1.1 | Чистый модуль `app/core/chunking.py`: `chunk(text, params) -> list[Chunk]`, без FastAPI/модели/I/O | есть+тест | `nlp-service/app/core/chunking.py:115-139`; 31 неперформанс-тест `test_chunking.py` зелёный в обоих полных прогонах файла |
| CHUNK-1.2 | Инвариант окна, включая резерв служебных токенов | есть+тест | `_chunk_max_tokens` `nlp-service/app/nlp_utils.py:259-269`, использование `:286`, `main.py:145`; `test_window_invariant_for_long_runs_code_and_table` `test_chunking.py:57`, `test_chunk_inputs_fit_window_including_special_tokens` `test_nlp_utils.py:276`; второй прогон в группе 52/52 |
| CHUNK-1.3 | Ложные границы `т.е.`, `др.`, числа, инициалы, URL не рвут предложение | есть+тест | правила/индекс `chunking.py:384-520`; параметризованный `test_false_sentence_boundaries_do_not_split` `test_chunking.py:87` и `test_token_rule_suppresses_the_boundary` `:97-119` зелёные |
| CHUNK-1.4 | Непробельный текст не теряется и не дублируется, `char_span` точен | есть+тест | `test_random_texts_preserve_non_whitespace_and_spans` и `test_nonmonotonic_counter_keeps_window_and_text_invariants` `test_chunking.py:124,:303`; зелёные |
| CHUNK-1.5 | `heading_path` на вложенных, соседних и выходящих наверх заголовках | есть+тест | разбор заголовков `chunking.py:247-310`; `test_nested_heading_path`/`test_sibling_and_level_up_heading_paths` `test_chunking.py:145-167` зелёные |
| CHUNK-1.6 | Заглушка `## [title](url)` даёт ноль чанков и `no_content`; заголовок инъецируется только во вход модели | есть+тест | stub-выход `chunking.py:124-125`, инъекция `:142-148`; API `main.py:95-112`; `test_embed_on_stub_note_is_no_content` `test_api.py:434`, `test_embed_on_chunks_and_injects_title` `:412` — в прогоне 52/52 |
| CHUNK-1.7 | Агрегация — среднее с L2-нормировкой, не первый чанк | есть+тест | `aggregate` `chunking.py:151-160`; `test_mean_with_l2_normalization` `test_chunking.py:325` зелёный |
| CHUNK-1.8 | Выключатель `off` сохраняет legacy, `on` идёт через чанки и `_doc_vector` | есть+тест | `compute_chunked_embedding`/`_doc_vector` `nlp_utils.py:271-315`; `test_embed_off_combines_title_and_text` `test_api.py:392`, `test_doc_vector_off_uses_legacy_word_chunks` `:484`, `test_doc_vector_on_uses_structural_chunks` `:468` — в прогоне 52/52 |
| CHUNK-1.9 | Умолчание `EMBED_CHUNKING=off` | сделано иначе | В v1 было `off`; текущие compose и `.env.example` ставят `1` (`.env.example:222`, `docker-compose.yml:67`, `docker-compose.test.yml:68`, `docker-compose.personal.yml:59`, `docker-compose.deploy.yml:77`). Это осознанная смена MODEL-2, задокументирована в `CONFIGURATION_EN.md:643` и `ARCHITECTURE_SUMMARY.md:256` |
| CHUNK-1.10 | Документация чанкера и выключателя | есть, проверяется конфигурацией | `docs/architecture/ARCHITECTURE_SUMMARY.md:256-269`, `docs/operations/CONFIGURATION_EN.md:643` |
| CHUNK-1.11 | Хвост ревью: мутации мест вызова `compute_chunked_embedding` и `/normalize` должны краснеть через рабочий путь | не сделано | Вынесено в `CHUNK-1-TAIL` после 1.0; текущий тест `_chunk_max_tokens` проверяет функцию бюджета, но не возвращает сырой window в местах вызова. Не потеряно — строка бэклога есть |
| CHUNK-PERF-1.1 | Нет состояния между точками; факты абзаца читаются из индекса | есть+тест | `_ParagraphIndex` `chunking.py:393-452`, `_is_false_boundary_at` `:473-520`; тесты token-rule в `test_chunking.py:97-119` зелёные |
| CHUNK-PERF-1.2 | Поиск символьной резки с удвоением окна и инвариантами при немонотонном счётчике | есть+тест | `_char_spans` `chunking.py:699-740`; `test_nonmonotonic_counter_keeps_window_and_text_invariants` `test_chunking.py:303` зелёный |
| CHUNK-PERF-1.3 | Проза/www по 400 КБ < 1 с, `1.`/`a.` по 400 КБ < 1,5 с | есть, без теста | Реализация присутствует; изолированный `pytest ...TestLongParagraphScaling::test_long_paragraph_is_chunked_quickly` — 4/4 за 4,65 с. Но полный `test_chunking.py` дважды красный именно на лимитах: сначала 2/4, затем 4/4; значит текущий сторож на этой машине нестабилен и не держит требование воспроизводимо. Нужна отдельная правка теста/замера, не в SPEC-AUDIT |
| CHUNK-PERF-1.4 | Правила таблицы закрыты в CI, не только ручной `equivalence.py` | есть+тест | Мелочь ревью закрыта текущими пинами `test_token_rule_suppresses_the_boundary` и `test_doubled_separator_is_a_real_boundary` `test_chunking.py:97-123`; зелёные |
| CHUNK-PERF-1.5 | Находка `_force_split` может выдать чанк длиннее окна при счётчике пробелов | не сделано | Осознанно вынесена в `CHUNK-PACK-1` после 1.0; в реализации отдельной проверки слитого спана нет, строка бэклога есть |

**Мутации для выборки ревью этапа C по этой группе:** снять резерв служебных токенов в
`_chunk_max_tokens`; вернуть `heading_path[:level]`; выключить title-injection в
`embedding_inputs`; заменить mean на первый вектор в `aggregate`; убрать удвоение окна в
`_char_spans`; удалить одну строку `_TOKEN_RULES`. Первые четыре мутации уже были красными в
разборе CHUNK-1, пятая/шестая соответствуют текущим тестам CHUNK-PERF-1.

### JAVA-HANDOVER-1 — передача чанкинга Java-сервису

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| JAVA-HANDOVER-1.1 | Единый пакет правил для Java-разработчика со ссылками на источник | не сделано | Пакета нет; задача осознанно после 1.0 вместе с Java-сервисом (решение 100), строка бэклога есть |
| JAVA-HANDOVER-1.2 | Примеры «вход → выход» из тестов | не сделано | То же решение; источники существуют (`test_chunking.py`), но пакет не собран |
| JAVA-HANDOVER-1.3 | Строки-атаки и замеры медленных шаблонов | не сделано | Замеры есть в CHUNK-PERF-1 как вход, передача Java не собрана |
| JAVA-HANDOVER-1.4 | Расхождения с ТЗ перечислены владельцу, ссылка добавлена в ТЗ | не сделано | Задача не начата по решению о сроках; это отсрочка, не потеря |

`CHUNK-1-measurement-findings.md` не содержит отдельных критериев приёмки: это эмпирический вход,
по которому выбраны mean-агрегация, title-injection и обработка stub-заметок. Его выводы учтены в
CHUNK-1.1–CHUNK-1.8; оговорка о сроке годности замеров после изменения корпуса остаётся действующей.

### LINKS-1 / LINKS-2 / LINKS-3 / LINK-PAIR-1 / LINK-TYPES-1 — автосвязи и типы

Текущие прогоны разбора: `go test ./internal/application/recommendation ./internal/domain/link
./internal/infrastructure/queue ./internal/config -count=1` — четыре backend-пакета зелёные;
`go test -tags=integration ./internal/infrastructure/queue -run
'TestWorker_ComputeEmbeddingCreatesGammaLinks|TestWorker_GammaLinkRemovedWithTarget' -count=1` — зелёный за 15,2 с;
`npm run test:unit -- --run src/widgets/graph-canvas/GraphCanvas.auto-links.spec.ts
src/widgets/cosmic-cockpit/CockpitNoteDetails.test.ts src/widgets/graph-canvas/GraphCanvas.links-detailed.spec.ts`
— 3 файла, 27 тестов passed. Код продукта не менялся. Архивные живые прогоны и мутации используются вместе с этими текущими подтверждениями.

#### LINKS-1 — подключение автосвязей

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| LINKS-1.1 | `GAMMA_LINK_MIN_SCORE` по тройке конфигурации, умолчание 0.6; ниже порога связи нет | есть+тест | `gamma_link_generator.go:38-52,:262`; `TestGammaLinkGenerator_EnforcesMinScore`, `TestGammaLinkMinScore`; текущий go-прогон зелёный; `CONFIGURATION_EN.md:470` |
| LINKS-1.2 | Степень ≤2, идемпотентность, ручная связь блокирует gamma, самосвязи нет | есть+тест | `maxOutDegree=2` в worker/regenerate; выбор `gamma_link_generator.go:220-276`; тесты recommendation зелёные; архивные мутации в `LINKS-1-findings.md` |
| LINKS-1.3 | После успешного embedding worker создаёт связи, публикует `LinkCreated`, ставит refresh источнику и целям | есть+тест | `worker.go:242,:257-274`; `TestWorker_ComputeEmbeddingCreatesGammaLinks` и `TestWorker_GammaLinkRemovedWithTarget` сейчас зелёные |
| LINKS-1.4 | `gamma-links-regenerate` удаляет только gamma, имеет `--dry-run`, batch-пересоздание и refresh | есть+тест | `cmd/gamma-links-regenerate/main.go:61-146`; архивный живой прогон `197/200` и повторная идемпотентность; мутация фильтра `source_type` красная |
| LINKS-1.5 | `note_links_closure` обновляется; степень 2 замерена | есть+тест | дефект миграции closure исправлен миграцией 032; refresh на сиде 125/33 мс при ~200 связях (`LINKS-1-findings.md`); повышение степени не разрешено без нового замера |
| LINKS-1.6 | gamma визуально отличима | есть+тест | `GraphCanvas.auto-links.spec.ts` в текущих 27/27 |
| LINKS-1.7 | Автосвязи описаны в архитектуре и эксплуатации | есть | `ARCHITECTURE_SUMMARY.md:240-246`, `CONFIGURATION_EN.md:470` |

#### LINKS-2 — подтверждение и отказ поверх gamma

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| LINKS-2.1 | `POST /links` поверх gamma повышает строку: 200, одна строка, `source_type=user`, `metadata.gamma` сохраняется | есть+тест | `TestCreateLink_PromotesGammaLink` `link_handler_test.go:1161` и reverse/weight cases; архивная мутация «409 вместо повышения» красная |
| LINKS-2.2 | Отказ от gamma/promoted пишется в нормализованную `link_suppressions`; чисто ручное удаление отказом не является | есть+тест | suppression lookup `gamma_link_generator.go:175-190`; `link_handler_test.go:1329-1390`; мутации suppressions/одного направления красные |
| LINKS-2.3 | Отказ симметричен и действует в worker, regenerate и `PlanForNotes`/`--dry-run` | есть+тест | unordered `pairKey` в `selectGammaLinks`; счётчик discarded candidates в regenerate; интеграционный worker-путь зелёный |
| LINKS-2.4 | Создание ручной связи на отвергнутой паре снимает suppression | есть+тест | `link_handler_test.go:1408-1412`; мутация «не снимать отказ» красная |
| LINKS-2.5 | Ручная поверх ручной остаётся 409; удаление заметки каскадно уносит suppressions/связи | есть+тест | linkhandler/repository integration coverage; текущий `TestWorker_GammaLinkRemovedWithTarget` зелёный |
| LINKS-2.6 | UI даёт «Подтвердить»/«Не связаны», предупреждение и promoted-формулировку | есть+тест | `CockpitNoteDetails.test.ts` в текущих 27/27 |
| LINKS-2.7 | `gamma_origin` доходит backend → graph-service → frontend независимо от текущего `source_type` | есть+тест | `graph_handler_extra_test.go:190-192`; `GraphCanvas.events.spec.ts`; мутации всех звеньев красные в `LINKS-2-review-findings.md` |
| LINKS-2.8 | OpenAPI и документация трёх состояний | есть | 200/201 у `POST /links`, архитектурный и product docs обновлены в принятой работе |

#### LINKS-3 — batch выбирает ближайших

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| LINKS-3.1 | SQL batch выбирает top-N по близости окном `row_number`, tie-break детерминирован | есть+тест | `FindSimilarNotesBatch` на пути `GenerateForNotes`; принятый REG-2/oracle, мутация UUID-order красная (`LINKS-3-review-findings.md`) |
| LINKS-3.2 | Batch и одиночный путь выбирают одних соседей при противоположном порядке UUID/близости | есть+тест | oracle-эквивалентность зафиксирована в ревью; текущий пакет recommendation зелёный |
| LINKS-3.3 | Источник исключён, SQL-лимит применяется | есть+тест | мутации удаления `note_id <>` и `rn <=` красные по ревью |
| LINKS-3.4 | Живой пересчёт даёт ближайшие цели и честный счётчик rejections | есть+тест | живой стенд 2026-09-23 в `LINKS-3-review-findings.md`, вердикт «принято» |
| LINKS-3.5 | Рабочий код не использует старый `GetNeighborsBatch` обходным путём | есть | центральный путь `FindSimilarNotesBatch` → `GammaLinkGenerator` подтверждён текущим grep |

#### LINK-PAIR-1 — одно gamma-ребро на unordered-пару

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| LINK-PAIR-1.1 | Нет второй gamma/`related` строки при живой строке в любом направлении; batch резервирует уже выбранные пары | есть+тест | `incidentLinksByNote`/`suppressedPairs`/unordered `pairKey` `gamma_link_generator.go:153-190,:220-276`; `ReverseGammaBlocksCandidate`, `BatchCreatesOneEdgePerUnorderedPair`; мутация направленного сравнения красная |
| LINK-PAIR-1.2 | Каноническое направление новых gamma: меньший UUID — source | есть+тест | `NewGammaLink(pa,pb,...)` `gamma_link_generator.go:271`; живой dev SQL после регенерации: 0 bidirectional и 0 noncanonical |
| LINK-PAIR-1.3 | `DeleteAndSuppress` удаляет все живые gamma строки пары и публикует событие для каждой | есть+тест | `TestDeleteAndSuppress_RemovesReverseGammaRows`, `TestOutbox_DeleteAndSuppressRecordsEvent`; мутация «только id» красная |
| LINK-PAIR-1.4 | Ручные `user` связи не удаляются gamma-очисткой и переживают регенерацию | есть+тест | `KeepsManualReverseLink`, `DeleteBySourceType`; живой SQL: user links не изменились, gamma на manual pair = 0 |
| LINK-PAIR-1.5 | Миграция 040 детерминированно чистит legacy-дубли и идемпотентна | есть+тест | `TestMigration040IntegrationSuite`, `HeaviestReverseGammaSurvives`, `EqualWeightsUseSmallestStableID`; dev/Personal операции зафиксированы в постановке |
| LINK-PAIR-1.6 | Разметка MODEL-2 пересобрана на валидных парах | есть как операция | после backup Personal: live gamma 62, duplicates 0, noncanonical 0, embeddings/keywords не тронуты; review artifacts пересобраны |

#### LINK-TYPES-1 — типы и визуализация

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| LINK-TYPES-1.1 | Тип по умолчанию `related` в БД/API/форме | есть+тест | `NormalizeLinkTypeValue` `value_objects.go:18-21`; omitted type → `related` `link_handler_test.go:202-242`; `TestColumnDefaultIsRelated` |
| LINK-TYPES-1.2 | legacy `reference`/`custom` принимаются, но сохраняются как `related` | есть+тест | `TestNormalizeLinkTypeValue`; `TestCreateLink_LegacyTypesNormalized` `link_handler_integration_test.go:220-254` |
| LINK-TYPES-1.3 | Миграция 037 корректно сливает legacy-типы и не смешивает user/gamma/deleted/reverse ошибочно | есть+тест | серия `migration_037_integration_test.go` Merge/Revives/NonGeneric/Weight/Rejected/Reverse/E2; финальный хвост принят, мутации красные |
| LINK-TYPES-1.4 | gamma имеет отдельный стиль/цвет и яркость по силе; ручные — своими типами | есть+тест | `GraphCanvas.auto-links.spec.ts` и `GraphCanvas.links-detailed.spec.ts` в текущих 27/27 |
| LINK-TYPES-1.5 | `dependency` подсвечивает цепочку в 2D/3D с общим depth config | есть+тест | `computeDependencyChain` в `GraphCanvas.svelte:51` и `features/graph-3d/lib/engine.ts:11`; `dependency_highlight_depth` `shared/config/config.ts:40-41,152`; rendering/fade/interactions specs покрывают dependency |
| LINK-TYPES-1.6 | Цикл dependency красным/предупреждением, панель «Требует/Нужна для» | частично подтверждено | canvas/cockpit suite содержит покрытие, текущий выборочный прогон зелёный; отдельный e2e цикла в аудите не перепрогонялся. Потери нет: область принята ревью после мутаций |
| LINK-TYPES-1.7 | Рекомендации бледным пунктиром при наведении | сделано иначе/вынесено | решение 83 вывело это из приёмки LINK-TYPES-1 в GRAPH-LIGHT-1; невыполнением LINK-TYPES-1 не считается |
| LINK-TYPES-1.8 | Документация типов/конфигурации/графа | есть | `LINK_TYPES*.md`, `GRAPH3D.md`, `CONFIGURATION_EN/RU.md`; docs-links сторож зелёный |

#### Осознанно не сделанные постановки группы

| Файл | Вердикт | Доказательство |
|---|---|---|
| LINK-NEXT-1 | не сделано | рамка следующей версии после 1.0; активной реализации быть не должно |
| ORIGIN-1 | не сделано | решение 94/решение владельца 2026-09-29: после 1.0; `parent`/`child` в 1.0 работают как есть |
| MATCH-1 | не сделано | решение 100: после 1.0; файл — идея/вопросы до постановки |
| RECO-1 | не сделано | решение владельца 2026-09-29 и DOC-AUDIT-2: полная формула после 1.0; в 1.0 остаются нынешние подсказки. `RECO-1-review-findings.md` — разведка без вердикта, не потерянная реализация |

Мутации для выборочного ревью этой группы: направленное сравнение пары; удаление `metadata.gamma` при повышении; удаление unordered suppression lookup; UUID-order в `FindSimilarNotesBatch`; удаление canonical `NormalizePair`; наивный survivor в миграции 037. Все перечисленные линии держатся названными тестами и/или уже были красными в принятых review-пакетах.

### MODEL/NLP/P11/W — модели, ключевые слова, нормализация, кластеризация и веса

Текущие прогоны разбора: `pytest tests/test_measure_models_report.py -q` — **5 passed** за 49,15 с;
`pytest tests/test_nlp_utils.py tests/test_api.py::TestKeywordsEndpoint -q` — **52 passed** за 30,29 с;
`go test ./internal/application/recommendation ./internal/infrastructure/queue ./internal/interfaces/api/notehandler ./internal/application/import -count=1` —
четыре backend-пакета зелёные. Код продукта не менялся.

#### MODEL-1 / MODEL-1B — первичные замеры модели

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| MODEL-1.1 | Пять таблиц по пяти вариантам на реальном корпусе | сделано иначе | Замер выполнен и описан в `MODEL-1-review-findings.md`; таблицы 1–3 с приватными текстами удалены решением 56, публичный пересказ сохранён. Это осознанное усечение артефакта приватности, а не потеря реализации |
| MODEL-1.2 | Проверить фактические параметры модели | есть+тест | Таблица 0 отчёта; генератор отчёта охраняется `test_measure_models_report.py`, текущий прогон 5/5 |
| MODEL-1.3 | Скрипт воспроизводим | есть+тест | `nlp-service/scripts/measure_models.py`; тесты выполняются без скачивания реальной модели |
| MODEL-1.4 | Продуктивная модель не меняется без отдельного решения | есть, проверяется конфигурацией | Сейчас активна `paraphrase-multilingual-MiniLM-L12-v2` уже по P11-2/MODEL-2; compose и `.env.example` согласованы |
| MODEL-1.5 | Офлайн-старт текущей модели | есть | offline-first зафиксирован в `nlp_utils.py` и проверялся живым стендом P11-2/MODEL-2; контейнерный прогон в SPEC-AUDIT не повторялся |
| MODEL-1B.1 | Замер разрыва «похожее/непохожее» | есть | `MODEL-1B-findings.md` и `MODEL-1B-measurement-gaps.md`; вывод: дефолт годится для рекомендаций, но хвост пустых/коротких заметок ограничивает доверие |
| MODEL-1B.2 | Публичный корпус без приватных данных | есть+тест | `MODEL-1B-public-findings.md`; `check_corpus_privacy.py` и `fetch_public_corpus.py` присутствуют |
| MODEL-1B.3 | Проверка разделения умышленно разных тем | есть | `MODEL-1B-separation-findings.md`/`separation-public.md`; вывод стал входом MODEL-2 |
| MODEL-1B.4 | Ревью и хвосты | есть | `MODEL-1B-review-findings.md`: ревью принято, хвосты закрыты |

`MODEL-1-findings-raw.md` — рабочий вход отчёта, а не критерий кода. Приватные данные осознанно не восстанавливались.

#### MODEL-2 — миграция на мультиязычную модель и normalized input

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| MODEL-2.1 | Pipeline нормализации включён и влияет на embedding path | есть+тест | compose/env ставят `NLP_PIPELINE_ENABLED`/`EMBED_CHUNKING=1`; `TestWorker_EmbedTextForNote` проверяет выбор normalized/raw; backend-прогон зелёный |
| MODEL-2.2 | Однократный пересчёт embeddings/keywords/gamma после бэкапа | есть как операция | `MODEL-2-final-findings.md`: Personal backup 2026-12-12, затем пересчёт; LINK-PAIR-1 подтверждает последующую корректную gamma-разметку |
| MODEL-2.3 | Контрольный замер варианта D против A | есть+тест | `measure_model2.py`, `MODEL-2-final-findings.md`; генератор отчёта покрыт текущими 5/5 pytest |
| MODEL-2.4 | Разметка владельца и объяснение деградаций | частично сделано | Два прохода записаны, но не закрыты: остались 3 lost anime-pairs из-за degree-cap и скрытый дефект усечения candidate pool |
| MODEL-2.5 | Офлайн NLP с новой моделью | есть | P11-2/MODEL-2 живые прогоны фиксируют health с `HF_HUB_OFFLINE=1`; кэш/entrypoint параметризованы по модели |
| MODEL-2.6 | Пороги gamma и нормализации заново откалиброваны | не сделано | `GAMMA_LINK_MIN_SCORE` остаётся умолчанием 0.6; калибровка вынесена в `MODEL-2-CAL-1`, вводные готовы, работа не выполнена |

Открытые дефекты/риски MODEL-2: усечение candidate pool до сортировки может прятать ближайших кандидатов; `NLP_NORMALIZATION_MIN_COSINE=0.7` наследован от e5-шкалы; 3 потерянные anime-пары не объяснены полностью. Это незакрытая часть MODEL-2, а не повод откатывать уже выполненную миграцию. `MODEL-3` осознанно не сделан и относится после 1.0.

#### NLP-2 / NLP-3 / NLP-4 — ключевые слова, устройство сервиса, нормализация

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| NLP-2.1 | KeyBERT-гибрид вместо YAKE | есть+тест | `extract_keywords` возвращает `(lemma,surface,weight)`; версия `keybert-hybrid-0.9`; `TestKeywordsEndpoint` и keyword-тесты в текущих 52/52 |
| NLP-2.2 | Лемматизация ru/en и дедуп по лемме с исходной формой | есть+тест | `test_russian_lemma`, `test_english_plural_lemma`, `test_dedup_by_lemma`, `test_surface_distinct_from_lemma` зелёные |
| NLP-2.3 | Backend хранит lemma/surface/extractor и находит заметки старой версии | есть+тест | `NoteKeywordModel`; `FindNoteIDsMissingExtractor`; worker persistence test; backend-пакеты зелёные |
| NLP-2.4 | API-контракт и учёт title | есть+тест | `TestKeywordsEndpoint`; `test_extract_keywords_passes_title` в 52/52 |
| NLP-2.5 | Ревью и мутации | есть | `NLP-2-review-findings.md` принят; мутации красные, живой стенд зафиксирован |
| NLP-3.1 | Отдельный разбор устройства nlp-service | частично сделано | Многие риски закрыты NLP-2/CHUNK/MODEL-2, но принятой карты endpoint→callers→frequency и полного вердикта по шести пунктам нет; задачу нельзя считать выполненной |
| NLP-4.1 | `/normalize` сохраняет artifact в Mongo и не переписывает `notes.content` | есть+тест | `worker_nlp4_test.go`: `SavesArtifact`, `NeverWritesNoteContent`, `SkipsUnchangedSource`; go-прогон зелёный |
| NLP-4.2 | Pipeline gate и очередь нормализации | есть+тест | `TestAsynqClient_NormalizeGatedByFlag`, `TestCreateBatch_EnqueuesNormalize`, import/service tests зелёные |
| NLP-4.3 | Embedding читает свежий normalized artifact, иначе raw fallback | есть+тест | табличный `TestWorker_EmbedTextForNote` зелёный |
| NLP-4.4 | Удаление заметки чистит artifacts | есть+тест | `DeletedNoteCleansArtifacts` и handler unit coverage зелёные |
| NLP-4.5 | Измерение порога и живой стенд | есть | `NLP-4-normalization-measurement.md` и принятый `NLP-4-review-findings.md` |
| NLP-4.6 | Порог валиден для новой модели | частично/не закрыто | механизм есть, но значение 0.7 мерилось на e5-шкале и входит в MODEL-2-CAL-1 |

#### P11-1 / P11-2 / P11-3 / P11-4 — кластеризационный трек

`P11-1` — журнал проектирования, а не постановка кода. Он выполнен как документ: решения о гибридной мультиязычной модели, нормализации ключевых слов, весе ребра и числах сходства записаны; из него выведены P11-2/3/4.

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| P11-2.1 | Модельно-осведомлённая схема и фильтрация векторов по `model_name` | есть+тест | миграция 030, backend integration coverage; graph-service query фильтрует `model_name` |
| P11-2.2 | Интеграционные тесты graph-service действительно запускаются | есть, проверяется конфигурацией | первый раунд ревью нашёл, что они не запускались нигде; сейчас `.github/workflows/_core-checks.yml` и `run-full-test-cycle` содержат `go test -tags=integration` в `services/graph-service` |
| P11-2.3 | `embed-recompute` в образе, без пароля в логе, пост-пересчёт описан | есть | замечания первого раунда закрыты и приняты во втором раунде `P11-2-review-findings.md` |
| P11-2.4 | Живой пересчёт и offline health | есть | `P11-2-live-verification.md`; кросс-языковые пары 0.96–0.99 против несвязанных 0.51–0.60 |
| P11-2.5 | Числа для P11-4 перенесены в журнал | есть | `P11-1-clustering-design-notes.md` содержит таблицу сходства |
| P11-3.1 | Два пустых keyword-набора → 0.0 во всех метриках | есть+тест | `keyword_similarity.go`; `both empty` cases и matcher test; backend package recommendation зелёный |
| P11-3.2 | Один пустой набор → 0.0 | есть+тест | table cases в `keyword_similarity_test.go` |
| P11-3.3 | NLP-2 нормализация сверена | есть+тест | lemma/surface/dedup подтверждены текущими pytest 52/52 |
| P11-3.4 | Мутация «вернуть 1.0» красная | есть+тест | ревью №10 принято: Jaccard/overlap/Tversky/cosine красные; weighted-Jaccard с непустыми весами недостижим на живых данных — мелочь |
| P11-4.1–10 | Louvain, два уровня, стабильные id, API, UI-области, команда пересчёта и документация | не сделано | В graph-service, backend API и frontend нет `cluster_id/subcluster_id` и кластерных областей; активная задача 1.0, не потерянная реализация |

#### W-1 — валидация формулы веса связи

| # | Требование | Вердикт | Доказательство |
|---|---|---|---|
| W-1.1 | Eval-харнес precision@k на `folder_path` | есть | `nlp-service/scripts/eval_link_formula.py`, `work-w1/` datasets/raw; `W-1-eval-findings.md` |
| W-1.2 | Baseline и grid-search α/β/γ | частично сделано | baseline снят: семантика доминирует, keywords ортогональны, предварительные веса α=0 β=0.25 γ=0.75; финальный grid на чистых входах не выполнен |
| W-1.3 | Split-brain реализаций рекомендаций | частично сделано | независимый семантический канал подтверждён и используется, но финальная формула RECO-1 после 1.0 не выбрана |
| W-1.4 | Порог автолинка и степень из кривой | частично сделано | кривая получена и использована как вход LINKS-1; эксплуатационный порог — предмет MODEL-2-CAL-1 |
| W-1.5 | Финальные веса в конфиге | не сделано | осознанно ждёт MODEL-2/NLP-2/LINKS-1 и относится после 1.0 |

Мутации/атаки для выборочного ревью группы: убрать `AND model_name = $2`; вернуть 1.0 на двух пустых keyword-наборах; заставить worker писать `notes.content` в normalize path; выбрать raw content при свежем artifact; убрать dedup по лемме; подменить extractor в `FindNoteIDsMissingExtractor`. Для перечисленных путей есть названные тесты либо уже зафиксированные красные мутации в review-пакетах.


## Этап D. Безопасность, данные, эксплуатация

| Файл | Статус разбора |
|---|---|
| A-1-auth-setup-review-findings.md | разобран в группе SEC/PUB: visual auth setup принят после двух отклонений |
| AUD-1-review-findings.md | разобран в группе CI/REG: найденная битая ссылка исправлена, asset path валиден |
| AUD-2-data-isolation.md | разобран в группе SEC/PUB: изоляция принята, cache-control и seeder на месте |
| AUD-2-review-findings.md | разобран в группе SEC/PUB: блокер сидера закрыт, ревью принято |
| AUD-2-seeder-issue.md | разобран в группе SEC/PUB: дефект сидера закрыт integration-тестом |
| ISOLATION-1-similar-notes-owner-scope.md | разобран в группе SEC/PUB: owner-scope принят, creator_id filters в коде |
| ISOLATION-1-review-findings.md | разобран в группе SEC/PUB: мутации owner-scope красные, живой прогон 9/9 |
| DEFECT-BACKLOG-1-found-defects-and-risks.md | разобран в группе CI/REG: живой реестр, FB-01/02/04/10/11 закрыты DEFECT-FIX-1; FB-22 и другие хвосты открыты |
| DEFECT-FIX-1-product-defects-before-1.0.md | разобран в группе SEC/PUB: пять продуктовых дефектов приняты ревью №56 |
| DEFECT-FIX-1-review-findings.md | разобран в группе SEC/PUB: доказательный пакет ревью №56 |
| DEPENDABOT-2-open-prs-2026-09.md | разобран в группе SEC/PUB: волна PR разобрана и принята ревью №14 |
| DEPENDABOT-2-review-findings.md | разобран в группе SEC/PUB: хвост DEPENDABOT-3 закрыт владельцем 2026-12-13 |
| DEPENDABOT-4-vulnerabilities-triage.md | разобран в группе SEC/PUB: triage выполнен, nltk/otel/root приняты, sentence-transformers обоснованно после 1.0 |
| DEPENDABOT-4-review-findings.md | разобран в группе SEC/PUB: миграция SvelteKit 3 и остатки приняты ревью №46/№50 |
| AUD-3-token-transport.md | разобран в группе SEC/PUB: транспорт токена принят, query-token и plain PKCE устранены |
| AUD-4-yandex-oauth-contract.md | разобран в группе SEC/PUB: OAuth contract принят живым стендом |
| AUD-5-perimeter-separation.md | разобран в группе SEC/PUB: периметр graph-service разделён и принят |
| AUD-6-bdd-reconnaissance.md | разобран в группе CI/REG: измерение 125 BDD выполнено и принято |
| AUD-7a-enforce-boundaries.md | разобран в группе CI/REG: depguard/FSD/coverage gate приняты; критерий CI подтверждён |
| AUD-7b-lint-tests-and-coverage-denominator.md | разобран в группе CI/REG: lint tests и src/** coverage реализованы и приняты |
| AUD-10-handoff-loop.md | разобран в группе CI/REG: контур kg-work принят; ослабления ограничений не найдены |
| AUD-10-review-findings.md | разобран в группе CI/REG: методологические мелочи зафиксированы, блокеров нет |
| AUTO-1-push-and-trigger.md | разобран в группе CI/REG: отменено владельцем 2026-09-08; замещено AUTOPUSH-2 |
| KG-WORK-121-review-findings.md | разобран в этапе E: принято ревью №30 — канон и pointers без дублирования |
| AUTOPUSH-2-ai-agents-runtime.md | разобран в группе CI/REG: автопуш runtime принят ревью №32 |
| AUTOPUSH-3-review-findings.md | разобран — хвостов нет |
| AUTOPUSH-3-runner-timeout.md | разобран — хвостов нет |
| AUTOPUSH-2-review-findings.md | разобран — хвостов нет |
| BACKUP-1-cloud-backup-setup.md | разобран в группе OPS/BACKUP: закрыто решением 31 — синхронизируемая папка вместо Yandex API |
| BACKUP-2-backup-location-single-source.md | разобран в группе OPS/BACKUP: единый backup policy принят |
| BACKUP-2-review-findings.md | разобран в группе OPS/BACKUP: ревью принято, три потребителя дают один вердикт |
| BACKUP-3-automatic-backups.md | разобран в группе OPS/BACKUP: событийный бэкап и страховка приняты, условие снято |
| BACKUP-3-review-findings.md | разобран в группе OPS/BACKUP: mount guard подключён, мутации красные |
| BACKUP-4-backup-gaps.md | разобран в группе OPS/BACKUP: pg+mongo proof, namespace и чужой каталог закрыты; есть мелочи |
| BACKUP-5-PS1-ps1-ascii-encoding.md | разобран в группе OPS/BACKUP: ASCII/BOM guard принят ревью №51 |
| BACKUP-5-PS1-review-findings.md | разобран в группе OPS/BACKUP: мутация em-dash красная, guard в CI |
| BACKUP-DIR-1-review-findings.md | разобран в группе OPS/BACKUP: canonical dir принят; позднее заменён backup-policy.env/D:\kg-backups |
| CI-1-circular-dependency.md | разобран в группе CI/REG: цикл shared снят переносом applyHueShift, принято |
| CI-3-local-check-runner.md | разобран в группе CI/REG: единый check-all/core-checks принят, findings закрыты round 2 |
| CI-3-review-findings.md | разобран в группе CI/REG: threshold/command drift/strict/lint-fix проверены мутациями |
| CI-MAIN-1-review-findings.md | разобран в группе CI/REG: ревью №49 принято; позже CI сужен решением 134 до CLOUD-CI-1 |
| CI-STEPS-1-review-findings.md | разобран — хвостов нет |
| CLEAN-1-docker-cleanup-honesty.md | разобран в группе OPS/BACKUP: cleanup honesty принят после round 2 |
| CLEAN-1-review-findings.md | разобран в группе OPS/BACKUP: admin-rights skip и phase mutations закрыты |
| CLEAN-2-ps1-encoding-and-backup-gate.md | разобран в группе OPS/BACKUP: PS1 encoding и KG_BACKUP_DIR isolation сделаны; сопутствующий guard оформлен BACKUP-5-PS1 |
| CONFIG-1-review-findings.md | разобран в группе OPS/BACKUP: resolveConfig принят; документ об обязательных ключах требовал обновления |
| COVERAGE-1-align-backend-coverage-threshold.md | разобран в группе OPS/BACKUP: порог 70 выровнен и принят |
| COVERAGE-1-review-findings.md | разобран в группе OPS/BACKUP: mutation порога красная; найденное неверное исключение graph client — хвост RECO-1 |
| CSP-1-content-security-policy.md | разобран в группе SEC/PUB: CSP принят, policy и csp-project в коде |
| CSP-1-review-findings.md | разобран в группе SEC/PUB: ревью принято, оговорки nginx/visual зафиксированы |
| DB-POOL-1-postgres-pool-config.md | разобран в группе OPS/BACKUP: pool параметризован, интеграционный тест есть |
| DB-POOL-1-review-findings.md | разобран в группе OPS/BACKUP: первое отклонение закрыто доработкой, принято |
| DEPENDABOT-25-yake-license.md | разобран в группе SEC/PUB: закрыто заменой YAKE на KeyBERT в NLP-2 |
| DEPENDABOT-79-nltk-vulnerability.md | разобран в группе SEC/PUB: закрыто обновлением nltk 3.10.4 в DEPENDABOT-4 |
| DEPLOY-2-deploy-images-from-ci.md | разобран в группе OPS/BACKUP: частично сделано; публикация подтверждена, deploy-compose/OpenAPI не доверифицирован |
| DEPLOY-2-review-findings.md | разобран в группе OPS/BACKUP: историческое отклонение по кредам снято, остался критерий 3 |
| DEPLOY-3-nlp-healthcheck-and-alpine-pin.md | разобран в группе OPS/BACKUP: healthcheck 180s и alpine pin на месте, принято |
| DEPLOY-3-review-findings.md | разобран в группе OPS/BACKUP: доказательный пакет DEPLOY-3 |
| DISK-1-everything-on-d.md | разобран в группе OPS/BACKUP: тяжёлые кэши на D: и deploy image без модели приняты |
| DISK-1-findings.md | разобран в группе OPS/BACKUP: эмпирический вход DISK-1 |
| DISK-1-review-findings.md | разобран в группе OPS/BACKUP: решение 59 выполнено; хвосты HF-CACHE-TRIM/DOCKER-COMPACT после 1.0 |
| PERF-AUDIT-1-operability-and-performance.md | разобран в группе OPS/BACKUP: принят ревью №58, три изменения держатся мутациями |
| PERF-AUDIT-1-review-findings.md | разобран в группе OPS/BACKUP: доказательный пакет ревью №58 |
| ENV-1-review-findings.md | разобран в группе OPS/BACKUP: test env JWT исправлен и принят запуском с нуля |
| GITHUB-SECURITY-1-triage.md | разобран в группе SEC/PUB: исторический triage закрыт последующими DEPENDABOT-2/4 |
| GORM-COMBINED-1-gorm-combined-update.md | разобран в группе OPS/BACKUP: GORM 1.31.2/driver 1.6.3/datatypes 1.2.7 в go.mod, принято |
| GO-TOOLCHAIN-1-go-1.26.md | разобран в группе OPS/BACKUP: Go 1.26 принят ревью №55 |
| GO-TOOLCHAIN-1-review-findings.md | разобран в группе OPS/BACKUP: CI/mutation/images/x-бампы подтверждены |
| LOG-1-zerolog-integration.md | разобран в группе OPS/BACKUP: отменено/замещено решением 136 — slog в VERIFY-LOG-1 |
| MONGO-1-drafts-storage-discussion.md | разобран в группе OPS/BACKUP: MongoDB остаётся решением 99; не только drafts |
| PUB-1-anonymous-read-and-search.md | разобран в группе SEC/PUB: анонимное чтение публичных принято на SKIP_AUTH=false |
| PUB-1-review-findings.md | разобран в группе SEC/PUB: ревью принято, хвост PUB-FIELD-1 закрыт как ошибка постановки |
| PUB-3-rename-graph-endpoints.md | разобран в группе SEC/PUB: rename принят, старый путь мёртв |
| PUB-3-review-findings.md | разобран в группе SEC/PUB: ревью принято; процессная находка о правке критерия зафиксирована |
| REG-1-review-findings.md | разобран в группе CI/REG: semantic suggestions regression принят, обе мутации красные |
| REG-1-semantic-similarity-card-regression.md | разобран в группе CI/REG: интеграционный тест pgvector покрывает score/title |
| REG-2-batch-similarity-integration-test.md | разобран в группе CI/REG: исходный тест принят, но позже перевёрнут LINKS-3 после найденного дефекта порядка |
| REG-2-review-findings.md | разобран в группе CI/REG: историческое ревью принято; урок ошибки зафиксирован в LINKS-3/DOC-RULE-2 |
| SEC-1-note-idor.md | разобран в группе SEC/PUB: IDOR закрыт, router guard test держит все /notes/:id |
| SEC-1-review-findings.md | разобран в группе SEC/PUB: ревью принято после мутации маршрутов |
| SEC-2-yandex-backup-token-rotation.md | разобран в группе SEC/PUB: токен ротирован владельцем, журнал 2026-09-14 |
| SECURITY-1-handoff.md | разобран в группе CI/REG: security handoff выполнен, API-key rotation задокументирована |

### SEC/PUB/AUD — безопасность, публичный периметр и зависимости

Текущий прогон разбора: `go test ./cmd/server ./internal/interfaces/api/middleware ./internal/interfaces/api/graphhandler ./internal/infrastructure/db/postgres -count=1` — четыре backend-пакета зелёные. Код продукта не менялся. Живые прогоны и мутации используются как зафиксированное доказательство ревью; аудит дополнительно проверил, что ключевые механизмы не потеряны в текущем коде.

| # | Требование/область | Вердикт | Доказательство |
|---|---|---|---|
| AUD-2.1 | Тестовая учётка создаётся сидером, дефект `Scan`/UUID закрыт | есть+тест | `AUD-2-review-findings.md`: round 2 принят; `seed_test.go` под integration tag; мутация теста красная |
| AUD-2.2 | `SKIP_AUTH` ограничен тестовым контуром, `APP_ENV` введён | есть, проверяется конфигурацией | compose/test конфиги и принятый разбор AUD-2; текущих регрессий в проверенных пакетах нет |
| AUD-2.3 | Приватные ответы не кэшируются публично | есть+тест | `cacheControlMiddleware` в `cmd/server/router.go`; `TestCacheControlMiddlewareHeaders` зелёный в текущем прогоне; мутация `public` была красной в ревью |
| AUD-3.1 | Access token не принимается из query | есть | постановка содержит принятие коммита `3950677`; текущий JWT middleware использует заголовки/куки, query-token путь не найден |
| AUD-3.2 | PKCE не `plain`, state проверяется на правильном флаге | есть | принято в AUD-3; живой разбор фиксирует зелёные критерии |
| AUD-4.1 | Yandex OAuth route/исключения/формат ответа согласованы | есть | принято коммитом `1a6f0a9` на живом стенде; аудит не перепроверял внешний OAuth живьём |
| AUD-5.1 | Клиентский `X-Internal-Auth`/`X-User-Id` не проходит через nginx в graph-service | есть | принято коммитом `6c371e3`; разделение периметра подтверждено запросами через живой стенд |
| SEC-1.1 | Чужая заметка по id недоступна на чтение/запись/удаление | есть+тест | `TestNoteIDRoutesRequireAccessGuard` в `cmd/server/router_test.go` перебирает реальные `r.Routes()`; текущий прогон `cmd/server` зелёный; ревью принято после красной мутации |
| SEC-1.2 | Новые `/notes/:id` маршруты не могут молча потерять guard | есть+тест | тест не список строк, а route enumeration с нижней границей количества; это закрывает исходный блокер ревью |
| SEC-2.1 | Скомпрометированный Yandex backup token ротирован | есть как операция владельца | `AI_LOG` 2026-09-14: токен ротирован, значения в репозитории нет; аудит не имеет доступа к Yandex для независимой проверки отзыва |
| ISOLATION-1.1 | Похожие заметки и автосвязи не пересекают владельца | есть+тест | `embedding_repo.go` содержит `n1.creator_id IS NOT DISTINCT FROM n2.creator_id` в обоих запросах; ревью 2026-09-30 принято, обе мутации красные, живьём 9/9 |
| PUB-1.1 | Аноним может читать публичную заметку и искать по публичным | есть+тест | `jwt.go` GET-only skip paths; `applyNoteScope` ограничивает anonymous `is_public=true`; ревью принято на реальном `SKIP_AUTH=false` |
| PUB-1.2 | Приватная заметка анониму скрыта как 404, публичная владельцу доступна | есть+тест | `RequireNoteAccess` и `applyNoteScope`; связанные backend-пакеты зелёные; мутации scope/access были красными в ревью |
| PUB-1.3 | `Cache-Control` остаётся `private`, `Vary` учитывает auth | есть+тест | `cacheControlMiddleware` и `router_cache_test.go`, текущий прогон зелёный |
| PUB-3.1 | `/graph/all` заменён на `/graph/public`, старого пути нет | есть+тест | `router.go` регистрирует `/graph/public`; `jwt.go` skip path; router/OpenAPI contract tests зелёные; PUB-3 ревью принято |
| CSP-1.1 | CSP присутствует одним заголовком и выведена из поведения приложения | есть+тест | `frontend/vite.config.ts` задаёт `kit.csp`; `frontend/tests/csp/csp-policy.spec.ts` и отдельный playwright project `csp` без `bypassCSP`; ревью принято |
| CSP-1.2 | Проверка падает при нарушении политики | есть+тест | мутация инлайновым `<script>` в ревью давала красные экраны; тестовая инфраструктура сохранена |
| DEFECT-FIX-1.1–5 | Пять продуктовых дефектов уведомлений/воронки удаления исправлены | есть+тест | ревью №56 принято: unit 1712/1712, svelte-check 0/0, мутации reset/catch/focus красные |
| DEPENDABOT-2.1 | 9 безопасных PR проверены и слиты, крупные отложены | есть | ревью №14 принято; GitHub-совпадение и локальные прогоны зафиксированы; DEPENDABOT-3 позже закрыт владельцем |
| DEPENDABOT-4.1 | 92 открытых алерта разобраны по таблице вердиктов | есть | `DEPENDABOT-4-vulnerabilities-triage.md` содержит разбор; frontend migration и NLP/root/go остатки приняты ревью №46/№50 |
| DEPENDABOT-4.2 | `nltk`, `otel`, root lockfile без открытых уязвимостей | есть | nltk 3.10.4, otel 1.47.0, root lockfile 0; принято ревью №50 |
| DEPENDABOT-4.3 | `sentence-transformers` major | сделано иначе/отложено | обоснованная отсрочка после 1.0: offline cache, локальная доверенная модель, смена major меняет эмбеддинги; это записано и принято, не потеряно |
| DEPENDABOT-25 | GPL `yake` | есть | устранено самой NLP-2: `yake` заменён на `keybert`; archive board 2026-09 фиксирует 8/8 критериев и отсутствие yake в образе |
| DEPENDABOT-79 | уязвимость `nltk` | есть | сентябрьское «нет исправления» устарело; обновление 3.10.4 принято в DEPENDABOT-4 |
| GITHUB-SECURITY-1 | три открытых алерта на 2026-09-14 | есть как исторический разбор | последующие DEPENDABOT-2/4 закрыли перечисленные ветки; текущая охраняющая метрика — security workflow/audit, не сам старый список |

**Открытые риски группы.** Активный `DEFECT-BACKLOG-1` продолжает пополняться и требует отдельного разбора; в рабочем дереве параллельной сессии уже зафиксирован новый FB-22 о логировании тел запросов. Этот аудит не принимает и не закрывает его — он должен попасть владельцу как высокий продуктовый риск после фиксации соответствующего коммита. `ACCESS-DOC-1` остаётся отдельной документационной задачей после 1.0.

Мутации для выборочного ревью группы: убрать guard с одного `/notes/:id` маршрута; вернуть `public` в `Cache-Control`; убрать owner predicate из embedding query; разрешить anonymous все заметки в `applyNoteScope`; добавить инлайновый script в CSP-проверку. Для первых четырёх путей есть либо текущие зелёные тесты, либо зафиксированные красные мутации в принятых review-пакетах.


### OPS/BACKUP — эксплуатация, бэкапы, диск, зависимости и производительность

Текущий прогон разбора: `go test ./internal/infrastructure/backup ./internal/infrastructure/db ./internal/config -count=1` — три backend-пакета зелёные. Проверка состава конфигурации выполнена чтением compose/Dockerfile/CI: NLP `start_period: 180s` есть во всех четырёх compose, backend image — `golang:1.26-alpine` → `alpine:3.19`, PS1 guard есть в `_core-checks.yml`. Код продукта не менялся.

| # | Требование/область | Вердикт | Доказательство |
|---|---|---|---|
| BACKUP-1.1 | Облачный бэкап Personal-стека | сделано иначе | решение 31: не Yandex API, а синхронизируемая папка владельца; журнал 2026-09-14 закрывает задачу. Современная документация — Drive mirror `D:\kg-backups` |
| BACKUP-2.1 | Один источник расположения бэкапа для скриптов и сторожа | есть, проверяется конфигурацией | `scripts/devops/backup-policy.env`, `KG_BACKUP_DIR`; `docs/operations/BACKUP.md` описывает канонический каталог; BACKUP-2 ревью принято |
| BACKUP-2.2 | Три потребителя дают один вердикт на одних данных | есть+тест | `test_guard_personal_data.py` и проверки `.ps1/.sh` в ревью; хук отказывает в плохих состояниях |
| BACKUP-3.1 | Изменение в Personal попадает в синхронизируемую папку без действий владельца | есть | worker-driven backup пишет `/backups`; compose монтирует `${KG_BACKUP_DIR:-D:/kg-backups}`; ревью BACKUP-3 принято |
| BACKUP-3.2 | Mount/retention охранены и условие ревью снято | есть+тест | `check-worker-backup-mount.py` есть в `core-checks.tsv` и CI; мутации mount/retention красные в разборе |
| BACKUP-4.1 | Пустой dump не считается бэкапом | есть+тест | `guard-personal-data.py` требует `COPY/INSERT` notes или валидный `.dump`; мутации 50 проверок красные |
| BACKUP-4.2 | MongoDB входит в бэкап | есть+тест | каждый producer пишет `.mongo.gz`; guard требует свежие Postgres+Mongo, namespace `knowledge_personal.`; текущий `infrastructure/backup` зелёный |
| BACKUP-4.3 | Стек из чужого каталога не считается Personal | есть+тест | `start-personal.ps1` проверяет compose project/prefix; в ревью подменный `docker.cmd` дал отказ до вызова docker |
| BACKUP-4.4 | Инструкция restore Mongo на Windows не лжёт | есть | ревью №28 принято: MSYS path conversion воспроизведён, `sh -c`/`MSYS_NO_PATHCONV` сохраняют `/tmp`, предупреждение стоит в `BACKUP.md` |
| BACKUP-5-PS1 | `.ps1` либо ASCII, либо UTF-8 BOM | есть+тест | `scripts/testing/check-ps1-ascii.py` подключён в `_core-checks.yml` и `core-checks.tsv`; ревью №51 принято, мутация em-dash красная |
| BACKUP-DIR-1 | Канонический каталог одинаково понимается compose/сторожем/проверкой | есть, сделано позже иначе | первичное решение `~/Desktop/my items` принято; затем решением владельца канон стал `D:\kg-backups` через `backup-policy.env`. Это не потеря, а развитие конфигурации |
| DEPLOY-2.1 | Push в `main` публикует 5 проверенных образов | частично сделано | Production Deployment 2026-12-12 зелёный, пять образов проверены по датированному тегу и `main`; blocker creds снят |
| DEPLOY-2.2 | Push в `ai-agents` не публикует | есть, проверяется конфигурацией | `deploy.yml` gate `github.ref == refs/heads/main` |
| DEPLOY-2.3 | deploy-compose с Hub и `/openapi.yaml` совпадает с репозиторием | не сделано | этот критерий остаётся открытой доверификацией; строка DEPLOY-2 после 1.0, не принята |
| DEPLOY-3 | NLP healthcheck 180s и alpine pin | есть, проверяется конфигурацией | `start_period: 180s` в deploy/personal/dev/test compose; `backend/Dockerfile` содержит `alpine:3.19` и `golang:1.26-alpine` |
| DISK-1.1 | Тяжёлые кэши и модели на D: | есть | решение 59 выполнено: deploy image без модели, серверный volume cache, CI Production Deployment зелёный; локальные пути описаны в BACKUP/DISK документах |
| DISK-1.2 | Ужать общий HF cache и компактизировать Docker vhdx | не сделано | осознанные хвосты `HF-CACHE-TRIM-1` и `DOCKER-COMPACT-1` после 1.0 (решение 90), не потеря |
| DB-POOL-1 | PostgreSQL pool параметризован | есть+тест | `config.go` читает `POSTGRES_MAX_OPEN_CONNS`/JSON с default 25; `infrastructure/db` применяет `SetMaxOpenConns`; integration mutation `25→7` красная в ревью; текущие пакеты зелёные |
| GORM-COMBINED-1 | GORM/driver/datatypes обновлены согласованно | есть, проверяется конфигурацией | `backend/go.mod`: `gorm.io/gorm v1.31.2`, `postgres v1.6.3`, `datatypes v1.2.7`; archive board фиксирует unit/integration зелёные |
| GO-TOOLCHAIN-1 | Go 1.26 в модулях, образах, CI и норме | есть, проверяется конфигурацией | ревью №55 принято: CI run success, mutation `GOTOOLCHAIN=go1.25.0` красная, оба Dockerfile 1.26, x/* bumps зелёные |
| MONGO-1 | Решить место MongoDB | есть как решение | решение 99: MongoDB остаётся; сейчас используется не только drafts, но `nlp_artifacts` и `quality_log`; бэкап Mongo закрыт BACKUP-4 |
| LOG-1 | Переход backend на zerolog | отменено/замещено | решение 136: вместо zerolog стандартный `log/slog` в VERIFY-LOG-1; сама реализация журнала — отдельная открытая VERIFY-LOG-1 |
| CLEAN-1 | Честный cleanup Docker без ложных PASS | есть+тест | round 2 принят: без admin rights фаза `optimize-disk` становится SKIP, мутация проглатывания отказа красная, документация исправлена |
| CLEAN-2 | PS1 encoding + изоляция backup gate | есть | em-dash дефект устранён, `KG_BACKUP_DIR` изолирует тест; позже охрана оформлена отдельным сторожем BACKUP-5-PS1 |
| CONFIG-1 | Missing JSON keys не затирают env/defaults пустыми значениями | есть+тест | `resolveConfig` выделен; review принят, обе точки загрузки исправлены; текущий `internal/config` зелёный. Хвост — документ о mandatory keys должен быть обновлён |
| COVERAGE-1 | Backend/frontend coverage threshold 70 выровнен | есть+тест | порог одинаков в CI/check-all/docs; mutation 75 красная; frontend ветки были 70.91 при запасе 0.9. Хвост: handwritten graph client ошибочно исключён, записан в RECO-1 |
| PERF-AUDIT-1 | Runtime health, backend timeout/concurrency, passive canvas, graph loading measurement | есть+тест | ревью №58 принято: 5/5 мутаций красных, unit 1715/1715, svelte-check 0/0; regression health tests присутствуют |

**Открытые риски группы.** DEPLOY-2 не принят до deploy-compose/OpenAPI проверки; LOG-1 не означает, что системный журнал уже есть — он в VERIFY-LOG-1; backup guard сознательно не доказывает содержательность raw volume archives и читает часть Mongo dump целиком (мелочи BACKUP-4). Эти пункты не потеряны, но не должны считаться закрытыми.

Мутации для выборочного ревью группы: `backup_has_data=True`; Postgres fresh без Mongo; убрать mount `/backups`; вернуть em-dash в `.ps1`; `SetMaxOpenConns(25)` вместо configured; `GOTOOLCHAIN=go1.25.0`; поднять coverage threshold до 75; вернуть synchronous NLP executor. Перечисленные мутации либо уже красные в принятых review-пакетах, либо держатся названными текущими сторожами.


### CI/REG/AUD — проверяемость, локальный CI, регрессии и процессные аудиты

Эта группа проверена преимущественно по принятым review-пакетам и текущему наличию сторожей; продуктовый код не менялся. Точечная текущая сверка: `backend/.golangci.yml` содержит `depguard`, backend coverage gate в `core-checks.tsv` и `_core-checks.yml` — 70%, `check-all.ps1/.sh`, `core-checks.tsv` и `check-core-workflow-sync.mjs` существуют; ссылка из AUD-1 теперь ведёт в существующий `docs/assets/a1-3d-visual-regression`.

| # | Область | Вердикт | Доказательство |
|---|---|---|---|
| AUD-6 | Разведка 125 неисполняемых BDD — задача на измерение | есть | 8 passed / 88 failed / 11 ambiguous / 18 undefined зафиксированы; коммит `cc09058` принят. Это не означает зелёный BDD — задача была измерить и дать владельцу решение |
| AUD-7a | Границы backend/FSD и coverage gate проверяемы | есть, проверяется конфигурацией | `depguard` в `.golangci.yml`, frontend import boundaries, coverage gate; принято с оговоркой, затем criterion 1 подтверждён зелёной Backend Checks |
| AUD-7b | Линтер на Go tests и честный знаменатель frontend coverage | есть, проверяется конфигурацией | этап 2 принят `fe0443d`: `run.tests` включён, 0 issues; `coverage.include` расширен на `src/**`, порог 70 сохранён |
| AUD-10 | Контур handoff/kg-work без ослабления ограничений | есть | ревью принято: запреты Personal/чужих разделов/самопроверки сохранены; замечания о полноте чек-листа и авторстве журнала — не блокеры |
| AUTO-1 | Push-trigger автозапуска Devin | отменено | владелец отменил 2026-09-08; позже рабочая модель реализована иначе через AUTOPUSH-2 |
| AUTOPUSH-2 | Автопуш-модель агентов | есть+тест | ревью №32 принято: задачи Ready/Last Result 0, heartbeat, `test-guards.sh` end-to-end, per-mode lock; чужая ветка не трогается |
| CI-1 | Циклический импорт frontend `shared` | есть | `applyHueShift` перенесён в leaf helper, цикл снят; журнал фиксирует принятие `e75c2f7`/`162c06c` |
| CI-3 | Один локальный runner, зеркалящий CI | есть+тест | `check-all.ps1/.sh`, `core-checks.tsv`, sync guard; round 2 принят: coverage threshold и command drift ловятся, strict skip работает, lint не правит исходники |
| MAIN-CI-1 review | 14 красных Playwright на main разобраны | есть, но контур изменён | ревью №49 принято: ghost-form/mass-import/UX-3 исправлены. Позже решение 134 временно сузило GitHub full tests до Partial до CLOUD-CI-1 — это отдельная открытая инфраструктурная строка, не откат принятых исправлений |
| REG-1 | Regression semantic similarity card | есть+тест | integration pgvector test проверяет score/title/source; обе мутации alias/title красные |
| REG-2 | Batch similarity integration test | сделано иначе/исторически опасно | первоначальный тест принят, но позже выяснилось, что он закреплял неверный UUID-order. LINKS-3 перевернул oracle и исправил SQL; текущая истина — разбор LINKS-3, а не первоначальный REG-2 |
| SECURITY-1 | Security handoff и API-key rotation | есть | этап 4 зелёный, PR #55 влит; `rotate-api-keys` CLI и инструкция присутствуют. Это operational handoff, не отдельный текущий критерий продукта |
| DEFECT-BACKLOG-1 | Реестр найденных дефектов | частично разобран/живой | FB-01/02/04/10/11 закрыты DEFECT-FIX-1; FB-03/06/07/09/12 и поздние FB-20/21/22 остаются открытыми или ждут решений. FB-22 высокий: `[API_LOG]` логирует тела запросов без redaction — подтверждён исполнением, не исправлен |

**Главные открытые риски этапа D после этой группы:** FB-22 (секреты/контент в docker logs), deploy-compose/OpenAPI в DEPLOY-2, временно суженный live-stack CI до CLOUD-CI-1, необновлённая документация mandatory keys из CONFIG-1, открытые строки DEFECT-BACKLOG. Потерянных принятых реализаций в этой группе не найдено; REG-2 — не потеря, а задокументированный случай ошибочного теста, исправленный LINKS-3.


## Этап E. Процесс и инструменты

| Файл | Статус разбора |
|---|---|
| AGMEM-1-agent-memory-in-db.md | разобран в этапе E: принято ревью №59 — SQLite memory, 16/16 тестов, мутации 6/6 |
| AGMEM-1-review-findings.md | разобран в этапе E: доказательный пакет AGMEM-1; ограничения v1 записаны, блокеров нет |
| A-1-review-findings.md | разобран в этапе E: round 2 принят; live stableRender и мутации 3D readiness подтверждены |
| A-3-review-findings.md | разобран в этапе E: round 4 принят — exit-code aggregation в test cycle покрыта тремя красными мутациями |
| ARCHIVE-1-discussion-history.md | разобран в этапе E: закрыто решениями 61/68 — архив доски и docs/tasks как история |
| AUTHOR-1-commit-authorship-guard.md | разобран в этапе E: authorship guard принят; эксплуатационное условие закрыто AUTHOR-2 |
| AUTHOR-1-review-findings.md | разобран в этапе E: блокеры authorship закрыты мутациями; corrections механизм действует |
| AUTHOR-2-hook-activation.md | разобран в этапе E: принято — hooks активны во всех клонах, подписи агентов разведены |
| AUTHOR-2-review-findings.md | разобран в этапе E: реальный коммит без трейлера красный; 43 исторических хеша признаны журналом |
| BOARD-1-handoff-retention.md | разобран в этапе E: retention доски принят — статусы/реплики как указатели, не пересказы |
| BOARD-1-review-findings.md | разобран в этапе E: доказательный пакет BOARD-1, хвостов нет |
| BOARD-2-board-size-and-backlog-policy.md | разобран в этапе E: лимиты доски приняты; текущий guard зелёный (Devin 1/3, review 4/5) |
| BOARD-2-review-findings.md | разобран в этапе E: 7 фикстур и мутации лимитов красные; .gitattributes снял шум CRLF |
| BOARD-3-board-archive.md | разобран в этапе E: архив доски принят — строки сохранены, индекс стабилен, мутации красные |
| CONFIG-AUDIT-1-config-precedence.md | разобран в этапе E: принято ревью №26 — реестр ключей, precedence и CodeQL-fix |
| CONFIG-AUDIT-1-review-findings.md | разбор — реестр 189 ключей, лимит графа, 16 мёртвых ключей владельцу |
| CHECK-ALL-1-runner-cannot-report-failure.md | разобран в этапе E: принято — runner снова ненулево краснеет, ASCII/dot-source guards есть |
| CHECK-ALL-2-review-findings.md | разобран в этапе E: принято — skip несёт причину, код и вывод docker info; мутация красная |
| CHECK-DECISIONS-2-review-findings.md | разобран в этапе E: принято — marker/date guard decisions краснеет на мутации |
| DECISIONS-1-decision-index-and-guard.md | разобран в этапе E: принято — DECISIONS index + guard; текущий check-decisions зелёный |
| DECISIONS-1-review-findings.md | разобран в этапе E: 4 мутации красные; ограничение «форма, не смысл» явно записано |
| DOC-AUDIT-1-documentation-inspection.md | разобран в этапе E: принято — 9 исправлений документации проверены без выдуманных фактов |
| DOC-AUDIT-1-review-findings.md | разобран в этапе E: доказательный пакет DOC-AUDIT-1; CONFIG-1 выделен отдельно |
| DOC-AUDIT-2-docs-vs-code.md | разобран в этапе E: исторический аудит docs-vs-code принят как завершённый срез |
| DOC-AUDIT-2-register.md | разобран в этапе E: исторический регистр учтён; не является текущим SPEC-AUDIT-1 |
| DOC-AUDIT-2-review-findings.md | разобран в этапе E: разбор DOC-AUDIT-2 учтён |
| DOC-REORG-1-implementation-notes.md | разобран в этапе E: реорганизация docs принята — 89 переименований, 0 чистых удалений |
| DOC-REORG-1-review-findings.md | разобран в этапе E: все 206 docs-путей в scripts/config разрешались на момент ревью |
| DOCS-LINKS-1-review-findings.md | разобран в этапе E: историческое отклонение historical-link logic; текущий check-docs-links зелёный |
| FACE-1-project-face-from-interview.md | разобран в этапе E: не сделано — сознательно отложено DeepSeek до конца состава 1.0 |
| I18N-1-review-findings.md | разобран в этапе E: принято ревью №9 — parity en/ru, мутации удаления ключей красные |
| P11-3-review-findings.md | разобран в этапе E: принято ревью №10 — пустые keyword sets дают 0.0; недостижимая weighted-Jaccard ветка — мелочь |
| FREEZE-3D-1-review-findings.md | разобран в этапе E: принято ревью №45 — blocker home-page закрыт, unit 1691/1691 |
| GORDON-1-gordon-documents-review.md | разобран в этапе E: отменено решением 100 — документы остаются архивом, внедрять не нужно |
| GORDON-2-deployment-package-analysis.md | разобран в этапе E: разбор принят; производные DEPLOY-3/DB-POOL-1 выполнены |
| HOUSEKEEPING-1-review-findings.md | разобран в этапе E: принято — ветки не потеряны; squash-merge учтён в методе проверки |
| JAVA-REVIEW-1-architecture-prep.md | разобран в этапе E: подготовка к ревью есть, само Java architecture review не проведено — активная строка Devin-mxt |
| KG-BOARD-1-board-summary-and-staleness.md | разобран в этапе E: принято ревью №23 круг 2 — board-status и staleness guards |
| KG-BOARD-1-review-findings.md | разобран в этапе E: четыре блокера сняты, test/source/config/skills проверены |
| BACKUP-4-review-findings.md | разобран в этапе E: BACKUP-4 принят ревью №28; остаточные мелочи учтены в OPS/BACKUP |
| MERMAID-1-overview-diagrams-markdown.md | разобран в этапе E: принято ревью №62 — тёмная drawio+markdown Mermaid sync; неблокирующий хвост подстроковых сторожей записан |
| MAIN-CI-1-red-full-suite.md | разобран в этапе E: принято ревью №49; позже CI временно сужен решением 134 |
| MAIN-CI-1-review-findings.md | разобран в этапе E: доказательный пакет MAIN-CI-1 учтён в CI/REG |
| CLOUD-CI-1-cloud-live-stack-ci.md | разобран в этапе E: не сделано — ждёт сервер/доступ/секреты владельца; full live-stack CI пока сужен |
| OVERLAY-1-agent-skills-overlay.md | разобран в этапе E: принято ревью №24 круг 3 — контуры skills/agents синхронизированы |
| OVERLAY-1-review-findings.md | разобран в этапе E: критерии 1–8 проверены; check-skills/test-guards зелёные |
| SKILLS-AUDIT-1-review-findings.md | разобран в этапе E: принято ревью №31 — mutation формулировки красная, check-skills 13/13 |
| KG-WORK-121-review-findings.md | разобран в этапе E: принято/закрыто по архиву доски |
| KG-WORK-REVIEW-1-review-findings.md | разобран в этапе E: принято — якоря kg-work проверены исполнением, блокеров нет |
| LICENSE-1-repository-license.md | разобран в этапе E: принято — PolyForm Noncommercial 1.0.0 действует с зафиксированного коммита |
| PROJECT-SKILLS-1-review-findings.md | разобран в этапе E: историческое отклонение навигации skills; исправление вошло в действующую систему |
| PROTO-CRITERIA-1-review-findings.md | разобран в этапе E: принято — норма review criteria в SKILL.md и graph API уточнены |
| RELEASE-1-scope-1.0.md | разобран в этапе E: принято решением 120 как рамка выпуска; сам выпуск не выполнен |
| RULES-IMPORT-1-external-skill-set.md | разобран в этапе E: внешний skill set разобран; вехи внедрения зафиксированы |
| RELEASE-TEST-1-manual-run-1.0.md | разобран в этапе E: не сделано — ручной прогон 1.0 ждёт RELEASE-TEST-2 и кандидата выпуска |
| RELEASE-TEST-2-verify-by-spec-rework.md | разобран в этапе E: не сделано — ждёт VERIFY-инфраструктуру |
| REVIEW-NUM-1-review-number-registry.md | разобран в этапе E: принято ревью №47 — registry+guard; текущий check-review-numbers зелёный |
| REVIEW-NUM-1-review-findings.md | разобран в этапе E: duplicate mutations красные, sync registry/headings 57/57 |
| GUARD-HARNESS-1-dsh-personal-data-guard.md | разобран в этапе E: принято ревью №42 — backup-policy snapshot единственный источник |
| GUARD-HARNESS-1-review-findings.md | разобран в этапе E: live deny/allow в Harness доказаны; мутации раскладки красные |
| GUARD-POLICY-1-personal-guard-policy-gaps.md | разобран в этапе E: принято ревью №48 — find/mv/git-clean закрыты |
| GUARD-POLICY-1-review-findings.md | разобран в этапе E: 111 assertions + bundle 14/14, мутации красные, snapshot byte-identical |
| SKILLS-AUDIT-1-skills-and-commands.md | разобран в этапе E: принято ревью №31 — skills/commands сведены и охраняются |
| SKILLS-DEDUP-1-devin-doubles-and-model-triggers.md | разобран в этапе E: принято ревью №63 — config/triggers исправлены; FB-23 остаётся отдельной открытой находкой |
| GAMMA-POOL-1-candidate-pool-margin.md | не начат (добавлено после сдачи аудита) |
| HF-CACHE-1-centralized-model-cache.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-architecture-dossier.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-author-code-problems.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-quiz-spot-the-defect.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-raw-material.md | не начат (добавлено после сдачи аудита) |
| MERMAID-1-review-findings.md | не начат (добавлено после сдачи аудита) |
| MSW-MIGRATE-1-msw3-migration.md | не начат (добавлено после сдачи аудита) |
| SKILLS-DEDUP-1-review-findings.md | не начат (добавлено после сдачи аудита) |
| VERIFY-INVENTORY-1-review-findings.md | не начат (добавлено после сдачи аудита) |
| VERIFY-TESTS-1-review-findings.md | не начат (добавлено после сдачи аудита) |
| GRAPH-FALLBACK-1-notes-fallback-semantics.md | не начат (добавлено после сдачи аудита) |
| NOTE-READING-1-markdown-reading-mode.md | не начат (добавлено после сдачи аудита) |
| SKIP-AUTH-1-reduce-to-dev-only.md | не начат (добавлено после сдачи аудита) |
| SPEC-AUTHOR-1-spec-authorship-guard.md | не начат (добавлено после сдачи аудита) |
| UX-4-graph-2d-live-evaluation.md | не начат (добавлено после сдачи аудита) |
| UX-5-live-use-bugs.md | не начат (добавлено после сдачи аудита) |
| UX-6-note-links-and-editor-bugs.md | не начат (добавлено после сдачи аудита) |
| UX-6-PAIR-MERGE-1-undirected-parallel-links.md | не начат (добавлено после сдачи аудита) |
| WORKTREES-3-parallel-session-protocol.md | не начат (добавлено после сдачи аудита) |
| GRAPH-SNAPSHOT-1-auto-link-snapshot-and-delta.md | не начат (добавлено после сдачи аудита) |
| LINK-ID-DELTA-1-delta-link-id-regression.md | не начат (добавлено после сдачи аудита) |
| MAIN-SYNC-1-owner-main-checkout.md | не начат (добавлено после сдачи аудита) |
| SKILLS-RENAME-1-kg-chat-to-kg-check-harness.md | не начат (добавлено после сдачи аудита) |
| VERIFY-LOG-1-queue-worker-handoff.md | не начат (добавлено после сдачи аудита) |
| VERIFY-LOG-1-durable-core-handoff.md | не начат (добавлено после сдачи аудита) |
| VERIFY-LOG-1-remainder.md | не начат (добавлено после сдачи аудита) |
| NLP-LENGTH-1-text-length-limit.md | не начат (добавлено после сдачи аудита) |
| EXTERNAL-INGRESS-1-messenger-entry.md | не начат (добавлено после сдачи аудита) |
| EXTRACT-1-1-mechanism-design.md | не начат (добавлено после сдачи аудита) |
| EXTRACT-1-2-block-model-whitespace.md | не начат (добавлено после сдачи аудита) |
| IMPORT-CONSISTENCY-1-transactional-guarantees.md | не начат (добавлено после сдачи аудита) |
| IMPORT-ERRORS-1-partial-errors-retry.md | не начат (добавлено после сдачи аудита) |
| IMPORT-FILE-TRANSPORT-1-large-files.md | не начат (добавлено после сдачи аудита) |
| IMPORT-PROVENANCE-1-source-metadata.md | не начат (добавлено после сдачи аудита) |
| JAVA-BOUNDARY-1-service-boundaries.md | не начат (добавлено после сдачи аудита) |
| JAVA-CONTRACT-1-queue-contract-gaps.md | не начат (добавлено после сдачи аудита) |
| JAVA-PIPELINE-1-analysis-and-quality-flow.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-deepseek-quiz-continuation.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-owner-discussion.md | не начат (добавлено после сдачи аудита) |
| JAVA-REVIEW-1-results.md | не начат (добавлено после сдачи аудита) |
| MODEL-2-V1PLUS-gamma-keyword-scoring.md | не начат (добавлено после сдачи аудита) |
| MODEL-2-CAL-2-gamma-v1-policy.md | не начат (добавлено после сдачи аудита) |
| UI-I18N-2-authTitle-autolinks-toggle.md | не начат (добавлено после сдачи аудита) |
| AUTHWALL-2-FIX-1-followup-boundaries.md | не начат (добавлено после сдачи аудита) |
| BOARD-LIMITS-1-return-to-3-and-5.md | не начат (добавлено после сдачи аудита) |
| BUILD-HYGIENE-1-images-and-builds.md | не начат (добавлено после сдачи аудита) |
| CLEAN-3-docker-cleanup-safety.md | не начат (добавлено после сдачи аудита) |
| CLOUD-PREP-1-cloud-deploy-blockers.md | не начат (добавлено после сдачи аудита) |
| DATA-SCOPE-1-note-repository-boundaries.md | не начат (добавлено после сдачи аудита) |
| GITHOOKS-1-legacy-githooks-disposition.md | не начат (добавлено после сдачи аудита) |
| MODEL-2-REGEN-1-FIX-1-evidence-and-policy-source.md | не начат (добавлено после сдачи аудита) |
| MODEL-2-REGEN-1-implementation-report.md | не начат (добавлено после сдачи аудита) |
| P11-4-TAIL-small-clusters-and-display.md | не начат (добавлено после сдачи аудита) |
| P11-4-rework-implementation-report.md | не начат (добавлено после сдачи аудита, 2027-01-02) |
| P11-4-slice1-implementation-report.md | не начат (добавлено после сдачи аудита) |
| P11-4-slice2-implementation-report.md | не начат (добавлено после сдачи аудита) |
| P11-4-slice3-implementation-report.md | не начат (добавлено после сдачи аудита) |
| P11-4-slice4-implementation-report.md | не начат (добавлено после сдачи аудита) |
| RULES-UNIFY-1-rules-single-source.md | не начат (добавлено после сдачи аудита) |
| SEC-ACCESS-1-network-and-service-auth.md | не начат (добавлено после сдачи аудита) |
| SEC-CREDS-1-default-credentials-and-secrets.md | не начат (добавлено после сдачи аудита) |
| UI-UNIFY-1-VERIFY-ui-unification-verification.md | не начат (добавлено после сдачи аудита) |
| UI-UNIFY-1-visual-unification.md | не начат (добавлено после сдачи аудита) |
| WORKTREES-3-implementation-report.md | не начат (добавлено после сдачи аудита) |
| SKILLS-TEXT-1-skill-text-leftovers.md | разобран в этапе E: принято ревью №36 круг 2 |
| SKILLS-TEXT-1-review-findings.md | разобран в этапе E: регрессии kg-backup/kg-new-chat красные end-to-end |
| SPEC-AUDIT-1-specs-vs-code.md | разобран в этапе E: сама текущая постановка; завершение фиксируется этим реестром и будущим review |
| WORKTREES-2-review-findings.md | разобран в этапе E: принято ревью №38 — create-заявки и ручной exact-path разведены |
| VERIFY-SPEC-1-evidence-testing-pilot.md | разобран в этапе E: не сделано — пилот/внедрение verify-by-spec после 1.0, первая задача за владельцем |
| VERIFY-ANCHORS-1-requirements-anchors.md | разобран в этапе E: не сделано — якоря требований после 1.0, первым этап D |
| VERIFY-BACKEND-1-backend-invariant-areas.md | разобран в этапе E: не сделано — backend invariant areas после VERIFY-ANCHORS-1 |
| VERIFY-ENV-1-test-environment-preflight.md | разобран в этапе E: не сделано — preflight/canary/контуры нужны до RELEASE-TEST-2 |
| VERIFY-FRONTEND-1-frontend-evidence-track.md | разобран в этапе E: не сделано — frontend evidence track нужен к RELEASE-TEST-2 |
| VERIFY-HARNESS-1-evidence-harness-design.md | разобран в этапе E: аналитический вход этапа 0 VERIFY; не отдельная реализация |
| VERIFY-HARNESS-1-run-harness.md | разобран в этапе E: не сделано — writers/harvest/сухая пара нужны к RELEASE-TEST-2 |
| VERIFY-INVENTORY-1-decision-inventory.md | разобран в этапе E: первый срез 26 точек и guard приняты ревью №65; DP-041/042 wording — неблокирующий хвост |
| VERIFY-TESTS-1-current-test-triage.md | разобран в этапе E: постановка принята ревью №66; реализация реестра и guard выполнена 2026-12-28 и ушла на ревью |
| VERIFY-LOG-1-system-event-journal.md | разобран в этапе E: не сделано — ждёт приёмки inventory; высокий риск FB-22 остаётся открытым |
| VERIFY-MASTER-1-evidence-testing-master.md | разобран в этапе E: этап 0 принят ревью №61, этап 1 записан; этап 2 не выполнен |
| VERIFY-MASTER-1-review-findings.md | разобран в этапе E: разбор ревью №61 учтён; мелочи ссылок/шапок открыты |
| VERIFY-PLAN-1-testing-types-and-architecture.md | разобран в этапе E: аналитический материал этапа 0, принят в составе ревью №61 |
| VERIFY-PLAN-2-expansion-options-detail.md | разобран в этапе E: аналитический материал этапа 0, принят в составе ревью №61 |
| VERIFY-PLAN-3-invariant-areas.md | разобран в этапе E: аналитический материал этапа 0, принят в составе ревью №61 |
| VERIFY-PROFILE-1-profile-consolidation.md | разобран в этапе E: не сделано — канонический профиль KG нужен вместе с inventory/harvest |
| SPEC-AUDIT-1-review-findings.md | разобран в этапе E: будущий разбор текущей задачи; не может быть принят до сдачи реестра |
| SPECS-1-review-findings.md | разобран в этапе E: историческое ревью постановок PUB/BOARD/AUTO; PUB-1 был возвращён и затем исправлен |
| TASKS-INDEX-1-review-findings.md | разобран в этапе E: принято — четыре мутации красные, регенерация чистая |
| TASKS-INDEX-1-task-discoverability.md | разобран в этапе E: индекс tasks реализован и охраняется; текущий check-tasks-index зелёный |
| TEST-AUDIT-1-tests-that-matter.md | разобран в этапе E: не сделано — после 1.0, большой аудит смысла тестов по этапам |
| TEST-PORTS-1-review-findings.md | разобран в этапе E: принято — graph-service порты 29090/29091, резерв проверяется |
| TRACE-1-decision-task-test.md | разобран в этапе E: не сделано — трассировка решение→задача→тест после 1.0 |
| VERIFY-FINDING-MIRROR-1-review-findings.md | разобран в этапе E: принято — зеркала нормы Verifying a Finding сверены |
| WORKTREE-1-agent-worktrees.md | разобран в этапе E: принято — карта worktrees, guards и делегирование протокола проверены |
| WORKTREE-1-review-findings.md | разобран — доработка у Claude Code (ветка отцеплена → норма; сторож реестра в пост-ребейзный список) |
| SEC-OWNERSHIP-1-links-and-drafts.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-BACKUP-1-cloud-backup-access.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-SSE-1-sse-token-transport.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| OPS-GRAPH-1-http-lifecycle-and-config-bounds.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-WEB-1-redirect-bookmarklet-reset-token.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-APIKEY-1-browser-api-key-storage.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| OPS-BACKEND-1-server-timeouts-file-modes-and-session-revocation.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| CI-GREEN-1-current-guards-and-graph-integration.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| NLP-SCORES-1-keyword-similarity-scale-and-normalize-guard.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| RECO-DEDUP-1-refresh-task-dedup-semantics.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| DOC-AUDIT-3-docs-vs-code-after-gordon-review.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| TAGS-SCOPE-1-global-tag-ownership.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| NOTE-TRACE-1-user-note-processing-timeline.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-REDIS-1-redis-auth-and-network.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| SEC-NET-1-shared-network-adversarial-audit.md | не начат (добавлено после сдачи аудита, 2027-01-02) |
| OWNER-NOTES-1-personal-learning-notes.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| OWNER-NOTES-1-implementation-report.md | не начат (добавлено после сдачи аудита, 2027-01-01) |
| FB-69-note-detail-login-flow.md | не начат (добавлено после сдачи аудита, 2027-01-02) |
| P11-4-OWNER-CHECK-1-learning-notes-cluster.md | не начат (добавлено после сдачи аудита, 2027-01-02) |


### Этап E — процесс, обвязка, VERIFY и открытые управленческие работы

Этап E проверен по действующим сторожам и принятым review-пакетам. Текущий повторяемый срез на этом HEAD: `check-decisions` зелёный; `check-board-limits` зелёный (Devin 1/3, review 4/5); `check-tasks-index` зелёный (286 entries); `check-skills` 13/13; `test_agent_memory.py` 16/16; `check-review-numbers` 57/57; `check-hooks-active` и `check-docs-links` зелёные. Это подтверждает, что принятая процессная обвязка не только была когда-то сдана, но и стоит в репозитории сейчас.

| Группа | Вердикт | Доказательство и остаток |
|---|---|---|
| Память агентов AGMEM-1 | есть+тест | SQLite memory реализована; 16/16 тестов, review №59, мутации 6/6. Ограничения v1 честно открыты: большой первый импорт Devin, архивная семантика удалений, Claude gzip перечитывается целиком, `thinking` вне FTS, ChatGPT ждёт экспорт |
| AUTHOR-1/2 | есть+тест | authorship guard активен; `check-hooks-active` зелёный. Реальный коммит без трейлера краснел, 43 исторических хеша признаны. Новые нарушения требуют corrections + AI_LOG |
| BOARD-1/2/3 + KG-BOARD-1 | есть+тест | retention, лимиты, архив и сводка доски приняты; текущие `board-status`/`check-board-limits` зелёные. Ограничение: сторожа формы не доказывают смысл статусов |
| DECISIONS-1/CHECK-DECISIONS-2/REVIEW-NUM-1/TASKS-INDEX-1 | есть+тест | индексы и сторожа на месте; текущие guards зелёные. Это формальные инварианты: они не читают смысл решений |
| CHECK-ALL/A-3/CI runner | есть+тест | дефект «runner не умеет краснеть» закрыт round 4 тремя мутациями; общий runner/sync guard существует |
| DOC-AUDIT/DOC-REORG/DOCS-LINKS | есть, проверяется конфигурацией | документационная реорганизация и аудиты приняты; текущий `check-docs-links` зелёный. Это не заменяет содержательный SPEC-AUDIT |
| CONFIG-AUDIT-1 | есть+тест | реестр конфигурации и precedence приняты ревью №26; CodeQL escaping закрыт. Отдельный хвост CONFIG-1 про устаревший mandatory-keys документ остаётся в этапе D |
| Skills/OVERLAY/KG-WORK/RULES/PROJECT-SKILLS | есть+тест | контуры `.devin/.agents/.claude` синхронизированы; check-skills 13/13. SKILLS-DEDUP-1 сейчас на ревью, не принят; FB-23 — новый открытый риск Devin guard |
| Guards Personal/Harness | есть+тест | GUARD-HARNESS-1 и GUARD-POLICY-1 приняты с live deny/allow и большими mutation suites. Но FB-23 показывает разрыв именно в контуре Devin: matcher `Bash` не равен `exec`, deny-list неполон |
| WORKTREE/WORKTREES/HOUSEKEEPING/ARCHIVE | есть | карты каталогов, архив доски и housekeeping приняты; потерь веток не найдено, squash-merge метод учтён |
| GORDON/LICENSE/RELEASE-1 | решения/входы | GORDON разобран или отменён, license принята, RELEASE-1 — рамка выпуска, а не доказательство готовности 1.0 |
| MERMAID-1 | на ревью | тёмная drawio тема и Mermaid markdown sync реализованы и переданы DeepSeek; независимого принятия нет |
| JAVA-REVIEW-1 | активно | архитектурная подготовка есть; само ревью Java-сервиса не проведено, держатель Devin-mxt |
| CLOUD-CI-1 | не сделано | ждёт сервер/доступ/секреты владельца; GitHub live-stack CI временно сужен решением 134 |
| FACE-1/RELEASE-TEST-1/2 | не сделано | release evidence и лицо проекта впереди; RELEASE-TEST-1 ждёт RELEASE-TEST-2, RELEASE-TEST-2 ждёт VERIFY-инфраструктуру |
| VERIFY-MASTER/PLAN | частично | этап 0 принят ревью №61, gap analysis этапа 1 записан; этап 2 не выполнен. PLAN-1/2/3 — аналитические входы, не реализация |
| VERIFY-INVENTORY-1 | частично/на ревью | первый срез 26 точек и guard переданы DeepSeek; полный каталог и приёмка не закрыты |
| VERIFY-LOG/HARNESS/PROFILE/ENV/FRONTEND/BACKEND/ANCHORS/SPEC | не сделано | это основной открытый стек доказательной инфраструктуры. VERIFY-LOG-1 особенно важен из-за подтверждённого FB-22 |
| Пост-сдачные добавления №62/63/65/66, GAMMA-POOL-1, JAVA-REVIEW, GRAPH-FALLBACK/SKIP-AUTH/NOTE-READING/UX-4/SPEC-AUTHOR и VERIFY-LOG handoff | частично/вне исходного среза | Файлы появились после `0da6ec4` и стали причиной отклонений №64/№69 только по completeness. Решение 143 сужает guard до постановок/рабочих файлов: review-findings — протоколы, не требования; перечисленные здесь новые постановки остаются вне исходного содержательного среза аудита |
| TEST-AUDIT-1/TRACE-1 | не сделано | осознанно после 1.0; это отсрочки, не потери |
| SPEC-AUDIT-1 | активно | текущий реестр является исполнением; review-findings появится только после передачи на ревью |

**Итог этапа E.** Потерянной процессной обвязки не найдено: большинство исторических задач принято и подтверждается текущими сторожами. Главный риск не в старых принятых задачах, а в новом незавершённом контуре доказательного тестирования VERIFY и в инфраструктуре выпуска: CLOUD-CI-1, RELEASE-TEST, VERIFY-LOG/ENV/HARNESS/PROFILE. Второй риск — FB-23: Personal guard в Devin фактически не срабатывает, несмотря на принятые harness/policy guards.

---

## Сводка по этапам

Две разные размерности не надо смешивать:

- **Полнота файлов** проверяется механически по решению 143: обязательны постановки и рабочие файлы; `*-review-findings.md` являются протоколами ревью и не обязаны входить в реестр. На 2026-12-13 в `docs/tasks/` 307 содержательных `.md`: 190 обязательных не-review файлов, 117 optional review-findings. Реестр перечисляет 303 файла; четыре optional review-findings (`GAMMA-POOL-1`, `MODEL-2-CAL-1`, `SPEC-AUTHOR-1`, `VERIFY-LOG-1`) сознательно не требуются. `README.md` и сам реестр исключены. Повторяемая проверка — `node scripts/testing/check-spec-audit-1-register.mjs .`.
- **Сводка ниже считает строки требований/групповых вердиктов в разборах**, а не файлы. Этапы A–D разобраны преимущественно по пунктам постановок; этап E — по группам процессных задач, потому что большинство его файлов являются review-findings или служебными постановками. Одна строка `KG-WORK-121-review-findings.md` сознательно учитывается в двух файловых классах.

| Этап | файлов в таблице | строк вердиктов | есть+тест/принято | есть без теста | конфигурация | иначе/частично/решение | потеряно | не сделано/открыто |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| A | 23 | 47 | 29 | 3 | 9 | 1 | 0 | 5 |
| B | 40 | 107 | 65 | 1 | 13 | 3 | 0 | 25 |
| C | 48 | 101 | 73 | 1 | 3 | 13 | 0 | 11 |
| D | 82 | 65 | 46 | 0 | 8 | 9 | 0 | 2 |
| E | 107 | 21 группа | 9 | 0 | 1 | 5 | 0 | 6 |
| **Σ** | **300 уникальных в реестре** | **341** | **222** | **5** | **34** | **31** | **0** | **49** |

Главный результат: **подтверждённых потерь принятой реализации на текущем HEAD не найдено**. Исторический случай UI-LOAD-1 относится к экспериментальному непринятому коду, а не к потере принятой функциональности; ошибочный oracle REG-2 исправлен LINKS-3. При этом «потерь нет» не значит «1.0 готова»: почти все крупные открытия сосредоточены в отложенных/незавершённых требованиях и в доказательной инфраструктуре выпуска.

### Что означает колонка «не сделано/открыто»

Это смесь трёх разных состояний, и их нельзя читать как одинаковый дефект:

1. **Сознательные отсрочки решениями владельца** — например 3D, EXTRACT-1, MATCH/RECO/DOMAIN-EVENTS/BATCH-DESIGN/SMART-CREATE, LINK-NEXT, PERF-3D, ORIGIN-1, TRACE-1, TEST-AUDIT-1, CHUNK-1-TAIL.
2. **Открытые строки 1.0** — MODEL-2/MODEL-2-CAL-1, AUTHWALL-1, CLOUD-CI-1, JAVA-ARCH-REVIEW-1, RELEASE-TEST-1/2, VERIFY-инфраструктура, часть defect backlog.
3. **Продуктовые пробелы, требующие решения** — массовый REFETCH, corpus-level cleanup, authwall gamma exclusion, CSP/static-file guard, FB-22, FB-23, DEPLOY-2 deploy-compose/OpenAPI verification.

---

## Список владельцу: открытое и требующее решения

Подтверждённого класса «потеряно» нет, поэтому коммиты появления/исчезновения не требуются. Ниже — действующие «не сделано» и частичные состояния, сгруппированные для решений о составе 1.0. Детальные ссылки на код и тесты — в соответствующих разделах выше.

| Тема | Состояние | Что решить |
|---|---|---|
| VIS-1 round2 / F-1 | `stableRender` в визуальных тестах по-прежнему мёртв из-за второго `?` в query | вернуть исправление в 1.0 или признать visual baseline ослабленным |
| UX-2/F-2 | тестовые страницы `/test*` остаются доступной поверхностью | закрыть/ограничить перед поставкой или принять риск |
| IMP-4/F-3 | импорт не ставит refresh recommendations напрямую; refresh зависит от gamma links | исправить в 1.0: у импортированной заметки без gamma рекомендации не пересчитываются |
| FB-22 | backend `[API_LOG]` логирует тела запросов без redaction | высокий приоритет безопасности; нужен код-фикс отдельной задачей |
| FB-23 | Devin `guard-personal-data` фактически не срабатывает (`Bash` ≠ `exec`), deny-list неполон | исправить Devin hook/config до операций с Personal stack |
| AUTHWALL-1 | inventory/refetch infrastructure частична; authwall classification и gamma exclusion не сделаны | принять этапный план: inventory → exclusion → mass refetch |
| REFETCH-1 | single-note refetch есть+тест; mass inventory/driver/dry-run/Personal operation нет | определить объём массовой операции для 1.0 |
| EXTRACT-1 | deterministic cleanup есть, corpus-statistical domain templates нет | подтвердить перенос после 1.0 или задать минимальный словарь доменов |
| SMART-CREATE-1 / URL-B / MODEL-2 | реализация SMART отклонена/reverted; stage B title ranking не начат; качество embedding model не выбрано | связать с MODEL-1/2 и Java-service sequencing |
| NLP-3 | owner-level evidence на живых Personal данных отсутствует | назначить операцию на реальных данных после деплойной готовности |
| P11-4 | audit записан, решения владельца по k/np/min-cluster нет | принять/отклонить рекомендуемые ручки |
| MAIN-CI/CLOUD-CI | локальные исправления MAIN-CI приняты, но GitHub full live-stack временно сужен; CLOUD-CI ждёт сервер/секреты | дать сервер/доступ или сознательно принять release without cloud live CI |
| DEPLOY-2 | Docker Hub creds сняты, images publish green; deploy-compose/OpenAPI verification не доказана | доверифицировать перед поставкой |
| JAVA-ARCH-REVIEW-1 | подготовка есть, ревью Java architecture/contract не проведено | держатель Devin-mxt должен выполнить до 1.0 по решению 138 |
| VERIFY stack | этап 0 принят; inventory первый срез на ревью; log/harness/profile/env/frontend/backend/release evidence не сделаны | это основной блок доказательной готовности 1.0 |
| DEFECT-BACKLOG | часть FB закрыта; FB-03/06/07/09/12/20/21/22/23 и связанные хвосты открыты | разнести на 1.0/после 1.0 явным решением |
| CSP-P1-1 | backend security headers есть; static frontend headers/CSP guard не доказаны | решить, входит ли в security perimeter 1.0 |
| NOTE-HEALTH/CHUNK-PACK/IMP-1/IMP-8/ORIGIN/TRACE/TEST-AUDIT | осознанно после 1.0 | оставить после 1.0 без дополнительного действия |

---

## Дефекты, найденные при аудите (подтверждены ревьюером 2026-09-27)

Внесены в реестр по методу постановки: вердикт + повторяемое доказательство. Это не пункты
постановок, а находки в коде — финальное решение за владельцем вместе со списком «потеряно».

| # | Дефект | Вердикт | Доказательство | Этап-файл |
|---|---|---|---|---|
| F-1 | `stableRender` в визуальном тесте не включается: URL собирается как `"…?q=…" + "?stableRender=true"` — второй `?` попадает в значение `q` | дефект в тесте (стабильный режим мёртв в трёх сценариях) | `frontend/tests/visual/visual-anonymous.spec.ts:75`, `visual-authenticated.spec.ts:128,139`; `STABLE_RENDER = "?stableRender=true"` | VIS-1 |
| F-2 | Тестовые страницы доступны без проверки окружения: `/test/500` бросает 500 по `?trigger=500`, рядом `/test`, `/test/isolated-node`, `/test/link-pair` | дефект (незакрытая поверхность) | `frontend/src/routes/test/500/+page.server.ts:5-6`; `hooks.server.ts` не закрывает `/test` | UX-2 |
| F-3 | Импорт не пересчитывает рекомендации: `ProcessImportTask` ставит keywords/embedding/normalize/link-weights, но не `EnqueueRefreshRecommendations`; worker ставит refresh только из `generateGammaLinks`, которая выходит раньше при `len(created)==0` | дефект (у импортированной заметки без гамма-связей рекомендации не пересчитываются) | `application/import/service.go:591-602`; `queue/worker.go:242-244` (ранний выход), :248/:254 (refresh только при созданных связях); контроль — `note_handler.go` ставит refresh всегда | IMP-4 |
