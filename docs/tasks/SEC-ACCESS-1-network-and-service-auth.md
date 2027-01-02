# SEC-ACCESS-1. Сетевое закрытие Postgres/Mongo/NLP и внутренняя аутентификация NLP

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** на ревью DeepSeek — реализация Devin завершена 2027-01-01

## Почему сейчас

Аудит 2027-01-01 подтверждён чтением compose-файлов и маршрутов NLP.
Публикация порта без явного `127.0.0.1` в Docker Compose означает bind на
все интерфейсы (`0.0.0.0`), а не только localhost. Отдельно проверено, что
NLP не имеет аутентификации на своих рабочих эндпоинтах.

### Порты, доступные не только с localhost

В [`docker-compose.yml`](../../docker-compose.yml):

- PostgreSQL — `"15432:5432"` (строки 15–16);
- MongoDB — `"27017:27017"` (строки 46–47), при этом `MONGO_INITDB_*`
  и аутентификация в сервисе не настроены;
- NLP — `"5000:5000"` (строки 63–64).

В [`docker-compose.personal.yml`](../../docker-compose.personal.yml) то же
для личных данных:

- PostgreSQL — `"5433:5432"` (строки 13–14);
- MongoDB — `"27018:27017"` (строки 39–40), без аутентификации;
- NLP — `"5001:5000"` (строки 55–56).

В [`docker-compose.deploy.yml`](../../docker-compose.deploy.yml) даже
боевой контур публикует наружу:

- PostgreSQL — `"15432:5432"` (строки 29–30);
- MongoDB — `"27017:27017"` (строки 59–60), без аутентификации;
- NLP — `"5000:5000"` (строки 73–74).

Redis в этих файлах уже привязан к `127.0.0.1`; backend, graph-service
(в dev/personal) и nginx тоже loopback-only. Тестовый стек
[`docker-compose.test.yml`](../../docker-compose.test.yml) публикует
Postgres/Mongo/NLP на loopback (строки 12–13, 44–45, 64–65) — его поведение
не должно ухудшиться. В personal-стеке отдельно публикуется frontend
`3001:3000`; это UI, а не хранилище, но при инвентаризации портов его
назначение надо назвать явно и не смешивать с исправлением портов БД/NLP.

### Рабочие маршруты NLP без аутентификации

Маршруты в [`nlp-service/app/main.py`](../../nlp-service/app/main.py):

- `GET /health` (строка 102) — нужен для healthcheck;
- `POST /extract_keywords` (строка 122);
- `POST /embed` (строка 138);
- `POST /normalize` (строка 195);
- `POST /similarity` (строка 253).

Ни один из рабочих маршрутов не проверяет вызывающего; middleware
аутентификации в сервисе нет. Любой, кто достаёт до порта 5000, может
вызывать модели и расходовать ресурсы, а через `/normalize` и
`/extract_keywords` — получать производные приватного текста. Это не
заменяется только привязкой к loopback: при утечке сети или ошибке
публикации внутренний токен остаётся вторым рубежом.

### Связанный дефект graph-service

`SKIP_AUTH` в graph-service читается без проверки `APP_ENV` — это отдельная
высокая находка, уже дописанная в
[`SKIP-AUTH-1`](SKIP-AUTH-1-reduce-to-dev-only.md). Здесь она не
дублируется и не закрывается сменой портов.

## Что сделать

### 1. Закрыть сетевую публикацию хранилищ и NLP

1. **Deploy:** у сервисов `postgres`, `mongo`, `nlp` убрать `ports`
   полностью: они доступны только внутри compose-сети, а наружу должен
   выходить nginx. Публикация БД/NLP на хосте боевого стенда не нужна.
2. **Dev и personal:** если локальный инструмент владельца (psql, mongosh,
   curl к NLP) требует доступа с хоста, привязать публикацию к
   `127.0.0.1:<порт>` по образцу уже так работающих сервисов. Если
   хост-доступ не нужен — убрать публикацию. В любом случае bind на
   `0.0.0.0`/без адреса для Postgres, Mongo и NLP недопустим.
