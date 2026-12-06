# PERF-AUDIT-1. Работоспособность и производительность приложения

Статус: **в работе, Devin**. Начато 2026-12-06 по просьбе владельца разобраться,
насколько приложение работоспособно и что можно оптимизировать. Это не закрытое
ревью: runtime-проверка `/health` и исправление backend health выполнены; остаются
frontend passive-режим и анализ ширины graph loading.

## Проверенная базовая работоспособность

Прогоны в `D:\knowledge-graph-ai-agents` на ветке `ai-agents`:

- backend: `go test ./...` — зелёный; `go vet ./...` и сборка `cmd/server`,
  `cmd/worker`, `cmd/cli` — зелёные;
- graph-service: `go test ./...` — зелёный;
- frontend: `npm run check` — 0 ошибок; `npm run build` — успешно;
  `vitest` — 166 файлов, 1700 тестов зелёные;
- NLP: после правки `pytest tests/ -q` — 137 passed.

Первый прогон NLP дал 4 падения `TestLongParagraphScaling` с превышением лимитов
на 7–13%. Прогон шёл параллельно с backend/frontend-тестами, сборками и запуском
Docker. Полный повтор без параллельной нагрузки зелёный (137 passed, 23,3 с), поэтому
регрессия чанкера сейчас **не подтверждена**; это повышенная чувствительность
порогов к нагруженной машине, а не доказанный дефект.

## Исправлено в этой сессии

### NLP-HEALTH-CPU — event loop starvation в nlp-service

Коммит: `6cba024 fix(nlp): keep health responsive during CPU-heavy inference`.

До правки endpoint'ы FastAPI были `async`, но выполняли CPU-heavy работу
(`extract_keywords`, `embed`, `normalize`, `similarity`) прямо в event loop.
Один длинный inference блокировал `/health` и объяснял наблюдавшиеся на тестовом
стенде ответы backend `/health` почти ровно по 5 секунд при нагруженном NLP.

После правки CPU-heavy работа уходит в отдельный `ThreadPoolExecutor(max_workers=1)`:
event loop остаётся отзывчивым, а обращения к модели по-прежнему сериализованы.

Проверка:

- `pytest tests/test_api.py -q` — 30 passed;
- `pytest tests/ -q` — 137 passed;
- regression `test_health_stays_responsive_while_keywords_are_computed` зелёный;
- mutation check: при возврате выполнения в event loop тест красный
  (`0.354 с` вместо порога `0.25 с`).

Документация обновлена: `docs/architecture/ARCHITECTURE_EN.md`, раздел NLP Service.

## Runtime-проверка `/health` после NLP-HEALTH-CPU

Прогон 2026-12-06 в изолированном стеке `kg-test-*` на HEAD `7d916bc`.
Точный исходный `6cba024` не является предком после переноса истории, но его
patch-id совпадает с входящим в HEAD `cc1f9ac`; образ `knowledge-graph-ai-agents-nlp-test`
`sha256:14c8d1cc8dd2344cfe0a10e556aaedfd685f42848863b2bd013b3d0efc5c1f95`
пересобран из этого дерева. Внутри контейнера проверены строки
`ThreadPoolExecutor(max_workers=1)` и `run_in_executor` в `/app/app/main.py`.

Методика нагрузки: после короткого warmup (`200`, 3,902 с) запущены 4 конкурентных
`POST /extract_keywords` напрямую в NLP (`127.0.0.1:15002`) с детерминированным
текстом 3000 символов, `top_n=10`. Пары `/health` backend+NLP снимались параллельно
примерно каждые 125 мс до завершения всех четырёх нагрузочных запросов. Нагрузка
реальная: все 4 запроса завершились `200`; длительности min/p50/max =
17,163/31,160/44,445 с, общее окно 44,493 с. Так как executor один, запросы
сериализованы; даже первый занял больше 17 с, то есть проверялся именно длинный
CPU-heavy inference, а не холостая очередь.

| метрика `/health` | backend idle | backend под нагрузкой | NLP idle | NLP под нагрузкой |
|---|---:|---:|---:|---:|
| samples | 12 | 245 | 12 | 245 |
| status 200 | 12/12 | 245/245 | 12/12 | 245/245 |
| healthy-инвариант | 0 нарушений | 0 нарушений | 0 нарушений | 0 нарушений |
| min | 20,4 мс | 17,9 мс | 12,7 мс | 6,9 мс |
| p50 | 39,4 мс | 40,9 мс | 22,5 мс | 20,7 мс |
| p95 | 151,2 мс | 92,8 мс | 66,3 мс | 52,1 мс |
| max | 151,2 мс | 137,2 мс | 66,3 мс | 95,1 мс |
| `>=1000` мс | 0 | 0 | 0 | 0 |
| `>=4500` мс | 0 | 0 | 0 | 0 |

Healthy-инвариант: у backend одновременно `status=healthy`, `database=healthy`,
`redis=healthy`, `nlp=healthy`; у NLP `status=healthy` и `model_loaded=true`.

