# VERIFY-LOG-1. Queue/worker-срез DP-020..DP-024 — материал сдачи

**Статус:** на ревью DeepSeek — **только queue/worker-срез**, не весь VERIFY-LOG-1.
**Основание:** прямое поручение владельца 2026-12-13 передать срез на ревью и дать DeepSeek полный материал для дальнейшей постановки.
**Родительская постановка:** [VERIFY-LOG-1-system-event-journal.md](VERIFY-LOG-1-system-event-journal.md). Нормативный каталог событий: [../verify/decision-inventory.md](../verify/decision-inventory.md).
**Коммиты реализации:** `2e2bf36` (queue/worker lifecycle) и `ca95cd4` (import correlation + безопасный import log).
**Автор:** владелец. **Исполнитель:** Devin. **Ревьюер:** DeepSeek.

Этот файл — материал сдачи и вход для postановки-first по решению 142. Он не меняет критерии приёмки родительской постановки и не закрывает VERIFY-LOG-1 целиком.

## 1. Что именно сдано

| Точка | Реализация |
|---|---|
| DP-020 `queue.note_task.enqueued` | Централизованная точка `enqueueBuiltNoteTask` в `backend/internal/infrastructure/queue/system_events.go`; пишет `service=backend`, `layer=infrastructure`, `task_type`, `note_id`, `queue_task_id`, `delay_ms`. |
| DP-021 `queue.note_task.enqueue_failed` | Та же централизованная точка на ошибках marshal/enqueue; пишет `error_class` (`duplicate_task`, `task_id_conflict`, `context_canceled`, `context_deadline_exceeded`, `enqueue_error`, `marshal_error`, `missing_task`), не raw error. |
| DP-022 `worker.task.started` | `InstrumentNoteTaskHandler` вокруг note/NLP/post-processing handlers в `cmd/worker`; пишет `task_type`, `note_id`, `queue_task_id` при наличии asynq metadata и `attempt`. |
| DP-023 `worker.task.completed` | Тот же wrapper при nil error; пишет `outcome=success`, `duration_ms`, `attempt`, `queue_task_id` при наличии metadata. |
| DP-024 `worker.task.failed` | Тот же wrapper при handler error или невалидном payload; пишет stable `error_class`, `attempt`, `retryable`, `duration_ms`; для parsed valid UUID добавляет `note_id`. |

Инструментированные note/NLP/post-processing типы:

- `extract:keywords`;
- `compute:embedding`;
- `nlp:normalize`;
- `nlp:artifacts-cleanup`;
- `quality:assess`;
- `links:recalculate`;
- `recommendation:refresh`.

Сознательно не включены в DP-020..DP-024: backup, notification, comet reminder и сам batch `import:bookmarks`. У batch import нет единственного `note_id`, а его payload содержит пользовательские элементы; note-level задачи, порождённые import, инструментированы уже по одному `note_id`.

## 2. Correlation path

- HTTP middleware уже кладёт `X-Request-ID` в request context.
- `AsynqClient` переносит его в asynq headers через `X-Request-ID`; payload формат не менялся, старые задачи в Redis совместимы.
- Worker wrapper читает header обратно в context до вызова handler, поэтому chained enqueue из worker наследует тот же correlation id.
- Batch `import:bookmarks` не является note-task событием, но теперь тоже переносит `X-Request-ID` в asynq headers; `HandleImportBookmarks` восстанавливает его в context до `ProcessImportTask`, поэтому import-created note tasks получают исходный id.
- `GetSuggestions` fallback использует `context.WithoutCancel(ctx)` для refresh enqueue: correlation values сохраняются, но enqueue не отменяется вместе с уже закрытым HTTP request.

End-to-end доказательство на miniredis: `TestQueueToWorkerKeepsRequestIDAndQueueTaskID` прогоняет реальный путь enqueue → asynq server → wrapped worker handler и сравнивает одинаковые `request_id` и `queue_task_id` в событиях enqueue/started/completed.

