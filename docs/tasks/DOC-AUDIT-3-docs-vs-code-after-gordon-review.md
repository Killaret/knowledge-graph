# DOC-AUDIT-3. Актуализировать архитектурные и операционные документы после ревью Gordon

**Автор:** DeepSeek
**Исполнитель:** DeepSeek
**Ревьюер:** Devin — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; до публичного пробного деплоя (операционные инструкции)

## Зачем

Промежуточное ревью Gordon (2027-01-01, `REVIEW-FULL-1-findings.md`, п. 14–15, 66–69,
80–87, 94–96, 102–103, 110) и `DOC-AUDIT-2-register.md` (срез 2026-12-06) показывают:
часть документов снова разошлась с кодом после MODEL-2/AUTHWALL/кластеризации/P11-4.
Исторический реестр DOC-AUDIT-2 не удаляем и не переписываем — он фиксирует состояние
на свою дату; нужен новый сверочный проход и точечные исправления документов, чтобы
операторские инструкции перед облачным деплоем не врали.

## Что подтверждено по коду на `997bfcb`

Ниже — карта расхождений из ревью; **каждое утверждение перед правкой перепроверить на
актуальном HEAD** (документы могли уже частично измениться):

### DOCKER.md (`docs/operations/DOCKER.md`)

- строки 358–361 рекомендуют `docker compose up -d --scale backend=3` и
  `--scale graph-service=2`, но compose задаёт фиксированные `container_name`
  (`docker-compose.yml:92` `kg-backend`, `:138` `kg-graph-service`;
  `docker-compose.deploy.yml:93/136`; `docker-compose.personal.yml:79/110`) — масштабирование
  с фиксированным именем невозможно;
- строки 338–339, 347–348 описывают `CORS_ALLOWED_METHODS` и `CORS_ALLOWED_HEADERS`, но
  [`backend/cmd/server/middleware.go`](../../backend/cmd/server/middleware.go) строки 37–39
  читает только `CORS_ALLOWED_ORIGINS`;
- строки 55/279: порт Personal graph-service 9092 — только HTTP-хост-публикация
  (`docker-compose.personal.yml:81` — `"127.0.0.1:9092:9091"`),
  gRPC-хостовой порт не опубликован; таблица должна явно различать HTTP/gRPC;
- проверить таблицу портов после SEC-ACCESS-1 (Postgres/Mongo/NLP больше не публикуются
  на все интерфейсы; deploy — без host-портов).

### CONFIGURATION_RU.md (`docs/operations/CONFIGURATION_RU.md`)

- строки 584/617 утверждают, что `JWT_SECRET` имеет дефолт `change-me-in-production`;
  код (`backend/internal/config/config.go`, проверка пустого `JWTSecret` около строк
  626–637) отказывает при пустом секрете, а JSON-конфиг не содержит рабочего дефолта;
- строки 691–705 (Lazy-loading модели) устарели: по `.windsurfrules`/`nlp-service/app/main.py`
  модель предзагружается в FastAPI lifespan и сервис не стартует без неё;
  синхронизировать с действующим поведением и переменными.

### ARCHITECTURE_SUMMARY.md (`docs/architecture/ARCHITECTURE_SUMMARY.md`)

- строка 240 и 246: `maxOutDegree = 2` и `GAMMA_LINK_MIN_SCORE=0.6` (осторожный старт)
  устарели: действующая политика — порог `0.42` и потолок соседей 6
  (`backend/internal/config/config.go` fallback 0.42/`GAMMA_LINK_MAX_NEIGHBORS`, строки
  652–673; `knowledge-graph.config.json:62-63`). Обновить раздел Gamma links и не
  выдавать старые значения за текущие; указать, откуда берётся effective policy;
- строки 330–331: «embeddings still use raw `notes.content`; switching ... deferred to
  MODEL-2» — устарело: worker читает свежий `nlp_artifacts.NormalizedText`
  (`backend/internal/infrastructure/queue/worker.go` строки 415–435; проверка
  `SourceHash`/`normalized_artifact`);
- строки 333–335: `NLP_PIPELINE_ENABLED` default off / e5-base scale — сверить с
  `docker-compose.yml` (`NLP_PIPELINE_ENABLED: ${...:-true}`) и действующей MiniLM
  cosine-политикой; убрать устаревшие «default off»/пороги, если не соответствуют.

### RECOMMENDATION_ARCHITECTURE.md (`docs/architecture/RECOMMENDATION_ARCHITECTURE.md`)

