# P11-4 — доработка после ревью №118: отчёт исполнителя

**Дата:** 2027-01-02

**Исполнитель:** Devin (`kg-devin-queue`)

**Основание:** [разбор ревью №118](P11-4-review-findings.md)

**Предмет проверки:** полный diff этой доработки относительно базового `origin/ai-agents`, а не исторические slice-отчёты. Коммитовая форма прозрачно не одна: основная реализация уже опубликована как `4805fd7`; этот отчёт, усиленный scale-benchmark, регистрационные правки и whitespace-нормализация журнала мутаций идут отдельным follow-up коммитом поверх неё. Ревьюировать нужно совокупность `4805fd7` и follow-up коммита, содержащего этот текст; промежуточный `86f971a` — отдельная board-запись DeepSeek про SEC-ACCESS-1, а не часть этой реализации.

## Короткий итог

Все семь блокеров ревью №118 закрыты исправлением на исполняемом пути, а не отдельной демонстрацией: `/graph` получает кластерный слой и live-delta, фильтр скрывает граничные связи и исключён из hit-test/drag/recommendations, дальний план молчит, имена кластеров участвуют в общем collision-контуре, удалённые метаданные дельты удаляются как id, memo-hit восстанавливает каноническое состояние, а критерий 9 измерен на реальном HTTP/PostgreSQL/Redis-пути на 1000 заметках. Контракт graph-service оформлен в [services/graph-service/openAPI.yaml](../../services/graph-service/openAPI.yaml), связанная документация обновлена.

## Карта закрытия блокеров

| № | Блокер ревью №118 | Что изменено | Доказательство |
|---|---|---|---|
| 1 | `/graph` не получает кластерный слой | `frontend/src/routes/graph/+page.svelte` теперь передаёт `clusters`, `subclusters`, `delta` и `onClusterRenamed`; страница использует тот же `PreloadService`/SSE/poll контур live-sync, что и главная, а не пересоздаёт canvas по `{#key}` | Route-тест `passes cluster metadata to the canvas so the legend and filter exist on /graph`; финальные пять снимков сняты именно с `/graph`; [capture.txt](../agents/screenshots/p11-4-clusters/capture.txt) |
| 2 | Фильтр оставляет граничные связи и работает только в draw | `drawAllLinks` при активном `clusterFilterIds` требует оба конца внутри фильтра, при этом fog-правило «хотя бы один конец» сохранено отдельно. Hit-test, click, drag и recommendations получают тот же набор видимых узлов; выбор карточки другого кластера сначала снимает фильтр | Мутации `05-cluster-filter-boundary-link` и `06-cluster-filter-hit-test-recommendations` красные ([P11-4-mutations.txt](P11-4-mutations.txt)); зелёные регрессии в `clusters-integration.test.ts`, `event-bridge.test.ts`, `recommendations.test.ts` |
| 3 | Имена кластеров не подчиняются правилам наложений | `drawClusterNames` измеряет текст в экранных координатах, ведёт общий `labelBoxes`, пропускает столкнувшиеся подписи и использует ту же геометрию для имён подкластеров. Типы модели вынесены в `cluster-model.ts`, чтобы убрать циклический импорт | Мутация `09-cluster-name-overlap` красная; canvas-mock регрессия фиксирует, что две одинаковые позиции дают одну подпись; `check:circular` зелёный |
| 4 | Лестница подписей включена без кластеров и подписывает дальний план | Лестница применяется только при наличии кластерной модели; на z<0.82 даже galaxy/star не подписываются в покое, а без кластеров сохранено прежнее поведение light-стиля. Hover/selection/search-подписи не запрещены | Мутация `07-far-plane-caption-ladder` красная; `caption-ladder.test.ts` и интеграционные тесты переписаны по таблице «Показ на графе»; `zoom-far.png` показывает точки без подписей заметок |
| 5 | Дельта не удаляет кластеры/подкластеры | Типы `removed_clusters`/`removed_subclusters` исправлены на string id, `PreloadService` удаляет записи по id, а OpenAPI и implementation совпадают: removed links остаются объектами, removed cluster/subcluster ids — строками | Мутация `04-delta-removed-cluster-metadata` красная; `PreloadService.real.test.ts` покрывает add/update/remove для обоих уровней |
| 6 | Memo-hit может потерять каноническое state и наследование | Канонический `persist=true` memo-hit записывает/ремонтирует `clustering:state:{scope}` атомарно с чтением; memo-result остаётся best-effort, а ошибка canonical state — ошибкой. Неканонический narrowed `limit` больше не становится baseline наследования | Мутация `01-memo-hit-state-repair` красная; Go-тесты `service_test.go`/`http_server_clustering_test.go` покрывают memo-hit repair и narrowed exploratory graph |
| 7 | Критерий 9 не доказан на 1000 заметках через API | На изолированном стенде `GRAPH_FULL_LIMIT` поднят до 1000; фикстура создана в реальной PostgreSQL storage-shaped форме: 1000 notes, 1000 embeddings по 384 dims, keyword rows, 2000 links. Каждый cold API run перед запросом меняет `updated_at`/`xmin` embeddings, то есть fingerprint кластеризации, поэтому memo не может отдать старый результат | Сырой отчёт [P11-4-scale-measurement.json](P11-4-scale-measurement.json): cold `/graph/full` 569.839/420.360/389.340 мс, median 420.360 мс, max 569.839 мс; warm cache 38.166 мс; `clustering-recalc` 694.765 мс end-to-end, 477.176 мс внутри scope. Cleanup проверен: fixture notes/user — 0/0 |

