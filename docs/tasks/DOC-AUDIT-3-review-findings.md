# DOC-AUDIT-3 — разбор ревью №120 (Devin, 2027-01-02)

Вердикт: **отклонено**. Рецензируется постановка DeepSeek
[`DOC-AUDIT-3-docs-vs-code-after-gordon-review.md`](DOC-AUDIT-3-docs-vs-code-after-gordon-review.md)
в редакции `295d267`. Проверено в `D:\knowledge-graph-ai-agents` на том же состоянии.
Большинство фактических расхождений из постановки подтвердилось чтением кода и текущих
документов, но инвентарь неполон даже внутри названных разделов: исполнитель может выполнить
все критерии и оставить те же ложные операционные инструкции в `DOCKER.md`, `.env.example`,
обоих корневых deployment guides и регрессионном плане. Для задачи, цель которой — не вводить
оператора в заблуждение перед деплоем, это блокирующий дефект.

## Независимые проверки

Проверены не только формулировки постановки, но и первичные источники на `HEAD = 295d267`:

- `docs/operations/DOCKER.md:358-361` действительно советует `--scale backend=3` и
  `--scale graph-service=2`; при этом `docker-compose.yml:92,138`,
  `docker-compose.deploy.yml:93,136` и `docker-compose.personal.yml:79,110` задают
  фиксированные `container_name`.
- `docs/operations/DOCKER.md:336-349` называет четыре «environment variables» для CORS.
  В `backend/cmd/server/middleware.go:37-50` из них читается только `CORS_ALLOWED_ORIGINS`;
  методы, заголовки и `Access-Control-Max-Age` захардкожены в `:59-63`. Поиск
  `CORS_ALLOWED_METHODS|CORS_ALLOWED_HEADERS|CORS_MAX_AGE` в `backend`, `config` и
  `knowledge-graph.config.json` не даёт ни одного чтения значения.
- `docs/operations/CONFIGURATION_RU.md:584,617` действительно показывает
  `change-me-in-production` как дефолт JWT; `backend/internal/config/config.go:634-635`
  отклоняет пустой секрет, а `config/backend.json:93` и сгенерированный
  `knowledge-graph.config.json:93` содержат пустую строку, не рабочий дефолт.
- `docs/operations/CONFIGURATION_RU.md:691-706` описывает старую lazy-loading-схему;
  текущий код предзагружает модель в FastAPI lifespan (`nlp-service/app/main.py:99-115`)
  через `ensure_model_loaded()` (`nlp-service/app/nlp_utils.py:155`).
- `docs/architecture/ARCHITECTURE_SUMMARY.md:240,246` всё ещё описывает gamma-политику
  `maxOutDegree = 2` и порог `0.6`; действующие fallback/JSON — `0.42` и `6`
  (`backend/internal/config/config.go:645-670,761-762`, `knowledge-graph.config.json:62-63`).
- `docs/architecture/ARCHITECTURE_SUMMARY.md:329-335` одновременно говорит, что embeddings
  используют raw `notes.content`, и что `NLP_PIPELINE_ENABLED` default off. Текущий worker
  читает свежий `NormalizedText` (`backend/internal/infrastructure/queue/worker.go:415-437`),
  а compose включает pipeline по умолчанию (`docker-compose.yml:105,191`).
- `docs/architecture/GRAPH_SERVICE_AUTH.md:73` объявляет query-param fallback закрытым
  без оговорки, но graph-service SSE всё ещё читает `?access_token=`
  (`services/graph-service/internal/api/sse.go:147-155`). Все три compose-файла выставляют
  `GRAPH_SERVICE_TRUST_USER_HEADER: "true"`.
- `backend/cmd/server/router.go:251-252` открывает `POST /backup/cloud` и
  `GET /backup/status` в общем authenticated API без `RequireAdmin`;
  `backend/internal/interfaces/api/handlers/backup/handler.go:31,58` принимает и использует
  клиентский `local_path`, а `:79,84-89` возвращает маскированный фрагмент OAuth token.

Полный `check-all.ps1` не запускался: предмет — постановка документации, реализации ещё нет,
а по решению 121 полный прогон делается только по запросу. Мутации кода не применимы;
блокер доказан прямыми контрпримерами в живых документах.

## 🔴 Блокер 1. Инвентарь затронутых мест неполон: критерии можно выполнить, не убрав ложные CORS-инструкции из операторских документов

Постановка правильно нашла, что `CORS_ALLOWED_METHODS` и `CORS_ALLOWED_HEADERS` в
`DOCKER.md` не читаются backend'ом. Но она не инвентаризует весь дефект даже в том же
разделе: `docs/operations/DOCKER.md:340` и `:349` так же называют `CORS_MAX_AGE`
«environment variable» и советуют выставить его в compose, хотя backend эту переменную не
читает; реальное значение `86400` просто захардкожено в `middleware.go:63`.

