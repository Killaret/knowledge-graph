# AUTHWALL-2. Проверка коротких импортных заметок: `is_imported`, `needs_review` и защита отметки

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2026-12-31
**Статус:** бэклог — 1.0 (решение владельца 166)
**Основание:** разбор AUTHWALL-1 (ревью №105), замечания 1–2; уточнение владельца
2026-12-31: ручные заметки и правки пользователя не считать thin/unavailable; добавить
`is_imported`; короткую импортную заметку проверять в интерфейсе; при изменении
заметки со статусом явно спрашивать пользователя; после импорта спросить, проверить
сейчас или оставить исключённой до проверки.

## Проблема

1. `contentstatus.Classify` помечает импортную заметку `unavailable` по одному
   признаку «тело после строки-ссылки короче 200 рун» (`thin-body`). На копии корпуса
   таких 32 из 51 помеченных; у 41 из 51 `quality.kind = text`. Короткая импортная
   заметка с полезным текстом выпадает из gamma и получает статус «контент
   недоступен», хотя доказательства авторизации/пустого захвата нет.
2. `cmd/authwall-mark` выполняет `UPDATE notes` и `DELETE FROM note_embeddings` по
   любому переданному `--dsn`; `--expect-hash` защищает от другого корпуса, но не от
   запуска по Personal-базе с её актуальным хешем.
3. Сейчас признак импорта выводится из формы контента (`source_url`, первая
   строка-ссылка), поэтому ручная API-заметка с `source_url` неотличима от импортной.

## Решения владельца (2026-12-31, решение 166)

- Ручное создание и изменение через UI/API — пользовательская заметка; она не
  получает `thin`/`unavailable` и не является кандидатом на проверку.
- Импортные заметки отличаются явным атрибутом БД `is_imported`, а не формой
  содержимого. Его обязаны выставлять все импортёры — Go, Java, будущие сервисы;
  ручной CRUD — `false`.
- Короткая импортная заметка получает состояние `needs_review`, а не `unavailable`:
  до проверки она не участвует в embeddings/gamma; после проверки статус снимается.
- При пользовательском изменении заметки с `needs_review`/`unavailable` интерфейс
  **явно спрашивает**, считать ли её проверенной. Без явного подтверждения статус
  сохраняется; молчаливое снятие запрещено.
- После импорта интерфейс сообщает пользователю, что коротких заметок N и что без
  проверки они будут исключены из подбора/автосвязей; предлагает «Проверить сейчас»
  или «Позже».

## Реализация

### 1. Provenance и статусы

- Миграция после 042: `notes.is_imported BOOLEAN NOT NULL DEFAULT false`; расширить
  допустимые `content_status` значением `needs_review`, оставив `unavailable`.
- Все import-пути (URL/закладки/пакет/Java/будущие) ставят `is_imported=true` и
  возвращают число коротких импортных заметок; обычные `POST/PUT /notes` — `false`.
  Java и будущие сервисы используют общий контракт/API, а не свою эвристику длины.
- `needs_review` — короткая импортная без прямого свидетельства недоступности.
  `unavailable` — прямой случай: `authwall-heuristic`, `owner-annotation`,
  `empty-body`, либо явное отклонение пользователем.
- Оба состояния (`needs_review`, `unavailable`) исключаются из embedding/gamma
  предикатом `content_status IS DISTINCT FROM 'unavailable'` расширить на
  `needs_review` (единый список исключённых); после снятия статуса worker/recompute
  обязан построить embedding заново.
- `is_imported` и `content_status` читаются в ответе API заметки и в импортном
  результате; клиент не задаёт `content_status` напрямую.

### 2. Проверка коротких импортов в UI

- После любого импорта с `needs_review > 0` показать понятное сообщение: «Импортировано
  N коротких заметок. Они не участвуют в подборе и автосвязях, пока вы их не
  проверите» с действиями **«Проверить сейчас»** и **«Позже»**. «Позже» оставляет
  `needs_review`; заметки остаются исключёнными.