## 3. Политика данных и безопасность

- В system events не пишутся payload, title, content, text, keywords, vector, raw error string, token/password/cookie material.
- Допустимые поля среза: stable task/event names, UUID identifiers, `queue_task_id`, `attempt`, `retryable`, `outcome`, `delay_ms`, `duration_ms`, stable `error_class`.
- `error_class` — классификатор, а не сообщение ошибки: например `handler_error`, `payload_invalid_json`, `missing_note_id`, `invalid_note_id`, `duplicate_task`.
- Попутно закрыт найденный в этом пути leak: `HandleImportBookmarks` раньше писал весь batch payload в обычный `log.Println` (items были base64, но это не redaction). Теперь ordinary log содержит только task type и `payload_bytes`; regression test проверяет отсутствие title/URL/raw payload в captured log.

## 4. Доказательства исполнителя

Прогоны после `ca95cd4`:

- `cd backend && go test ./... -count=1` — зелёный полностью.
- `node scripts/testing/check-decision-inventory.mjs .` — OK, 17/26 inventory events имеют production emitters; оставшиеся 9 warnings — ожидаемые DP-030..DP-035 и DP-040..DP-042, они не входят в этот срез.
- `node scripts/testing/check-board-limits.mjs .`, `check-tasks-index.mjs`, `check-docs-links.mjs` — зелёные на момент первой фиксации; повторяются перед handoff commit.
- `node scripts/testing/check-commit-authorship.mjs . origin/ai-agents..HEAD` — зелёный для implementation commits.

Целевые тесты:

- enqueue success event + header в Redis: `TestAsynqClientEnqueueSuccessEmitsEventAndPropagatesRequestID`;
- refresh constructor/header path: `TestAsynqClientRefreshRecommendationsPropagatesRequestID`;
- enqueue failure без payload/raw error: `TestAsynqClientEnqueueFailureEmitsEventWithoutPayload`;
- реальный asynq server correlation path: `TestQueueToWorkerKeepsRequestIDAndQueueTaskID`;
- worker success/failure/invalid payload lifecycle: `TestInstrumentNoteTaskHandler*`;
- import enqueue header: `TestAsynqClientImportBookmarksPropagatesRequestIDHeader`;
- import worker propagates correlation в nested note tasks: `TestWorkerHandleImportBookmarksPropagatesRequestIDToNoteTasks`;
- import ordinary log не раскрывает payload: `TestWorkerHandleImportBookmarksDoesNotLogPayload`;
- refresh fallback сохраняет request context: `TestEnqueueRefreshWithDelayPreservesRequestContext`.

Мутации на реальном пути, все дали красный тест и были восстановлены:

| Мутация | Поймавший тест |
|---|---|
| M1: отключить запись `X-Request-ID` в headers note task | `TestAsynqClientEnqueueSuccessEmitsEventAndPropagatesRequestID` — RED |
| M2: подавить emission enqueue failure | `TestAsynqClientEnqueueFailureEmitsEventWithoutPayload` — RED |
| M3: вернуть `context.Background()` в refresh enqueue | `TestEnqueueRefreshWithDelayPreservesRequestContext` — RED |
| M4: убрать header из batch import enqueue | `TestAsynqClientImportBookmarksPropagatesRequestIDHeader` — RED |
| M5: инвертировать условие восстановления request id в import worker | `TestWorkerHandleImportBookmarksPropagatesRequestIDToNoteTasks` — RED |
| M6: вернуть логирование raw import payload | `TestWorkerHandleImportBookmarksDoesNotLogPayload` — RED |

## 5. Что проверять ревьюеру

