# VERIFY-INVENTORY-1 — инвентарь точек решений, первый срез

Статус: **первый срез на ревью DeepSeek**. Дата: 2026-12-13. Исполнитель: Devin.
Основание: [`../tasks/VERIFY-INVENTORY-1-decision-inventory.md`](../tasks/VERIFY-INVENTORY-1-decision-inventory.md), [`../tasks/VERIFY-LOG-1-system-event-journal.md`](../tasks/VERIFY-LOG-1-system-event-journal.md), [`gap-analysis.md`](gap-analysis.md).

Этот файл — **нормативный каталог имён событий** для первой партии системного журнала. Он не описывает желаемую архитектуру «вообще»: каждая строка связывает реальную точку ветвления в текущей системе с событием, которое обязано быть машинно читаемым после внедрения VERIFY-LOG-1.

## Правила формата

1. Таблица ниже — единственная машинно читаемая часть каталога. Один ID на строку, стабильные колонки, без объединённых ячеек.
2. ID имеет формат `DP-NNN` и не перенумеровывается после ревью. Новая точка получает новый номер; удаление строки — отдельное решение с комментарием.
3. `event` — стабильное имя события без динамических данных: нижний регистр, слова через `_` внутри сегмента, сегменты через `.`. Переименование после внедрения требует осознанной миграции всех использований; старые журналы не переписываются.
4. `service` — контур испускания: `backend`, `worker`, `nlp`, `graph-service`, `frontend`, `operations`.
5. `layer` — слой внутри контура: `interfaces`, `application`, `domain`, `infrastructure`, `worker`, `nlp`, `graph`, `frontend`, `operations`.
6. `level` — один из `debug`, `info`, `warn`, `error`. Успешное решение — обычно `info`; отказ по бизнес-правилу — `warn` или `info` по таблице; сбой инфраструктуры/обработки — `error`.
7. `durable=yes` означает запись в будущую таблицу `event_log` в дополнение к stdout. Durable — только выбранные события безопасности, данных и операций, а не весь поток.
8. `areas` — одна или несколько областей O1–O12 через запятую, либо `operations`, если точка служебная и не принадлежит продуктовой области.
9. `data policy` — граница полей `data`: идентификаторы, размеры, счётчики, коды и технические причины допустимы; секреты, токены, cookies, пароли, заголовки авторизации, заголовки и тексты заметок, длинные пользовательские тексты запрещены.
10. Guard проверяет эту таблицу: формат, уникальность ID/event, допустимые enum-значения и соответствие событий, найденных в production-коде. До завершения миграции отсутствие строки в коде — предупреждение; событие вне каталога — ошибка.

## Контракт поиска событий для guard

Первый контракт намеренно простой и проверяемый:

- Go production-код обязан передавать имя события строковым литералом или строковой константой в поле/параметр, на строке которого есть `Event`, `event` или `systemlog`.
- Python production-код обязан передавать имя события строковым литералом в параметре `event` или через совместимый helper системного журнала.
- Тесты (`*_test.go`, `test_*.py`) не являются production-эмиттерами и не сканируются.
- Пример в Markdown не является событием: guard сканирует только `.go` и `.py` в заданных production-корнях.
- Пока первая миграция VERIFY-LOG-1 не завершена, guard работает в режиме: внешнее событие — ошибка, строка инвентаря без найденного эмиттера — предупреждение. После стабилизации режим ужесточается `--strict-unused`.

## Первый срез точек решений