Вывод: ожидание подтвердилось — под реальной длительной NLP-нагрузкой backend
`/health` не занимает стабильно ~5 с; максимум наблюдения 137,2 мс, у NLP —
95,1 мс. Это закрывает проверку исправления event-loop starvation на живом стеке.
На тот момент это ещё не закрывало отдельный риск зависшего/недоступного NLP:
backend последовательно ждал optional-зависимость с timeout 5 с. Этот сценарий
разобран и исправлен в следующем разделе.

Smoke runtime того же стека: frontend `GET http://127.0.0.1:3002/` — `200` HTML;
backend `GET :18083/health` — `200 healthy`; NLP `GET :15002/health` —
`200 healthy`; graph-service `GET :29091/health` — `200 {"status":"ok"}`;
nginx `GET :18086/health` — `200 OK`. Корень nginx `/` даёт `404` ожидаемо для
этого mapping: `18086` проброшен на API-perimeter `8080`, а frontend-сервер nginx
`8081` в test-compose наружу не опубликован; корень graph-service тоже не является
endpoint'ом, проверяется `/health`.

## Backend `/health`: concurrency и timeout зависшего NLP

Исправление 2026-12-06 после runtime-подтверждения выше. До правки backend
проверял Postgres → Redis → NLP последовательно, а `NLPClient.HealthCheck` имел
собственный timeout 5 с — ровно у границы Docker healthcheck. Теперь проверки
зависимостей запускаются параллельно и разделяют общий deadline 2 с; NLP остаётся
optional: его ошибка помечает только поле `nlp`, но не переводит весь backend в
`503`.

Regression-тесты в `backend/cmd/server/health_test.go`:

- `TestHealthHandler_ChecksDependenciesConcurrently` — на коде до правки красный:
  NLP-проверка не стартовала, пока Redis был заблокирован;
- `TestHealthHandler_HangingNLPStaysWithinHealthcheckBudget` — на коде до правки
  красный: зависший NLP удерживал `/health` на `4,0008 с` при бюджете теста 2,5 с;
- после правки оба зелёные: второй завершается за ~2,0 с; полный `go test ./...`
  в backend зелёный.

Runtime-проверка на изолированном стеке: backend-образ
`sha256:93fd5b34fb614527d95ea68c312fffc7d47cb24e6ef8bbcbea29695272f9a1b8`.
До паузы backend `/health` — `200` за 25,4 мс, все зависимости healthy. После
`docker pause kg-test-nlp` три подряд запроса backend `/health` дали
`200` за 2,0115/2,0130/2,0116 с; body каждый раз: `database=healthy`,
`redis=healthy`, `nlp=unhealthy` с `context deadline exceeded`, общий
`status=healthy`. Docker health state backend остался `healthy`. После
`docker unpause` NLP `/health` — `200` за 12,1 мс, backend `/health` — `200` за
17,9 мс с `nlp=healthy`. Это доказывает, что зависший NLP больше не съедает
5-секундный Docker timeout, а восстановление не требует перезапуска backend.

## Подтверждённые риски и кандидаты на следующие правки

1. **Тестовый стенд тяжёлый для Docker Desktop на Windows.**
   Во время первого runtime-прогона Docker Desktop перестал отвечать на IPC `/ping`;
   named pipe Linux engine исчезал. Причина не доказана. После перезапуска Docker
   daemon отвечает, но контейнеры тестового стека отсутствуют. Нельзя называть это
   дефектом приложения до повторения и замера памяти/CPU.

2. **Canvas графа продолжает rAF-loop даже при скрытой вкладке.**
   Тяжёлая отрисовка уже пропускается в стабильном состоянии, но сам цикл не имеет
   passive-режима по `document.hidden`. Кандидат на экономию CPU/battery: останавливать
   loop на hidden и перерисовывать при возвращении. Нужен unit-тест цикла и аккуратная
   интеграция с `scheduleRedraw`.

3. **Загрузка графа потенциально широкая.**
   `graphLoader` в personal mode сначала загружает все notes, затем graph/full graph.
   Для текущего масштаба это может быть допустимо, но при росте пользователя — риск
   по памяти и latency. Требуется runtime-замер на seeded dataset, прежде чем менять API.

## Что осталось сделать

1. ~~Поднять изолированный стек после проверки чужих прогонов~~ — сделано
   2026-12-06, чужого Docker test-stack не было.
2. ~~Замерить `/health` backend и NLP после пересборки образа с исправлением~~ —
   сделано; результат выше: стабильных ~5 с под NLP-нагрузкой нет.
3. ~~Пройти smoke runtime~~ — сделано; путь и ожидаемый nginx-нюанс записаны выше.
4. ~~Исправить backend health timeout/concurrency с regression-test~~ — сделано;
   regression и live-проверка через `docker pause kg-test-nlp` записаны выше.
5. Следующий кандидат — frontend passive-режим и возможная пагинация/ограничение
   graph loading.

## Не делать

- Не чистить и не пересоздавать Personal-стек и его volumes.
- Не трактовать первые 4 падения chunk-scaling как подтверждённую регрессию без
  повторного одиночного прогона.
- Не цитировать старое несоответствие CI `main` как текущее состояние `ai-agents`:
  для этой ветки локальные unit/build проверки выше зелёные.