3. **Mongo:** сеть закрывается независимо от того, есть ли пароль. Отсутствие
   аутентификации Mongo в этих compose-файлах — отдельный дефект; его
   закрывает [`SEC-CREDS-1`](SEC-CREDS-1-default-credentials-and-secrets.md).
   Не оставлять Mongo на внешнем интерфейсе «потому что пока без пароля».
4. **Тестовый стек** сохраняет loopback-привязки и текущие тестовые порты;
   его правка допустима только как явная тестовая конфигурация.
5. **Машинная проверка портов.** Добавить тест/скрипт (например, в
   `scripts/testing/`), который разбирает compose-файлы и падает, если
   Postgres/Mongo/NLP публикуются не на `127.0.0.1`; для deploy-файла —
   если у этих трёх сервисов вообще есть host-`ports`. Проверить, что
   проверка краснеет на возврате старой строки `"5000:5000"`.

### 2. Внутренний токен для NLP

1. Ввести обязательный общий секрет (предлагаемое имя `NLP_INTERNAL_TOKEN`,
   передаётся в заголовке по уже принятому в проекте образцу
   `X-Internal-Auth`). Секрет не хранить в коде и не иметь дефолтного
   значения в production/development.
2. Проверять токен на `/embed`, `/normalize`, `/similarity`,
   `/extract_keywords`; при отсутствии/неверном токене — `401`, без
   выполнения модели. `/health` остаётся открытым для Docker/проб.
3. Если токен не задан или пуст, сервис должен падать на старте (fail
   closed), а не стартовать в открытом режиме. В тестовом стеке токен
   задаётся явной тестовой строкой через env.
4. Обновить всех вызывающих NLP: backend (server, worker, CLI
   recompute/refetch и любые другие места, находящие адрес через
   `NLP_SERVICE_URL`) и централизовать добавление заголовка в общем
   клиенте, а не в каждом вызове. Проверить health-клиент, чтобы он не
   требовал токен для `/health`.
5. Добавить в compose dev/personal/deploy/test переменные токена для
   NLP и backend/worker; секреты не коммитить в значениях по умолчанию —
   только ссылки на env/secret. Для тестового контура допустим явный
   тестовый токен.
6. Задокументировать переменную в `.env.example` и операционной
   документации, не вписывая реальное значение.

### 3. Тесты и доказательство

- NLP: без заголовка и с неверным токеном — `401` на каждом рабочем
  маршруте; с правильным — успешный ответ; `/health` доступен без токена;
  пустой `NLP_INTERNAL_TOKEN` не даёт стартовать (или явно падает по
  конфигурации).
- Клиенты: unit-тест, что общий NLP-клиент выставляет заголовок; smoke на
  тест-стеке подтверждает, что реальные сценарии (embed/normalize)
  работают с токеном.
- Compose: статическая проверка портов красная на старом
  `"15432:5432"`/`"27017:27017"`/`"5000:5000"` и зелёная после
  исправления; `docker compose config` показывает loopback/отсутствие
  публикации.
- Проверка реальным доступом с другого интерфейса/контейнера: до
  исправления порт достижим, после — нет (результаты в отчёте; на боевые
  данные не покушаться).

## Что не делать

- Не открывать компенсирующие порты наружу через nginx без отдельного
  разрешения владельца.
- Не заменять аутентификацию только firewall-правилом или привязкой к
  loopback; оба слоя нужны.
- Не менять `SKIP_AUTH`-логику graph-service в этой задаче — только
  ссылка на [`SKIP-AUTH-1`](SKIP-AUTH-1-reduce-to-dev-only.md).
- Не запускать personal-стек и не менять его тома для проверки.

## Критерии приёмки

1. В deploy у Postgres, Mongo и NLP нет host-публикации; в dev и personal
   нет bind на все интерфейсы (только `127.0.0.1` или отсутствие `ports`).
2. Тестовый стек не сломан: его loopback-порты и healthcheck работают;
   автоматическая проверка портов ловит `0.0.0.0`-публикацию для трёх
   сервисов и проходит на исправленных compose-файлах.
3. NLP отвечает `401` без/с неверным токеном на всех четырёх рабочих
   маршрутах и не запускает модель; `/health` открыт; пустой токен не
   допускает открытый старт.
