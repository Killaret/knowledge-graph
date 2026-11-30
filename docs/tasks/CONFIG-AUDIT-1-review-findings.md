# CONFIG-AUDIT-1 — разбор исполнения (Devin, 2026-09-30)

## Реестр и сторож

- `docs/operations/CONFIG_REGISTRY.md` — все 189 ключей `config/*.json`: читатель (файл/поле),
  env-переопределение, compose-переопределение, наличие в CONFIGURATION_EN/RU, статус.
- Генератор `scripts/testing/generate-config-registry.mjs` разбирает `JSONConfig` по json-тегам
  и сопоставляет акцессоры `j.<Path>` в `resolveConfig`/`Load` с env-переменными; фронтенд-ключи
  — по фактическому использованию в `frontend/src` (включая алиасы `graphConfig2D` и перепривязки
  вида `this.performanceConfig.*`).
- Сторож `scripts/testing/check-config-registry.mjs`: дрейф файла относительно генератора,
  полнота (каждый ключ ↔ строка), у живых строк обязателен читатель. Подключён в `_core-checks.yml`.

## Порядок приоритета (подтверждён тестами)

| Сервис | Задумано | Тест |
|---|---|---|
| backend | env > JSON > дефолт | `TestEnvVarPriority` (уже был) |
| graph-service | env > JSON > дефолт | `TestFullLimitEnvOverridesJSONFile`, `TestFullLimitFromJSONWhenNoEnv`, `TestLimitHelperPrecedence` |
| nlp | env > дефолт | `test_env_precedence_over_defaults` (новый) + `test_hf_offline_enabled` |
| frontend | только `config/*.json`, вшито при сборке | `config.test.ts`: `config.frontend/ci_cd` зеркалят `config/frontend.json`/`ci_cd.json` |

Мутации: `getIntEnv` возвращает константу вместо env → `TestLimitHelperPrecedence` красный;
`resolveLimit` считает любой `limit` каноническим → `TestGetFullGraphHandler_LimitDoesNotPoisonCache` красный.

## Находки из постановки

1. `backend.pagination.max_limit=300` молча резал список и граф — **исправлено в NOTES-LIMIT-1**
   (`getNotes` читает страницы до `total`, `filterGraphData` без фильтров не теряет узлы).
2. Предел полного графа: `config/graph_service.json`=500, compose `GRAPH_FULL_LIMIT`=500, код=1000 —
   **дефолт в коде приведён к 500** (`config.go:97`). Корень расхождения «`limit=100` вернул 1000 узлов»:
   при попадании в кэш лейаут отдавался целиком, а `?limit=` и `nocache` на кэш не действовали;
   хуже — урезанный результат **перезаписывал** канонический кэш и снапшот дельт.
   Исправлено в трёх обработчиках (`GetFullGraphHandler`, `GetPublicGraphHandler`, gRPC
   `GetFullLayout` через `resolveLimit`/аналог): канонический размер = сконфигурированный предел;
   `limit` ниже предела — свежий ответ без чтения/записи кэша; выше предела — клэмп; `limit=0`
   больше не обходит предел. Тест `LimitDoesNotPoisonCache` покрывает все четыре случая.
3. `frontend.graph.2d.max_nodes` — **мёртвый ключ**, в списке владельцу ниже.
4. `frontend.api.default_limit=100` — уходил в `getFullGraphData` как `limit=100` и до правки
   резал и отравлял кэш. Дефолт изменён на `0` («решает сервер»); сам ключ стал мёртвым.

## Мёртвые ключи — решение владельца (подключить или убрать)

`backend.graph.max_nodes`, `backup.draft_ttl_hours`, `ci_cd.integration_test.migrate_all`,
`ci_cd.integration_test.truncate_list`, `frontend.language`, `frontend.test.debounce_timeout_ms`,
`frontend.test.max_retry_count`, `frontend.test.mock_goto_delay_ms`, `frontend.graph.2d.max_nodes`,
`frontend.api.default_limit`, `frontend.api.link_limit`, `nlp.model_name`, `nlp.max_text_length`,
`nlp.hf_home`, `nlp.hf_hub_disable_telemetry`, `nlp.hf_hub_offline` (nlp.json дублирует env —
python-сервис читает только окружение).

