# SEC-ACCESS-1 — разбор ревью №121 (DeepSeek, 2027-01-02)

**Вердикт: отклонено.** Ядро защиты работает: текущие compose-файлы не публикуют
Postgres/Mongo/NLP наружу, NLP закрыт токеном fail-closed, клиенты передают
токен. Но тестовый контур ломается после обязательного добавления токена в
корневой `.env`, а два машинных сторожа обходятся валидными формами YAML и
shell. Это блокирует приёмку критериев 2 и 4.

**Предмет:** `997bfcb` (реализация) и `a0ded94` (регистрация тестов в triage);
проверка на `86f971a` (коммит отметки чтения не меняет код).

## Независимые проверки

- `backend`: `go test ./internal/infrastructure/nlp ./internal/config ./cmd/server ./cmd/worker`
  — exit 0; затем `go test ./...` — exit 0, все пакеты `ok` или без тестов.
- `nlp-service`: `TestInternalAuth` — 11/11 passed. Полный `pytest -q` под
  параллельной тяжёлой нагрузкой дал 149 passed, 4 skipped, 4 failed — только
  параметры `TestLongParagraphScaling::test_long_paragraph_is_chunked_quickly`
  в `tests/test_chunking.py:301` по таймингу (≈1.127/1.502/1.887/1.900 с при
  лимитах 1.0/1.0/1.5/1.5). Файлы chunker и теста не менялись в SEC-ACCESS-1;
  после освобождения CPU изолированный повтор дал **5/5 passed** за 5.59 с.
  Это не регрессия SEC-ACCESS-1, но полный прогон в шумной среде не был зелёным.
- Node: `check-compose-port-exposure.mjs .` — exit 0; его mutation-сьют —
  exit 0; `check-deploy-workflow-nlp-probe.mjs .` — exit 0; его mutation-сьют —
  exit 0; `check-core-workflow-sync.mjs` — `63 local phases match 63 CI steps`.
- `python scripts/verify/test_preflight.py` — 25 tests OK;
  `python scripts/testing/test_nlp_embed_stub.py` — 3 tests OK.
- `docker compose config` для dev/personal/deploy/test: dev
  `127.0.0.1:15432`, `127.0.0.1:27017`, `127.0.0.1:5000`; personal
  `127.0.0.1:5433`, `127.0.0.1:27018`, `127.0.0.1:5001`; deploy — ключ
  `ports` у трёх сервисов отсутствует; test — `127.0.0.1:15434`,
  `127.0.0.1:27019`, `127.0.0.1:15002`.
- Read-only проверка живого `kg-test-nlp`: `/health` — 200; `/embed` без
  токена и с неверным токеном — 401; с правильным тестовым токеном — 200,
  размерность 384. Контейнеры не перезапускались, Personal-стек и его тома не
  изменялись. Полный `check-all.ps1` не запускался.

## Блокеры