4. Все реальные клиенты NLP отправляют токен; smoke-тест на тест-стеке
   подтверждает embed/normalize; секреты не зашиты в код и дефолты.
5. В отчёте приложены результаты проверки доступности порта до/после и
   прогоны новых тестов/мутаций; существующие security-тесты зелёные.
6. В документации `.env.example` и TESTING/DEPLOY отражены новые
   переменные и закрытые порты; нет обещания, что host-порт БД/NLP
   доступен снаружи.

## Исполнение Devin (2027-01-01)

### Итог по критериям приёмки

| Критерий | Итог | Доказательство ниже |
|---|---|---|
| 1. Нет host-публикации в deploy; нет all-interface bind в dev/personal | выполнено | `docker compose config` по четырём файлам, сторож compose |
| 2. Тестовый стек не сломан | выполнено | точные порты/health, LAN/loopback-probe, preflight 9/9 |
| 3. NLP закрыт токеном fail-closed | выполнено | живая матрица 401/200, startup/unit-тесты, OpenAPI |
| 4. Реальные клиенты отправляют токен; секреты не зашиты | выполнено | централизованный Go client, worker smoke, scan дефолтов |
| 5. Отчёт содержит порты до/после и прогоны/мутации | выполнено | разделы ниже |
| 6. `.env` examples и TESTING/DEPLOY обновлены | выполнено | список документов ниже |

### Что изменено

1. **Сетевая публикация.** В `docker-compose.yml` и `docker-compose.personal.yml` PostgreSQL, MongoDB и NLP привязаны к `127.0.0.1`; локальные инструменты владельца с хоста сохранены. В `docker-compose.deploy.yml` у PostgreSQL, MongoDB и NLP нет host-`ports` вовсе. Тестовый compose сохранил явные loopback-порты `15434`, `27019`, `15002`.
2. **Внутренний периметр NLP.** `/extract_keywords`, `/embed`, `/normalize`, `/similarity` требуют `X-Internal-Auth`; `/health` остаётся открытым. Сравнение — `secrets.compare_digest`; неверный/отсутствующий токен получает `401` до вызова модели. Отсутствующий, пустой или whitespace-only `NLP_INTERNAL_TOKEN` останавливает lifespan до загрузки модели; если конфигурация каким-то образом исчезла на request path, маршрут отвечает `503`, а не открывается.
3. **Клиенты.** `NewNLPClient(baseURL, redis, ttl, internalToken)` централизованно добавляет заголовок на четыре вычислительных метода и не добавляет его на `/health`. Production wiring передаёт `cfg.NLPInternalToken` в `cmd/server`, `cmd/worker`, `cmd/refetch-batch`; compose передаёт одно значение NLP/backend/worker/CLI. Остальные recompute-команды прямых compute-вызовов не делают: они ставят задачи в очередь либо читают только открытый `/health`.
4. **CI/deploy.** CI NLP stub стал fail-closed и воспроизводит `401` на protected endpoints; worker в CI получает тот же несекретный `ci-nlp-internal-token`. Deploy workflow генерирует одноразовый токен `openssl rand -hex 32` для проверки стека и ждёт NLP по container health, а не по несуществующему host-порту.
5. **Сторожа.** `check-compose-port-exposure.mjs` проверяет четыре compose-файла и fail-closed разбирает неизвестные формы `ports`; `check-deploy-workflow-nlp-probe.mjs` запрещает runner-host NLP probe и требует container-health proof. Оба сторожа и их mutation-сьюты включены в `core-checks.tsv` и `_core-checks.yml`.
6. **Документация и нормы.** Обновлены `.env.example`, `.env.test.example`, `backend/.env.example`, `nlp-service/.env.example`, `BOOTSTRAP.md`, `COMMANDS.md`, `DEPLOY.md`, `DEPLOY.ru.md`, `CONFIGURATION_EN/RU`, `DEPLOYMENT_EN`, `DOCKER`, `REFETCH_BATCH`, `REGRESSION_TEST_PLAN`, `STACK_CONFIGURATION_COMPARISON`, `TESTING`, `TESTING_COMMANDS`, `PROJECT_REVIEW_AI_AGENTS`, `.windsurfrules` и производные (`knowledge-graph` skill, `kg-regression`, оба master prompt). Дополнительно `backend/.env.example` нормализован в LF, а `*.example text eol=lf` добавлено в `.gitattributes`: файл исторически хранился в CRLF, и любая новая строка краснела в `git diff --check` как trailing whitespace. В корневых deployment guides заодно исправлены уже устаревшие примеры портов: dev NLP — 5000, а не 5001, а data/service ports в примере смены портов сохраняют обязательный `127.0.0.1:` prefix.