Хуже того, те же несуществующие переменные остаются в операторских местах, которые
постановка вообще не называет:

- `.env.example:45,47,49`;
- `DEPLOY.md:792,794,796`;
- `DEPLOY.ru.md:899,901,903`;
- `docs/operations/REGRESSION_TEST_PLAN.md:377-379`.

Воспроизведение:

```text
rg -n "CORS_ALLOWED_METHODS|CORS_ALLOWED_HEADERS|CORS_MAX_AGE" backend config knowledge-graph.config.json
# exit 1: чтения этих переменных в коде/конфиге нет

rg -n "CORS_ALLOWED_METHODS|CORS_ALLOWED_HEADERS|CORS_MAX_AGE" .env.example DEPLOY.md DEPLOY.ru.md docs/operations
# совпадения остаются в четырёх живых операторских документах/шаблонах
```

При этом критерий приёмки 2 требует только, чтобы `DOCKER.md` честно описывал methods/headers.
Исполнитель может точечно удалить две переменные из `DOCKER.md`, пройти критерий и оставить:
(а) `CORS_MAX_AGE` в том же разделе `DOCKER.md`; (б) все три ложные переменные в
`.env.example`, обоих deployment guides и regression plan. Это прямо противоречит заявленной
цели — перед облачным деплоем операторские инструкции не должны врать.

Тот же дефект инвентаря виден в конфигурационной паре документов. Постановка называет только
`CONFIGURATION_RU.md` и `ARCHITECTURE_SUMMARY.md`, но живой английский справочник
`docs/operations/CONFIGURATION_EN.md:817` всё ещё описывает порог нормализации как
`e5-base scale`, хотя решение 88 оставило MiniLM, а русская строка уже переписана на MiniLM.
Если задача сверяет конфигурационные документы с кодом, параллельный справочник нельзя
оставлять вне инвентаря молча.

Что нужно в доработке: закрытый инвентарь ложных/устаревших утверждений и всех живых мест,
где они повторяются. Минимально по CORS — включить `CORS_MAX_AGE`, `.env.example`,
`DEPLOY.md`, `DEPLOY.ru.md` и `REGRESSION_TEST_PLAN.md`, а в критерии добавить машинно
проверяемый запрет на остаточные живые вхождения вне исторических разборов. Если часть мест
сознательно выносится из объёма, постановка должна назвать отдельную обязательную задачу до
публичного деплоя, а не оставлять пробел неявным. Для параллельных RU/EN справочников нужно
явное правило: либо оба синхронизируются в этой задаче, либо указано, почему конкретная
правка относится только к одному языку.

## Не блокирует, но закрыть в доработке

- 🟡 **WEIGHTS_CALCULATION требует двухпутевого описания.** Постановка в разделе
  RECOMMENDATION_ARCHITECTURE верно замечает различие graph-service/backend fallback, но
  пункт про `WEIGHTS_CALCULATION.md` ссылается только на backend fallback
  `semanticScore := 0.0`. При правке надо прямо потребовать описать оба пути:
  graph-service считает semantic component по embeddings
  (`services/graph-service/internal/engine/recommendations.go:74-88`), backend fallback —
  нет (`backend/internal/domain/graph/traversal_service.go:118-165`).
- 🟡 **Место итогового отчёта не названо.** Критерии говорят «в отчёте — таблица
  доказательств», но постановка не указывает, должен ли это быть
  `DOC-AUDIT-3-implementation-report.md` или правка самой постановки. Лучше зафиксировать
  канонический путь, иначе ревью результата начнётся с поиска артефакта.
- 🟡 **Базовый коммит может уйти.** Постановка разумно требует перепроверки на текущем HEAD,
  но SEC-ACCESS-1 сейчас ещё находится на ревью. Если его доработка изменит compose/порты,
  пункты DOCKER/GRAPH_SERVICE_AUTH надо пересверить именно после того вердикта; это стоит
  записать явно как порядок зависимости.

## Итог

Фактическая база постановки в основном точна и полезна: подтверждены scale с фиксированными
именами, ложный JWT-дефолт, устаревший lazy-loading, gamma `0.6/2`, normalized embeddings,
SSE query token, trust header и риск cloud backup. Но в текущем виде задача не задаёт полного
периметра правок и допускает формально зелёную приёмку с сохранением тех же ложных
операторских инструкций. После закрытого инвентаря повторов, включения `CORS_MAX_AGE` и
RU/EN-правила постановку можно вернуть на ревью.