| ID | service | layer | file/function/route | entry condition | outcomes | event | level | durable | areas | data policy |
|---|---|---|---|---|---|---|---|---|---|---|
| DP-001 | backend | interfaces | `backend/internal/interfaces/api/handlers/auth/handler.go: Login`, `POST /api/v1/auth/login` | переданы login/password и проверка завершилась успехом | выданы access/refresh токены | `auth.login.succeeded` | info | yes | O9 | user_id, login, auth method; никогда password, tokens, cookies |
| DP-002 | backend | interfaces | `backend/internal/interfaces/api/handlers/auth/handler.go: Login`, `POST /api/v1/auth/login` | login/password переданы, но аутентификация не удалась | 401/403 по причине invalid credentials, disabled account или validation; без раскрытия лишней причины клиенту сверх контракта | `auth.login.failed` | warn | yes | O9 | reason class, user_id только если установлен; никогда password/token |
| DP-003 | backend | interfaces | `backend/internal/interfaces/api/middleware/jwt.go: JWTAuth` | запрос к защищённому маршруту не прошёл JWT/API-key аутентификацию | 401 missing, malformed, revoked, invalid или expired token | `auth.token.rejected` | warn | yes | O9 | route template, reason class, token lookup type; никогда token value/headers |
| DP-004 | backend | interfaces | `backend/internal/interfaces/api/middleware/note_access.go: RequireNoteAccess` | объектный доступ к `/notes/:id` запрещён или объект скрывается как отсутствующий | 404 concealment для foreign/private/missing/deleted target по правилу доступа | `note.access.denied` | warn | yes | O9 | note_id, route template, access level, authenticated flag, public flag; не писать title/content |
| DP-010 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Create`, `POST /api/v1/notes` | валидная заметка успешно сохранена в репозитории | 201, заметка создана, запущены post-processing side effects | `note.create.accepted` | info | yes | O2 | note_id, user_id, type, content_length, has_due_at; не писать title/content |
| DP-011 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Create`, `POST /api/v1/notes` | вход отклонён или сохранение не удалось | 400 validation, 500 save failure; заметка не создана | `note.create.rejected` | warn | no | O2 | reason class, field names, content_length; не писать title/content |
| DP-012 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Update`, `PUT /api/v1/notes/:id` | существующая заметка успешно обновлена | 200, изменения сохранены, запущены cache/queue side effects | `note.update.accepted` | info | yes | O2 | note_id, user_id, changed fields, text_changed flag, content_length; не писать значения полей |
| DP-013 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Update`, `PUT /api/v1/notes/:id` | вход отклонён, заметка не найдена или сохранение не удалось | 400 validation, 404 concealment/not found, 500 failure; обновление не применено | `note.update.rejected` | warn | no | O2 | note_id when parsed, reason class, field names; не писать значения полей |
| DP-014 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Delete`, `DELETE /api/v1/notes/:id` | существующая заметка успешно soft-deleted | 204, заметка в корзине, cleanup/backup side effects поставлены | `note.delete.accepted` | info | yes | O5 | note_id, user_id; не писать title/content |
| DP-015 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Delete`, `DELETE /api/v1/notes/:id` | id невалиден, заметка не найдена или удаление не удалось | 400/404/500; состояние не изменилось | `note.delete.rejected` | warn | no | O5 | note_id when parsed, reason class; не писать title/content |
| DP-016 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Restore`, `POST /api/v1/notes/:id/restore` | удалённая заметка успешно восстановлена | 204, заметка снова активна | `note.restore.accepted` | info | yes | O5 | note_id, user_id; не писать title/content |
| DP-017 | backend | interfaces | `backend/internal/interfaces/api/notehandler/note_handler.go: Restore`, `POST /api/v1/notes/:id/restore` | id невалиден, заметка не найдена/не удалена или restore не удался | 400/404/500; состояние не изменилось | `note.restore.rejected` | warn | no | O5 | note_id when parsed, reason class; не писать title/content |
| DP-020 | backend | infrastructure | `backend/internal/infrastructure/queue/asynq_client.go: Enqueue*` | после mutation/import/application decision задача NLP/post-processing успешно поставлена | задача принята Redis/asynq и получила queue id | `queue.note_task.enqueued` | info | no | O10 | task_type, note_id, queue_task_id, delay_ms, request_id; не писать payload с текстом |
| DP-021 | backend | infrastructure | `backend/internal/infrastructure/queue/asynq_client.go: Enqueue*` | постановка задачи NLP/post-processing завершилась ошибкой | ошибка marshal/enqueue; HTTP mutation может быть уже committed, поэтому нужен явный след расхождения | `queue.note_task.enqueue_failed` | error | yes | O10,O12 | task_type, note_id, error class, request_id; не писать payload с текстом |
| DP-022 | worker | worker | `backend/internal/infrastructure/queue/worker.go: Handle*` | worker получил задачу из asynq и payload валиден | обработка задачи начата | `worker.task.started` | info | no | O10 | task_type, note_id, queue_task_id, attempt, request_id; не писать payload с текстом |
| DP-023 | worker | worker | `backend/internal/infrastructure/queue/worker.go: Handle*` | обработчик задачи завершился без ошибки | side effects применены или осознанно no-op по состоянию | `worker.task.completed` | info | no | O10 | task_type, note_id, outcome, duration_ms, counts; не писать title/content/keywords |
| DP-024 | worker | worker | `backend/internal/infrastructure/queue/worker.go: Handle*` | обработчик вернул ошибку или payload невалиден | retry scheduled, retries exhausted или non-retryable failure по политике asynq | `worker.task.failed` | error | yes | O10,O12 | task_type, note_id when parsed, error class, attempt, retryable; не писать payload с текстом |
| DP-030 | worker | infrastructure | `backend/internal/infrastructure/nlp/client.go: Embed`, вызывается из `worker.go: HandleComputeEmbedding` | worker готов вызвать NLP `/embed` для заметки | outbound request отправлен или cache hit выбран до сети | `worker.embedding.requested` | info | no | O10 | note_id, source kind, cache_hit, text_length, request_id; не писать text/title |
| DP-031 | worker | infrastructure | `backend/internal/infrastructure/nlp/client.go: Embed`, вызывается из `worker.go: HandleComputeEmbedding` | NLP вернул embedding или валидный cache hit использован | embedding получен и может быть сохранён | `worker.embedding.completed` | info | no | O10 | note_id, dimensions, cache_hit, duration_ms, request_id; не писать vector/text |
| DP-032 | worker | infrastructure | `backend/internal/infrastructure/nlp/client.go: Embed`, вызывается из `worker.go: HandleComputeEmbedding` | NLP недоступен, вернул ошибку/невалидный ответ или сохранение embedding невозможно | задача embedding завершается ошибкой/retry | `worker.embedding.failed` | error | yes | O10,O12 | note_id, status_code or error class, attempts, retryable, duration_ms; не писать response body/text |
| DP-033 | nlp | nlp | `nlp-service/app/main.py: embed_endpoint`, `POST /embed` | входной `/embed` запрос успешно обработан моделью | embedding возвращён backend/worker | `nlp.embed.completed` | info | no | O10 | dimensions, text_length, chunking_enabled, duration_ms, request_id; не писать text/title/vector |
| DP-034 | nlp | nlp | `nlp-service/app/main.py: embed_endpoint`, `POST /embed` | вход невалиден или вычисление embedding завершилось ошибкой | 4xx validation или 5xx internal failure | `nlp.embed.failed` | error | yes | O10,O12 | reason class, text_length, chunking_enabled, duration_ms, request_id; не писать text/title/traceback целиком |
| DP-035 | nlp | nlp | `nlp-service/app/nlp_utils.py: ensure_model_loaded`, `nlp-service/app/main.py: lifespan/health` | модель не загружена, offline cache отсутствует или проверка readiness не проходит | startup failure или health not ready | `nlp.model.unready` | error | yes | O10,O12 | model name, offline flag, cache present flag, error class; не писать local paths с пользовательскими данными |
| DP-040 | worker | application | `backend/internal/infrastructure/queue/worker.go: generateGammaLinks` | после embedding worker запускает autosync/gamma generation для заметки | генератор кандидатов вызван | `worker.autosync.started` | info | no | O3,O10 | note_id, request_id; не писать text/vector |
| DP-041 | worker | application | `backend/internal/infrastructure/queue/worker.go: generateGammaLinks` | autosync/gamma generation завершён | создано zero или более gamma links, применены threshold/cap/suppression/manual exclusions, refresh recommendations поставлен | `worker.autosync.completed` | info | no | O3,O10 | note_id, candidates, created, suppressed, skipped_manual, degree_cap_hit, duration_ms, request_id; не писать text/title/vector |
| DP-042 | worker | application | `backend/internal/infrastructure/queue/worker.go: generateGammaLinks` | autosync/gamma generation или последующий refresh завершился ошибкой | embedding task считается failed/retryable по политике worker | `worker.autosync.failed` | error | yes | O3,O10,O12 | note_id, stage, error class, retryable, duration_ms, request_id; не писать text/title/vector/payload |

## Первый durable-набор

Для первой миграции `event_log` durable являются только:

- security/data mutations: `auth.login.succeeded`, `auth.login.failed`, `auth.token.rejected`, `note.access.denied`, `note.create.accepted`, `note.update.accepted`, `note.delete.accepted`, `note.restore.accepted`;
- операционные расхождения/сбои: `queue.note_task.enqueue_failed`, `worker.task.failed`, `worker.embedding.failed`, `nlp.embed.failed`, `nlp.model.unready`, `worker.autosync.failed`.

Успешные высокочастотные события очереди и NLP остаются stdout-only на первом этапе, чтобы таблица не стала второй очередью и не ухудшала критический путь. Пересмотр durable-набора — через изменение этой таблицы и ревью.

## Границы первого среза

Не входят пока: import/document pipeline detail, reminders/comet scheduler, backup, quality gate, draft/Mongo sync, search/similarity API, graph-service cache/SSE и frontend UX decisions. Они перечислены в разделе 8 `gap-analysis.md` и добавляются следующими партиями после приёмки первого контура.

## Ревью DeepSeek

Ожидается. Проверить прежде всего: полноту минимального набора для VERIFY-LOG-1/VERIFY-ENV-1, имена событий, durable-набор, границы `data` и пригодность таблицы для guard.
