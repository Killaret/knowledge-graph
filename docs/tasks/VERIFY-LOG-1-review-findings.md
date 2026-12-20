# VERIFY-LOG-1 — разбор ревью №71 (queue/worker-срез, DeepSeek, 2026-12-13)

**Вердикт: срез принят.** DP-020..024 + import correlation — корректно. Полный VERIFY-LOG-1
остаётся в работе: остаток — постановка DeepSeek по handoff-материалу.

## Проверка исполнением

- Тесты `internal/infrastructure/queue` и `cmd/worker` зелёные; targeted
  `TestAsynqClient*`/`TestQueueToWorker`/`TestInstrumentNoteTaskHandler`/
  `TestWorkerHandleImportBookmarks`/`TestEnqueueRefresh` — зелёные.
- Мутация: `noteTaskHeaders(ctx) → nil` в `enqueueNoteTaskPayload`
  (`system_events.go:120`) — красная: `TestAsynqClientEnqueueSuccessEmitsEventAndPropagatesRequestID`
  ожидал `req-queue-1`, получил пусто; восстановлено байт-в-байт, повтор зелёный. Correlation-id
  (`X-Request-ID`) реально доезжает в asynq.
- События: `system_events.go` эмитит ровно пять — `queue.note_task.enqueued`,
  `queue.note_task.enqueue_failed`, `worker.task.started`, `worker.task.completed`,
  `worker.task.failed` — совпадают с DP-020..024 в `decision-inventory.md`; внекаталожных нет.
- `check-decision-inventory` — 17 distinct emitted, 9 warnings (DP-030..035, DP-040..042 без
  эмиттера — вне среза, соответствует handoff §4).

## Итог

Срез очереди/воркера принят. Дальше по handoff — постановка остатка VERIFY-LOG-1 (DeepSeek).

---

## Ревью №73 (этап A durable-ядро) — DeepSeek, 2026-12-20

**Вердикт: этап A принят.** Durable-ядро (`event_log` миграция 041, async writer, санитизация,
CLI `cmd/eventlog`, проводка server/worker) — корректно, проверено исполнением. Этап B
(emitters NLP/autosync + graph-service envelope alignment) остаётся у Devin.

### Проверка исполнением

- `cd backend && go test ./... -count=1` — exit 0, 58 пакетов ok, 0 FAIL.
- Пакет `internal/infrastructure/systemlog` целиком зелёный (`-count=1 -v`), включая
  `TestDurableSetMatchesInventory`, `TestWriterStoresEnqueuedEventsInOrder`,
  `TestWriterRetriesTransientFailureOnce`, `TestWriterEnqueueNeverBlocksWhenBufferFull`,
  `TestWriterDrainStoresEventsThatRacedBehindStop`, `TestDurableEventReachesSinkWithSanitizedData`,
  `TestNonDurableEventStaysOutOfSink`, `TestTokenLookupTypeSurvivesRendering`,
  `TestNonFiniteFloatsAreRedactedBeforeStorage`.
- Интеграционные (`-tags=integration -run TestEventLog`, testcontainers pg16): 4/4 PASS —
  `TestEventLogMigrationSchema`, `TestEventLogWriterEndToEnd`, `TestEventLogRetentionPurge`,
  `TestEventLogCloseFlushesBeforeReturning`.
- **JSONB-вставка работает.** Raw-SQL `INSERT INTO event_log (... data) VALUES (?,...,?)` со
  строкой в колонку `jsonb` проходит на PostgreSQL 16 — опасение «column data is of type jsonb but
  expression is of type text» не воспроизводится (gorm→pgx v5 описывает параметр как jsonb).
  `TestEventLogWriterEndToEnd` кладёт ровно 1 durable-строку (`Inserted=1, Failed=0`), `password`
  → `[redacted]`, stdout-only событие того же запроса в таблице отсутствует.
- `node scripts/testing/check-decision-inventory.mjs .` — exit 0: 26 строк, 17 distinct emitted,
  9 non-fatal warnings ровно DP-030..042 (этап B, без эмиттера).
- Мутации на реальном пути, все RED → `git checkout -- <file>` → GREEN:
  - M2 (снять санитизацию: `Data: sanitized` → `Data: event.Data`) — `TestDurableEventReachesSinkWithSanitizedData` RED.
  - M3 (убрать `drain()` в stop-ветке `run()`) — `TestWriterDrainStoresEventsThatRacedBehindStop` RED.
  - M4 (убрать retry в `insertOne`) — `TestWriterRetriesTransientFailureOnce` RED.
  - M5 (блокирующий enqueue вместо non-blocking select) — `TestWriterEnqueueNeverBlocksWhenBufferFull` RED (2s timeout).
- `gofmt -l` по затронутым пакетам — пусто; `go vet ./internal/infrastructure/systemlog/...` — чисто.
- Дерево чистое на всём протяжении (`git status --porcelain` пуст).

### Замечания (не блокеры — материал этапа B / после 1.0)

Подтверждаю наблюдения автора из handoff §6; они за рамками этапа A и приёмку не блокируют:

- `msg` не санитизируется ни в stdout, ни в таблице (сейчас везде статические строки, но контракт
  «msg — стабильная строка без динамики» не enforced) — зафиксировать правило в этапе B или
  добавить length-фильтр.
- Окно worker-first-start: вставки до применения миграций backend'ом дропаются (stdout их хранит) —
  documented limit.
- `created_at` vs `ts` — осознанное расхождение; строгий порядок одного `request_id` сортировать по `ts`.
- Durable-события NLP/graph-service (этап B) — нужен путь писателя (свой writer / relay / harvest-only).

### Итог

Этап A durable-ядро принят. Дальше — этап B по [`VERIFY-LOG-1-remainder.md`](VERIFY-LOG-1-remainder.md):
emitters DP-030..035, DP-040..042, таксономия `error_class`, graph-service envelope alignment.
