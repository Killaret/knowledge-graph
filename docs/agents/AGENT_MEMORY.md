# Память агентов: транскрипты в SQLite + FTS5

Подсистема AGMEM-1. Хранит транскрипты чатов агентов контура в локальной SQLite-базе с полнотекстовым индексом FTS5. Код — [`scripts/agmem/agent_memory.py`](../../scripts/agmem/agent_memory.py), тесты — [`scripts/agmem/test_agent_memory.py`](../../scripts/agmem/test_agent_memory.py).

Граница с нормами не меняется: транскрипты и найденные в них уроки — сырьё и кандидаты. Норма по-прежнему рождается решением владельца и записью в репозитории (`.windsurfrules`, скиллы, постановки); база не является вторым источником истины.

## Расположение

- Основная база на машине владельца: `D:\kg-agent-memory\agent-memory.db`. По решению владельца (2026-12-12) база живёт вне системного диска: корпус транскриптов растёт до гигабайт.
- Путь переопределяется `KG_AGMEM_DB`; значение по умолчанию записано в `scripts/devops/backup-policy.env`. На машине без диска `D:` задайте переменную окружения `KG_AGMEM_DB` или передайте `--db`.
- Файл намеренно лежит вне синхронизируемых папок: живой SQLite нельзя отдавать sync-клиенту. В синхронизацию попадают только консистентные копии, созданные SQLite backup API, — каталог бэкапов `D:\kg-backups` (решение владельца 2026-12-12, `KG_BACKUP_DIR` там же в `backup-policy.env`), который владелец зеркалирует в Google Drive клиентом. Прямая запись в поток `G:\My Drive` не используется: Docker не умеет bind-mount виртуальной FS Drive — записи контейнеров молча теряются (доказано 2026-12-12).
- База и её копии могут содержать всё, что попало в чаты агентов, включая секреты и личные данные. В репозиторий они не коммитятся; `*.db`, `*.sqlite` и архивы закрыты `.gitignore`.

## Схема v1

- `agents` — имя агента и инструмент (`Devin`/`devin-cli`, `Claude Code`/`claude-code`).
- `sessions` — внешний id сессии, заголовок, время начала/последней активности, источник, рабочий каталог, JSON-метаданные. Уникальность — `(agent_id, external_id)`, поэтому одинаковые id разных инструментов не сталкиваются.
- `messages` — текст сообщения, роль, время, порядковый номер, внешний id и `parent_external_id` для ветвящегося дерева, JSON-метаданные, хеш содержимого. Уникальность — `(session_id, external_id)`.
- `messages_fts` — FTS5 external-content индекс поверх `messages.content` (`unicode61`). Индексируются все роли, включая `tool` и `system`: транскрипт не должен терять исполнение команд.
- `ingestion_cursors` — инкрементальная позиция по каждой сессии.

## Источники и инкремент

### Devin

Источник по умолчанию: `%APPDATA%\devin\cli\sessions.db` (или `KG_DEVIN_SESSIONS_DB`). Адаптер читает `sessions` и `message_nodes` напрямую в режиме read-only. Курсор — максимальный прочитанный `row_id` по каждой сессии. Повторный прогон читает только добавленные строки.

`--full` перечитывает все строки и обновляет изменившееся содержимое через upsert. Удалённые в источнике ветки из памяти не стираются: база является архивной памятью, а не зеркалом текущего состояния инструмента.

### Claude Code

Источник по умолчанию: `D:/kg-agent-memory/sources/claude-code/raw.tar.gz` (или `KG_CLAUDE_TRANSCRIPTS`). Принимаются `.jsonl`, каталог с `.jsonl` и tar/tar.gz-архив. Импортируются записи `user`, `assistant`, `system`; `custom-title` и `summary` становятся заголовком/метаданными сессии. Блоки `text`, `tool_use` и `tool_result` нормализуются в searchable text; `thinking` сохраняется в JSON-метаданных сообщения.

