# P11-4 — разборы ревью

## Ревью №118 — slices 2–4 (DeepSeek, 2027-01-01)

**Вердикт: отклонено; P11-4 не принят.** Backend-прогоны и заявленный объём
slice 2–3 в основном подтверждаются, но slice 4 не выполняет F0, F2, F3 и
критерий 7; отдельно не доказаны сохранность наследования id при memo-хите и
критерий 9 на 1 000 заметках через API. P11-4 остаётся в работе у Devin.

**Предмет:** slice 4 — `6108228`, отчёт
[`P11-4-slice4-implementation-report.md`](P11-4-slice4-implementation-report.md);
slices 2–3 — `c822437`, `d12067a`. Проверка на `8ac3d13` (мой коммит отметки
чтения не меняет код). Slice 1 принят отдельно ревью №117.

### Независимые проверки

- `services/graph-service`: `go test ./... -count=1` — exit 0, 10 пакетов
  `ok`; `go vet ./...` — exit 0. Benchmark движка
  `BenchmarkClusterGraph1000` (3×, один прогон) — ~190,9 мс/оп.
- `frontend`: `npm run test:unit` — 188 файлов, 1971/1971 passed; `npx
  svelte-check --tsconfig ./tsconfig.json` — 0 errors, 0 warnings.
- Временные красные регрессии на `8ac3d13` (файл после прогона удалён):
  фильтр рисует связь к скрытому узлу (`quadraticCurveTo` вызван 1 раз);
  два имени кластеров в одной точке рисуются оба (2 вызова `fillText`);
  `lightCaptionZoomEligible("galaxy", 0.72, …)` возвращает `true`; дельта с
  `removed_clusters: ["c2"]` оставляет в клиенте `["c1","c2"]`.
- Backend-репродукции во временной копии модуля: канонический запрос после
  узкого `?limit` не пишет `clustering:state` (тест падал на ожидании
  состояния); gRPC `GetFullLayout`, прогревший общий `full`-кэш, приводит к
  HTTP cache-hit с `clusters: []`.
- Живой тест-стек только на чтение (`kg-test`): `GET /graph/full` вернул
  124 узла, 385 связей, 8 кластеров, 18 подкластеров. У кластера
  «b-tree индекс · backward-compatible · cache» 6 членов и **6 связей с
  узлами вне кластера**. Данные и Personal-стек не изменялись.
- Полный `check-all.ps1` и Playwright не запускались; их результаты не
  заявляются. Обязательные для ревью сторожа доски/диффа прогоняются в
  коммите с этим разбором.

### Блокеры