### Compose: машинное доказательство

`docker compose -f <file> config` после правок:

| stack | postgres | mongo | nlp |
|---|---|---|---|
| dev | `127.0.0.1:15432 -> 5432` | `127.0.0.1:27017 -> 27017` | `127.0.0.1:5000 -> 5000` |
| personal | `127.0.0.1:5433 -> 5432` | `127.0.0.1:27018 -> 27017` | `127.0.0.1:5001 -> 5000` |
| deploy | no host `ports` | no host `ports` | no host `ports` |
| test | `127.0.0.1:15434 -> 5432` | `127.0.0.1:27019 -> 27017` | `127.0.0.1:15002 -> 5000` |

Статический сторож: `Compose port exposure OK (4 compose files)`.

### Реальная доступность порта до/после

Важная поправка к методу: `host.docker.internal` на Docker Desktop не является честным «внешним» интерфейсом — он достучался даже до loopback-публикации. Поэтому внешняя проверка снята через LAN-IP машины `192.168.1.39`, а loopback-проверка оставлена контролем.

До пересоздания dev-контейнера был зафиксирован старый publish и доступность из LAN:

```text
before_mapping=15432:5432
5432/tcp -> 0.0.0.0:15432
5432/tcp -> [::]:15432
192.168.1.39:15432 - accepting connections
lan_probe_exit=0
```

После пересоздания с новой привязкой:

```text
after_mapping=127.0.0.1:15432:5432
5432/tcp -> 127.0.0.1:15432
192.168.1.39:15432 - no response
lan_probe_exit=1
127.0.0.1:15432 - accepting connections
loopback_probe_exit=0
```

Финальный probe изолированного test-стека после перезапуска (`docker ps` показывал только loopback mappings):

```text
kg-test-postgres 127.0.0.1:15434->5432/tcp
kg-test-mongo    127.0.0.1:27019->27017/tcp
kg-test-nlp      127.0.0.1:15002->5000/tcp

postgres 127.0.0.1:15434 connect-ok; 192.168.1.39:15434 connect-failed:TimeoutError
mongo    127.0.0.1:27019 connect-ok; 192.168.1.39:27019 connect-failed:TimeoutError
nlp      127.0.0.1:15002 connect-ok; 192.168.1.39:15002 connect-failed:TimeoutError
NETWORK_EXPECTED=True
```

### Живой NLP auth matrix на test-стеке

Прогон `2027-01-01T16:35:28Z`, база `http://127.0.0.1:15002`:

| endpoint | без токена | wrong token | правильный test token |
|---|---:|---:|---|
| `GET /health` | `200`, `model_loaded=true`, `extractor=keybert-hybrid-0.9` | — | — |
| `/extract_keywords` | `401` | `401` | `200`, `keywords=3`, `extractor=keybert-hybrid-0.9` |
| `/embed` | `401` | `401` | `200`, `embedding_len=384`, `chunks=1` |
| `/normalize` | `401` | `401` | `200`, `normalized_len=51`, `chunks=1`, `pipeline_version=norm-v1` |
| `/similarity` | `401` | `401` | `200`, `similarity=0.9694733561932622` |

Итог скрипта: `SMOKE_EXPECTED=True`.

Runtime OpenAPI той же живой службы:

```text
InternalAuth = apiKey header X-Internal-Auth
/extract_keywords, /embed, /normalize, /similarity security=[{"InternalAuth":[]}]
/health security=null
OPENAPI_EXPECTED=True
```

### Smoke реальной backend/worker цепочки

