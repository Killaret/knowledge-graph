# AGMEM-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-12 (ревью №59)

Работа: Devin — `b965563` (v1 SQLite+FTS5), `249d66f` (адаптер DeepSeek Harness), `8193d8c` (путь на диске
данных). Постановка: [`AGMEM-1-agent-memory-in-db.md`](AGMEM-1-agent-memory-in-db.md).

**Вердикт: принято.** Хранилище транскриптов агентов (SQLite+FTS5, stdlib-only) реализовано, покрыто 16 тестами;
мутационная проверка 6/6 красных, 0 промахов; бэкап и CI увязаны.

## Проверено исполнением, не по описанию

- **Тесты.** `python -m pytest scripts/agmem/test_agent_memory.py -q` → 16 passed (3,2 с).
- **Мутации 6/6 красных.** Курсор Devin не сохраняется → `test_devin_incremental_cursor_and_full_update`;
  search без экранирования FTS → `test_plain_search_escapes_fts_syntax_and_supports_unicode`;
  незавершённый JSONL-tail читается целиком → `test_claude_unterminated_tail_is_reprocessed_after_completion`;
  FTS update-trigger пишет пустое содержимое → `test_devin_incremental_cursor_and_full_update`;
  курсор DeepSeek не сохраняется → `test_deepseek_incremental_cursor_counts_only_new_message_events`;
  DeepSeek reasoning попадает в content → `test_deepseek_ingest_normalizes_messages_tools_compaction_and_fts`.
  Промахов нет.
- **FTS-безопасность.** `plain_fts_query` токенизирует `\w+` и кавычит токены — пользовательские `OR`/`*`/`(`
  не становятся FTS-операторами; мутация «без экранирования» → `sqlite3.OperationalError: fts5: syntax error near "OR"`.
- **Backup.** `backup_database` через SQLite `backup()` API → gzip (не побайтовое копирование живого WAL);
  `test_backup_writes_valid_sqlite_gzip` проверяет заголовок `SQLite format 3`. `backup-personal.{ps1,sh}`
  создают и чистят `*.agmem.sqlite.gz` в retention.
- **Путь данных.** `resolve_home_path` различает абсолютный `D:/kg-agent-memory/agent-memory.db` (решение владельца
  2026-12-12, вне системного диска) и относительный хвост; `KG_AGMEM_DB` в `backup-policy.env` + env-override.
  Фаза `agmem-tests` в `core-checks.tsv` и `_core-checks.yml`.

## Runtime-свидетельства (живой архив, по документу — не повторялись)

Claude `raw.tar.gz` — 21 сессия/29 521 сообщение, повтор 1,2 с по fingerprint; DeepSeek Harness — 90 сессий/4 633
события; первичное наполнение v1 на диске данных — 258 сессий/502 207 сообщений, инкремент 3 с. Эти прогоны
требуют реальных локальных БД, по документу Devin согласованы.

## Мелочи (не блокеры)

- 🟢 В мутациях 1 и 4 тест падает до `src.close()`, из-за чего `tearDown` на Windows даёт побочный `PermissionError`
  при удалении временного `devin.db` (файл ещё залочен). Ключевые ассерты сработали штатно — это артефакт раннего
  падения, а не промах мутации.

Сторожа перед выставлением: `check-tasks-index`, `check-review-numbers`, `check-board-limits`, `check-docs-links`,
`check-decisions` — зелёные.