Для файлов JSONL курсор — байтовое смещение после последней строки, завершённой `\n`. Незавершённый хвост не считается прочитанным: если писатель допишет строку позже, она будет прочитана заново и обновлена upsert'ом. Для tar-архива инкремент внутри gzip невозможен; неизменный архив пропускается по fingerprint, изменённый перечитывается с upsert.

### DeepSeek Harness

Источник по умолчанию: `~/.dsh/sessions/sessions.sqlite` (или `KG_DEEPSEEK_SESSIONS_DB`). Это event-sourced SQLite общей истории Harness. В транскрипт импортируются message-like события `user/message`, `assistant/message`, `tool/result`, `system/message`, `developer/message` и `compaction/summary`; lifecycle/config/job/request события пропускаются как служебные. Отдельные `tool/call` не дублируются: те же вызовы уже являются `tool-call` блоками внутри `assistant/message`. `reasoning` сохраняется в JSON-метаданных, но не входит в FTS `content` v1 — так же, как Claude `thinking`.

Курсор — максимальный прочитанный `t_session_events.f_id` по каждой сессии. Родительские ссылки берутся из `f_parent_id`; они могут указывать на служебные события, которые сознательно не импортируются, поэтому dangling parent в архиве допустим. Ограничение `--max-messages` не пропускает boundary-событие: оно будет прочитано следующим прогоном.

ChatGPT пока не имеет локального источника на машине; адаптер добавляется после того, как владелец укажет экспорт.

## CLI

```bash
# создать/мигрировать базу
python scripts/agmem/agent_memory.py init

# инкрементальная загрузка
python scripts/agmem/agent_memory.py ingest devin
python scripts/agmem/agent_memory.py ingest claude
python scripts/agmem/agent_memory.py ingest deepseek
python scripts/agmem/agent_memory.py ingest all

# точечная проверка без полной загрузки
python scripts/agmem/agent_memory.py ingest devin --session <id> --max-messages 20

# полнотекстовый поиск; обычный ввод экранируется как набор слов
python scripts/agmem/agent_memory.py search "SQLite FTS5"
python scripts/agmem/agent_memory.py search "транскрипт" --agent Devin --role user --limit 10
python scripts/agmem/agent_memory.py search 'content:"exact phrase"' --fts

# чтение
python scripts/agmem/agent_memory.py recent
python scripts/agmem/agent_memory.py show <session-id> --max-chars 2000
python scripts/agmem/agent_memory.py stats

# консистентная gzip-копия в canonical backup dir
python scripts/agmem/agent_memory.py backup
```

Все команды принимают `--db <path>`; это обязательный способ прогонов на временных копиях, чтобы не трогать живую память.

## Бэкап

`backup` использует SQLite backup API и затем gzip; не копирует живой файл побайтно. `backup-personal.ps1` и `backup-personal.sh` добавляют `backup-personal-<mode>-<timestamp>.agmem.sqlite.gz` рядом с дампами Postgres и MongoDB, когда скрипт запущен на хосте и Python доступен. В `backup_scheduler` внутри Docker шаг пропускается: host-local база туда не монтируется, и это сознательное ограничение v1.

Полнота транскриптов Devin может быть много-гигабайтной: исходный `sessions.db` на 06.12.2026 занимал 5,4 ГБ. Перед первым полным `ingest all` нужно проверить свободное место на диске с домашним каталогом и учесть, что gzip-копии в синхронизируемой папке тоже будут большими.

## Проверка

```bash
python scripts/agmem/test_agent_memory.py
```

Сьют входит в `scripts/testing/core-checks.tsv` и `.github/workflows/_core-checks.yml` как `agmem-tests`.
Замер на реальном архиве владельца 06.12.2026 (временная БД, без вывода содержимого):
21 сессия Claude, 29 521 сообщение, 29,4 с первого прогона; повторный прогон неизменного
архива — 1,2 с, все сессии пропущены по fingerprint. Замер живой истории DeepSeek Harness:
90 сессий, 4 633 message-like события, 11 939 служебных событий пропущено; первый прогон 7,1 с,
повторный без новых сообщений — 1,0 с.