Через API test-backend создана заметка `0afa0a61-ca41-4419-a145-05eba3782f7e` (`status 201`, текст: `Runtime smoke proves that the worker sends X-Internal-Auth while embedding and normalizing this note.`). Worker log показал реальные задачи, а не только enqueue:

```text
extract:keywords completed, extracted 5 keywords
compute:embedding completed, dimensions=384
nlp:normalize completed, stored artifact (rolled_back=false, chunks=1)
normalized re-embed completed, source_kind=normalized_artifact, dimensions=384
```

Проверка источников данных после финального перезапуска стека:

```text
postgres note_embeddings: 1 row, vector_dims=384
mongo nlp_artifacts current:
{"pipeline_version":"norm-v1","model_version":"paraphrase-multilingual-MiniLM-L12-v2","chunks":1,"status":"current","normalized_len":101,"source_hash":"dc2c11a1cd2d0ee0ddcd87cc73622237a249b8422ba5dde9de80fceada7aecdc"}
```

Токен в запущенных контейнерах сравнивался только по хешу/длине, без печати секрета:

```text
kg-test-nlp/backend/worker sha256_12=64ee0c99eb7d len=23
default test token sha256_12=64ee0c99eb7d
all_equal=true
```

Preflight после финального перезапуска: `ok=true`, `failed=[]`, проверки `containers,no-foreign-stack,ports,health,nlp-model,seed,seed-version,skip-auth,isolation` — 9/9 зелёные; контрольный `/embed` вернул размерность 384.

Во время финального прохода test-стек был обнаружен остановленным одновременным `Exited (255)` без OOM. Владение label проверено (`knowledge-graph-ai-agents`), personal/dev не трогались; существующие test-контейнеры подняты обратно без `down -v`, после чего network/auth/preflight evidence пересняты заново. Причина одновременной остановки в эту задачу не входит.

### Прогоны

| Прогон | Результат |
|---|---|
| `cd nlp-service && pytest -q` | `153 passed, 4 skipped, 1 warning` (финальный прогон 61.49s; более ранний 27.44s) |
| `cd backend && go test ./...` | exit 0, все пакеты зелёные |
| `python scripts/verify/test_preflight.py` | `Ran 25 tests ... OK` |
| `python scripts/testing/test_nlp_embed_stub.py` | `Ran 3 tests ... OK` |
| `node scripts/testing/check-compose-port-exposure.mjs .` | exit 0 |
| `node scripts/testing/check-compose-port-exposure.test.mjs` | fixtures OK |
| `node scripts/testing/check-deploy-workflow-nlp-probe.mjs .` | exit 0 |
| `node scripts/testing/check-deploy-workflow-nlp-probe.test.mjs` | fixtures OK |
| `node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` | `63 local phases match 63 CI steps` |
| YAML parse | deploy/ci/core workflows, четыре compose файла и `nlp-service/openapi.yaml` — OK |
| shell syntax | extracted deploy env/wait scripts и `start-test.sh` — OK |
| `python scripts/ai/check-harness.py` | OK |
| `git diff --check` | exit 0 |

### Мутации реального execution path

| Мутация | Красное доказательство | После восстановления |
|---|---|---|
| реальный `docker-compose.yml`: вернуть `"5000:5000"` у dev NLP | guard exit 1: `port "5000:5000" binds all interfaces (0.0.0.0); expected 127.0.0.1` | guard exit 0 |
| реальный `.github/workflows/deploy.yml`: вернуть `wait_for "http://127.0.0.1:5000/health" nlp 150` | guard exit 1: host probe impossible + missing container-health proof | guard exit 0 |
| убрать `dependencies=[Depends(require_internal_token)]` у `/embed` | auth test: `assert 200 == 401`; mocked NLP work не вызван бы при закрытом пути | targeted pytest `1 passed` |
| заменить первый `- InternalAuth: []` в committed `openapi.yaml` | committed-openapi test красный на `/extract_keywords` | targeted pytest `1 passed` |
| убрать `c.setInternalAuthHeader(req)` из Go `/embed` | client test: expected `client-internal-secret`, actual `""` | targeted Go test OK |