## Важные замечания ревью

- **Selected without hover.** `lightFocusTarget` теперь считает выбранную заметку самостоятельным источником фокуса; мутация `11-selection-keeps-cloud-focus` красная.
- **Геометрия после дельты.** Любой reheat через `applyDeltaToSimulation` сбрасывает `graphStable`, поэтому кэш центроидов не переиспользуется как settled-геометрия.
- **Reactive identity после дельты.** `PreloadService` изменяет кэш in-place, поэтому `getPreloadedGraph()` теперь возвращает свежий top-level object/array identity. Без этого после первого присвоения в Svelte-state последующие metadata/node deltas оставались невидимы для reactive props, даже когда кэш уже обновился; мутация `12-preloaded-graph-reactive-identity` красная.
- **gRPC против HTTP cache.** Протоколы разделены по Redis namespace (`grpc-full`, `grpc-snapshot`, `grpc-delta`), чтобы некластеризованная gRPC-раскладка не травила HTTP full-layout; мутация `02-grpc-http-cache-boundary` красная, тест добавлен в `grpc_server_test.go`.
- **Старые автоматические имена на cache-hit.** `RefreshLayoutNames`/`refreshCachedClusterNames` проецирует свежие автоматические имена поверх served-layout cache; если проекция меняет метаданные, hash/cache/snapshot цепочка инвалидируется и delta-клиент получает rename как metadata. Мутации `03-cache-hit-name-refresh` и `10-stale-empty-delta-after-keywords` красные.
- **Classic.** `groupNotesByClusterForStyle` возвращает `null` для classic, поэтому классический список сохраняет прежнюю плоскую форму даже при наличии кластерных метаданных.
- **Sort by.** В кластерном списке контрол скрыт и заменён явной локализованной подписью о фиксированном порядке «celestial order, then title»; это видно на `list-columns.png`.
- **Порядок слоёв.** Добавлен тест реального относительного порядка canvas-вызовов; мутация `08-cluster-layer-order` красная.
- **Отчёт/свидетельства.** Ранее смешанные прогоны заменены одним финальным прогоном на `/graph`: 124 nodes, 392 links, 8 clusters, 17 subclusters; все пять файлов перезаписаны в одном запуске и журнал приложен рядом.

## Неблокирующие замечания