- «Проверить сейчас» открывает список коротких импортных заметок (title, короткий
  текст/причина «короткая импортная», чекбокс «проверена» и действие подтверждения).
  Отмеченная заметка получает `content_status=NULL` и возвращается в embedding/gamma;
  неотмеченная остаётся `needs_review`; явное отклонение — `unavailable`.
- Массовый/асинхронный импорт не блокируется чекбоксами; Java-импорт и будущие каналы
  показывают тот же счётчик/ссылку в общем UI (если у сервиса свой UI — он использует
  тот же API-контракт).

### 3. Изменение заметки со статусом

- При пользовательском сохранении заметки с `needs_review`/`unavailable` UI задаёт
  явный вопрос: «Отметить заметку проверенной (снять статус)?» с вариантами
  «Да, проверена» / «Нет, оставить статус». По умолчанию статус сохраняется.
- «Да» снимает статус и запускает пересчёт embedding/gamma; «Нет» — сохраняет.
- В API тот же смысл: обычный `PUT` без явного решения статус не снимает; явное
  действие/поле проверки (`reviewed=true`) доступно только пользовательскому
  сценарию и не принимается как часть импорта. Фоновые/системные записи не задают
  решение пользователя.

### 4. Переклассификация и защита отметки

- Повторный проход на копии корпуса: 32 `thin-body` перевести из `unavailable` в
  `needs_review` (не в обычные), 11 `empty-body` и 8 `owner-annotation` оставить
  `unavailable`; проверить `authwall-heuristic` (на копии 0). Embeddings созданных
  `needs_review` остаются удалёнными; после проверки пользователем — пересчитать.
- `cmd/authwall-mark`: по умолчанию только `--dry-run`, запись — явным `--apply`;
  отказ при неоднозначном/Personal DSN; в отчёт — базу/host, hash, число строк.
  Добавить отдельный проход/reclassify, не меняющий контент и ручные связи.
- Доказательство дельты AUTHWALL повторить после исправления канонического baseline
  ([`MODEL-2-REGEN-1`](MODEL-2-REGEN-1-canonical-regeneration.md)); до этого числа
  полной регенерации не объявлять подтверждёнными.

## Критерии приёмки

1. Ручная короткая заметка, созданная через UI/API, и ручная правка имеют
   `is_imported=false` и `content_status=NULL`; они не thin/unavailable и участвуют
   в embedding/gamma.
2. Короткая импортная заметка (`is_imported=true`, тело <200 рун) получает
   `needs_review` и не попадает в gamma; форма входа, пустой захват и авторская
   пометка «за авторизацией» получают `unavailable`. Проверка пользователя снимает
   статус, запускает embedding и затем gamma; без проверки заметка остаётся
   исключённой.
3. После импорта UI показывает сообщение с N и выбором «Проверить сейчас»/«Позже»;
   список проверки показывает короткие импортные заметки, чекбокс и причину; это
   работает для импорта из Go и Java/будущих сервисов через общий API-контракт.
4. При изменении заметки со статусом UI явно спрашивает и по умолчанию сохраняет
   статус; API без явного решения статус не снимает; выбор «проверена» снимает и
   пересчитывает.
5. `authwall-mark` не пишет по Personal-подобному DSN и без `--apply`, проверка
   покрыта тестом; успешный проход на копии воспроизводит hash инвентаря,
   переклассифицирует 32 thin в `needs_review`, не меняя контент/metadata/ручные
   связи.
6. Мутации: вернуть `thin-body` в автоматический `unavailable` — тест красный;
   убрать `is_imported` у импортной заметки — она ошибочно обычная; снять вопрос
   проверки/блокировку `needs_review` от gamma — соответствующий тест красный;
   снять защиту контура у `authwall-mark` — тест отказа красный.
7. Обновлены миграция, API/OpenAPI, профиль и документация; старые критерии
   AUTHWALL-1 не переписываются — это отдельная задача-исправление.

## Вне объёма

