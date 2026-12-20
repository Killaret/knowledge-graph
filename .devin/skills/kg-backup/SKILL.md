---
name: "kg-backup"
description: "Бэкап Personal-стека и отказ хука — «сделай бэкап», «восстанови данные», «команду заблокировал guard-personal-data», перед down -v и docker volume rm: когда нужен бэкап, как его сделать и проверить."
triggers:
  - user
  - model
---

# Сохранность данных Personal-стека

Использовать перед любой операцией, способной уничтожить данные, и при разборе отказа «команда заблокирована, нет свежего бэкапа».

Выведено из: `scripts/devops/backup-personal.ps1`, `scripts/devops/guard-personal-data.py`, `.claude/settings.json`, `docs/operations/BACKUP.md`, `start-personal.ps1` и `start-personal.sh`. При их изменении скилл проверить.

## Что защищается

Три именованных тома с живыми данными владельца:

```
pgdata_personal
redisdata_personal
mongodbdata_personal
```

Решение владельца: удалять их **можно**, полного запрета нет. Условие одно — существует свежий непустой бэкап.

## Из worktree база выглядит пустой: проверить проект Compose

Имя `pgdata_personal` в YAML — ключ, а не имя тома в Docker. Без переопределений Compose берёт имя проекта из каталога первого compose-файла. Одинаковый файл **из другого worktree** — другой проект: при `up` получатся тома `<worktree>_…`, а не данные из `knowledge-graph_…`. Фиксированные `container_name` или занятые порты могут вместо этого дать конфликт. Ни здоровый контейнер, ни знакомое имя `kg-postgres-personal` сами по себе не доказывают, что подключён нужный том.

До запуска или вывода «данных нет» сравни **план** и **фактический mount**. Из каталога с проверяемым файлом, PowerShell; эти команды ничего не создают:

```powershell
$plan = docker compose -f .\docker-compose.personal.yml config --no-interpolate --format json | ConvertFrom-Json
$plan.name
$plan.volumes.pgdata_personal.name

docker volume ls --filter 'label=com.docker.compose.volume=pgdata_personal' --format '{{.Name}}'
$db = (docker inspect kg-postgres-personal | ConvertFrom-Json)[0]
$db.Config.Labels.'com.docker.compose.project'
$db.Mounts | Where-Object Destination -eq '/var/lib/postgresql/data' | Select-Object Name,Destination
```

Для Personal ожидается пара `knowledge-graph` / `knowledge-graph_pgdata_personal`. На REFETCH-1 план из агентской папки дал `kg-devin-refetch-inventory_pgdata_personal`, хотя уже работающий Postgres использовал настоящий том. Для dev проверка та же, но ключ `postgres_data`, контейнер `kg-postgres`; у test свой стек. При несовпадении **не запускать `up`, не восстанавливать дамп и не чистить тома**. Работать с проверенным контейнером; если нужен именно запуск Personal — только по просьбе владельца штатным `start-personal` из `D:\knowledge-graph`, а не подбором `-p` к чужому файлу с другими bind mounts. Предыдущий инцидент и его последствия для бэкапов: [BACKUP-4, п. 3](../../../docs/tasks/BACKUP-4-backup-gaps.md).

## Как сделать бэкап

Основной путь — **событийный** (BACKUP-3): воркер `worker_personal` делает дамп через ~30 с после любого изменения заметки и пишет `backup-personal-auto-<ts>.sql.gz` прямо в синхронизируемую папку (том `${KG_BACKUP_DIR}` → `/backups`, `BACKUP_LOCAL_PATH=/backups`). Ручной запуск нужен только как страховка — её же делает `start-personal.ps1`, когда свежайший бэкап старше `KG_BACKUP_MAX_AGE_HOURS`:

```powershell
.\scripts\devops\backup-personal.ps1            # режим daily по умолчанию
.\scripts\devops\backup-personal.ps1 -Mode weekly
```