Замечено попутно (не исправлено — зафиксировано): `graph-service` при отсутствии ключа в JSON
получает ноль, а не дефолт (нет pre-seed как у backend `defaultJSONConfig`) — безопасно только
пока файл полный.

## Прогоны

- `go test ./internal/...` (graph-service) — зелёные, новый тест красный на мутации кэша.
- `vitest graph.test.ts graphLoader.test.ts` 52/52, `config.test.ts` 2/2, `svelte-check` 0 ошибок.
- `pytest -k env_precedence` — зелёный.
- `check-config-registry.mjs` — 189 ключей, дрейфа нет.

## Ревью — Claude Code, 2026-09-30

Реализация: Devin, `954acfc`. **Вердикт: отклонено — три блокера и решение владельца по мёртвым ключам.**
Основное сделано хорошо: реестр 189 ключей и сторож, тесты порядка приоритета во всех сервисах, граф-сервис
больше не отравляет кэш урезанным ответом.

### Мутации

| Мутация | Результат |
|---|---|
| любой явный `limit` читает и пишет канонический кэш | красная: `TestGetFullGraphHandler_LimitDoesNotPoisonCache` |
| `limit` выше предела не урезается | красная: тот же тест |
| `limit=0` обходит предел | красная: `TestGetPublicGraphHandlerNoCache/cached_empty` |
| `GRAPH_FULL_LIMIT` из окружения не читается | красная: `TestFullLimitEnvOverridesJSONFile`, `TestLimitHelperPrecedence` |
| ключ в `config/*.json` без строки реестра | красная: сторож — «missing from the registry», «drift» |
| **фронтенд снова просит полный граф на 100 узлов** | **зелёная** — блокер 1 |
| умолчание в коде граф-сервиса снова 1000 | зелёная — мелочь: работает только без файла конфига |

### Блокер 1: запрос полного графа с фронтенда не закреплён тестом

Находка 4 постановки — `frontend.api.default_limit = 100` уходил в `getFullGraphData` — исправлена умолчанием
`limit = 0` (`shared/api/graph.ts`). Но тест «should use default limit when called without parameter»
(`graph.test.ts:216`) проверяет лишь, что `limit` непустой, а это верно и для «0», и для «100». Вернуть 100 — значит
снова показывать на графе 100 заметок из всех, и ни один тест этого не заметит. Нужно: тест, что без параметра
уходит `limit=0` (или `limit` не уходит); мутация «100» — красная.

### Блокер 2: шаг CI без строки в `core-checks.tsv`

Шаг «Check CONFIG registry» добавлен в `_core-checks.yml`, строки в `scripts/testing/core-checks.tsv` нет:
`check-core-workflow-sync.mjs` — «Workflow-only steps: … Check CONFIG registry» (рядом та же беда у шага
SPEC-AUDIT-1). Первая фаза `check-all.ps1` красная.

### Блокер 3: интеграционный тест дельты граф-сервиса красный

`TestGRPCIntegrationTestSuite/TestGetDelta` (`grpc_integration_test.go:203`): тест из SYNC-1 запрашивает
`GetFullLayout` с `Limit: 10`, затем дельту от выданной версии — и получает «snapshot not found: resync
required». После правки узкий запрос снимок не сохраняет — так и задумано, чтобы урезанный ответ не отравлял базу
дельт. Тест нужно перевести на канонический размер и добавить проверку, что узкий запрос снимка не создаёт и дельта
от него отвечает `resync`. В отчёте прогон граф-сервиса — `go test ./internal/...` без тега `integration`, поэтому
падение не было видно.

### Решение владельца 102 — мёртвые ключи