- Новый детектор при захвате, перезахват и полная UI-индикация — после 1.0.
- Полная регенерация и проверка канонического baseline — отдельная
  [`MODEL-2-REGEN-1`](MODEL-2-REGEN-1-canonical-regeneration.md).

---

## Отчёт об исполнении (Devin, 2027-01-01)

### Что реализовано

1. **Provenance и словарь статусов.** Миграция 043 добавляет `notes.is_imported`
   и расширяет `content_status` значением `needs_review`. Runtime-классификатор
   больше не выводит происхождение из формы контента: ручная заметка с
   `source_url` или первой строкой импортного вида остаётся ручной; сигналы формы
   использованы только в одноразовой legacy-backfill миграции и как диагностика в
   inventory.
2. **Единый классификатор.** `contentstatus.Classify(title, content, sourceURL,
   isImported)` используется импортом Go, generic `/import/batch` для Java и
   будущих сервисов, inventory и `authwall-mark`. Тонкая импортная заметка
   получает `needs_review`; пустое тело, canonical authwall evidence и авторская
   пометка получают `unavailable`; содержательная импортная и любая ручная —
   `NULL`.
3. **Исключение из semantic participation.** Оба статуса централизованно
   исключены в embedding-repository из corpus enumeration, recompute scan и обеих
   сторон similarity joins. Worker при встрече такой заметки удаляет stale
   embedding и не вызывает NLP/gamma. Импорт создания не ставит embedding/link
   weight задачи для исключённых строк, хотя keyword extraction/normalization
   по-прежнему допустимы.
4. **Явное решение пользователя.** API не принимает `content_status` как
   клиентское поле записи. `PUT /notes/{id}` понимает только `reviewed`:
   отсутствие ключа сохраняет статус даже при правке текста/metadata,
   `reviewed:true` очищает статус и запускает embedding/link-weight пересчёт
   даже без изменения текста, `reviewed:false` переводит заметку в
   `unavailable`. ТипScript `UpdateNoteInput` намеренно не позволяет передать
   `content_status` напрямую.
5. **UI проверки.** После bookmarklet, массового импорта и smart create
   показывается число коротких импортных заметок и объяснение, что они не
   участвуют в suggestions/automatic links до проверки. Есть действия «review
   now/later»; список показывает причину, явно подписанный checkbox
   «reviewed/проверена» и ссылку inspect-in-new-tab. В редакторах статусной
   заметки default — сохранить статус.
6. **Общий контракт импорта.** `/import/batch` возвращает top-level
   `needs_review`; async import task `progress.needs_review` и refs
   `{id,title,is_imported,content_status,reason}` обслуживают Go bookmark import
   и Java document/smart import через один API, без параллельной Java-эвристики
   длины.
7. **Безопасный bulk writer.** `authwall-mark` по умолчанию dry-run; требует
   явные `--dsn` и `--expect-hash`; `DATABASE_URL` больше не является fallback;
   `--apply --dry-run` отклоняется; host/database обязаны быть явными;
   Personal-подобные host/database/user отклоняются; запись происходит одной
   транзакцией только в `content_status` и `note_embeddings`.

### Матрица критериев приёмки

