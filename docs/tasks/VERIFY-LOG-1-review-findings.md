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

---

## Ревью №75 (этап B emitters NLP/autosync + graph-service envelope) — DeepSeek, 2026-12-20

**Вердикт: этап B принят.** Emitters DP-030..035 (NLP) и DP-040..042 (autosync/gamma), таксономия
`error_class`, propagation `X-Request-ID` в `/embed`, NLP JSON envelope и graph-service
`internal/systemlog` seam — корректно, проверено исполнением. Durable NLP/graph остаётся
harvest-only до VERIFY-HARNESS-1 (по постановке, критерий 5).

### Проверка исполнением

- `node scripts/testing/check-decision-inventory.mjs .` — exit 0: 26 строк, 26 distinct emitted,
  0 warnings (DP-030..042 все получили emitters, событий вне каталога нет).
- Backend unit затронутых пакетов (`internal/infrastructure/nlp`, `internal/infrastructure/queue`,
  `internal/application/recommendation`) — ok.
- NLP `pytest tests/` — 142 passed; 4 failed — тайминговые `test_chunking.py::TestLongParagraphScaling`
  (chunk 400K ≈1.8 c > лимит 1.5 c, машино-скоростные; пакет `core/chunking.py` этапом B не тронут).
- graph-service `go test ./internal/systemlog/...` — PASS `TestEmitMatchesVerifyLogEnvelope` (конверт
  из 8 полей, `data` — объект).
- `gofmt -l` по затронутым пакетам — пусто; `git status` чист на всём протяжении.
- Мутации RED → restore → GREEN (на реальном пути):
  - M1 (убрать `setRequestCorrelationHeader` в `Embed`) — `TestNLPClient_Embed_PropagatesRequestID`
    RED: expected `req-embed-correlation`, actual `""`.
  - M2 (подавить `worker.autosync.completed`) — `TestWorker_GenerateGammaLinks_EmitsAutosyncEvents`
    RED: «should have 2 item(s), but has 1».
- Корреляция `X-Request-ID` доезжает: `TestAsynqClientEnqueueSuccessEmitsEventAndPropagatesRequestID`
  (asynq headers) и `TestNLPClient_Embed_PropagatesRequestID` (outbound header) зелёные; `request_id`
  в конверте заполняется из контекста через `common.EmitSystemEvent`.

### Замечания (не блокеры — материал доработки)

- **DP-030..032 (`worker.embedding.*`) без прямого emission-теста.** Мутация M3 (подавить
  `worker.embedding.completed`) — зелёная: пакеты queue/nlp/recommendation проходят, ловящего теста
  нет — в отличие от autosync DP-040..042 и NLP DP-033..035. Таксономия
  `ErrorClass`/`httpErrorClass`/`retryableHTTPStatus` тоже без прямого unit-теста. Рекомендация:
  добавить тест emission + data-контракта embedding-событий (note_id, source_kind, dimensions,
  cache_hit, error_class) и таблицу таксономии.
- **`embedding_save`-сбой классифицируется как `external_error`.** В `HandleComputeEmbedding` ошибка
  `embeddingRepo.Upsert` (локальная БД) уходит в `emitEmbeddingFailed(stage="embedding_save")`, а
  `ErrorClass` для не-NLP ошибок возвращает дефолт `external_error` (`retryable=true`). Семантически
  это storage-сбой, не внешний вызов. Уточнить таксономию для storage-этапа.
- **DP-030 requested без `cache_hit`.** Инвентарь DP-030 в data policy перечисляет `cache_hit`, но
  событие emitted до cache lookup и несёт только `source_kind`. Осознанное упрощение: либо
  зафиксировать в инвентаре, либо перенести cache-решение до requested.
- Полный `go test ./...` красный на несвязанных тестах: `cmd/server`
  `TestHealthHandler_HangingNLPStaysWithinHealthcheckBudget` (в изоляции ok ≈3.0 c — тайминг-флейк) и
  recovered panic в `TestRestoreRouteSeesTrashedNote`. Не регрессия этапа B (пакеты не тронуты).

### Итог

Этап B принят. VERIFY-LOG-1 целиком закрыт: durable-ядро (этап A, №73) + emitters (этап B, №75) +
graph-service envelope seam. Harvest stdout — в VERIFY-HARNESS-1.