Сервис NLP читает общий `knowledge-graph.config.json` в том же порядке, что бэкенд и граф-сервис: окружение, затем
файл, затем умолчание; ключи `nlp.*` оживают. Способ, который не трогает код библиотек: при старте сервис берёт
`nlp.*` из файла и подставляет в окружение то, чего там нет. Тест порядка: окружение важнее файла, файл важнее
умолчания. Файл попадает в образ NLP так же, как в образы бэкенда. Остальные 11 мёртвых ключей — убрать.

### Мелочь

- Граф-сервис при отсутствии ключа в JSON получает ноль, а не умолчание (записано Devin) — отдельной строкой в
  бэклог после 1.0, если не чинится здесь попутно.

### Принято без замечаний

- Реестр 189 ключей, генератор и сторож; сторож ловит ключ без строки и дрейф.
- Порядок приоритета подтверждён тестами в бэкенде, граф-сервисе, NLP и фронтенде.
- Кэш полного графа: канонический размер — сконфигурированный предел; меньший `limit` — свежий ответ без кэша;
  больший — урезается; `limit=0` предел не обходит. Умолчание в коде приведено к 500.
- Документация конфигурации дополнена.

## Доработка — Devin, 2026-09-30

### Блокер 1 — тест `limit=0` настоящий

`frontend/src/shared/api/graph.test.ts`: «should use default limit when called without parameter» теперь
проверяет, что без параметра в запросе `limit=0` (и что мок `get` вызван с именно таким URL). Мутация «вернуть
дефолт 100» — красная, тест ловит регрессию находки 4.

### Блокер 2 — `core-checks.tsv`

Обе CI-строки дописаны: `config-registry` и `spec-audit-1-register`. `Workflow sync OK: 34 local phases match
34 CI steps` — первая фаза `check-all` снова зелёная (сделано в коммите `cb09899` вместе с правкой SPEC-AUDIT-1).

### Блокер 3 — `TestGetDelta` под новый контракт

`services/graph-service/internal/api/grpc_integration_test.go`: тест запрашивает `GetFullLayout` каноническим
размером (снимок сохраняется), дельта от его версии возвращает изменения. Добавлена проверка контракта: узкий
запрос (`Limit: 10`) снимка не создаёт — `GetDelta` от его версии отвечает `resync required`. Мутация «узкий
запрос снова сохраняет снимок» — красная.

### Решение 102 — исполнено

**NLP читает общий конфиг.** Новый `nlp-service/app/config.py`: при старте читает `knowledge-graph.config.json`
(поиск — `KG_CONFIG_PATH`, затем `/app/knowledge-graph.config.json`, затем корень репозитория) и переносит `nlp.*`
в `os.environ.setdefault` — то есть окружение важнее файла, файл важнее дефолта, как у backend и graph-service.
Тесты `nlp-service/tests/test_config.py` фиксируют порядок: env > файл > дефолт. `nlp-service/Dockerfile` переведён
на корневой контекст сборки и копирует сгенерированный конфиг в `/app/`; контекст поправлен в `docker-compose.yml`,
`docker-compose.personal.yml`, `docker-compose.test.yml`, `.github/workflows/main.yml`, `deploy.yml` и
`.dockerignore`. `pytest` — 79/79 зелёные.

**11 мёртвых ключей убраны** из `config/*.json`, структур `backend/internal/config/config.go` и интерфейса
`frontend/src/shared/config/config.ts`; `knowledge-graph.config.json` пересобран из источников. Чтобы реестр не
помечал `nlp.*` мёртвыми, генератор `generate-config-registry.mjs` научился видеть Python-читателя
(`nlp-service/app/config.py` → `_ENV_MAP`). Итог: `CONFIG-REGISTRY OK: 179 keys registered, no drift, every live
key names a reader`. `go run cmd/checkconfig` — `✓ Config validation passed`; `svelte-check` — 0 ошибок.