| AC | Доказательство | Итог |
|---|---|---|
| 1. Ручная короткая заметка и ручная правка — `is_imported=false`, `content_status=NULL`, участвуют в embeddings/gamma | Классификатор: `TestClassify_AUTHWALL2_ManualShortWithSourceURLStaysNormal`; manual create testcontainers: клиентский `is_imported` игнорируется, в БД `false`; migration integration: post-migration insert держит default `false`; embedding predicate не исключает `NULL` | выполнен |
| 2. Thin import — `needs_review`; empty/authwall/owner annotation — `unavailable`; оба исключены до решения | unit classifier; import service/handler tests; real PostgreSQL `TestEmbeddingRepository_ContentReviewStatusesExcluded`; worker integration `TestWorker_ExcludedContentStatusesExcludedFromGamma` и `TestWorker_ComputeEmbeddingSkipsExcludedContentStatuses` | выполнен |
| 3. После импорта UI показывает N, объяснение исключения и выбор now/later; общий API для Go/Java | `/import/batch` integration проверяет `needs_review=1` и игнорирование `reviewed` внутри import item; live Playwright mass import видит notice с `2` и текстом `automatic links`; bookmarklet live видит тот же review list; smart/mass/bookmarklet unit suites зелёные | выполнен |
| 4. При редактировании статусной заметки explicit decision; omission сохраняет | real SQL `TestReviewedDecision_ClearsAndRejectsThroughRealSQL`: omission сохраняет, `true` очищает и является recompute trigger, `false` пишет `unavailable`; live standalone edit: formatting-only save сохранил `needs_review`, explicit verify очистил | выполнен |
| 5. `authwall-mark` dry-run/hash/Personal guard и корректная переклассификация 32 строк без побочных записей | unit DSN/mode/target tests; integration fixture 32+19 rows; доказательство на копии реального корпуса — см. ниже | выполнен |
| 6. Обязательные мутации красные | таблица ниже; все мутации выполнялись на текущем execution path и восстановлены | выполнен |
| 7. Миграция/API/OpenAPI/документация обновлены | migration integration up/down; `backend/openAPI.yaml` разобран как OpenAPI 3.0.3 YAML (70 paths, 57 schemas); обновлены `API_EN`, `ARCHITECTURE_SUMMARY`, `AUTHWALL`, `TESTING`, `BOOKMARKLET`, `FRONTEND_FEATURES` | выполнен |

### Adversarial-фаза и найденные дефекты

Зелёный первый прогон не использовался как достаточное доказательство. Атаки по
категориям границ, enum validity, ownership/contract bypass, side effects и
реального execution path дали следующие исправленные находки:

1. **Implicit target bulk writer.** После первой реализации guard `authwall-mark`
   всё ещё наследовал `DATABASE_URL` как default `--dsn`. Это не нарушало букву
   старого CLI, но противоречило цели защиты: на машине владельца переменная
   может указывать на живой стек. Исправлено: default deliberately empty,
   `DATABASE_URL` игнорируется даже когда установлен.
2. **Import contract был неполон для Java/future importers.** Первый вариант
   показывал count в bookmark flow, но generic `/import/batch` не возвращал
   top-level `needs_review`. Добавлен контракт и integration regression.
3. **Review UI мог быть непонятен.** Checkbox первоначально не был достаточно
   явно подписан, а у строки не было inspect-in-new-tab. Добавлены visible label
   и ссылка; live spec проверяет оба элемента.
4. **Первый notice называл только число.** Пользователь видел «2 short notes»,
   но не последствие «out of suggestions and automatic links». Текст исправлен и
   live spec проверяет именно эту фразу.
5. **Edit modal молча стирал metadata.** Существующая форма отправляла
   `metadata:{}`; для AUTHWALL это уничтожало `source_url`. Форма теперь опускает
   ключ, потому что metadata в ней не редактируется; regression проверяет
   отсутствие `metadata` в payload.
6. **Multi-select race.** Наивная реализация массового подтверждения теряла часть
   выбранных id, когда completed rows выходили из списка во время sequential
   requests. Regression фиксирует снимок selected ids и подтверждает оба вызова.
7. **Test fixture был честно остановлен SSRF guard.** Первая live-фикстура на
   RFC1918 Docker network не являлась дефектом продукта: guard правильно ответил
   `host "import-fixture" does not resolve to a public IP`. Инфраструктура
   исправлена изолированной public-looking Docker-only сетью `11.0.0.0/24`,
   fixture `11.0.0.10`; canonical `docker-compose.test.yml` и `TESTING.md`
   документируют границу.
