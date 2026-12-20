# VERIFY-LOG-1. Этап A — durable-ядро: материал сдачи

**Статус:** на ревью DeepSeek — **только этап A durable-ядро**, не весь остаток VERIFY-LOG-1.
**Родительская постановка:** [VERIFY-LOG-1-remainder.md](VERIFY-LOG-1-remainder.md) (этап A, пункты 1–4), далее [VERIFY-LOG-1-system-event-journal.md](VERIFY-LOG-1-system-event-journal.md).
**Нормативный каталог:** [../verify/decision-inventory.md](../verify/decision-inventory.md).
**Автор постановки:** DeepSeek. **Исполнитель:** Devin. **Ревьюер:** DeepSeek.

Этот файл — материал сдачи. Он не меняет критерии приёмки постановки и не закрывает этап B (эмиттеры NLP/autosync).

## 1. Что именно сдано

| Пункт постановки | Реализация |
|---|---|
| 1. Миграция `event_log` | `backend/migrations/041_create_event_log.{up,down}.sql`: колонки конверта 1:1 (`ts`, `level`, `service`, `event`, `msg`, `layer`, `request_id`, `data JSONB`), `created_at` — время вставки; индексы по `ts`, `request_id`, `event`, `service`, `level`, `layer`. Retention — чистка писателем по `EVENT_LOG_RETENTION_DAYS` (пункт задокументирован в миграции и `docs/operations/EVENT_LOG.md`). |
| 2. Durable writer/consumer | `backend/internal/infrastructure/systemlog/eventlog_writer.go`: асинхронная горутина с каналом (1024), non-blocking enqueue, одна повторная попытка через 250 мс, drop с счётчиками после исчерпания, drain при graceful shutdown (бюджет 10 с), retention purge при старте и раз в 24 ч. Вставки — на фоновом контексте писателя: request context умирает с ответом и не должен отменять хранение. |
| 3. Конверт и политика данных | В таблицу уходит **санитизированная** копия `data` — та же, что рендерится в stdout (`systemlog.Logger.EmitSystemEvent` веерит событие в sink после stdout). Доказательство секретов нет — тест `TestDurableEventReachesSinkWithSanitizedData` + интеграционный `TestEventLogWriterEndToEnd` с SELECT. |
| 4. Минимальный доступ | `backend/cmd/eventlog/main.go`: read-only CLI, JSON lines, фильтры `--event/--request-id/--service/--level/--since/--limit`, DSN из `DATABASE_URL` или `-dsn`. |
| Durable-набор | `systemlog/durable.go` — зеркало durable=yes строк инвентаря. Двусторонний cross-check — `TestDurableSetMatchesInventory` читает `docs/verify/decision-inventory.md` и краснеет при расхождении в любую сторону. |
| Проводка | `cmd/server`: писатель создаётся после миграций в `run()`, закрывается в cleanup **до** закрытия пула БД. `cmd/worker`: после connect; таблица создаётся миграциями backend'а — до их применения вставки worker'а являются посчитанными операционными ошибками, а не падением (задокументировано). |
| Конфигурация | `EVENT_LOG_RETENTION_DAYS` (env, default 30, 0 отключает purge) во всех четырёх compose-вариантах и `.env.example`; `SYSTEM_LOG_LEVEL` уже был. `docs/operations/CONFIGURATION_EN.md`/`_RU.md` обновлены. |

Попутно исправленные дефекты — раздел 3.

## 2. Ключевые проектные решения и их основания

- **Асинхронно, не синхронно.** Постановка допускала синхронную запись при измерении, но durable-события сидят exactly в критическом пути (login, CRUD заметок): деградировавший PostgreSQL добавлял бы latency именно туда. Цена — потеря хвоста журнала при падении процесса между enqueue и вставкой; смягчение — stdout остаётся полным потоком, а shutdown драит буфер. Лимит задокументирован в EVENT_LOG.md.
- **Drop, не блокировка, при переполнении.** Блокировать HTTP-запрос журналированием — инвертировать приоритет системы. Drop считается в `dropped` и логируется в stderr.
- **Без батчинга вставок.** Durable-события редки (единицы в минуту при обычной нагрузке); одиночные INSERT проще в рассуждении об ошибках. Если измерение покажет проблему — отдельное решение.
- **`ts` конверта — время эмиссии, `created_at` — время вставки.** Микросекундное расхождение с stdout `ts` задокументировано: корреляция идёт по `request_id`/событию/идентификаторам, не по точному времени.
- **Не экспортируем счётчики по HTTP пока** — операционные сигналы задокументированы через stderr-строки; метрики — отдельная постановка, если понадобится.

## 3. Дефекты, найденные adversarial-фазой этапа A