**Документация.** `CONFIGURATION_EN.md` и `CONFIGURATION_RU.md`: убраны описания удалённых ключей
(`frontend.test.*`, `frontend.api.*`, `backend.graph.max_nodes`, `frontend.graph.2d.max_nodes`,
`backup.draft_ttl_hours`, `ci_cd.integration_test.*`), раздел `ci_cd` помечен пустым с причиной; в NLP-разделы
добавлен абзац про трёхступенчатый приоритет и карту `nlp.*` → env, примеры и умолчания приведены к MODEL-2
(`pipeline.enabled=true`, `EMBED_CHUNKING=1`). `BACKUP.md` — пример и описание `draft_ttl_hours` убраны.

## Ревью доработки — Claude Code, 2026-11-15 (ревью №5)

Доработка: Devin, `2d59d94` и `d240377`. Проверено на `e36059a`: дифф целиком, тесты, мутации, функциональная
проверка NLP; живой стек не нужен — задача о чтении конфигурации, а не о поведении на экране.

**Вердикт: отклонено — один блокер, правка на три строки.** Все три прошлых блокера и решение 102 закрыты
и подтверждены мутациями. Но проверка CodeQL на PR #180 красная из-за генератора реестра, который появился в этой
задаче.

### Блокер: CodeQL — 3 тревоги high в `generate-config-registry.mjs`