Fixture-мутации сторожей дополнительно покрывают: старые `"15432:5432"`/`"5000:5000"`, deploy publication, потерю test loopback, drift host-port, `127.0.0.2`, long syntax `host_ip: 0.0.0.0`, нераспознанную запись, flow-style `ports: ["5000:5000"]`, `network_mode: host`; deploy fixtures — удаление NLP verification, `host.docker.internal`, schemeless/uppercase host probe, попытку «отмыть» host probe поздним `docker exec` в той же строке и деградацию health helper с `.State.Health.Status` на обычный `.State.Status`.

### Adversarial-находки и решения по ним

1. **Реальный дефект найден трассировкой:** `deploy.yml` всё ещё ждал NLP на host `127.0.0.1:5000/health`, хотя deploy-compose перестал публиковать NLP. Это сделало бы deploy smoke невозможным. Исправлено на container-health proof; регрессионный сторож включён в Core Checks.
2. **Blind spots нового compose-стража:** flow-style `ports: ["5000:5000"]` первоначально не попадал в разбор list entries. Исправлено fail-closed: неизвестная форма — ошибка, а не silent pass; мутация добавлена. Дополнительно любой `network_mode` на storage/NLP теперь запрещён: `network_mode: host` обходил бы сам инвариант «экспозицией управляют только loopback/no-host ports».
3. **Deploy guard ужёсточён:** помимо старого `127.0.0.1` он теперь краснеет на любом runner-host URL порта 5000 (`host.docker.internal`, bridge/IP), включая schemeless `localhost:5000/health` и uppercase scheme; поздний `docker exec` в той же строке не отмывает host probe. Второй blind spot закрыт отдельно: вызов `wait_container_healthy kg-nlp` больше не считается доказательством сам по себе — в workflow должны присутствовать `docker inspect` и `.State.Health.Status`, иначе fake/деградировавший helper проходил бы сторож. Легитимные `http://nlp:5000` внутри compose-сети и `docker exec kg-nlp curl localhost:5000/health` остаются разрешёнными.
4. **Preflight `.env.test`:** первая версия читателя снимала кавычки по dotenv-соглашению, но `start-test.ps1/sh` экспортируют значение после trim без unquote. Это дало бы ложный 401 на quoted custom token. Preflight выровнен по фактическому loader; регрессионный unit сохраняет кавычки как часть значения.
5. **CI stub:** startup без токена уже был fail-closed; ветка пустого class attribute дополнительно изменена с fail-open на fail-closed для defence-in-depth. Тест incorrect token использует Latin-1 `tokén`: прежний non-ASCII вариант был ошибкой измерения, потому что сам Python HTTP client не мог закодировать такой header.
6. **Метрика внешнего интерфейса:** `host.docker.internal` отвергнут как доказательство внешней доступности на Docker Desktop; использован LAN-IP `192.168.1.39` с loopback control.
7. **Historical evidence:** файлы `docs/verify/**/preflight*.json` с до-SEC unauthenticated `/embed 200` не редактировались. Они являются неизменяемыми историческими артефактами прежнего состояния, а не действующей инструкцией; активные документы и preflight обновлены.
8. **Call-site scan без нового дефекта:** nginx не проксирует NLP; source-text-handler и frontend прямых compute-вызовов не имеют; `keyword-recompute` читает только `/health`, `embed-recompute`/`nlp-artifacts-recompute`/quality/gamma пути работают через очередь или сохранённые embeddings. Все прямые compute-вызовы идут через централизованный Go client.

### Секреты и эксплуатационная граница

- Реальных секретов в diff нет. Коммитятся только явные несекретные значения изолированных контуров: `test-nlp-internal-token`, `ci-nlp-internal-token` и unit-test constants.
- Dev/personal/deploy не имеют committed default: compose использует `${NLP_INTERNAL_TOKEN:-}`; пустое значение закрывает сервис, а не открывает его. Deploy workflow создаёт случайное значение только для ephemeral verification stack.
- После получения этого изменения владельцу нужно один раз добавить одинаковый случайный `NLP_INTERNAL_TOKEN` в локальный `.env` для dev/personal. Personal-стек в этой задаче не запускался и его тома не менялись.
- `SKIP_AUTH` и Mongo credentials сознательно не менялись: это `SKIP-AUTH-1` и `SEC-CREDS-1`.

