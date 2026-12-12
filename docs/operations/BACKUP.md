# Knowledge Graph Backup System

Backup system for the personal Knowledge Graph instance.

> **How this actually runs (owner's decision, 2026-09-14; location updated 2026-12-12).** The off-machine copy is made by
> **the Drive client's folder mirror of the local backup directory, not by the Yandex.Disk API**: backups are written to
> `D:\kg-backups` on the data drive, and the owner syncs that folder to Google Drive in the Drive-for-desktop settings.
> Nothing backup-related is stored on the system drive any more (owner decision 2026-12-12); the earlier
> `%USERPROFILE%\Desktop\my items` layout is superseded. No OAuth token is involved.
>
> **Why not the Drive stream directory directly.** Writing straight into `G:\My Drive` works for host processes,
> but Docker Desktop cannot bind-mount the Drive virtual filesystem: writes through such a mount silently vanish
> in both directions (proven 2026-12-12 with a plain `alpine` container, control mount on `D:` works). The backup
> scheduler and the event-driven worker write through the `/backups` bind mount, so the canonical directory must
> be a real volume — the cloud upload is the mirror's job, not the writer's.
>
> `BACKUP_CLOUD_ENABLED` therefore defaults to `false` everywhere, `docker-compose.personal.yml`
> included. The REST-API path below still works and is kept — set `BACKUP_CLOUD_ENABLED=true`
> and supply a token to opt back in — but it is no longer the default and no longer required.
>
> The local backup directory, freshness threshold and glob patterns are configured in one place:
> `scripts/devops/backup-policy.env`. `KG_BACKUP_DIR` is the canonical variable: it may be
> an absolute path or a tail relative to the user's home directory (`D:/kg-backups`
> on the owner's machine). All consumers —
> `backup-personal.{ps1,sh}`, `check-personal-backup.{ps1,sh}`, `guard-personal-data.py` and
> `docker-compose.personal.yml` — use the same source. The same file also defines `KG_AGMEM_DB`, the host-local agent-memory transcript database whose consistent copies join these backups (AGMEM-1). Set `KG_BACKUP_DIR` in `.env` to override
> the default. Decisions 31-32 in [`DECISIONS.md`](../DECISIONS.md).

## 📋 System Overview

The backup system includes:

- **Local scripts**: `scripts/devops/backup-personal.sh` (Linux/Mac) and `scripts/devops/backup-personal.ps1` (Windows)
- **Go service**: `backend/internal/infrastructure/cloud/yandex_disk.go` for Yandex.Disk REST API integration
- **Asynq tasks**: `TypeBackupToCloud` for asynchronous backup uploads, `TypeDatabaseBackup` for full database dumps
- **Docker service**: `backup_scheduler` in `docker-compose.personal.yml` for scheduled daily backups
- **Worker-driven backup**: `backend/cmd/worker` performs local `pg_dump`, compresses the result and uploads it to Yandex.Disk after note changes
- **Configuration**: `knowledge-graph.config.json` backup section

### Backup Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                   Backup Scheduler (Docker)                   │
│              - Daily scheduled execution                      │
│              - Executes backup-personal.sh                    │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│              Backup Script (backup-personal.sh/ps1)          │
│              - PostgreSQL pg_dump                             │
│              - MongoDB mongodump                              │
│              - Agent-memory SQLite copy (host runs, AGMEM-1)  │
│              - Gzip compression                               │
│              - Upload to Yandex.Disk (optional)               │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│               Local Storage (mirrored to Google Drive)        │
│               D:\kg-backups\                         │
│               backup-personal-<mode>-<timestamp>.sql.gz       │
│               backup-personal-<mode>-<timestamp>.mongo.gz     │
│               backup-personal-<mode>-<timestamp>.agmem.sqlite.gz │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼ (if cloud backup enabled)
┌─────────────────────────────────────────────────────────────┐
│               Yandex.Disk (REST API) - opt-in, off by default │
│               /KnowledgeGraphBackups/                        │
└─────────────────────────────────────────────────────────────┘

### Three producers — and which one is primary (BACKUP-3)

| Producer | When it fires | Writes to | File name | Caveat |
|---|---|---|---|---|
| Worker on note change (`worker_personal`) | ~30 s after any note mutation, 5-min dedup | `/backups` = the synced host folder | `backup-personal-auto-<ts>.sql.gz` + `.mongo.gz` | **Primary path** — fires exactly when there is something to save |
| `backup_scheduler` cron | 02:00 daily, 23:00 Sun weekly | `/backups` = synced folder | `backup-personal-{daily,weekly}-<ts>.sql.gz` + `.mongo.gz` | Only when the stack is up at that minute — on a laptop that sleeps at night it almost never fires |
| `scripts/devops/backup-personal.ps1` by hand | When the owner remembers | synced folder | `backup-personal-<mode>-<ts>.sql.gz` + `.mongo.gz` (+ `.agmem.sqlite.gz` when the host memory DB exists) | Not automation; also run as insurance by `start-personal.ps1` when the newest backup is stale. Agent memory is host-local, so containerized cron skips that file by design |
| `scripts/devops/backup-personal-volumes-raw.{ps1,sh}` — cold raw snapshot (BACKUP-5) | automatically by `start-personal.ps1` before the stack boots; by hand anytime | synced folder | `personal-volumes-raw-<ts>-<volume>.tar.gz` | Needs **no running containers** — the only producer that works while the stack is down for weeks; crash-consistent is enough (Postgres/MongoDB journaled), pre-boot it is fully cold. Verified 2026-12-06: restore-test of the pgdata archive booted in `postgres:16-alpine`, `SELECT count(*) FROM notes` = 113 |

Since BACKUP-4 every producer also writes `backup-personal-<mode>-<ts>.mongo.gz` — a `mongodump --archive --gzip` of the personal MongoDB (`nlp_artifacts`, `quality_log`), same timestamp as the SQL file. The worker runs `mongodump` from `mongodb-tools` in its image; the cron container installs the same package; the host scripts fall back to `docker exec kg-mongo-personal` when `mongodump` is not on PATH.

Retention is per-producer: the worker deletes only `backup-personal-auto-*` older than `BACKUP_RETENTION_DAYS`, the cron script only its own mode (`daily`/`weekly`), so one producer's cleanup cannot eat another's snapshots. `start-personal.ps1` additionally prints the freshness line (`check-personal-backup.ps1`) on every start and makes a `daily` dump when the newest backup is older than `KG_BACKUP_MAX_AGE_HOURS`.

**What counts as a backup (BACKUP-4).** `guard-personal-data.py` and `check-personal-backup.{ps1,sh}` accept a file only when it provably holds data: `.sql[.gz]` must contain a `COPY`/`INSERT` for the `notes` table (the 913-byte envelope dump that used to pass is rejected), `.dump` must list tables via `pg_restore --list` (no `pg_restore` → unverifiable → rejected), `.mongo.gz` must mention the `knowledge_personal.` namespace, `personal-volumes-raw-*` counts for its own datastore by name (`pgdata`/`mongodbdata`). A usable state needs a fresh file for **both** Postgres and MongoDB — a single fresh dump no longer covers the other store.

**Harness guard (GUARD-HARNESS-1).** DeepSeek Harness receives the same policy through the workspace bundle `harness/kg-personal-guard`: its `tools/pre-execute` listener intercepts `bash`/`pwsh` and the persistent-terminal input (`terminal_send.text`), sends the command to `guard-personal-data.py`, and fails closed when the guard cannot run or answer. The bundle does not reimplement destructive-command or backup-content policy. The guard also gates loss of the backup storage itself behind the same freshness check: deletion by `rm`/`rmdir`/`del`/`Remove-Item`; `find` with `-delete` or a destructive `-exec`/`-execdir` when its root is the backup storage, an ancestor of it, a path carrying a `backups` segment, or a sweeping current-directory target; moves/renames of the backup storage or its ancestor by `mv`/`move`/`Move-Item`/`rename`/`Rename-Item`/`ren`; and destructive `git clean` with `-x` and `-d` (dry-run excluded). Absolute paths equal to, inside, or ancestors of `KG_BACKUP_DIR` count, as do repository-local paths carrying a `backups` segment. Since review 40 the scan runs twice (as written and with backslashes normalized to `/`), because POSIX shlex would otherwise eat `\` before path analysis while pwsh treats it as a path separator; a `cd`/`pushd` into the backup storage marks the rest of the chain, so later relative deletion or movement is gated too. The bundle is installed from a stable copy at `%LOCALAPPDATA%\kg-personal-guard` (see `harness/kg-personal-guard/install.ps1`); the copy snapshots the Python policy, and the profile `repoRoot` points at it, so neither the bundle nor the policy depends on a git worktree. User overrides live in the Harness profile `cordis.patch.yml` under `kg-personal-guard.config` (`repoRoot`, `backupDir`, `backupMaxAgeHours`, `pythonCommand`, `timeoutMs`); `backupDir`/`backupMaxAgeHours` are translated to the canonical `KG_BACKUP_DIR`/`KG_BACKUP_MAX_AGE_HOURS` only for the guard subprocess. Every `tools/pre-execute` invocation is appended as one JSON line to `guard-log.jsonl` (default `%LOCALAPPDATA%/kg-personal-guard/guard-log.jsonl`, config key `logFile`) with tool name, whether a command was intercepted, and the decision — logging is fail-safe and never affects decisions.

**Where the stack may start (BACKUP-4).** `start-personal.{ps1,sh}` refuse to run unless the Compose project name resolves to `knowledge-graph` (`COMPOSE_PROJECT_NAME`, else the directory name). Compose prefixes named volumes with the project name, so a start from another worktree would boot on empty volumes and its backups would overwrite the real ones — the 2026-09-30 incident.

### Event-driven backup flow

```
┌─────────────────────────────────────────────────────────────┐
│                    Note changes (Create/Update/Delete)        │
│                    Import, Bookmarklet, Batch restore          │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│                 Asynq queue (TypeDatabaseBackup)              │
│                 - 5-minute unique window                      │
│                 - 30-second delay                             │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│                 Worker backup runner                          │
│                 - pg_dump                                     │
│                 - gzip                                        │
│                 - local retention                             │
│                 - Yandex.Disk upload (REST API)               │
└─────────────────────────────────────────────────────────────┘
```

## ⚙️ Backup Configuration

### Step 1: Configure `knowledge-graph.config.json`

```json
{
  "backup": {
    "enabled": false,
    "local_path": "./backups",
    "cloud": {
      "enabled": true,
      "provider": "yandex",
      "yandex": {
        "oauth_token": "your_oauth_token_here",
        "backup_folder": "/KnowledgeGraphBackups",
        "max_backups": 10
      }
    },
    "schedule": "0 2 * * *",
    "retention_days": 7
  }
}
```

**Configuration Parameters:**

- `enabled` — master switch for event-driven database backups (default `false`)
- `local_path` — directory **as the worker process sees it**, not the host folder: in the personal stack compose sets `BACKUP_LOCAL_PATH=/backups` (the `${KG_BACKUP_DIR}` bind), so `./backups` is only the fallback for a bare `go run` outside Docker. The canonical host folder is `D:/kg-backups` (`backup-policy.env`, `KG_BACKUP_DIR`)
- `cloud.enabled` — enable cloud backup
- `cloud.provider` — cloud storage provider (only `yandex`)
- `cloud.yandex.oauth_token` — Yandex.Disk OAuth token
- `cloud.yandex.backup_folder` — folder on Yandex.Disk for backups
- `cloud.yandex.max_backups` — maximum number of backups to keep in cloud (currently not enforced; all backups are kept on Yandex.Disk by design)
- `schedule` — cron schedule (default `0 2 * * *` — daily at 2:00 AM)
- `retention_days` — number of days to keep local backups

### Step 2: Get Yandex.Disk OAuth Token

#### Creating the Application

1. Go to [Yandex OAuth](https://oauth.yandex.ru/client/new)
2. Fill out the form:
   - **Application Name**: Knowledge Graph Backup
   - **Description**: Database backup system
   - **Website URL**: `http://localhost`
   - **Redirect URI**: `https://oauth.yandex.ru/verification_code`
   - **Permissions (DLS)**: Select "Yandex.Disk REST API"
3. Get your **Client ID**

#### Getting Token via Browser

1. Open in browser:
   ```
   https://oauth.yandex.ru/authorize?response_type=token&client_id=YOUR_CLIENT_ID
   ```
   Replace `YOUR_CLIENT_ID` with your Client ID
2. Log in to Yandex
3. Grant access to Yandex.Disk
4. The token will be in the URL after redirect:
   ```
   https://oauth.yandex.ru/verification_code#access_token=YOUR_TOKEN&...
   ```
5. Copy the token (part after `access_token=`)

#### Getting Token via curl

```bash
curl -X POST "https://oauth.yandex.ru/token" \
  -d "grant_type=refresh_token" \
  -d "refresh_token=YOUR_REFRESH_TOKEN" \
  -d "client_id=YOUR_CLIENT_ID" \
  -d "client_secret=YOUR_CLIENT_SECRET"
```

#### Regenerating / Refreshing the Token

**OAuth token cannot be "regenerated" directly — you can only get a new one or use a refresh token.**

1. **Via browser (same as first time):**
   - Open:
     ```
     https://oauth.yandex.ru/authorize?response_type=token&client_id=YOUR_CLIENT_ID
     ```
   - Log in, grant access, copy the new `access_token` from the redirect URL.
   - Update `.env`:
     ```bash
     BACKUP_YANDEX_OAUTH_TOKEN=new_token
     ```
   - Restart the worker / scheduler:
     ```bash
     docker compose -f docker-compose.personal.yml restart worker_personal
     docker compose -f docker-compose.personal.yml up -d --force-recreate backup_scheduler
     ```

2. **Via refresh token (if your application received one):**
   - Yandex issues a refresh token only if the client requested `offline` access and the application has that permission.
   - Store `refresh_token` securely.
   - Use it to get a new access token without opening the browser:
     ```bash
     curl -X POST "https://oauth.yandex.ru/token" \
       -d "grant_type=refresh_token" \
       -d "refresh_token=YOUR_REFRESH_TOKEN" \
       -d "client_id=YOUR_CLIENT_ID" \
       -d "client_secret=YOUR_CLIENT_SECRET"
     ```
   - Update `.env` with the new `access_token` from the response.

3. **If the token is compromised or lost:**
   - Go to [Yandex Passport → Applications](https://passport.yandex.ru/profile/access) and **revoke access** for the old app token, then repeat step 1.

> **Important:** The worker, scheduler, and scripts use `BACKUP_YANDEX_OAUTH_TOKEN` (or the older `BACKUP_YANDEX_TOKEN` alias). After changing `.env`, recreate the relevant container for the new value to take effect.

### Step 3: Set Environment Variables (Optional)

Add to `.env` file:

```bash
# Enable event-driven database backups
BACKUP_ENABLED=true

# Enable cloud backup
BACKUP_CLOUD_ENABLED=true
BACKUP_CLOUD_PROVIDER=yandex

# Yandex.Disk OAuth token (used by the worker and Go scheduler)
BACKUP_YANDEX_OAUTH_TOKEN=your_oauth_token_here

# Folder on Yandex.Disk
BACKUP_YANDEX_FOLDER=/KnowledgeGraphBackups

# Local backup directory on the host (default: D:/kg-backups;
# see scripts/devops/backup-policy.env)
#KG_BACKUP_DIR=D:/kg-backups

# Local retention for daily/weekly backups (cloud backups are kept forever)
BACKUP_DAILY_RETENTION_DAYS=7
BACKUP_WEEKLY_RETENTION_DAYS=90

# Clean old backups (true/false)
CLEANUP_OLD_BACKUPS=true
```

The legacy scripts (`scripts/devops/backup-personal.sh` and `backup-personal.ps1`) also accept `BACKUP_YANDEX_TOKEN` as a fallback alias.

## 🔔 Event-driven Backup

The worker automatically schedules a full database backup after any note change when `BACKUP_ENABLED=true`:

- `POST /api/v1/notes` (create)
- `PUT /api/v1/notes/:id` (update)
- `DELETE /api/v1/notes/:id` (delete)
- `POST /api/v1/notes/batch` (batch delete)
- `POST /api/v1/notes/:id/restore` (restore)
- `POST /api/v1/import/bookmarklet` (bookmarklet)
- `POST /api/v1/import/bookmarks` async batch import

Multiple changes within 5 minutes are deduplicated by Asynq's `Unique` option (the task payload is constant so the window works correctly). The actual dump is delayed by 30 seconds to avoid backing up in the middle of a burst of edits. The worker produces a timestamped file like:

```
backup-personal-auto-YYYY-MM-DD-HHMMSS.sql.gz
```

in the synced folder (`worker_personal` mounts the same `${KG_BACKUP_DIR}` at `/backups` and `BACKUP_LOCAL_PATH=/backups`)

and uploads it to Yandex.Disk if `BACKUP_CLOUD_ENABLED=true`.

> **Stack scoping:** `docker-compose.yml` and `docker-compose.test.yml` set `BACKUP_ENABLED=false` for the backend and worker, so event-driven backups only run in the personal stack (`docker-compose.personal.yml` sets `BACKUP_ENABLED=true` by default).

## 🚀 Manual Backup Execution

### Windows (PowerShell)

```powershell
# Set environment variables
$env:BACKUP_CLOUD_ENABLED = "true"
$env:BACKUP_YANDEX_OAUTH_TOKEN = "your_oauth_token_here"
$env:BACKUP_YANDEX_FOLDER = "/KnowledgeGraphBackups"

# Daily backup (default)
.\scripts\devops\backup-personal.ps1

# Weekly backup
.\scripts\devops\backup-personal.ps1 -Mode weekly
```

### Linux/Mac

```bash
# Set environment variables
export BACKUP_CLOUD_ENABLED=true
export BACKUP_YANDEX_OAUTH_TOKEN="your_oauth_token_here"
export BACKUP_YANDEX_FOLDER="/KnowledgeGraphBackups"

# Daily backup (default)
./scripts/devops/backup-personal.sh

# Weekly backup
./scripts/devops/backup-personal.sh weekly
```

### Via Docker Compose (personal instance)

```bash
# Start backup_scheduler service
docker-compose -f docker-compose.personal.yml up backup_scheduler

# Or one-time backup execution
docker-compose -f docker-compose.personal.yml run --rm backup_scheduler
```

## 📅 Automatic Backups

### Via Docker Compose (Recommended)

The `backup_scheduler` service in `docker-compose.personal.yml` runs `crond` inside the container and creates two backups:

- **Daily** at `02:00` → `backup-personal-daily-YYYY-MM-DD-HHMMSS.sql.gz`, local retention 7 days
- **Weekly** at `23:00` every Sunday → `backup-personal-weekly-YYYY-MM-DD-HHMMSS.sql.gz`, local retention 90 days

Cloud backups on Yandex.Disk are **never deleted** by these scripts.

```yaml
backup_scheduler:
  image: postgres:16-alpine
  container_name: kg-backup-scheduler
  volumes:
    - "${KG_BACKUP_DIR:-D:/kg-backups}:/backups"
    - ./scripts/devops:/scripts:ro
    - ./knowledge-graph.config.json:/config/config.json:ro
  environment:
    BACKUP_DIR: /backups
    BACKUP_CLOUD_ENABLED: ${BACKUP_CLOUD_ENABLED:-false}
    BACKUP_YANDEX_OAUTH_TOKEN: ${BACKUP_YANDEX_OAUTH_TOKEN:-${BACKUP_YANDEX_TOKEN:-}}
    BACKUP_YANDEX_FOLDER: ${BACKUP_YANDEX_FOLDER:-/KnowledgeGraphBackups}
    BACKUP_DAILY_RETENTION_DAYS: ${BACKUP_DAILY_RETENTION_DAYS:-7}
    BACKUP_WEEKLY_RETENTION_DAYS: ${BACKUP_WEEKLY_RETENTION_DAYS:-90}
    PERSONAL_POSTGRES_HOST: postgres_personal
    PERSONAL_POSTGRES_PORT: 5432
    PERSONAL_POSTGRES_USER: ${PERSONAL_POSTGRES_USER:-personal}
    PERSONAL_POSTGRES_PASSWORD: ${PERSONAL_POSTGRES_PASSWORD:-personal_password}
    PERSONAL_POSTGRES_DB: ${PERSONAL_POSTGRES_DB:-knowledge_personal}
  command: >
    sh -c "
      apk add --no-cache curl gzip &&
      mkdir -p /var/spool/cron/crontabs /backups &&
      {
        echo '0 2 * * * /scripts/devops/backup-personal.sh daily';
        echo '0 23 * * 0 /scripts/devops/backup-personal.sh weekly';
      } > /var/spool/cron/crontabs/root &&
      crond -f -l 2
    "
  depends_on:
    postgres_personal:
      condition: service_healthy
  restart: unless-stopped
```

### Via cron (Linux/Mac)

Add to crontab (`crontab -e`):

```bash
# Daily backup at 2:00 AM, weekly at 23:00 every Sunday
0 2 * * *  cd /path/to/knowledge-graph && BACKUP_CLOUD_ENABLED=true BACKUP_YANDEX_OAUTH_TOKEN=your_token ./scripts/devops/backup-personal.sh daily  >> /var/log/kg-backup.log 2>&1
0 23 * * 0 cd /path/to/knowledge-graph && BACKUP_CLOUD_ENABLED=true BACKUP_YANDEX_OAUTH_TOKEN=your_token ./scripts/devops/backup-personal.sh weekly >> /var/log/kg-backup.log 2>&1
```

### Via Task Scheduler (Windows)

1. Open Task Scheduler
2. Create **Daily** task:
   - Triggers → Daily at 2:00 AM
   - Action: Start a program
     - Program: `powershell.exe`
     - Arguments: `-ExecutionPolicy Bypass -File "D:\knowledge-graph\scripts\devops\backup-personal.ps1"`
   - Environment variables:
     - `BACKUP_CLOUD_ENABLED=true`
     - `BACKUP_YANDEX_OAUTH_TOKEN=your_token`
     - `BACKUP_YANDEX_FOLDER=/KnowledgeGraphBackups`
3. Create **Weekly** task:
   - Triggers → Weekly, every Sunday at 23:00
   - Action: Start a program
     - Program: `powershell.exe`
     - Arguments: `-ExecutionPolicy Bypass -File "D:\knowledge-graph\scripts\devops\backup-personal.ps1" -Mode weekly`
   - Use the same environment variables

## 🔄 Backup Restoration

### Step 1: Download Backup

**From Yandex.Disk (web interface):**

1. Open [Yandex.Disk](https://disk.yandex.ru)
2. Navigate to `KnowledgeGraphBackups` folder
3. Download the desired backup: `backup-personal-{daily,weekly}-YYYY-MM-DD-HHMMSS.sql.gz`

**From Yandex.Disk (via REST API):**

```bash
# Get a public/public-ish download link
TOKEN="your_oauth_token"
BACKUP_NAME="backup-personal-daily-2026-08-06-082943.sql.gz"
DOWNLOAD_URL=$(curl -s -X GET \
  -H "Authorization: OAuth ${TOKEN}" \
  "https://cloud-api.yandex.net/v1/disk/resources/download?path=/KnowledgeGraphBackups/${BACKUP_NAME}" \
  | sed -n 's/.*"href":"\([^"]*\)".*/\1/p')

curl -X GET "$DOWNLOAD_URL" --output "$BACKUP_NAME"
```

**From local storage:**

```bash
# Backups are in the canonical host folder (default D:/kg-backups)
ls /d/kg-backups/
```

### Step 2: Extract Backup

```bash
gunzip backup-personal-daily-2026-08-06-082943.sql.gz
```

### Step 3: Restore to PostgreSQL

```bash
# Drop the existing schema before restoring a plain SQL dump
docker exec -e PGPASSWORD=personal_password kg-postgres-personal psql -U personal -d knowledge_personal -c "DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public; GRANT ALL ON SCHEMA public TO public;"

# Restore to personal database
psql -h localhost -p 5433 -U personal -d knowledge_personal < backup-personal-daily-2026-08-06-082943.sql

# Or via Docker
docker exec -e PGPASSWORD=personal_password -i kg-postgres-personal psql -U personal -d knowledge_personal < backup-personal-daily-2026-08-06-082943.sql
```

### Step 4: Verify Restoration

```bash
# Connect to database and verify data
docker exec -it kg-postgres-personal psql -U personal -d knowledge_personal

# Inside psql
SELECT COUNT(*) FROM notes;
SELECT COUNT(*) FROM links;
\q
```

### Restoring MongoDB from a `.mongo.gz` dump

Since BACKUP-4 every producer writes `backup-personal-<mode>-<ts>.mongo.gz` next to the SQL file.
Restore it into the running `kg-mongo-personal`. The archive is first copied into the container,
because PowerShell has no `<` redirection, and piping binary data through it is not safe:

```bash
docker cp backup-personal-daily-2026-11-15-020000.mongo.gz kg-mongo-personal:/tmp/restore.mongo.gz
docker exec kg-mongo-personal mongorestore --archive=/tmp/restore.mongo.gz --gzip --drop --nsInclude 'knowledge_personal.*'
docker exec kg-mongo-personal mongosh --quiet knowledge_personal --eval 'db.getCollectionNames().forEach(c => print(c, db.getCollection(c).countDocuments()))'
```

**Git Bash on Windows rewrites the container path** (review no. 18 of BACKUP-4): MSYS converts
`/tmp/restore.mongo.gz` inside `--archive=` into the Windows `%TEMP%` path before docker sees it, so
`mongorestore` reports `Failed: stat C:/Users/.../restore.mongo.gz: no such file or directory` and
restores nothing — while the `docker cp` above succeeds, because its argument is not converted. Either
prefix the command with `MSYS_NO_PATHCONV=1`, or wrap it in `sh -c` (the form `backup-personal.ps1`
uses):

```bash
MSYS_NO_PATHCONV=1 docker exec kg-mongo-personal mongorestore --archive=/tmp/restore.mongo.gz --gzip --drop --nsInclude 'knowledge_personal.*'
docker exec kg-mongo-personal sh -c 'mongorestore --archive=/tmp/restore.mongo.gz --gzip --drop --nsInclude "knowledge_personal.*"'
```

The tail `0 document(s) restored successfully` is **not** proof of anything: `mongorestore` prints it
both for a missing file and after a failed restore, with exit code 1. Judge by the counts from the
`mongosh` line above, and by the exit code.

`--drop` replaces every collection that is in the dump. A collection that is not in the dump stays
as it was.

### Restoring from raw volume archives

`personal-volumes-raw-<ts>-{pgdata,mongodbdata,redisdata}_personal.tar.gz` are tar copies of the three
Personal-stack volumes. Each file is the volume root, with entries starting at `./`. They are the only
copy that holds all three stores, Redis included. Use them to move the stack to another machine, or
when no SQL and Mongo dump is fresh enough. If you only need Postgres, Steps 1–4 above are simpler.

No script produces these archives; they are made by hand (see the end of this section). The
2026-10-01 set was taken before the move to another laptop. Until now the procedure lived only in
`README.txt` of the transfer folder.

**Before you start — all four must hold:**

1. **The clone folder is named `knowledge-graph`.** Compose takes the project name from it, and the
   volumes are named `knowledge-graph_<volume>`. Under any other name the stack starts on empty
   volumes. Since BACKUP-4, `start-personal.{ps1,sh}` refuses to start in that case.
2. **The volumes do not exist yet,** that is, the Personal stack has never started on this machine.
   Check:

   ```bash
   docker volume ls --filter name=knowledge-graph_
   ```

   If `knowledge-graph_pgdata_personal` or its siblings are listed, **stop and ask** — do not delete
   them. They may hold data newer than the archive. `guard-personal-data.py` blocks `docker volume rm`
   on them anyway until a fresh backup exists.
3. **Major versions match.** The archives come from `pgvector/pgvector:pg16` (the archive's
   `PG_VERSION` says `16`), `mongo:7` and `redis:7-alpine`, as in `docker-compose.personal.yml`. A
   Postgres data directory does not open on another major version. In that case use the SQL dump.
4. **The archives are in the backup folder,** `D:\kg-backups` by default
   (`KG_BACKUP_DIR`).

**Restore.** Run this from the backup folder. Set `$ts` to the archive's timestamp. Each volume is
created with Compose labels: without them, `docker compose up` warns that the volume "already exists
but was not created by Docker Compose".

PowerShell:

```powershell
cd "D:\kg-backups"
$ts = '2026-10-01-085733'
'pgdata_personal','mongodbdata_personal','redisdata_personal' | ForEach-Object {
  docker volume create --label com.docker.compose.project=knowledge-graph --label "com.docker.compose.volume=$_" "knowledge-graph_$_"
  docker run --rm -v "knowledge-graph_$($_):/data" -v "$($PWD.Path):/backup:ro" alpine:3.19 tar xzf "/backup/personal-volumes-raw-$ts-$($_).tar.gz" -C /data
}
```

Bash (Git Bash on Windows needs `MSYS_NO_PATHCONV=1`, or it rewrites `/data` and `/backup`):

```bash
cd ~/Desktop/my\ items
ts=2026-10-01-085733
for v in pgdata_personal mongodbdata_personal redisdata_personal; do
  docker volume create --label com.docker.compose.project=knowledge-graph --label com.docker.compose.volume=$v knowledge-graph_$v
  docker run --rm -v knowledge-graph_$v:/data -v "$PWD:/backup:ro" alpine:3.19 tar xzf /backup/personal-volumes-raw-$ts-$v.tar.gz -C /data
done
```

`tar` runs as root inside the container and keeps the archived owners (uid 999 for Postgres and
Mongo). The database images need exactly that, so no `chown` follows.

**Start and verify.** From the clone root, run `.\start-personal.ps1`, then:

```bash
docker exec kg-postgres-personal psql -U personal -d knowledge_personal -Atc "SELECT count(*) FROM notes" -c "SELECT count(*) FROM links"
docker exec kg-mongo-personal mongosh --quiet --eval 'db.getMongo().getDBNames()'
docker exec kg-redis-personal redis-cli DBSIZE
```

**Checked 2026-11-15** with the Bash form on throwaway volumes (names without `_personal`) and the
2026-10-01 archives:

- Postgres opened without recovery errors: 113 notes and 34 links, the same 113 notes as
  `backup-personal-auto-2026-09-21-214357.sql.gz`.
- Redis: 61 keys.
- MongoDB holds only `admin`, `config` and `local`. When the archive was made there was no
  `knowledge_personal` database at all, so the raw Mongo archive carries no project data.
- A volume without labels triggered the Compose warning; a labelled one did not.
- `mongorestore` through `docker cp` restored a test dump and dropped a stale document.

The PowerShell form is the one from the transfer folder's `README.txt` and was not run on 2026-11-15.

**Making a raw archive.** Stop the stack first, because a copy of a running database is not
consistent. Then, from the backup folder:

```bash
ts=$(date +%Y-%m-%d-%H%M%S)
for v in pgdata_personal mongodbdata_personal redisdata_personal; do
  docker run --rm -v knowledge-graph_$v:/data:ro -v "$PWD:/backup" alpine:3.19 tar czf /backup/personal-volumes-raw-$ts-$v.tar.gz -C /data .
done
```

The guard and `check-personal-backup.*` count such a file as a backup only for its own store
(`pgdata` → Postgres, `mongodbdata` → MongoDB), and only when it is non-empty.

## 📊 Backup Management

### View Backup List

**Local backups:**

```bash
ls -lh ~/Desktop/my\ items/
```

**Yandex.Disk backups (web interface):**

1. Open [Yandex.Disk](https://disk.yandex.ru)
2. Navigate to `KnowledgeGraphBackups` folder

**Yandex.Disk backups (via API):**

Go service `YandexBackupService` supports `ListBackups` method to get file list:

```go
files, err := service.ListBackups(ctx, "")
// files contains list of backup filenames
```

### Delete Old Backups

**Automatic cleanup:**

Backup scripts automatically delete local backups older than 7 days (configurable via `CLEANUP_OLD_BACKUPS` and `retention_days`).

**Manual deletion of local backups:**

```bash
# Delete backups older than 30 days (canonical dir: D:/kg-backups)
find /d/kg-backups -name "backup-personal-*.sql.gz" -mtime +30 -delete
```

**Delete backups from Yandex.Disk:**

1. Open [Yandex.Disk](https://disk.yandex.ru)
2. Navigate to `KnowledgeGraphBackups` folder
3. Delete unwanted files

Go service supports `DeleteBackup` method for programmatic deletion:

```go
err := service.DeleteBackup(ctx, "backup-personal-2024-05-17.sql.gz")
```

## 🔍 Troubleshooting

### Error "BACKUP_YANDEX_TOKEN not set"

**Cause:** Environment variable `BACKUP_YANDEX_TOKEN` is not set.

**Solution:**

```bash
# Linux/Mac
export BACKUP_YANDEX_TOKEN="your_token"
echo $BACKUP_YANDEX_TOKEN

# Windows PowerShell
$env:BACKUP_YANDEX_TOKEN = "your_token"
echo $env:BACKUP_YANDEX_TOKEN
```

### Error "Yandex.Disk upload failed"

**Possible causes:**

1. Token is invalid or expired
2. Not enough space on Yandex.Disk
3. Internet connection issues
4. Incorrect folder path on Yandex.Disk

**Solution:**

1. Check token and get new one if necessary
2. Check available space on Yandex.Disk (free tier - 10 GB)
3. Check internet connection
4. Ensure `KnowledgeGraphBackups` folder exists or can be created

### Error "pg_dump: command not found"

**Cause:** `pg_dump` utility is not installed or not in PATH.

**Solution:**

```bash
# Install PostgreSQL (includes pg_dump)
# Ubuntu/Debian
sudo apt-get install postgresql-client

# macOS
brew install postgresql

# Windows
# Download PostgreSQL from https://www.postgresql.org/download/windows/
```

### Error "Permission denied" when writing backup

**Cause:** Insufficient permissions to write to backup directory.

**Solution:**

```bash
# Create the backup directory with proper permissions (canonical: D:/kg-backups)
mkdir -p /d/kg-backups
chmod 755 /d/kg-backups
```

### Error 401 Unauthorized when uploading to Yandex.Disk

**Cause:** Token is invalid or expired.

**Solution:**

1. Get new OAuth token following instructions above
2. Update `BACKUP_YANDEX_TOKEN` in `.env` file
3. Restart backup service

### Backup created locally but not uploaded to cloud

**Cause:** Cloud backup is disabled or misconfigured.

**Solution:**

```bash
# Check if cloud backup is enabled
echo $BACKUP_CLOUD_ENABLED  # should be "true"

# Check token
echo $BACKUP_YANDEX_TOKEN

# Check configuration in knowledge-graph.config.json
cat knowledge-graph.config.json | grep -A 10 backup
```

## 🔒 Security

- **Never commit** `.env` file with real tokens
- Store token in a secure location (password manager)
- Regularly rotate OAuth token
- Limit application permissions to Yandex.Disk only
- Use separate tokens for different environments (dev, staging, prod)
- Encrypt backups when storing in sensitive environments
- Regularly test backup restoration

## 📈 Monitoring & Logging

### View Backup Logs

**Docker service:**

```bash
docker logs kg-backup-scheduler
```

**Local execution:**

```bash
# Redirect output to file
./scripts/devops/backup-personal.sh >> /var/log/kg-backup.log 2>&1

# View logs
tail -f /var/log/kg-backup.log
```

### Backup Metrics

Recommended to monitor:

- Frequency of successful backups
- Backup size
- Backup execution time
- Available space on Yandex.Disk
- Number of stored backups

## 📚 Additional Documentation

- [Yandex.Disk Backup Setup (detailed)](../archive/YANDEX_DISK_BACKUP.md) — detailed Yandex.Disk configuration guide
- [Cloud Backup Setup](../archive/CLOUD_BACKUP_SETUP.md) — general cloud backup information
- [System Configuration](CONFIGURATION_EN.md) — complete configuration guide
- [Architecture](../architecture/ARCHITECTURE_SUMMARY.md) — backup system architecture

## 🆘 Support

If you encounter issues with backup system setup or usage:

1. Check this document for solutions
2. Review [docs/archive/YANDEX_DISK_BACKUP.md](../archive/YANDEX_DISK_BACKUP.md)
3. Check system logs
4. Create issue in project repository with problem description