Результат — пара `backup-personal-<режим>-<метка времени>.sql.gz` и `….mongo.gz` в каталоге бэкапов. После прогона — `.\scripts\devops\check-personal-backup.ps1`: он засчитывает только файлы с содержимым (BACKUP-4). Нулевые и пустые дампы от прошлых неудачных попыток бэкапом не считаются.

Linux и Mac: `scripts/devops/backup-personal.sh`.

**Восстановление** описано в `docs/operations/BACKUP.md`, раздел «Backup Restoration». Там три пути: Postgres из SQL, MongoDB из `.mongo.gz` и все три тома из сырых архивов `personal-volumes-raw-*`. Сырые архивы разворачиваются только в тома, которых ещё нет. Если `knowledge-graph_*_personal` уже существуют, остановиться и спросить владельца, ничего не удалять.

## Почему команда может быть заблокирована

К командам, способным уничтожить данные Personal-стека, подключён сторож `scripts/devops/guard-personal-data.py` — он отказывает, пока нет свежего бэкапа.

Что считается деструктивным:

- `docker volume rm`, `docker volume prune`, `docker system prune`;
- `down -v` и `down --volumes` для personal-стека;
- `rm -r` по путям, где встречается `personal`;
- потеря самого хранилища бэкапов (GUARD-HARNESS-1, ревью Б2; GUARD-POLICY-1): любой путь с сегментом `backups` и абсолютный путь внутри `KG_BACKUP_DIR` или его родителя — `rm`/`rmdir`/`del`/`Remove-Item`; `find` с `-delete` либо деструктивным `-exec`/`-execdir`; перенос или переименование через `mv`/`move`/`Move-Item`/`rename`/`Rename-Item`/`ren`; `git clean` с `-x` и `-d` (dry-run не считается). Обёртки `bash -c` разворачиваются.

Свежесть по умолчанию — **24 часа**, порог меняется переменной `KG_BACKUP_MAX_AGE_HOURS`. Годным считается не просто непустой файл, а файл **с доказуемым содержимым** (BACKUP-4): `.sql[.gz]` — `COPY`/`INSERT` таблицы `notes`, `.dump` — таблицы по `pg_restore --list` (нет `pg_restore` — не считается), `.mongo.gz` — пространство `knowledge_personal.`, `personal-volumes-raw-*pgdata*`/`…mongodbdata*` — по имени тома. Нужны свежие файлы **для обоих** хранилищ — Postgres и MongoDB; один свежий дамп второе хранилище не покрывает. Каждый производитель пишет пару: `backup-personal-<mode>-<ts>.sql.gz` и `….mongo.gz` (mongodump). Personal-стек стартует только из каталога `knowledge-graph` — `start-personal.{ps1,sh}` отказывают при другом имени проекта Compose (инцидент 2026-09-30: стек из чужого каталога работал на пустых томах).

Изолированный тест-стек под ограничение не попадает: `docker compose -f docker-compose.test.yml down -v` проходит свободно. Обёртки не спасают — `bash -c "docker volume prune"` разворачивается и проверяется.

## Что делать при отказе

Отказ приходит с текстом, где названы имя последнего бэкапа и его возраст. Порядок:

1. Сделать бэкап и проверить его `check-personal-backup.ps1`.
2. Повторить команду.
3. Если бэкап заведомо не нужен — поднять порог переменной окружения на один вызов, но это осознанное решение, а не способ обойти проверку.

Не обходить хук через переименование команды и не отключать его в настройках. Это единственный технический барьер под правилом, всё остальное держится на дисциплине.

## Проверка самого барьера

```powershell
python scripts/devops/test_guard_personal_data.py
```

111 проверок: деструктивные случаи, ложные срабатывания (упоминание команды в тексте коммита), обёртки, обходы через `find`, перенос и `git clean`, ветки решения по бэкапу — нет, пустой, конверт без таблиц, устаревший, свежий, — и обязательная пара Postgres + MongoDB.