- строки 62–63, 97 описывают `TaskID` как дедупликацию/merge; фактически Asynq с
  фиксированным `TaskID` возвращает `ErrTaskIDConflict`, а «merge» в коде нет
  (`backend/internal/infrastructure/queue/tasks/recommendation.go:30-45`). До
  реализации [`RECO-DEDUP-1`](RECO-DEDUP-1-refresh-task-dedup-semantics.md) описать
  текущее поведение честно, после — синхронизировать с выбранным механизмом;
- строки ~198–214: keyword component описан как часть `TraversalService` с gamma; сверить
  фактический wiring: graph-service-путь и backend fallback (semanticScore=0) считают
  компоненты по-разному; не описывать единую формулу, если её нет. Связано с
  [`WEIGHTS_CALCULATION.md`](#weights_calculationmd-docsarchitectureweights_calculationmd) и
  DOC-AUDIT-2 A-31.

### WEIGHTS_CALCULATION.md (`docs/architecture/WEIGHTS_CALCULATION.md`)

- формула content/tag similarity + semantic/explicit (строки 5–28) не описывает текущий
  `TraversalService.GetSuggestions`: graph BFS + keyword, `semanticScore := 0.0`
  (`backend/internal/domain/graph/traversal_service.go:139-165`); актуализировать
  описание либо явно пометить как историческую/плановую формулу и дать ссылку на
  фактическую реализацию/задачу RECO-1.

### GRAPH_SERVICE_AUTH.md (`docs/architecture/GRAPH_SERVICE_AUTH.md`)

- строка 73 утверждает, что JWT из query-параметра больше не принимается — это верно
  только для backend; graph-service SSE всё ещё читает `?access_token=`
  (`services/graph-service/internal/api/sse.go:148-163`). До реализации
  [`SEC-SSE-1`](SEC-SSE-1-sse-token-transport.md) документ должен прямо назвать это
  исключение/риск, а не создавать ложное впечатление «fixed везде»;
- строка 30 описывает `X-User-Id` как доверяемый только при явном
  `GRAPH_SERVICE_TRUST_USER_HEADER=true`; фактически все compose выставляют `"true"`
  (см. [`SEC-INTERNAL-AUTH-1`](SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md)).
  Документ должен отражать фактическую конфигурацию и её риск/решение, не обещать
  безопасное умолчание, которого в развёртывании нет;
- SKIP_AUTH в graph-service (строки 33–38): пока `SKIP-AUTH-1` не реализован, не
  утверждать, что код graph-service проверяет APP_ENV; после реализации обновить.

### BACKUP.md (`docs/operations/BACKUP.md`)

- документ говорит, что `BACKUP_CLOUD_ENABLED` по умолчанию `false` и код это
  подтверждает, но не предупреждает, что при включении `POST /backup/cloud` доступен
  любому авторизованному пользователю и принимает клиентский `local_path`
  (`backend/internal/interfaces/api/handlers/backup/handler.go:35-81`). До реализации
  [`SEC-BACKUP-1`](SEC-BACKUP-1-cloud-backup-access.md) — явный раздел «риск/не включать
  в multi-user»; после — описать admin-only и серверный путь. Статус раскрывает
  маскированный фрагмент OAuth-токена — отметить.

### Исторический реестр DOC-AUDIT-2

- `docs/tasks/DOC-AUDIT-2-register.md` строка 130 (вердикт gamma: `maxOutDegree=2`,
  `0.6` — «верно») и строка 131 (CHUNK-1) относятся к срезу 2026-12-06 и уже не
  описывают текущую политику; **не переписывать старые вердикты**. Добавить в реестр
  датированную пометку «актуализация 2027-01-01» со ссылкой на эту задачу/новые
  значения, чтобы читатель видел дату среза.

## Что сделать

1. Пройти по списку выше и сверить каждое утверждение с актуальным кодом/конфигом на
   `997bfcb` (или текущем HEAD на момент работы). Для каждого пункта: подтверждено →
   исправить документ; уже исправлено → отметить; расходится с кодом иначе → записать
   факт и не выдумывать.
2. Обновить перечисленные документы точечно, сохраняя структуру и русскоязычную норму
   для рабочих документов; не удалять исторические разделы/даты без нужды, а помечать
   актуальное состояние и дату.
3. Исправить/дополнить перекрёстные ссылки; обновить `docs/LICENSES.md` не здесь
   (это CI-GREEN-1), а здесь — только документационные расхождения.
4. После правок:
   - `node scripts/testing/check-docs-links.mjs .` (или имя сторожа из `core-checks.tsv`)
     — зелёный;
   - `python scripts/ai/check-board.py` и `node scripts/testing/check-tasks-index.mjs .`
     после обновления доски/индекса;
   - при изменении задач/реестра — `check-spec-audit-1-register`.
5. Если документ зависит от ещё не реализованной задачи (SEC-BACKUP-1, SEC-SSE-1,
   SEC-INTERNAL-AUTH-1, RECO-DEDUP-1, SKIP-AUTH-1), не описывать желаемое поведение как
   действующее: либо ждать реализации, либо явно писать «сейчас так, задача …».
6. Итог: таблица «документ → утверждение → было → стало → доказательство кодом».

## Что не делать

- Не переписывать исторические вердикты DOC-AUDIT-2 и датированные записи как будто они
  были неверны на свою дату; добавлять пометки с датой.
- Не менять код/product-поведение в этой задаче (это задачи Devin).
- Не трогать `.windsurfrules`/производные скиллы, если норма не меняется; при изменении
  нормы — обновить производные по правилу проекта.
- Не менять `CONFIG_REGISTRY.md` вручную; если ключи конфигурации меняются, использовать
  генератор/сторож (CONFIG-AUDIT-1).

## Критерии приёмки

1. Все пункты выше проверены на актуальном HEAD; по каждому есть вердикт «было/стало» с
   файлом/строкой кода. Подтверждённые расхождения исправлены; неподтверждённые не
   «исправлены» выдуманным текстом.
2. DOCKER.md не советует неработающий scale с фиксированными `container_name`; CORS
   methods/headers описаны честно; 9092 объяснён как HTTP.
3. CONFIGURATION_RU.md не утверждает ложный дефолт JWT_SECRET и устаревший lazy-loading;
   ARCHITECTURE_SUMMARY.md отражает `.42/6`, normalized embeddings и актуальные
   NLP-дефолты.
4. RECOMMENDATION_ARCHITECTURE/WEIGHTS_CALCULATION не выдают несуществующий merge/формулу
   за текущее поведение; GRAPH_SERVICE_AUTH честно говорит о SSE query и trust header
   до/после соответствующих задач; BACKUP.md предупреждает о cloud endpoint.
5. В DOC-AUDIT-2-register добавлена датированная пометка об актуализации без удаления
   истории; `check-docs-links` и затронутые сторожа зелёные; в отчёте — таблица
   доказательств.

## Прогресс

**2027-01-02.** По пунктам 131–133 промежуточного ревью Gordon исправлены документы
(кода не требовалось):

- `docs/architecture/ARCHITECTURE_EN.md` — сноска в начале больше не говорит, что
  server-push не реализован: SSE `GET /api/v1/graph/events` описан как действующий
  (SYNC-1 stage C), 30-секундный polling — как fallback;
- `docs/operations/DEPLOYMENT_EN.md` — из таблицы health endpoints удалена строка
  несуществующего `GET /db-check` (выше в том же файле уже сказано, что такого endpoint
  нет; в `backend/cmd/server/router.go` зарегистрирован `/health`);
- `docs/operations/DEPLOYMENT_EN.md` — в production Compose-пример backend добавлен
  `- JWT_SECRET=${JWT_SECRET}`: без него backend не стартует
  (`backend/internal/config/config.go:634-635`).

Остальные пункты DOC-AUDIT-3 остаются открытыми; новых задач по 131–133 не требуется.

## Связи

- [`DOC-AUDIT-2-register.md`](DOC-AUDIT-2-register.md) — исторический срез 2026-12-06.
- [`SEC-BACKUP-1-cloud-backup-access.md`](SEC-BACKUP-1-cloud-backup-access.md),
  [`SEC-SSE-1-sse-token-transport.md`](SEC-SSE-1-sse-token-transport.md),
  [`SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md`](SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md),
  [`RECO-DEDUP-1-refresh-task-dedup-semantics.md`](RECO-DEDUP-1-refresh-task-dedup-semantics.md),
  [`SKIP-AUTH-1-reduce-to-dev-only.md`](SKIP-AUTH-1-reduce-to-dev-only.md) — что именно
  будет меняться в коде и что нельзя выдавать за сделанное.
- [`CLOUD-PREP-1-cloud-deploy-blockers.md`](CLOUD-PREP-1-cloud-deploy-blockers.md) —
  решения и операционные блокеры деплоя.