8. **Operational boundary bulk writer.** Self-review показал, что inventory hash
   связывает содержимое корпуса, но не может отличить legacy `unavailable` от
   более позднего человеческого решения с тем же значением. Поэтому
   `docs/operations/AUTHWALL.md` прямо фиксирует: `authwall-mark` — одноразовый
   миграционный шаг до появления review decisions, а не repair tool после них.

### Мутации реального execution path

Каждая мутация применялась точечно, прогон давал красный результат, файл затем
восстанавливался; финальные зелёные прогоны выполнены после восстановления.

| Мутация | Красное доказательство |
|---|---|
| thin-body снова автоматически `unavailable` в `Classify` | `go test ./internal/application/contentstatus` — exit 1; ожидалось `needs_review`, получено `unavailable` |
| explicit provenance заменён на `false` в async bookmark import | `TestProcessImportTask_AUTHWALL2_ShortImportsNeedReviewAndSkipEmbedding` — exit 1; `progress.needs_review` стал 0 вместо 1 |
| explicit provenance заменён на `false` в `/import/batch` | `TestImportBatch_AUTHWALL2_ThinImportNeedsReviewAndSkipsEmbedding` — exit 1: сохраняемая заметка потеряла `needs_review`, matcher реального `Save` не совпал |
| `needs_review` удалён из централизованного embedding predicate | integration pgvector tests краснели: excluded notes возвращались в corpus/recompute/similarity |
| worker mutation, разрешающая embedding/gamma для `needs_review` | worker integration краснел: появлялся embedding/gamma путь для исключённой заметки |
| removal/ignoring explicit review decision в update path | real SQL/unit tests краснели: omission или `reviewed:false/true` переставали иметь требуемый результат |
| removal/default bypass review question в frontend paths | component specs краснели на обоих editors и review panel |
| Personal-target protection заменена на allow | `authwall-mark` unit tests отказа краснели |
| `is_imported` удалён из inventory reproducibility hash | inventory test краснел: provenance drift не менял hash |
| boundary `<=` вместо `<` у 200-rune thin threshold | classifier boundary tests краснели на ровно 200 рун |

### Доказательство на копии реального корпуса

Полный журнал и агрегаты лежат в
`docs/verify/authwall2-inventory-2026-12-31/README.md` и `inventory-report.md`;
построчные JSONL/DSN/данные корпуса в Git не включены.

- Backup восстановлен только в disposable Docker copy; Personal-стек не
  запускался и не изменялся.
- После миграций 042/043: 117 живых заметок, 107 imported и 10 manual.
- Два inventory-запуска побайтово совпали; hash:
  `7ce3e84629eb305756fe490f4cee91c3123b1473bc78dc0f2fbd13eee9051b3d`.
- Inventory counts: `needs_review=32`, `unavailable=19`,
  `manual_or_available=66`, `borderline=4`.
- Так как backup предшествовал operational marking AUTHWALL-1, на copy прозрачно
  восстановлено входное состояние: те же 51 строка были `unavailable` перед
  проверкой перехода.
- `authwall-mark --apply` вывел:
  `done: status rows written=51 embedding rows purged=51`.
- Fingerprint до/после:
  `bb77ab93b4417ff522d2187933cf9526|6415fb2d1e8ef0be75b185d359acd9ce|16|121`
  → `bb77ab93b4417ff522d2187933cf9526|6415fb2d1e8ef0be75b185d359acd9ce|16|70`.
  Digest контента/metadata, digest ручных связей и число 16 ручных связей не
  изменились; изменилось только число embedding rows.
- Финальное распределение: `needs_review=32`, `unavailable=19`, `NULL=66`.
  Оставшиеся 70 embeddings — 66 живых непомеченных + 4 soft-deleted строки.

### Финальные проверки

Backend:

- `cd backend && go test ./...` — exit 0, все пакеты зелёные.
- production backend Docker build `docker build -f backend/Dockerfile -t
  kg-authwall2-backend-proof .` — exit 0, image
  `sha256:76e8f500fed2a74244758e24f291a31287515158129944f8247bcfbdb1cfa3dd`.