1. 🔴 **Тестовый стек получает токен владельца из корневого `.env`, а
   preflight его не знает.** В
   [`docker-compose.test.yml:70`](../../docker-compose.test.yml#L70),
   [`:106`](../../docker-compose.test.yml#L106) и
   [`docker-compose.test.yml:249`](../../docker-compose.test.yml#L249) стоит
   `${NLP_INTERNAL_TOKEN:-test-nlp-internal-token}`. `docker compose -f
   docker-compose.test.yml` читает корневой `.env` проекта; при этом
   [`start-test.ps1:14-27`](../../scripts/testing/start-test.ps1#L14-L27) и
   [`start-test.sh:11-22`](../../scripts/testing/start-test.sh#L11-L22) умеют
   подгрузить только необязательный `.env.test` и не передают `--env-file`.
   Сейчас `.env.test` отсутствует.

   Воспроизведение без реального секрета: временная копия
   `docker-compose.test.yml` рядом с `.env`, содержащим
   `NLP_INTERNAL_TOKEN=owner-secret-sentinel`; `docker compose config`
   показывает этот sentinel у `nlp-test`, `backend-test` и `worker-test`.
   После обязательного по требованиям задачи добавления случайного
   `NLP_INTERNAL_TOKEN` в корневой `.env` тестовый стек, следовательно, берёт
   реальный токен владельца. [`preflight.py:275-281`](../../scripts/verify/preflight.py#L275-L281)
   ищет токен только в process env → `.env.test` → константе
   `test-nlp-internal-token` и получает 401 на `/embed` при здоровом стеке;
   обещание `TESTING.md` о тестовом токене и критерий 4 нарушены. Нужно
   отделить тестовый токен от корневого `.env` (например, явный
   `TEST_NLP_INTERNAL_TOKEN` или `--env-file .env.test` с обязательным
   тестовым значением), синхронно поправить start-test и preflight и
   добавить регрессию «корневой `.env` задан, `.env.test` отсутствует».

2. 🔴 **Сторож портов не ловит валидные YAML-формы публикации.**
   [`check-compose-port-exposure.mjs:135`](../../scripts/testing/check-compose-port-exposure.mjs#L135)
   распознаёт `network_mode` только строкой без inline-комментария. Вызов
   экспортируемого `checkComposeText` на фикстуре с
   `network_mode: host # local tools` и loopback-портами вернул `[]` — guard
   зелёный, хотя Compose игнорирует `ports` в host-режиме и NLP слушает
   интерфейсы хоста. Вторая воспроизведённая форма — YAML merge
   `<<: *host_net`, где `network_mode: host` задан в якоре `x-host-net`: guard
   тоже вернул `[]`. Текущие четыре compose-файла безопасны, но заявленный
   fail-closed сторож не выполняет критерий 2 для валидных compose-форм.
   Нужно разбирать YAML/резолвить anchors и `extends` либо явно запрещать
   неподдерживаемые формы; добавить обе фикстуры в mutation-сьют.

## Важное

- 🟡 **Сторож deploy-пробы обходится составной shell-командой.**
  [`check-deploy-workflow-nlp-probe.mjs:20-44`](../../scripts/testing/check-deploy-workflow-nlp-probe.mjs#L20-L44)
  считает `docker exec` левее URL доказательством in-container пробы, а
  `HOST_NLP_URL` разрешает такую строку. Временная проверка
  `docker exec kg-nlp true && curl -fsS http://127.0.0.1:5000/health`
  вернула `[]`: guard зелёный, хотя `curl` выполняется на runner вне
  контейнера. Текущий deploy workflow использует корректный helper и
  container-health proof; проблема в стороже. Нужно разрешать только
  `docker exec kg-nlp` непосредственно перед `curl`/`wget` без `&&`/`;` и
  добавить фикстуру.
- 🟡 **`work-w1/make_synthetic.py` остаётся прямым клиентом `/embed` без
  токена.** [`work-w1/make_synthetic.py:69-77`](../../work-w1/make_synthetic.py#L69-L77)
  отправляет запрос на Personal `127.0.0.1:5001/embed` только с
  `Content-Type`. После настройки Personal-токена скрипт начнёт получать 401;
  это не обход защиты, но пункт «все реальные клиенты» не закрыт. Нужно либо
  читать `NLP_INTERNAL_TOKEN` из окружения и ставить `X-Internal-Auth`, либо
  явно пометить скрипт устаревшим/неподдерживаемым.
- 🟡 **OpenAPI расходится с фактическими кодами ошибок.**
  [`nlp-service/openapi.yaml:81-86`](../../nlp-service/openapi.yaml#L81-L86) и
  [`nlp-service/openapi.yaml:119-124`](../../nlp-service/openapi.yaml#L119-L124)
  описывают `400` для валидации `/extract_keywords` и `/embed`, тогда как
  FastAPI возвращает `422`; `503` при пропавшей конфигурации токена в
  [`main.py:77-79`](../../nlp-service/app/main.py#L77-L79) в контракте не
  описан. Новые `401` и схема `InternalAuth` корректны; ошибки валидации
  следует привести к коду.

## Заметки вне объёма SEC-ACCESS-1

- Доказательный compose P11-4
  [`docker-compose.p114.yml`](../verify/p11-4-2027-01-02/docker-compose.p114.yml)
  не задаёт `NLP_INTERNAL_TOKEN` для `nlp`/`backend`/`worker`. После
  SEC-ACCESS-1 такой стенд fail-closed не поднимется. Это дефект артефакта
  P11-4 (`4805fd7`), не этой задачи; его нужно учесть при ревью P11-4.
- Go-тесты проверяют загрузку `NLPInternalToken` в конфиг и передачу литерала
  в `NewNLPClient`, но не проверяют, что конкретные `cmd/server`, `cmd/worker`
  и `cmd/refetch-batch` передают именно `cfg.NLPInternalToken`. Сами call
  sites прочитаны и корректны; это пробел прочности теста, а не найденный
  обход. Аналогично live-smoke проверяет согласованность токенов контейнеров,
  а unit-тесты — только литерал/заголовок.

## Что подтверждено

- [`nlp-service/app/main.py:56-83`](../../nlp-service/app/main.py#L56-L83):
  пустой/пробельный `NLP_INTERNAL_TOKEN` даёт `None`; `lifespan` падает до
  загрузки модели; все четыре compute-маршрута защищены зависимостью;
  сравнение — `secrets.compare_digest` по bytes; `/health` открыт; при
  исчезнувшей конфигурации на запрос — 503, не 200.
- [`backend/internal/infrastructure/nlp/client.go:214-218`](../../backend/internal/infrastructure/nlp/client.go#L214-L218)
  ставит `X-Internal-Auth` на `ExtractKeywords`, `Embed`, `Similarity` и
  `Normalize`; `HealthCheck` его не ставит. Wiring `cmd/server`, `cmd/worker`,
  `cmd/refetch-batch` передаёт `cfg.NLPInternalToken`; других production
  compute-вызовов, кроме `work-w1`, поиск не нашёл.
- Текущие compose-файлы безопасны по портам, токен прокинут в NLP/backend/
  worker/CLI в dev/personal и в NLP/backend/worker в deploy/test; секретов в
  значениях по умолчанию нет. CI/deploy передают корректный токен, stub
  fail-closed. Существующие security-тесты не ослаблены.

## Что нужно для повторного ревью

Закрыть оба 🔴 с красными регрессиями (сценарий `.env` без `.env.test` и
фикстуры `network_mode`/merge anchors), а также, по возможности, важные
замечания. После исправлений — повторный прогон затронутых тестов и живой
проверки тест-стека; Personal-стек без явной просьбы владельца не запускать.