## Доработка после ревью №121 (2027-01-02)

### Что изменено после отклонения

1. **Тестовый токен отделён от корневого `.env`.** В `docker-compose.test.yml` NLP/backend/worker теперь интерполируют `TEST_NLP_INTERNAL_TOKEN` с несекретным дефолтом `test-nlp-internal-token`, а не dev/personal `NLP_INTERNAL_TOKEN`. `preflight.py` решает токен в том же порядке, что и test-loader: process `TEST_NLP_INTERNAL_TOKEN` → `.env.test` → deterministic test default. `.env.test.example` и `docs/operations/TESTING.md` обновлены; legacy-ключ `NLP_INTERNAL_TOKEN` в `.env.test` явно документирован как игнорируемый. `start-test.ps1/sh` уже загружают все ключи `.env.test` в process env, поэтому отдельной правки загрузчика не потребовалось: custom `TEST_NLP_INTERNAL_TOKEN` попадает в compose тем же путём, что и раньше.
2. **Port guard закрывает YAML-обходы.** Inline-комментарий после `network_mode` теперь остаётся внутри скаляра и корректно срезается `stripInlineComment`; `network_mode` и `ports` распознаются не только при одном жёстком отступе. YAML merge keys (`<<:`) и Compose `extends:` в storage/NLP-сервисах осознанно **не разрешаются**, а запрещаются fail-closed с явной диагностикой — это разрешённый ревью вариант для неподдерживаемых форм. Flow-style `ports` по-прежнему красный как неподдержанная форма.
3. **Deploy-probe guard закрывает shell-обход.** Только команда, начинающаяся как `docker exec [flags] kg-nlp curl|wget`, считается in-container пробой. `docker exec kg-nlp true && curl ...`, `docker exec` после URL и строка внутри `echo`/кавычек доказательством не являются.
4. **`work-w1/make_synthetic.py` больше не unauthenticated client.** Скрипт требует `NLP_INTERNAL_TOKEN` из окружения и ставит `X-Internal-Auth` на `/embed`; при отсутствии токена падает до отправки запроса. Это archival eval utility, не production path.
5. **Committed OpenAPI приведён к фактическим кодам.** Для всех compute endpoints описаны `422` FastAPI validation и `503` missing internal-token configuration; устаревшие `400` у `/extract_keywords` и `/embed` убраны.

### Красные регрессии до исправления

| Проверка | Красное состояние до правки |
|---|---|
| `python scripts/verify/test_preflight.py` | 29 tests, 4 failures: process-owner token leak, TEST-token resolution, static compose interpolation, реальный `docker compose config` с root `.env` sentinel |
| `node scripts/testing/check-compose-port-exposure.test.mjs` | `network_mode: host # local tools` unexpectedly passed |
| `node scripts/testing/check-deploy-workflow-nlp-probe.test.mjs` | `docker exec kg-nlp true && curl ...` unexpectedly passed |
| `python -m pytest nlp-service/tests/test_work_w1_make_synthetic.py -q` | 2 failed: нет `X-Internal-Auth`, запрос отправлялся без configured token |
| `pytest ...test_committed_openapi_yaml_documents_real_error_codes` | 1 failed: `/extract_keywords` не описывал фактический `422` |

### Зелёные прогоны после исправления

| Прогон | Результат |
|---|---|
| `python scripts/verify/test_preflight.py` | `Ran 29 tests ... OK` |
| `node scripts/testing/check-compose-port-exposure.mjs .` | `Compose port exposure OK (4 compose files)` |
| `node scripts/testing/check-compose-port-exposure.test.mjs` | fixtures OK, включая inline-comment, YAML merge и Compose extends |
| `node scripts/testing/check-deploy-workflow-nlp-probe.mjs .` | `Deploy workflow NLP probe OK` |
| `node scripts/testing/check-deploy-workflow-nlp-probe.test.mjs` | fixtures OK, включая `docker exec true && curl` и quoted/echo probe |
| `python -m pytest nlp-service/tests/test_work_w1_make_synthetic.py nlp-service/tests/test_api.py::TestInternalAuth -q` | `14 passed` |
| `cd nlp-service && python -m pytest -q` | `156 passed, 4 skipped, 1 warning in 22.91s` |
| YAML parse | `nlp-service/openapi.yaml`, `docker-compose.test.yml` — OK |
| `git diff --check` | exit 0 |