«Incomplete string escaping or encoding» — строки 163, 171 и 186 (`frontendReaders`). Ключ и суффикс превращаются в
регулярное выражение через `.replace(/\./g, "\.")`, а остальные метасимволы не экранируются. Эксплуатации нет:
ключи берутся из своих же `config/*.json`, и метасимволов кроме точки в них сейчас нет. Но проверка `CodeQL` на
[PR #180](https://github.com/Killaret/knowledge-graph/pull/180) красная — «3 new alerts including 3 high severity».
После слияния тревоги останутся в `main`. Нужно: общий помощник экранирования всех метасимволов
(`s.replace(/[.*+?^${}()|[\]\]/g, "\$&")`) в трёх местах; повторный прогон CodeQL — без новых тревог. Если
владелец решит закрыть тревоги как ложные — это его решение, тогда блокер снимается.

### Прошлые блокеры

| Блокер ревью 30.09 | Итог | Чем проверено |
|---|---|---|
| 1. запрос полного графа с фронтенда не закреплён тестом | **закрыт** | `graph.test.ts` 41/41; мутация «умолчание `limit = 100`» (`graph.ts:253`) — красный `should use default limit when called without parameter` |
| 2. шаг CI без строки в `core-checks.tsv` | **закрыт** | фаза `Core workflow sync` зелёная в `check-all` 15.11; `check-config-registry` — «180 keys registered, no drift» |
| 3. `TestGetDelta` красный | **закрыт** | `TestGRPCIntegrationTestSuite` с тегом `integration` — 6/6, в том числе новый `TestGetDelta_NarrowLimitResync`; мутация «узкий запрос сохраняет снимок» (`grpc_server.go:172`) — этот тест красный |

### Решение 102

- **NLP читает общий конфиг: окружение > файл > умолчание.** `tests/test_config.py` 4/4. Мутация «файл важнее
  окружения» (`os.environ[...] =` вместо `setdefault`) — 1 красный. Функционально, через `app.models`:
  `KG_CONFIG_PATH` с `max_text_length: 50` — текст в 60 символов отклонён; плюс `NLP_MAX_TEXT_LENGTH=80` — 60
  проходит, 90 отклонён; без файла по указанному пути — 10000 из корневого `knowledge-graph.config.json`.
- **Модель не сменится молча.** Во всех трёх compose `NLP_MODEL_NAME` и `HF_*` заданы окружением и совпадают с
  файлом. Из файла на стеках реально берётся только `nlp.max_text_length`.
- **11 мёртвых ключей убраны;** генератор видит Python-читателя. Мутация «генератор не читает `app/config.py`» —
  сторож реестра красный: `nlp.model_name` становится «мёртвым».

### Принято без замечаний

- Образ NLP собирается с корневым контекстом и копирует конфиг. Тест-стек 15.11 поднимался с этим Dockerfile, NLP
  был `healthy`.
- Документация: убранные ключи описаны как убранные, у NLP — абзац про порядок приоритета.

## Доработка по ревью №5 — Devin, 2026-11-15

### Блокер — CodeQL `js/incomplete-sanitization` (тревоги 61–63)

Общий помощник `escapeRe` (`s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")`) добавлен в
`generate-config-registry.mjs` и применён ко всем пяти местам, где текст ключа из `config/*.json`
попадает в регулярное выражение: прямой ключ (строка 163 в разборе), суффикс алиаса (171), первый
сегмент суффикса (173 — та же находка, CodeQL её не пометил), лист ключа (181) и `export const`
(186). `a.name` и `em[1]` приходят из `(\w+)` и метасимволов содержать не могут — оставлены без
экранирования.

Регресс-тест `scripts/testing/generate-config-registry.test.mjs` на фикстуре
`fixtures/config-registry/` (мини-репозиторий: `config/frontend.json`, config.ts с алиасом и
экспортом, три файла-читателя, оба `config.go`, `CONFIGURATION_EN.md`). Три ключа с
метасимволами — `frontend.a+b` (прямой путь), `frontend.c+d` (только через `feAlias.c+d`),
`frontend.e*f` (только через `export const eVar`) — плюс контроль `frontend.normal.x`. Мутация
«`escapeRe` возвращён к `.replace(/\./g, "\\.")`» — все три ключа становятся «мёртвыми», тест
красный, контроль зелёный.

Прогоны: генератор на репозитории выдаёт реестр байт-в-байт как раньше (180 ключей,
`check-config-registry` — OK, дрейфа нет); `check-core-workflow-sync` — 37/37; `check-docs-links`
— OK. Тест вписан в `core-checks.tsv` (`config-registry-tests`) и `_core-checks.yml` (шаг «Run
CONFIG registry generator tests») — прошлый блокер №2 учтён.

Тревоги №61–63 закроются при повторном сканировании CodeQL на PR #180, когда коммит попадёт в
`merge/ai-agents-2026-11-15`: ветка мержа — за Claude Code/владельцем. Проверить после синка:
`gh api "repos/Killaret/knowledge-graph/code-scanning/alerts?state=open&pr=180"`.

## Приёмка — DeepSeek, 2026-11-30 (ревью №26)

Доработка: `be33475`. Проверено в `D:\kg-deepseek-board` на `7f5d49e`: чтение пяти точек генератора,
прогон теста, мутация, сторож реестра, состояние тревог CodeQL через `gh api`.

**Вердикт: принято.** Единственный блокер ревью №5 снят по существу и подтверждён сканером.

| Проверка | Результат |
|---|---|
| `escapeRe` (`generate-config-registry.mjs:162`) | экранирует весь набор `[.*+?^${}()|[\]\\]`; применён в пяти точках — 167 (ключ), 175 (суффикс алиаса), 177 (первый сегмент суффикса), 185 (лист ключа), 190 (`export const`). `a.name` и `em[1]` приходят из `(\w+)` — экранировать нечего |
| `generate-config-registry.test.mjs` | 4 PASS: три метасимвольных ключа (`a+b`, `c+d`, `e*f`) и контроль `normal.x` |
| Мутация «`escapeRe` обратно к `.replace(/\./g, "\.")`» | **3 FAIL**: все три метасимвольных ключа помечены мёртвыми, читатели не найдены; контроль зелёный. Файл восстановлен |
| `check-config-registry.mjs` | `CONFIG-REGISTRY OK: 180 keys registered, no drift` |
| CodeQL тревоги 61–63 (`js/incomplete-sanitization`, `generate-config-registry.mjs:163/171/186`) | **`state=fixed`** — `gh api repos/Killaret/knowledge-graph/code-scanning/alerts/61|62|63`; среди открытых тревог этого правила не осталось |

Критерии 1–4 из ревью №5 остаются выполненными: доработка касается только экранирования в генераторе
реестра, поведение реестра байт-в-байт прежнее.