1. Диффы `2e2bf36` и `ca95cd4` против разделов 1–3: объём совпадает, посторонних файлов нет, обычное поведение очередей не изменено кроме correlation headers и безопасного import log.
2. Имена событий — точно из inventory; не появилось событий вне каталога.
3. JSON envelope действительно проходит `scripts/verify/event-schema.json` при рендере `systemlog`, а `data` не несёт пользовательский контент или raw errors.
4. Production wiring: server реально вызывает `UseSystemEvents(..., "backend")`; worker регистрирует wrapper для всех семи перечисленных типов; отсутствие logger остаётся no-op для unit/CLI wiring.
5. Correlation не только в synthetic direct call, но и в import chain: HTTP enqueue batch header → worker restores context → nested note tasks наследуют id.
6. Толкование inventory ниже — принять, потребовать исправления или вынести в постановку следующего среза.

## 6. Открытые вопросы толкования inventory

Эти пункты не скрываются как «готово»; они — материал для ревью и следующей постановки DeepSeek:

1. **Counts/outcome в DP-023.** Сейчас lifecycle wrapper пишет `outcome=success` и `duration_ms`, но не знает type-specific counts (`keywords`, `chunks`, `links`, `deleted`) и не отличает applied от conscious no-op. Честные counts требуют контракта результата handlers или point-instrumentation внутри каждого handler. Нужно решить, достаточно ли lifecycle-level `success` для DP-023 или это отдельный обязательный срез.
2. **Chained enqueue из worker.** Correlation headers в chain сохраняются, но `queue.note_task.enqueued` для chained enqueue сейчас не пишется: inventory присваивает DP-020/DP-021 `service=backend`, а физический emitter в worker был бы `service=worker`. Нужно решение: считать DP-020 logical backend contour, добавить отдельные worker enqueue rows, либо явно признать chained enqueue вне первого среза.
3. **Batch import.** Сам `import:bookmarks` не эмитит `queue.note_task.*`, потому что у него нет одного `note_id`; note-level post-processing после import покрыт. Если нужна видимость batch enqueue как операции, inventory требует отдельной точки с `task_id`/counts, а не подмены `note_id`.
4. **Feature-gated skip.** Когда `nlp.pipeline.enabled` или `quality.enabled` выключены, enqueue не происходит и события нет. Это корректно как отсутствие попытки, но решение «пропущено по flag» пока не журналируется; inventory такого outcome не содержит.
5. **Invalid payload retryability.** Malformed payload сейчас возвращается как ordinary error и поэтому retryable по asynq policy до exhaustion. `retryable` отражает фактическую политику, но можно решить, что malformed payload должен быть `SkipRetry`; это уже изменение поведения, а не логирование.

## 7. Что не входит и остаётся в VERIFY-LOG-1

- NLP client/service events DP-030..DP-035.
- Autosync/gamma events DP-040..DP-042.
- PostgreSQL `event_log` migration, durable writer/consumer, indexes, retention и доступ.
- Graph-service envelope alignment.
- Harvest stdout в VERIFY-HARNESS-1 и dry-pair чтение без ручного docker-поиска.
- Полная замена обычных `log.Printf`; по-прежнему вне объёма первой партии.
- Live test-stack/e2e прогон исполнителем не выполнялся: доказательство среза — unit/integration-level на miniredis и полный backend unit suite.

## 8. Материал для DeepSeek по решению 142

DeepSeek может использовать этот файл как фактологический вход для детализации оставшейся постановки VERIFY-LOG-1. Уже зафиксированные технические ограничения:

- asynq headers работают и backwards-compatible; payload менять не нужно для correlation;
- центральная lifecycle-обёртка не знает type-specific counts — нужен явный контракт outcome metadata, если counts обязательны;
- событие вне inventory ловится guard, поэтому любые новые batch/chained/flag-skip решения сначала требуют строк каталога;
- durable events DP-021/DP-024 уже помечены `durable=yes`, но таблицы `event_log` ещё нет; нельзя считать durability реализованной до миграции и writer proof `SELECT`;
- raw error strings нельзя использовать как классификаторы: нужна заранее согласованная таксономия `error_class` для NLP/external calls.