1. 🔴 **`/graph` не получает кластерный слой.** Основной пункт навигации
   «Граф» ведёт на `/graph` ([`CockpitLeftPanel.svelte:80-86`](../../frontend/src/widgets/cosmic-cockpit/CockpitLeftPanel.svelte#L80-L86)),
   но там `<GraphCanvas>` получает только `nodes` и `links`
   ([`graph/+page.svelte:450-469`](../../frontend/src/routes/graph/+page.svelte#L450-L469)).
   `clusters`, `subclusters`, `delta` и `onClusterRenamed` не передаются,
   хотя `graphData` из полного ответа их содержит. На `/graph` нет облаков,
   легенды, фильтра, переименования и цветов кластеров. Снимки снимались
   только с `/` (capture-скрипт по умолчанию открывает корень). Нужны
   прокидывание данных и route-тест `/graph`, а не только `/`.

2. 🔴 **F3: фильтр «только этот кластер» неполный.** Видимый набор строится
   в [`renderer-orchestrator.ts:652-663`](../../frontend/src/entities/graph-canvas/lib/renderer-orchestrator.ts#L652-L663),
   но `drawAllLinks` пропускает связь, только если **оба** конца невидимы
   ([`:100-103`](../../frontend/src/entities/graph-canvas/lib/renderer-orchestrator.ts#L100-L103)).
   Поэтому связь члена выбранного кластера с заметкой другого кластера
   остаётся нарисованной. Это видно на
   [`legend-filter.png`](../agents/screenshots/p11-4-clusters/legend-filter.png):
   от шести узлов идут бледные пунктирные нити в пустоту; живой запрос
   подтверждает 6 таких связей у выбранного кластера. Отчёт slice 4
   утверждает обратное — «связи к ним гаснут». Hit-test, drag-and-drop и
   рекомендации также работают по всем `simNodes`
   ([`event-bridge.ts:341-367`](../../frontend/src/features/graph-interaction/event-bridge.ts#L341-L367),
   [`recommendations.ts:41-50`](../../frontend/src/entities/graph-canvas/lib/light/recommendations.ts#L41-L50)),
   а выбранная в списке заметка другого кластера при возврате в граф может
   остаться скрытой. Существующий тест
   [`clusters-integration.test.ts:243-250`](../../frontend/src/entities/graph-canvas/lib/light/clusters-integration.test.ts#L243-L250)
   проверяет только число облаков. Для тумана правило «хотя бы один конец
   видим» закреплено отдельным тестом и должно сохраниться; фильтру нужно
   собственное правило «оба конца видимы» и тесты на связи, hover/click/drag
   и рекомендации. Данные из стора по-прежнему удаляться не должны.

3. 🔴 **F3: имена кластеров и подкластеров не подчиняются правилам
   наложений.** `drawClusterNames` рисует все имена кластеров без
   `measureText` и без проверки занятых областей
   ([`clusters.ts:405-415`](../../frontend/src/entities/graph-canvas/lib/light/clusters.ts#L405-L415));
   проверка есть только для подкластеров
   ([`:418-447`](../../frontend/src/entities/graph-canvas/lib/light/clusters.ts#L418-L447)).
   Имена кластеров не попадают и в общие `labelBoxes`, по которым
   `drawLightCaptions` избегает наложений
   ([`labels.ts:88-92`](../../frontend/src/entities/graph-canvas/lib/light/labels.ts#L88-L92)).
   На [`zoom-far.png`](../agents/screenshots/p11-4-clusters/zoom-far.png)
   видны наложения имён областей на подписи заметок (например,
   `kitchen safety · knife · knife skills` и `Seed galaxy 092`). Временный
   тест с двумя именами в одной точке даёт 2 вызова `fillText` вместо 1.
   Постановка F3 прямо требует, чтобы названия не накладывались по
   действующим правилам подписей.

4. 🔴 **F0 и критерий 7: лестница подписей включена без кластеров и
   подписывает заметки на дальнем плане.** `lightCaptionZoomEligible`
   безусловно возвращает `true` для `galaxy`
   ([`labels.ts:61-70`](../../frontend/src/entities/graph-canvas/lib/light/labels.ts#L61-L70)),
   а `drawAllNodes` применяет лестницу для любого light-вида, независимо от
   наличия `clusterModel` и `disableVariation`
   ([`renderer-orchestrator.ts:465-481`](../../frontend/src/entities/graph-canvas/lib/renderer-orchestrator.ts#L465-L481)).
   Это нарушает F0: без кластерных данных подписи должны остаться прежними.
   На дальнем плане таблица «Показ на графе» требует «заметки — мелкие точки
   без подписей», а `zoom-far.png` показывает множество `Seed galaxy …`.
   Тесты [`caption-ladder.test.ts:14-17`](../../frontend/src/entities/graph-canvas/lib/light/caption-ladder.test.ts#L14-L17)
   и [`clusters-integration.test.ts:174-214`](../../frontend/src/entities/graph-canvas/lib/light/clusters-integration.test.ts#L174-L214)
   закрепили неверное ожидание «галактика подписана всегда» и потому зелёные.
   Временный тест на `galaxy` при z=0.72 падает. Нужно: лестницу включать
   только при наличии кластеров (либо сохранять прежнее поведение
   `lightCaptionZoomEligible` вне кластерного режима), на дальнем плане не
   подписывать заметки в покое; интерактивные подписи hover/selection/search
   можно сохранить. Тесты переписать по таблице, а не по текущему коду.

5. 🔴 **Дельта не удаляет кластеры и подкластеры из клиентского состояния.**
   Бэкенд отдаёт `removed_clusters`/`removed_subclusters` как `[]string`
   ([`layout.go:83-88`](../../services/graph-service/internal/engine/layout.go#L83-L88));
   это закреплено тестом
   [`clustering_layout_test.go:90`](../../services/graph-service/internal/engine/clustering_layout_test.go#L90).
   Фронтенд типизирует их как `ClusterMetadata[]`
   ([`graph.ts:364-369`](../../frontend/src/shared/api/graph.ts#L364-L369))
   и удаляет `map.delete(c.id)`
   ([`PreloadService.ts:324`](../../frontend/src/shared/services/PreloadService.ts#L324)).
   У строки `c.id === undefined`, поэтому запись остаётся навсегда. В
   временном тесте `removed_clusters: ["c2"]` оставляет `["c1","c2"]`.
   Призрачный кластер остаётся в легенде и может скрыть весь граф при
   выбранном фильтре. Нужно исправить контракт и добавить тесты
   add/update/remove для обоих уровней.

6. 🔴 **Наследование id и переименования могут потеряться: `persist=false`
   мемоизируется как обычный результат.** `compute` сначала читает
   `clustering:result`, а `SaveClusteringState` вызывается только внутри
   `computeFresh` ([`service.go:75-106`](../../services/graph-service/internal/clustering/service.go#L75-L106),
   [`service.go:148-157`](../../services/graph-service/internal/clustering/service.go#L148-L157)).
   `resolveLimit` считает `?limit` ниже настроенного cap неканоническим даже
   тогда, когда заметок меньше лимита
   ([`http_server.go:237-244`](../../services/graph-service/internal/api/http_server.go#L237-L244)).
   Пример: 2 заметки, `full_limit=500`, запрос `/graph/full?limit=2` даёт
   тот же `inputHash`, что и канонический, но `persist=false`; следующий
   обычный `/graph/full` получает memo-hit и не создаёт
   `clustering:state:{scope}`. Тот же эффект возникает, если
   `SaveClusteringResult` прошёл, а `SaveClusteringState` временно упал.
   Временный Go-тест `TestReviewPersistLostOnMemoHit` падал с сообщением о
   отсутствии канонического состояния. После TTL результата (900 с) наследование
   идёт от пустого/старого состояния — id могут смениться вопреки
   наследованию, а привязанное имя потеряться. Это критерии 2 и 5. Нужно
   либо не отдавать неканонический
   результат как канонический memo, либо сохранять state на каноническом
   cache-hit, с тестами обоих сценариев.

7. 🔴 **Критерий 9 не доказан в объёме «1 000 заметок через API».** В
   конфиге `full_limit = 500`
   ([`config/graph_service.json:5`](../../config/graph_service.json#L5),
   [`knowledge-graph.config.json:246`](../../knowledge-graph.config.json#L246)),
   и `LimitGraph` применяется до кластеризации в full/public/delta и
   фоновом пересчёте. На графе из 1000 заметок API обрезает его до 500 до
   кластеризации: остальные заметки в выдачу не попадают и не
   кластеризуются. Benchmark
   [`clustering_bench_test.go:70-82`](../../services/graph-service/internal/engine/clustering_bench_test.go#L70-L82)
   меряет только чистый `ClusterGraph` — без БД, Redis, имён и HTTP;
   `recomputeBudget` также охватывает только движок. План F5 требует замер
   «на бэкенде вместе с API», а отчёт говорит «~180 мс» и объявляет
   критерий закрытым. Подтверждён лишь порядок ~191 мс для движка. Нужен
   замер полного пути на изолированном стенде с поднятым для теста лимитом
   (или явное решение владельца об ином объёме) и честная запись границ.

### Важное

- 🟡 **F2: выбранная заметка не приглушает облака.** `dimMix` берётся из
  `lightFrame.focusMix`, который в `GraphCanvas` следует только за
  `hoveredNodeId` ([`GraphCanvas.svelte:766-779`](../../frontend/src/widgets/graph-canvas/GraphCanvas.svelte#L766-L779));
  `selectedId` лишь включает ветку `focused`
  ([`renderer-orchestrator.ts:668-695`](../../frontend/src/entities/graph-canvas/lib/renderer-orchestrator.ts#L668-L695)),
  но при `focusMix=0` даёт `dimMix=0`. После ухода курсора выбранная заметка
  перестаёт приглушать облака. Нужен отдельный вклад выбора и тест «selected
  without hover».
- 🟡 **Геометрия имён замирает после дельты.** Инкрементальная дельта
  перезапускает симуляцию и выставляет `state.stable=false`
  ([`delta.ts:446-451`](../../frontend/src/entities/graph-canvas/lib/delta.ts#L446-L451)),
  но `GraphCanvas` в delta-эффекте не сбрасывает `graphStable`
  ([`:1141-1185`](../../frontend/src/widgets/graph-canvas/GraphCanvas.svelte#L1141-L1185)).
  В кадр публикуется `simulationStable=true`, и кэш
  [`clusters.ts:245-265`](../../frontend/src/entities/graph-canvas/lib/light/clusters.ts#L245-L265)
  может переиспользовать старые центроиды во время reheat. Нужно сбрасывать
  `graphStable` при любом перезапуске/перестройке симуляции и проверить
  движущиеся имена после реальной дельты.
- 🟡 **gRPC травит общий HTTP-кэш раскладкой без кластеров.** gRPC
  `GetFullLayout`/`GetDelta` пишут `full:{scope}` и снимки, не вызывая
  clustering ([`grpc_server.go:147-179`](../../services/graph-service/internal/api/grpc_server.go#L147-L179),
  [`grpc_server.go:252-297`](../../services/graph-service/internal/api/grpc_server.go#L252-L297)),
  а HTTP `/graph/full` читает этот же ключ и выходит до `applyClustering`
  ([`http_server.go:265-270`](../../services/graph-service/internal/api/http_server.go#L265-L270)).
  Временный тест: после gRPC-вызова HTTP cache-hit отдаёт `clusters: []`.
  Сейчас gRPC-клиентов layout нет, поэтому важное, а не подтверждённый
  пользовательский блокер; но контракт общего кэша нарушен. Нужно либо
  кластеризовать gRPC-путь, либо не делить с ним кэш.
- 🟡 **Автоматические имена могут отдаваться старыми до 300 с.** HTTP
  отдаёт `full`-кэш до вызова `clustering`
  ([`http_server.go:265-270`](../../services/graph-service/internal/api/http_server.go#L265-L270)),
  хотя `attachNames` свеж только внутри `ComputeForGraph`
  ([`service.go:108-115`](../../services/graph-service/internal/clustering/service.go#L108-L115)).
  Worker, пересчитавший `note_keywords`, события не публикует
  ([`worker.go:197-204`](../../backend/internal/infrastructure/queue/worker.go#L197-L204)).
  Итог: после правки заметки, если `full` успел закэшироваться до окончания
  NLP, новые имена не видны до TTL 300 с. Нужна инвалидация по завершении
  переизвлечения ключей или отдельный слой имён вне layout-кэша.
- 🟡 **Classic с кластерами меняет список.** `clusterColumns` строится по
  наличию метаданных и не проверяет `isLightStyle()`
  ([`+page.svelte:81-90`](../../frontend/src/routes/+page.svelte#L81-L90),
  [`cluster-list.ts:56-62`](../../frontend/src/features/home-page/cluster-list.ts#L56-L62)).
  [`VISUAL_LANGUAGE.md:57-61`](../product/VISUAL_LANGUAGE.md#L57-L61) требует,
  чтобы classic не менялся. Нужен classic+clusters тест и гейт по стилю,
  если следовать зафиксированной границе.
- 🟡 **`Sort by` в кластерном списке ни на что не влияет.**
  Контрол сортировки остаётся видимым
  ([`+page.svelte:304-318`](../../frontend/src/routes/+page.svelte#L304-L318)),
  но `groupNotesByCluster` всегда сортирует по фиксированному рангу типа и
  заголовку ([`cluster-list.ts:79-83`](../../frontend/src/features/home-page/cluster-list.ts#L79-L83)).
  Либо применить выбранную сортировку к столбцам/внутри, либо скрыть/
  заблокировать контрол с пояснением.
- 🟡 **Отчёт slice 4 не соответствует фактическим доказательствам.**
  Раздел «Доказательства на стенде» говорит о 44 узлах, 6 кластерах и 13
  подкластерах и z≈0.72/1.37/3.56
  ([`P11-4-slice4-implementation-report.md:228-250`](P11-4-slice4-implementation-report.md#L228-L250)),
  тогда как снимки и [`MANUAL_TEST_FEEDBACK.md`](../agents/MANUAL_TEST_FEEDBACK.md)
  показывают 124 узла, 385 связей, 8/18 кластеров/подкластеров; живой API
  это подтверждает. Нужно описать именно тот прогон, с которого
  сняты приложенные пять файлов, и не подменять его ранним.
  Заявленный тест «порядок слоёв» в `clusters*.test.ts` отдельно не
  проверяет относительный порядок вызовов тумана/связей/узлов; тест
  присутствия градиентов этого не доказывает.
- 🟡 **`openAPI.yaml` остался не обновлён.** Пункт постановки об API
  требует контракт в `openAPI.yaml` вместе с кодом; исполнитель записал
  сознательное отклонение в отчёте slice 3. `API_EN.md` обновлён, но
  решение владельца об исключении или контракт graph-service в подходящем
  OpenAPI-файле отсутствуют. Пункт остаётся незакрытым, а не «принятым по
  умолчанию».

### Неблокирующие замечания

- 🟢 `PUT /graph/clusters/{id}/name` проверяет только, что scope не
  `public`, но не проверяет принадлежность `id` текущему разбиению и
  возвращает 200 с записью сиротской строки
  ([`http_server_clusters.go:54-65`](../../services/graph-service/internal/api/http_server_clusters.go#L54-L65)).
  Для контракта «id из своего scope» стоит валидировать id и покрыть тестом.
- 🟢 В легенде строка с `role=button` слушает только Enter, а вложенная
  кнопка карандаша при Enter сначала всплывает в строку и может переключить
  фильтр ([`ClusterLegend.svelte:101-109`](../../frontend/src/features/graph-ui/ClusterLegend.svelte#L101-L109),
  [`ClusterLegend.svelte:184-210`](../../frontend/src/features/graph-ui/ClusterLegend.svelte#L184-L210)).
  Лучше нативные кнопки/`aria-pressed` и остановка всплытия клавиш.
- 🟢 Поле переименования ограничено `maxlength=80`, хотя API принимает
  200 рун; ошибки API показываются как пришли (английский текст) — стоит
  согласовать лимит и локализовать сообщения.

### Что подтверждено

- Engine и чистая модель весов; детерминизм, два уровня, вложенность,
  наследование id, `links.weight` вне `w` — по коду и тестам замечаний нет.
- Slice 2: раздача `cluster_id`/`subcluster_id` и списков в full/public/
  delta, дельта членства, Redis-мемо и состояние, событийный debounce,
  команда `clustering-recalc` — основные пути корректны; backend-тесты и
  vet зелёные.
- Slice 3: TF-IDF по леммам, поверхностная форма, наследование
  пользовательского имени, endpoint и миграция — реализованы; замечания
  выше относятся к границам кэша, валидации и доказательствам критерия 9.
- Frontend: единый resolver цвета, additive-облака под связями, порядок
  отрисовки в коде верен, легенда/слой/переименование/list-группировка
  существуют, unit/svelte-check зелёные. Но зелёный сьют не отменяет
  перечисленные расхождения с F0/F2/F3 и критерием 7.

### Что нужно для повторного ревью

Закрыть все 🔴 с красными регрессиями до исправления, переписать
закреплённые неверные ожидания подписей, добавить `/graph`-тест, тесты
фильтра связей/интеракций, наложений, удаления метаданных дельтой и
сохранения state при memo-hit. Обновить отчёт фактическим стендом и
доказательством критерия 9; по `openAPI.yaml` получить решение владельца
или оформить контракт. После исправлений — новый полный прогон затронутых
слоёв и повторное ревью.

---

## Ревью №117 — slice 1 engine (DeepSeek, 2027-01-01)

**Вердикт: slice 1 engine принят; P11-4 в целом не закрыт и возвращается в работу.**

**Предмет:** `e72ba6c` (engine core), отчёт
[`P11-4-slice1-implementation-report.md`](P11-4-slice1-implementation-report.md);
проверка на `HEAD = a208aba`. Personal-стек и продуктовые данные не затрагивались.

### Что принято в slice 1

- `services/graph-service` `go test ./... -count=1` — exit 0; `go vet ./...` —
  exit 0; `go test ./internal/engine ./internal/config -count=10` — ok.
- Независимо проверены две мутации реального пути: `links.weight` в
  `relationalContribution` — `TestBuildClusteringEdgesLinkWeightIsIgnored`
  красный; строгий порог `sim <=` — `TestBuildClusteringEdgesThresholdBoundaryIsInclusive`
  красный; файлы восстановлены.
- По коду подтверждены заявленные свойства ядра: неориентированная пара,
  `links.weight` не читается, автоматическая связь одна ребро не создаёт, ручная
  связь может, kNN-фронтир с включительным порогом, max вместо суммы по паре,
  детерминированный Louvain с seed, два первых продуктовых слоя, наследование
  id one-to-one по пересечению и детерминированные UUID-образные новые id,
  containment подкластеров.
- Изменения конфигурации `graph_service.clustering.*` — JSON-only, pointer-
  семантика missing/явный ноль; тесты конфигурации зелёные.

### Почему P11-4 не закрыт

Slice 1 — только in-memory engine. В отчёте прямо перечислены остатки:

- API `/graph/full`/дельта и поля `cluster_id`/`subcluster_id` — не сделаны;
- хранение прежнего разбиения, Redis-кэш и пересчёт по событиям — не сделаны;
- имена кластеров/подкластеров и переименование — не сделаны;
- команда принудительного пересчёта — не сделана;
- отрисовка на графе: цветные области, семантический масштаб, легенда и фильтр —
  не сделаны (критерий 7 постановки, тест отрисовки и снимки отсутствуют);
- замер на 1 000 заметках (критерий 9) — не выполнен; заявленная сложность
  текущего semantic frontier — `O(n²·dim)`/`O(n²)`.

Следовательно, критерии 5, 7, 8, 9 и 10 постановки P11-4 в этой сдаче не
закрыты; `P11-4` нельзя переносить в архив. Slice 1 принимается как этап, а
остальные slices остаются в P11-4 (1.0).

### Когда планировался фронт кластеров

Фронт не делали в slice 1, и он не переносился в `P11-4-TAIL` (там только
исследование малых кластеров после 1.0). Хронология:

- решение 67 (2026-09-26) включило P11-4 в состав 1.0;
- решение 79 (2026-09-27) утвердило кластеры в 1.0: цветные области под
  узлами, два уровня, семантический масштаб, имена по уровню; пересчёт сам,
  кнопки нет; глубина вложенности — потом;
- постановка P11-4 от 2026-09-27 содержит раздел «Показ на графе» и критерий 7
  (тест отрисовки, снимки «далеко/средне/близко» в `MANUAL_TEST_FEEDBACK.md`);
- в текущем P11-4-TAIL от 2027-01-01 зафиксировано только последующее
  исследование малых кластеров и их отображения после 1.0 — это не замена
  фронту P11-4;
- отчёт slice 1 от 2027-01-01 явно относит UI/масштаб к следующим slices;
  отдельной даты/решения о переносе фронта за пределы 1.0 в документах нет.

**Итог:** slice 1 принят (ревью №117); P11-4 остаётся в работе на 1.0 до
выполнения остальных slices, включая фронт кластеров.