- Rename `PUT /graph/clusters/{id}/name` валидирует принадлежность id текущему partition и возвращает `404` вне его; тесты `http_server_rename_test.go` покрывают unknown/out-of-partition id.
- Rename проверен end-to-end на живом стенде после снятия evidence (2027-01-02): `PUT` → 200, full отдаёт новое имя с новым served hash; delta против до-rename hash несёт ровно `updated_clusters` с переименованной записью без node/link-шума, `current_hash` совпадает с новым hash full; кириллическое имя с `·` проходит round-trip корректно (единственная кракозябра пробы была артефактом shell-кодировки curl, не продукта — воспроизводится `curl --data-binary` с UTF-8 файлом). После пробы кластер возвращён к исходному автоматическому имени, стенд соответствует снимкам.
- Клавиатурная модель легенды: нативный button для rename, остановка всплытия клавиш, `aria-pressed` у layer-toggle; регрессия Enter-on-rename добавлена.
- `maxlength` согласован с API (200 рун); известные API-ошибки rename локализуются вместо сырого английского текста.
- `LinkTooltip` получил `pointer-events:none` с opt-in `pointer-events:auto` у action-кнопок. Без этого ближний план capture был недостижим: wheel/pan попадали в невидимый overlay над canvas. CSS-контракт покрыт тестом.
- Тематический markdown-импорт для стенда чинит реальную ловушку обвязки: `seed-test-data.ps1` теперь явно приводит markdown `content` к строке перед `ConvertTo-Json`; регрессия `test-seed-markdown-json.ps1` зелёная под Windows PowerShell 5.1 (`PASS: markdown seed content serializes as a JSON string`).

## Критерий 7 — фактический прогон

Команда выполнялась из `frontend` против изолированного P11-4 стенда:

```bash
BACKEND_URL=http://127.0.0.1:28083 \
GRAPH_SERVICE_URL=http://127.0.0.1:39091 \
node scripts/capture-p11-4-clusters.mjs http://127.0.0.1:3003/graph
```

Фактический стенд перед прогоном: **124 узла, 392 связи, 8 кластеров, 17 подкластеров, 124/124 узла с cluster_id**. Его точная временная compose-конфигурация приложена как evidence snapshot: [docker-compose.p114.yml](../verify/p11-4-2027-01-02/docker-compose.p114.yml); она нужна потому, что канонический `kg-test` стенд уже занят другими прогонами, а порты/имена у P11-4 стенда отдельные. Все пять файлов ниже — один успешный прогон после пересборки frontend runtime image; журнал — [capture.txt](../agents/screenshots/p11-4-clusters/capture.txt).

| Свидетельство | Наблюдение |
|---|---|
| [zoom-far.png](../agents/screenshots/p11-4-clusters/zoom-far.png) | z≈0.71: заметки — точки без подписей; поле несут имена кластеров и облака |
| [zoom-mid.png](../agents/screenshots/p11-4-clusters/zoom-mid.png) | z≈1.37: видны имена подкластеров и подписи главных/крупных заметок |
| [zoom-near.png](../agents/screenshots/p11-4-clusters/zoom-near.png) | z≈3.30: 30 узлов в кадре, подписи у видимых типов включая dust/debris; облака растворены до слабого остатка |
| [legend-filter.png](../agents/screenshots/p11-4-clusters/legend-filter.png) | компактный кластер `21688ff6-…`: члены горят, не-члены пропускаются отрисовкой; счётчик остаётся `124 nodes · 392 links`, данные не удаляются |
| [list-columns.png](../agents/screenshots/p11-4-clusters/list-columns.png) | список группируется в столбцы по кластерам в цветах кластеров, порядок объяснён явной подписью |

Capture-скрипт намеренно не использует deterministic stable-render override, потому что тот принудительно включал бы все captions и уничтожил предмет проверки семантического зума. Он отказывается от вакуумных свидетельств: без cluster assignments, открытой ghost note form, отсутствующих legend/list элементов или недостижимого z target прогон падает.

## Критерий 9 — фактический замер

Каноническое воспроизведение задокументировано в `COMMANDS.md` на изолированном `kg-test` стенде: `GRAPH_FULL_LIMIT=1000` теперь можно передать через environment override, а `SKIP_AUTH=false` задаётся только на время запуска этого стенда. Фактический запуск шёл на параллельном P11-4 стенде, потому что `kg-test` был занят; его точная compose-конфигурация приложена как [docker-compose.p114.yml](../verify/p11-4-2027-01-02/docker-compose.p114.yml). Команда фактического запуска:

```bash
GRAPH_SERVICE_URL=http://127.0.0.1:39091 \
POSTGRES_CONTAINER=kg-p114-postgres POSTGRES_PORT=25434 \
REDIS_CONTAINER=kg-p114-redis REDIS_PORT=26381 \
GRAPH_SERVICE_CONTAINER=kg-p114-graph-service \
node scripts/testing/measure-p11-4-scale.mjs
```

Скрипт перед замером проверяет, что целевой graph-service действительно запущен с `SKIP_AUTH=false` и тестовым `GRAPH_SERVICE_TRUST_USER_HEADER=true`; иначе он отказывается измерять user-scope. Это конфигурация изолированного стенда, не изменение product-auth.

Результаты из [P11-4-scale-measurement.json](P11-4-scale-measurement.json):

- fixture verified: notes=1000, embeddings=1000, keyword_notes=1000, links=2000;
- cold API run 1: **569.839 ms**, nodes=1000, clusters=10, subclusters=10;
- cold API run 2: **420.360 ms**;
- cold API run 3: **389.340 ms**;
- median cold: **420.360 ms**, max cold: **569.839 ms** — при бюджете 2000 ms;
- warm API cache hit: **38.166 ms**;
- documented `clustering-recalc`: **694.765 ms** end-to-end; лог внутри команды — `10 clusters, 10 subclusters … in 477.1764ms`;
- cleanup выполнен и перепроверен прямым `psql` после завершения: `notes fixture user=0`, `users fixture user=0` (readback `0|0`, при этом тематический визуальный набор остался 124 активными заметками); Redis graph keys были сброшены, оставшиеся ключи — живые heartbeat asynq.

Важная граница честности: это изолированный стенд и синтетическая storage-shaped фикстура, а не production hardware и не Personal-набор. Зато это не in-memory benchmark: запрос идёт через HTTP API graph-service, реальные PostgreSQL и Redis; перед каждым cold run меняется fingerprint входа, поэтому memo не может обслужить запрос старым результатом. Одинаковый served `hash` между cold runs здесь означает детерминированность той же векторной фикстуры, а не memo-hit: fingerprint входа меняется через `updated_at`/`xmin`, а содержимое и итоговая раскладка остаются теми же.

## F5 — замер кластерного слоя

`frontend/src/entities/graph-canvas/lib/light/clusters.perf.test.ts` прогнан отдельно с `--disable-console-intercept`, чтобы числа не потерялись в сводке Vitest. Это JS-orchestration benchmark внутри реального `draw()`, без стоимости настоящей растеризации GPU/canvas; он не подменяет живые снимки критерия 7 и не вводит production performance budget. Кроме масштабных procedural rows в тест добавлена **та же storage-shaped форма**, что у фикстуры критерия 9: 1000 заметок в 10 semantic blobs по 100, 10 измеренных кластеров и 10 подкластеров, ровно 2000 ring-links (`j+1` weight 0.8 и `j+2` weight 0.6). Stable with/without на scale-форме измерены трижды в чередующемся порядке и взяты по медиане, чтобы не принять JIT/cache warm-up за стоимость слоя; прогон выполнялся после завершения parallel Go integration suite, а не под ним.

```text
200 nodes:         without=7.17ms  with-stable=6.25ms  with-unstable=5.48ms  overhead-stable=-0.92ms
500 nodes:         without=12.25ms with-stable=13.27ms with-unstable=13.30ms overhead-stable=+1.02ms
1000 nodes:        without=21.04ms with-stable=26.07ms with-unstable=24.87ms overhead-stable=+5.03ms
1000 scale fixture: without=49.25ms with-stable=54.89ms with-unstable=65.84ms overhead-stable=+5.65ms
```

Граница чтения чисел: это canvas stub и shared Windows machine с уже работающими test/personal стендами, поэтому абсолютные ms не переносятся на production hardware; полезный сигнал — относительный paired overhead в одном прогоне. На точной 1000-note scale-форме stable overhead составил **+5.65 ms/frame (~11.5% от безкластерного прохода)**, sanity-bound теста зелёный. Rasterization и живой кадр дополнительно видны на снимках стенда; отдельного production budget этот прогон не устанавливает.

## Мутации

Полный журнал — [P11-4-mutations.txt](P11-4-mutations.txt). Все 12 мутаций стоят на реальном исполняемом пути и красные:

1. `01-memo-hit-state-repair` — canonical memo-hit без state;
2. `02-grpc-http-cache-boundary` — разделение protocol cache;
3. `03-cache-hit-name-refresh` — свежие automatic names на cache-hit;
4. `04-delta-removed-cluster-metadata` — удаление metadata по string id;
5. `05-cluster-filter-boundary-link` — граничные связи фильтра;
6. `06-cluster-filter-hit-test-recommendations` — hit-test/recommendations вне фильтра;
7. `07-far-plane-caption-ladder` — молчание дальнего плана;
8. `09-cluster-name-overlap` — collision имён кластеров;
9. `10-stale-empty-delta-after-keywords` — stale empty delta после прихода keywords;
10. `11-selection-keeps-cloud-focus` — selection как самостоятельный focus;
11. `08-cluster-layer-order` — реальный порядок cloud/link/node draw calls;
12. `12-preloaded-graph-reactive-identity` — свежая reactive identity после in-place delta merge.

## Проверки после исправлений

Финальный прогон выполнен после rebase на тогдашний `origin/ai-agents @ 1325fbd` и после последующей fast-forward синхронизации с `origin/ai-agents @ 86f971a`; дополнительный внешний коммит `86f971a` затрагивает только доску/index после claim SEC-ACCESS-1 и не влияет на кодовый diff:

- backend `go test ./...` — exit 0;
- graph-service `go test ./...` и `go vet ./...` — exit 0; targeted `go test -tags=integration -p=1 -count=1 ./...` — exit 0 (включая `internal/db` на testcontainers, 50.5 s);
- frontend `npm run test:unit` после финальной benchmark-правки — 188 files, **1990/1990 passed**, exit 0; в выводе остаётся уже задокументированный шум happy-dom `AbortError` при teardown без failing tests (см. [UI-I18N-2](UI-I18N-2-authTitle-autolinks-toggle.md)); в более раннем прогоне того же дерева встречался и уже задокументированный шум `ECONNREFUSED ::1:8080` (см. [UX-6-PAIR-MERGE-1](UX-6-PAIR-MERGE-1-undirected-parallel-links.md));
- `npm run lint` — exit 0; `npm run format:check` — exit 0;
- `npm run check` — 0 errors, 0 warnings в проверяемом объёме (сохраняются известные alias/tsconfig informational warnings SvelteKit);
- `npm run check:circular` — `No circular dependencies found (271 files checked)`;
- `clusters.perf.test.ts` — exit 0, числа F5 выше;
- сторожа: `check-tasks-index` 398 entries, `check-docs-links`, `check-decisions`, `check-board-limits`, `check-board-size`, `check-board.py`, `check-spec-audit-1-register`, `check-doc-audit-2-register`, `check-config-registry`, `check-promises`, `check-event-channel-consistency`, `check-compose-port-exposure`, `check-hooks-active` — exit 0; у `check-board.py` остаются 8 warning-замечаний вне этого diff (старые поля постановок/архив/AI_LOG и кандидаты stale worktree; один дополнительный stale-worktree кандидат появился на машине уже между прогонами);
- `docker compose -f docker-compose.test.yml config` и config приложенного evidence compose — exit 0; `services/graph-service/openAPI.yaml` парсится как OpenAPI 3.0.3, 5 paths;
- Docker frontend/backend/graph-service образы для P11-4 стенда собраны; runtime image/project сверены перед capture после обнаружения ловушки старого контейнера. Capture финальным образом — exit 0.

Полный `check-all.ps1` без `-Quick` не запускался: по правилу доски он выполняется только по запросу/на выпускных воротах. Это не скрывается под видом полного regression.

## Известные границы

- Синтетический scale-fixture удаляется после себя; он не предназначен для ручного просмотра UI.
- Визуальные снимки фиксируют 124-note тематический набор, а не 1000-note scale-fixture: первый проверяет семантический UI, второй — время полного пути. Эти прогоны специально не смешиваются.
- Capture-log содержит одну browser console 404 от favicon fallback; `/favicon.svg` отдаёт 200. Это не графовый API failure и не влияет на свидетельства.