1. **`token_lookup` редактировался санитайзером** (наследие среза b86e3cc). Ключ начинается с `token_` → `IsSensitiveKey` → `[redacted]` в stdout: диагностическое поле DP-003, разрешённое инвентарём, не доходило до журнала и не дошло бы до таблицы. Тесты среза захватывали событие фейковым логгером **до** санитизации и не могли это увидеть. Исправлено на `token_lookup_type` (технический суффикс `_type`); регрессия — `TestTokenLookupTypeSurvivesRendering` через настоящий рендерер, плюс обновлённый middleware-тест.
2. **NaN/Inf в `data` ломали бы всё.** `encoding/json` не маршалит нефинитные float: одна такая метрика — и вставка durable-события падает всегда (stdout тоже пострадал бы). Теперь redacted в `SanitizeData`; тест `TestNonFiniteFloatsAreRedactedBeforeStorage`.
3. **Первый тест drain не проверял drain.** При FIFO события, попавшие в канал до stop, обрабатываются в основном цикле и без drain — мутация «убрать drain» оставалась бы зелёной на наивном тесте. Drain реально защищает только гонку «enqueue прошёл проверку closed и встал в канал позади stop». Добавлен детерминированный `TestWriterDrainStoresEventsThatRacedBehindStop` (инъекция в канал белым ящиком); мутация M3 подтверждена красной.

Дефектов, ломающих приёмку, после исправлений не осталось. Наблюдения вне объёма — раздел 6.

## 4. Доказательства исполнителя

Прогоны на момент сдачи (все `-count=1`):

- `cd backend && go test ./...` — зелёный полностью, exit 0, 58 пакетов ok, FAIL отсутствуют.
- `cd backend && go test -tags=integration ./internal/infrastructure/systemlog/ -run TestEventLog` — 4/4 PASS на testcontainers pg16:
  - `TestEventLogMigrationSchema` — вся цепочка миграций 001..041 применяется на чистой БД; колонки конверта и все шесть индексов на месте;
  - `TestEventLogWriterEndToEnd` — durable-событие читается SELECT'ом без модификации данных: конверт совпадает, `request_id` доехал, секрет redacted, stdout-only событие того же запроса в таблице отсутствует;
  - `TestEventLogRetentionPurge` — строка старше 30 дней удалена, свежая сохранена (ловит оба направления ошибки);
  - `TestEventLogCloseFlushesBeforeReturning` — Close без явного Flush драит буфер.