- `go test -tags=integration ./internal/infrastructure/db/postgres -run
  'TestMigration043_|TestEmbeddingRepository_ContentReviewStatusesExcluded' -count=1`
  — ok, 47.420s.
- `go test -tags=integration ./internal/infrastructure/queue -run
  'TestWorker_ExcludedContentStatusesExcludedFromGamma|TestWorker_ComputeEmbeddingSkipsExcludedContentStatuses'
  -count=1` — ok, 25.332s.
- `go test -tags=integration ./cmd/authwall-mark -run
  'TestAuthwallMarkIntegration_ReclassifiesThinAndPurgesEmbeddings' -count=1` —
  ok, 7.851s.
- `go test -tags=integration ./internal/interfaces/api/notehandler -run
  'TestNoteHandlerIntegrationSuite/TestReviewedDecision' -count=1` — ok,
  6.979s.

Frontend/static contract:

- `npm run test:unit` — **181/181 файлов, 1900/1900 тестов**, 186.39s.
- `npm run check` — exit 0, **0 errors / 0 warnings**; сохраняются только
  pre-existing SvelteKit alias/tsconfig notices вне diagnostics.
- `npm run lint -- --no-cache` — exit 0.
- `npm run check:circular` — exit 0, циклов нет, 267 файлов.
- `python scripts/verify/test_preflight.py` — **22/22 OK**; вывод `9/9` относится
  к числу preflight checks, а не контейнеров, и теперь покрывает десятый
  `kg-test-import-fixture`.
- `python` YAML parse `backend/openAPI.yaml` — OpenAPI 3.0.3, 70 paths, 57
  schemas. Полный внешний schema validator в окружении не установлен, поэтому это
  parser-level validation плюс contract tests, не формальный валидатор схемы.

Live proof на изолированном стенде `kg-devin-authwall2` с реальной auth,
backend `127.0.0.1:20083`, frontend `127.0.0.1:3202`:

- production frontend image собран из финального кода, image
  `sha256:792dc8efdd1ea411092fe19e3fd710a4424d79a9d900321ba8f0870e42eafd6f`;
- backend/frontend health 200, `SKIP_AUTH=false`, fixture resolution
  `import-fixture -> 11.0.0.10`;
- `FRONTEND_URL=http://127.0.0.1:3202 BACKEND_URL=http://127.0.0.1:20083 npx
  playwright test tests/authwall-2-live.spec.ts --project=chromium-real-auth` —
  **3/3 passed, 9.4s**;
- сценарии доказали: mass import notice/count, verify→`NULL`, reject→
  `unavailable`, standalone edit omission preserves/explicit verify clears,
  bookmarklet review list, open links и visible reason.

Скриншоты визуально проверены и лежат в `docs/agents/screenshots/authwall-2/`:

- `mass-review-notice.png` — notice с числом 2 и explicit последствием для
  automatic links;
- `mass-review-list.png` — две строки review list с reason/open/reviewed;
- `mass-review-complete.png` — решения сохранены, pending rows ушли;
- `edit-review-default.png` — default preserve в редакторе;
- `edit-review-verify.png` — explicit verify перед сохранением;
- `bookmarklet-review.png` — тот же review list после bookmarklet import.

### Границы и нерешённое вне объёма

- Полная canonical gamma regeneration и baseline noise delta **не** объявляются
  доказанными здесь; это explicit scope of `MODEL-2-REGEN-1`.
- Верификация пользователя не вычисляет embedding синхронно в HTTP request; она
  запускает обычный asynchronous pipeline.
- `authwall-mark` — одноразовый migration step, а не repair/merge tool после
  появления пользовательских review decisions; эта граница записана в
  `docs/operations/AUTHWALL.md`.
- Reduced search payload не расширялся review fields; полный note/import task
  response является контрактом для UI.
- RFC1918 SSRF guard не ослаблялся. Public-looking `11.0.0.0/24` используется
  только внутри isolated Docker bridge для deterministic fixture и не должен
  переиспользоваться для реальных сервисов.