### Реальная машинная проверка утечки токена

На машине владельца в этой сессии root `.env` существует, содержит `NLP_INTERNAL_TOKEN`, а `.env.test` отсутствует. Без печати секрета выполнен реальный `docker compose -f docker-compose.test.yml config`:

```text
compose_config_rc=0
token_line_count=3
all_default_test_token=True
root_owner_token_configured=True
owner_token_present_in_rendered_config=False
env_test_exists=False
```

Это прямо закрывает сценарий ревью: корневой dev/personal токен задан, `.env.test` отсутствует, а rendered test compose всё равно получает только deterministic non-secret test token.

### Мутации реального execution path после доработки

| Мутация | Красное доказательство | Итог |
|---|---|---|
| M1: вернуть `${NLP_INTERNAL_TOKEN` в три места `docker-compose.test.yml` | `test_preflight` rc=1, regression `test_compose_test_stack_does_not_interpolate_owner_nlp_token` | RED-OK |
| M2: вернуть regex `network_mode` на строгий `\S+` без inline-comment | compose fixture rc=1 на `host network mode with inline comment` | RED-OK |
| M3: отключить отказ YAML merge key | compose fixture rc=1 на `YAML merge key can hide host network mode` | RED-OK |
| M4: отключить отказ Compose extends | compose fixture rc=1 на `Compose extends can hide host network mode` | RED-OK |
| M5: вернуть старое правило «docker exec левее URL» | corrected mutation дала `docker exec true before && ...: mutation unexpectedly passed` | RED-OK |
| M6: убрать `X-Internal-Auth` из `work-w1` | utility tests `2 failed` | RED-OK |
| M7: вернуть первый OpenAPI `422` в `400` | committed-openapi test `1 failed` | RED-OK |

Важная находка самой мутации: первая версия M5 была красной по неправильной причине. Hostile fixtures заменяли единственный container-health proof, поэтому guard падал как «proof missing» даже когда laundering был принят. Это не доказывало обнаружение именно обхода. Fixtures усилены: враждебная строка теперь добавляется **при сохранённом валидном** `wait_container_healthy kg-nlp`; после этого честная мутация делает guard зелёным и fixture краснеет как `mutation unexpectedly passed`.

### Живой test-stack и граница проверки

Пересоздание test-стека не выполнялось: Personal-стек запущен, а владелец ранее явно запретил его останавливать; кроме того, на машине активны отдельные live-контуры других задач. Вместо деструктивного пересоздания текущий `kg-test-*` контур проверен read-only preflight: `containers`, `ports`, `health`, `nlp-model` (embedding 384), `seed`, `seed-version`, `skip-auth`, `isolation` зелёные; единственный красный — ожидаемый `no-foreign-stack`, потому что Personal намеренно запущен. Новая защита от утечки относится к render-time compose configuration и доказана реальным `docker compose config` выше; она не требует пересоздания контейнеров для проверки интерполяции.

## Связи

- [`SEC-CREDS-1`](SEC-CREDS-1-default-credentials-and-secrets.md) —
  предсказуемые пароли, DSN-fallback и пароль в crontab; отдельно
  закрывает аутентификацию Mongo;
- [`SKIP-AUTH-1`](SKIP-AUTH-1-reduce-to-dev-only.md) — `SKIP_AUTH` в
  graph-service и frontend;
- [`AUD-2-data-isolation.md`](AUD-2-data-isolation.md) — исторический
  контекст изоляции данных;
- [`YC-DEPLOY-1`](../AI_HANDOFF.md) — пробный публичный деплой:
  до него порты и токены должны быть закрыты;
- [`.windsurfrules`](../../.windsurfrules) — раздел безопасности.