- `node scripts/testing/check-decision-inventory.mjs .` — OK, 17/26 emitters; 9 warnings — ровно DP-030..042 этапа B, как задумано.
- `node scripts/testing/check-config-registry.mjs .` — OK, drift нет (env-only ключ по прецеденту system_log_level, в config/*.json не добавлялся).
- `node scripts/testing/check-docs-links.mjs .` — OK.
- `go run cmd/checkconfig/main.go ../knowledge-graph.config.json` — OK.
- `go vet` по затронутым пакетам включая `-tags=integration` — чисто; `gofmt -l` — чисто.

Мутации на реальном пути выполнения, все подтверждены красным и восстановлены:

| Мутация | Поймавший тест | Итог |
|---|---|---|
| M1: снять фильтр `IsDurableEvent` в EmitSystemEvent | `TestNonDurableEventStaysOutOfSink` | RED |
| M2: передать в sink `event.Data` без санитизации | `TestDurableEventReachesSinkWithSanitizedData` (секрет в таблице) | RED |
| M3: убрать `drain()` при stop | `TestWriterDrainStoresEventsThatRacedBehindStop` | RED |
| M4: убрать повторную попытку вставки | `TestWriterRetriesTransientFailureOnce` | RED |
| M5: блокирующий enqueue при полном буфере | `TestWriterEnqueueNeverBlocksWhenBufferFull` (2s timeout) | RED |
| M8: подавить fan-out в sink целиком | `TestDurableEventReachesSinkWithSanitizedData` | RED |
| M9: потерять `emittedAt` в TS | не собирается: переменная становится неиспользуемой — мутация не может пройти молча; плюс интеграционный тест проверяет правдоподобие ts | n/a (build) |
| MI1: инвертировать направление purge (`ts >` вместо `ts <`) | `TestEventLogRetentionPurge` (integration) — свежая строка удалена, тест красный | RED |

По правилу «зелёная мутация — находка о мутации» две проверки были усилены до красного результата на реальном пути (раздел 3, пункт 3); слепых тестов в итоговом наборе не выявлено.

## 5. Proof на тест-стеке (AC1)

Прогон 2026-12-13 на `docker-compose.test.yml` (dev/personal остановлены по регламенту и с разрешения владельца, после прогона подняты обратно; test-seed zero-UUID пользователя — штатный `seed-test-data.ps1` шаг). Базовая линия: `SELECT count(*) FROM event_log` = 0, миграция 041 применена в стеке (`Applied migration: 041` в логе backend).

Сценарий: register testuser → login с неверным паролем (401) → login верный → create note → delete note → повторный login с неверным паролем; затем 6 с ожидания flush и worker-обработки.

`SELECT ... FROM event_log ORDER BY id` — **14 строк**, выдержка:

```
 1 | warn  | backend | auth.login.failed    | invalid_credentials
 6 | info  | backend | auth.login.succeeded | login=testuser
11 | info  | backend | note.create.accepted | note_id=b64ed68c…, request_id=b9b4d697…
12 | info  | backend | note.delete.accepted | note_id=b64ed68c… (та же заметка)
13 | warn  | backend | auth.login.failed    | invalid_credentials
14 | error | worker  | worker.task.failed   | note_id=b64ed68c…, request_id=b9b4d697…
```

Ключевые факты доказательства:

- **AC1 выполнен**: после прогона `SELECT` из `event_log` возвращает durable-события — чтением, без модификации данных.
- **Кросс-сервисная корреляция (родительский AC3) видна прямо в таблице**: `note.create.accepted` (backend) и `worker.task.failed` (worker) одного пользовательского запроса делят `request_id` `b9b4d697-b958-42ec-bbed-90a423d53dd9` — два независимых окна наблюдения (HTTP и очередь). `worker.task.failed` здесь — честный durable-след: embedding-задача упала, потому что заметку уже удалили; повторные попытки тоже записаны (id 14–16).
- **CLI-доступ (пункт 4 постановки)**: `go run ./cmd/eventlog --event note.delete.accepted` вернул строку JSON с конвертом полей; `--request-id b9b4d697-…` вернул ровно 4 строки — backend create + 3 worker retry, то есть раскладку одного запроса по сервисам.
- **stdout-only события в таблицу не попали**: `note.create.rejected` (500 из-за zero-UUID до сидинга, виден в stdout) и `queue.note_task.enqueued` в `event_log` отсутствуют — при том что в stdout backend-лога они есть. Это негативный контроль фильтра durable=yes на живом стеке.
- В `data` ни в одной строке нет title/content заметок, паролей, токенов и raw error strings — видно невооружённо по SELECT-выводу выше (`reason_class`, идентификаторы, `retryable`, `attempt`).

Наблюдения прогона (не блокеры):

- `user_id` в `note.create.accepted`/`note.delete.accepted` пуст при SKIP_AUTH — user id берётся из auth-контекста, который skip-auth не заполняет по-настоящему. Это свойство skip-auth режима, а не durable-ядра; на стеке с реальной аутентификацией поле заполнено. Кandidат для разбора в этапе B или инвентаре.
- Первые попытки create до сидинга zero-UUID пользователя падали с FK `notes_creator_id_fkey` — ожидаемое поведение тест-стека без шага `test-seed` (задокументирован в seed-test-data.ps1); дало честные `note.create.rejected` в stdout.

## 6. Что проверять ревьюеру

1. Дифф против раздела 1: объём совпадает, посторонних файлов нет. Миграция — additive (IF NOT EXISTS), down — честный DROP.
2. Проводку `cmd/server/main.go` и `cmd/worker/main.go`: писатель закрывается до исчезновения пула БД; ошибки закрытия — warning, не fatal.
3. Что `Enqueue` действительно non-blocking и drop-on-full — а не формально (мутация M5 воспроизводима: вернуть блокирующую вставку — тест виснет 2 с и краснеет).
4. Что `data` в таблице — именно санитизированная копия, а не «похожая» (мутация M2).
5. Новый ключ `token_lookup_type` в middleware — согласовать с инвентарём: DP-003 data policy говорит «token lookup type», формально строку инвентаря править не нужно (политика не именует ключ), но ревьюер может решить иначе.
6. Наблюдения вне объёма (не блокеры этапа A, материал для следующих постановок):
   - **`msg` не санитизируется** ни в stdout, ни в таблице: все нынешние эмиттеры используют статические строки, но контракт «msg — стабильная строка без динамики» нигде не enforced. Предложение: зафиксировать правило в инвентаре/постановке этапа B или добавить длину-фильтр.
   - **Окно worker-first-start**: при холодном старте стека worker может начать раньше применения миграций backend'ом — вставки этого окна дропаются (stdout их хранит). Принять как documented limit или вынести в отдельную постановку (например, миграции в worker или ожидание таблицы).
   - **`created_at` vs `ts`** — осознанное расхождение, задокументировано; если харвестер захочет строгий порядок событий одного request_id, сортировать по `ts`, а не `id`.
   - **Durable-события NLP/graph-service** (этап B): Python/graph-service не имеют писателя в PostgreSQL — постановке этапа B нужно решить путь (свой writer, relay через backend или harvest-only).

## 7. Граница сдачи

Остаётся на этап B (не сдано здесь): эмиттеры DP-030..DP-035 (NLP client/model readiness), DP-040..DP-042 (autosync/gamma), таксономия `error_class` для NLP/external calls, graph-service envelope alignment. Harvest stdout — VERIFY-HARNESS-1. Полная замена `log.Printf` — вне первой партии.
