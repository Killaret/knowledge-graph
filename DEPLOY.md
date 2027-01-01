# Knowledge Graph — Deployment Guide

> Practical guide for starting the **dev**, **personal**, and **test** Docker Compose stacks on a new machine.  
> For production, Kubernetes, and CI/CD details see [`docs/operations/DEPLOYMENT_EN.md`](docs/operations/DEPLOYMENT_EN.md).  
> Testing — [`docs/operations/TESTING.md`](docs/operations/TESTING.md), backups — [`docs/operations/BACKUP.md`](docs/operations/BACKUP.md).

---

## Table of Contents

- [What you need](#what-you-need)
- [Quick Start (TL;DR)](#quick-start-tldr)
- [Clone and branch](#clone-and-branch)
- [Setting up `.env`](#setting-up-env)
- [Databases: users, passwords, connection](#databases-users-passwords-connection)
- [Services: what to configure](#services-what-to-configure)
- [NLP model and `huggingface_cache`](#nlp-model-and-huggingface_cache)
- [The three stacks](#the-three-stacks)
- [Ports and URLs after start](#ports-and-urls-after-start)
- [Verification](#verification)
- [Creating the first user and administrator](#creating-the-first-user-and-administrator)
- [Advanced configuration: OAuth, SMTP, resources](#advanced-configuration-oauth-smtp-resources)
- [Full annotated `.env` template](#full-annotated-env-template)
- [Full deployment checklist](#full-deployment-checklist)
- [Troubleshooting by service](#troubleshooting-by-service)
- [Working inside the Docker network](#working-inside-the-docker-network)
- [Updating between releases](#updating-between-releases)
- [Port conflicts](#port-conflicts)
- [Backup, restore, and verification](#backup-restore-and-verification)
- [WSL2 and Docker Desktop: Windows pitfalls](#wsl2-and-docker-desktop-windows-pitfalls)
- [Log journal: common messages and what they mean](#log-journal-common-messages-and-what-they-mean)
- [Hardening and security](#hardening-and-security)
- [Performance tuning](#performance-tuning)
- [Updating code](#updating-code)
- [Moving Personal data to another machine](#moving-personal-data-to-another-machine)
- [Do not touch](#do-not-touch)
- [Related documents](#related-documents)

---

## What you need

- **Windows 10/11** with **WSL2** and **Docker Desktop** (WSL2 integration enabled).
- **Git**.
- **RAM**: 8 GB minimum, 16 GB recommended (NLP model + PostgreSQL + Redis + Mongo).
- **Disk**: 30–50 GB free.
- **Internet** for the first start (to download Docker images and the NLP model), or a pre-copied `huggingface_cache`.

> For Linux/Mac the commands are the same; replace Windows `C:\` paths and PowerShell snippets with `bash` equivalents.

---

## Quick Start (TL;DR)

```powershell
git clone https://github.com/Killaret/knowledge-graph.git
cd knowledge-graph
cp .env.example .env
# open .env and replace JWT_SECRET, POSTGRES_PASSWORD, PERSONAL_POSTGRES_PASSWORD, NLP_INTERNAL_TOKEN

# Download the NLP model once
docker compose -f docker-compose.personal.yml run --rm -e HF_HUB_OFFLINE=0 nlp-personal python - <<'PY'
from sentence_transformers import SentenceTransformer
SentenceTransformer('paraphrase-multilingual-MiniLM-L12-v2')
PY

# Start Personal (your private data)
docker compose -f docker-compose.personal.yml up -d --build
```

---

## Clone and branch

```powershell
git clone https://github.com/Killaret/knowledge-graph.git
cd knowledge-graph
```

The branch with the latest fixes is `ai-agents`:

```powershell
git checkout ai-agents
git pull origin ai-agents
```

---

## Setting up `.env`

```powershell
cp .env.example .env
```

`.env` **is not committed** (it is listed in `.gitignore`). Open it and fill the required fields:

| Variable | Value | Why it matters |
|----------|-------|----------------|
| `JWT_SECRET` | Long random string, at least 32 chars | Signs access/refresh tokens. If empty, auth fails. |
| `NLP_INTERNAL_TOKEN` | Long random string | Shared secret for backend/worker/CLI → NLP compute endpoints. NLP refuses startup when it is empty. |
| `POSTGRES_PASSWORD` | Strong password | Dev database password. |
| `PERSONAL_POSTGRES_PASSWORD` | Strong password | Personal database password. |
| `TEST_POSTGRES_PASSWORD` | Password | For the isolated test stack. |
| `MONGO_URL` | `mongodb://kg-mongo-personal:27017` | MongoDB connection. App reads `MONGO_URL`, not `MONGODB_URL`. |
| `MONGO_DATABASE` | `knowledge_graph` | MongoDB database name. |

If you plan cloud backups, set `BACKUP_YANDEX_TOKEN` as an **environment variable**, not inside `.env` — see [`docs/operations/BACKUP.md`](docs/operations/BACKUP.md).

---

## Databases: users, passwords, connection

### PostgreSQL

When PostgreSQL is started by Docker Compose, **you do not need to create a user** — the PostgreSQL image creates a superuser and database from environment variables:

```env
PERSONAL_POSTGRES_USER=personal
PERSONAL_POSTGRES_PASSWORD=change_me_personal
PERSONAL_POSTGRES_DB=knowledge_personal
```

Under the hood (Docker init):

```sql
CREATE USER personal WITH PASSWORD 'change_me_personal' SUPERUSER;
CREATE DATABASE knowledge_personal OWNER personal;
```

The backend connects via `DATABASE_URL` (dev) or `PERSONAL_DATABASE_URL` (personal), or through a compose template:

```env
PERSONAL_DATABASE_URL=postgresql://personal:change_me_personal@postgres_personal:5432/knowledge_personal?sslmode=disable
```

#### If PostgreSQL already exists (not Docker)

1. Create the database and user:

```sql
-- connect as superuser (e.g. psql -U postgres)
CREATE USER knowledge WITH PASSWORD 'your_password';
CREATE DATABASE knowledge_personal OWNER knowledge;
CREATE DATABASE knowledge_base OWNER knowledge;
```

2. Verify access:

```powershell
psql -h 127.0.0.1 -U knowledge -d knowledge_personal -c "SELECT 1;"
```

3. Set in `.env`:

```env
PERSONAL_DATABASE_URL=postgresql://knowledge:your_password@127.0.0.1:5432/knowledge_personal?sslmode=disable
DATABASE_URL=postgresql://knowledge:your_password@127.0.0.1:5432/knowledge_base?sslmode=disable
```

4. Make sure `docker-compose.personal.yml` does not start `postgres_personal`, or the port `5433` will be taken by a different instance.

### MongoDB

In the default Docker Compose, MongoDB starts **without authentication**. You do not need a user if:

- Mongo is started by the same `docker compose` command;
- it is not exposed externally (ports bind only to `127.0.0.1` or not at all).

Environment variables read by the backend:

```env
MONGO_URL=mongodb://kg-mongo-personal:27017
MONGO_DATABASE=knowledge_graph
```

> **Important:** `.env.example` uses `MONGODB_URL` and `MONGODB_DATABASE`, but the backend expects `MONGO_URL` and `MONGO_DATABASE`. For external/secured Mongo use `MONGO_URL` and `MONGO_DATABASE`.

#### If MongoDB is external or with authentication

1. Create the user in the database:

```javascript
// connect via mongosh
use knowledge_graph;
db.createUser({
  user: "kg_user",
  pwd: "your_password",
  roles: [
    { role: "readWrite", db: "knowledge_graph" }
  ]
});
```

2. Verify access:

```powershell
mongosh "mongodb://kg_user:your_password@127.0.0.1:27017/knowledge_graph?authSource=knowledge_graph" --eval "db.getName()"
```

3. Set in `.env`:

```env
MONGO_URL=mongodb://kg_user:your_password@127.0.0.1:27017/knowledge_graph?authSource=knowledge_graph
MONGO_DATABASE=knowledge_graph
```

4. Disable the built-in Mongo service in `docker-compose.personal.yml`.

### Redis

Redis in Docker Compose starts **without a password**. Backend and graph-service connect via `REDIS_URL`:

```env
REDIS_URL=redis:6379
PERSONAL_REDIS_URL=redis_personal:6379
```

> For Personal, use `PERSONAL_REDIS_URL`. If the variable is empty, graph-service falls back to `redis:6379`, so it is better to set it explicitly.

#### Redis with password (external instance)

1. In `redis.conf` enable:

```
requirepass your_password
```

2. In `.env`:

```env
PERSONAL_REDIS_URL=redis://:your_password@127.0.0.1:6379/0
REDIS_URL=redis://:your_password@127.0.0.1:6379/0
```

3. Verify:

```powershell
redis-cli -h 127.0.0.1 -a "your_password" ping
```

4. Disable the `redis` service in `docker-compose.personal.yml`.

### Summary

| Database | Inside Docker Compose | External instance |
|---|---|---|
| **PostgreSQL** | Created automatically from `.env` | Manually create user + DB, set `DATABASE_URL` / `PERSONAL_DATABASE_URL` |
| **MongoDB** | No auth, no user needed | Manually create, set `MONGO_URL` and `MONGO_DATABASE` (not `MONGODB_URL`!) |
| **Redis** | No auth by default | Set `requirepass`, use `redis://:password@host:6379/0` |

---

## Services: what to configure

### Backend and Worker

Backend and worker are the same Go binary with different `CMD`:

- `kg-backend-personal` — HTTP API (`./server`).
- `kg-worker-personal` — background processing (`./worker`).

Required environment from `.env`:

```env
# Databases
DATABASE_URL=postgresql://...        # for dev
PERSONAL_DATABASE_URL=postgresql://... # for personal
REDIS_URL=redis://...
PERSONAL_REDIS_URL=redis://...
MONGO_URL=mongodb://...
MONGO_DATABASE=knowledge_graph

# Security
JWT_SECRET=your_secret

# Graph service
GRAPH_SERVICE_URL=http://graph-service-personal:9091
GRAPH_SERVICE_INTERNAL_TOKEN=        # if configured, see below

# NLP
NLP_SERVICE_URL=http://nlp-personal:5000
NLP_INTERNAL_TOKEN=your_random_nlp_internal_token  # same value in NLP, backend, worker, and CLI
NLP_MODEL_NAME=paraphrase-multilingual-MiniLM-L12-v2

# Optional
SKIP_AUTH=false
BACKUP_ENABLED=true
```

**Verify backend:**

```powershell
curl http://127.0.0.1:18085/health
```

**Verify worker:**

The worker does not expose a port. Check logs:

```powershell
docker logs -f kg-worker-personal
```

Expected: `worker started`, `asynq: ready`, no `connection refused` errors.

### Graph Service

Graph Service is a separate Go microservice. It reads links from PostgreSQL and caches layouts in Redis. For JWT-protected requests, it must use the same `JWT_SECRET` as the backend.

Required variables:

```env
JWT_SECRET=your_secret
POSTGRES_URL=postgresql://personal:change_me_personal@postgres_personal:5432/knowledge_personal?sslmode=disable
REDIS_URL=redis://redis_personal:6379/0
NLP_MODEL_NAME=paraphrase-multilingual-MiniLM-L12-v2
```

> In practice, compose sets `POSTGRES_URL` from `PERSONAL_DATABASE_URL` and `REDIS_URL` from `PERSONAL_REDIS_URL`.

**Verify:**

```powershell
curl http://127.0.0.1:9092/health
```

**If note detail does not show links**, clear the cache:

```powershell
docker exec -i kg-redis-personal redis-cli --scan --pattern "graph-service:*" | ForEach-Object { docker exec -i kg-redis-personal redis-cli del $_ }
```

#### Graph service internal token

`GRAPH_SERVICE_INTERNAL_TOKEN` is an optional shared secret between backend and graph-service. If set:

- Backend calls graph-service with the `X-Internal-Auth` header.
- Graph-service validates it and trusts `X-User-Id`.
- It is not needed in the frontend `.env`, because the browser does not call graph-service directly.

For first start you can leave it empty. In production, set a 32+ random string.

### Frontend

The frontend is built inside Docker and served through nginx. Vite variables are baked at build time:

```env
VITE_API_URL=/api
VITE_GRAPH_SERVICE_URL=/graph-service
VITE_API_TARGET=http://backend_personal:8080
GRAPH_SERVICE_URL=http://graph-service-personal:9091
GRAPH_SERVICE_INTERNAL_TOKEN=        # for SSR only
```

> Usually these do not need editing in `.env`. Change them only if you run the frontend locally (`npm run dev`) or if the backend URL changes.

**Verify:**

```powershell
curl -s http://127.0.0.1:18084 | head
```

Expected: HTML with `__data`.

### nginx

nginx is the single gateway. Its config is mounted from `nginx.personal.conf`. Edit it only if:

- you move the stack to different ports;
- you add new `location` blocks or security headers.

- Port `18082` — API / backend.
- Port `18084` — frontend.

**Verify:**

```powershell
curl http://127.0.0.1:18082/health
curl http://127.0.0.1:18084
```

### Backup scheduler

Check whether the `backup_scheduler` service is enabled in `docker-compose.personal.yml`. If it is, it backs up Postgres on a cron schedule.

Basic variables:

```env
BACKUP_ENABLED=true
BACKUP_LOCAL_PATH=/backups
BACKUP_SCHEDULE=0 23 * * 0
BACKUP_RETENTION_DAYS=14
```

For cloud backup to Yandex:

```powershell
$env:BACKUP_YANDEX_TOKEN = "your_oauth_token"
docker compose -f docker-compose.personal.yml up -d backup_scheduler
```

Manual local backup:

```powershell
.\scripts\devops\backup-personal.ps1 -Mode daily
```

---

## NLP model and `huggingface_cache`

The NLP service runs **offline** (`HF_HUB_OFFLINE=1`) and reads the model from the bind-mount `${HF_CACHE_DIR:-./huggingface_cache}:/root/.cache/huggingface`. On first start the folder is empty.

Set `HF_CACHE_DIR` in `.env` to share one cache across clones and stacks (e.g. `HF_CACHE_DIR=D:/kg-hf-cache`) — the mount then survives clone cleanup; Docker prunes never touch it. Default keeps the per-clone `./huggingface_cache`.

The production compose uses the named volume `nlp_hf_cache` instead of a host bind mount. Its first start runs with `HF_HUB_OFFLINE=0`, downloads only the JSON/tokenizer/model-safetensors files required by the service, and reuses them on later starts. The image itself never contains the model; the server therefore needs network access only while populating an empty volume.

### Option A — with internet

Download the model through the same container:

```powershell
docker compose -f docker-compose.personal.yml run --rm -e HF_HUB_OFFLINE=0 nlp-personal python - <<'PY'
from sentence_transformers import SentenceTransformer
SentenceTransformer('paraphrase-multilingual-MiniLM-L12-v2')
PY
```

After that, `./huggingface_cache` will contain `models--sentence-transformers--paraphrase-multilingual-MiniLM-L12-v2`.

### Option B — without internet

Copy the `huggingface_cache` folder from an existing machine into the repository root.

### Option C — download locally (not Docker)

```powershell
pip install sentence-transformers
python -c "from sentence_transformers import SentenceTransformer; SentenceTransformer('paraphrase-multilingual-MiniLM-L12-v2')"
```

Then find the HuggingFace cache on your machine (`%USERPROFILE%\.cache\huggingface` on Windows) and copy it to `./huggingface_cache`.

---

## The three stacks

### Personal

The personal stack. Data lives in named volumes `pgdata_personal`, `redisdata_personal`, `mongodbdata_personal`. **Do not delete them** without a backup.

```powershell
docker compose -f docker-compose.personal.yml up -d --build
```

The `--build` flag is needed when code changes. The first run is slow because it builds all images. Later you can use:

```powershell
docker compose -f docker-compose.personal.yml up -d
```

Check status:

```powershell
docker ps --format "table {{.Names}}\t{{.Status}}"
```

### Dev

The common dev stack. Its data lives in volumes `postgres_data`, `redis_data`, `mongodb_data`.

```powershell
docker compose up -d --build
```

UI — `http://127.0.0.1:18081`, API — `http://127.0.0.1:18080`.

Dev and Personal can run at the same time (different ports), but on weaker hardware it is better to start them one by one.

### Test

Isolated stack for E2E/BDD/Playwright. Stop Dev and Personal first to avoid port conflicts.

```powershell
# Make sure other stacks are down
docker compose down
docker compose -f docker-compose.personal.yml down

# Start and seed
.\scripts\testing\start-test.ps1
.\scripts\testing\seed-test-data.ps1 -NoteCount 20 -LinkCount 10 -Seed 42 -PublicPercent 50
```

Playwright:

```powershell
cd frontend
$env:FRONTEND_URL = "http://127.0.0.1:3002"
$env:BACKEND_URL = "http://127.0.0.1:18083"
npx playwright test --project=chromium-skip-auth
```

Then:

```powershell
.\scripts\testing\stop-test.ps1
```

---

## Ports and URLs after start

| Stack | UI / Frontend | API gateway (nginx) | Backend direct | Graph service | PostgreSQL | Redis | MongoDB | NLP |
|-------|---------------|---------------------|----------------|---------------|------------|-------|---------|-----|
| **Personal** | http://127.0.0.1:18084 | http://127.0.0.1:18082 | http://127.0.0.1:18085 | http://127.0.0.1:9092 | 5433 | 16380 | 27018 | 5001 |
| **Dev** | http://127.0.0.1:18081 | http://127.0.0.1:18080 | http://127.0.0.1:9000 | http://127.0.0.1:9091 | 15432 | 16379 | 27017 | 5000 |
| **Test** | http://127.0.0.1:3002 | http://127.0.0.1:18086 | http://127.0.0.1:18083 | http://127.0.0.1:29091 | 15434 | 16381 | 27019 | 15002 |

The browser always goes through nginx (for Personal — `18084`). The backend direct port is only for debugging. PostgreSQL, Redis, MongoDB, NLP, backend, and graph-service host ports are bound to `127.0.0.1`; they are not LAN endpoints.

---

## Verification

```powershell
# Container list and status
docker ps --format "table {{.Names}}\t{{.Status}}"

# Health of backend / graph / nlp
curl http://127.0.0.1:18085/health
curl http://127.0.0.1:9092/health
curl http://127.0.0.1:5001/health

# Logs of a specific service
docker logs -f kg-backend-personal
docker logs -f kg-graph-service-personal
docker logs -f kg-nlp-personal

# Compose status
docker compose -f docker-compose.personal.yml ps
```

All services should be `Up` and `(healthy)`.

---

## Creating the first user and administrator

### Through the frontend

1. Open `http://127.0.0.1:18084`.
2. Go to `/register`, enter email, name, and password.
3. Log in through `/login`.
4. Create your first note. After a few seconds the NLP model will compute embeddings and recommendations appear.

### Through the API (headless / automation)

```powershell
$body = @{
    email = "admin@example.com"
    name = "Admin"
    password = "StrongPass123!"
} | ConvertTo-Json

Invoke-RestMethod -Method POST -Uri http://127.0.0.1:18082/api/v1/auth/register -ContentType "application/json" -Body $body
```

Then log in:

```powershell
$login = @{
    email = "admin@example.com"
    password = "StrongPass123!"
} | ConvertTo-Json

$response = Invoke-RestMethod -Method POST -Uri http://127.0.0.1:18082/api/v1/auth/login -ContentType "application/json" -Body $login -SessionVariable s
```

### Assign the admin role

Registration defaults to the `user` role. Migrations create three roles: `admin`, `user`, `guest`.

1. Find the role ID:

```sql
SELECT id, name FROM user_roles;
```

2. Find the user ID:

```sql
SELECT id, email FROM users;
```

3. Update the role:

```sql
UPDATE users SET role_id = (SELECT id FROM user_roles WHERE name = 'admin') WHERE email = 'admin@example.com';
```

> Run through `psql` inside the container:
> ```powershell
> docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "UPDATE users SET role_id = (SELECT id FROM user_roles WHERE name = 'admin') WHERE email = 'admin@example.com';"
> ```

### First user for the test stack

For tests, use `cmd/seed`:

```powershell
$env:APP_ENV = "test"
$env:SEED_TEST_USER_PASSWORD = "TestPassword123!"
docker compose -f docker-compose.test.yml run --rm seed
```

This creates user `testuser` with password `TestPassword123!`.

---

## Advanced configuration: OAuth, SMTP, resources

### Yandex OAuth

If you want login through Yandex:

1. Create an app in [Yandex OAuth](https://oauth.yandex.ru/).
2. In `.env`:

```env
YANDEX_CLIENT_ID=your_client_id
YANDEX_CLIENT_SECRET=your_client_secret
PKCE_ENABLED=true
```

3. Rebuild backend: `docker compose -f docker-compose.personal.yml up -d --build backend_personal`.
4. Yandex redirect URL: `http://127.0.0.1:18084/auth/yandex/callback`.

### SMTP for password reset

For production or a Personal stack exposed externally:

```env
SMTP_HOST=smtp.yandex.ru
SMTP_PORT=587
SMTP_USER=your@yandex.ru
SMTP_PASSWORD=app_password
SMTP_FROM=your@yandex.ru
```

> Gmail requires an "App Password"; for testing you can leave it empty — password reset will not work.

### Docker Desktop resources

Open **Settings → Resources → WSL integration**. Recommended:

- **Memory**: at least 6 GB, preferably 8–12 GB.
- **Swap**: 1–2 GB.
- **Disk image location**: on SSD.
- **WSL integration**: enabled for the distro from which you run Docker.

If the stack crashes with OOM, increase the limits or reduce `RECOMMENDATION_TOP_N` and `GRAPH_MAX_LIMIT` in `knowledge-graph.config.json`.

### CI/CD and GitHub Actions

The project is checked in `.github/workflows/main.yml` (on push to `main`) and `_core-checks.yml` (reusable). For CI to work:

1. The GitHub repository must have Actions enabled.
2. Secrets in `Settings → Secrets → Actions`:

| Secret | Purpose |
|---|---|
| `JWT_SECRET` | For test backend and migrations. Any 32+ character string. |
| `GRAPH_SERVICE_INTERNAL_TOKEN` | For E2E tests (if configured). |

3. **Branches**:
   - `main` — production, CI/CD, release.
   - `ai-agents` — Devin/Windsurf.
   - `feature/...` — small fixes.

4. **What CI checks**:
   - `go test ./...` in backend.
   - `npm run test:unit`, `npm run lint` in frontend.
   - `golangci-lint`.
   - Migration check against `pgvector/pgvector:pg16`.
   - Playwright and Cucumber against an isolated PostgreSQL/Redis/Mongo.

5. **Local pre-push check**:

```powershell
cd backend  && go test ./...
cd frontend && npm run lint
cd ..       && .\scripts\ci\check-stacks-identity.ps1
```

### Production: HTTPS and SSL

The local `nginx.personal.conf` uses HTTP. For production with HTTPS:

1. Get a certificate. Example with Let's Encrypt (on the host, not inside Docker):

```bash
sudo certbot certonly --standalone -d example.com
```

2. Create `nginx.production.conf` based on `nginx.personal.conf` and add:

```nginx
server {
    listen 443 ssl http2;
    server_name example.com;

    ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
    ssl_protocols TLSv1.3;
    ssl_prefer_server_ciphers on;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header X-Frame-Options DENY;
    add_header X-Content-Type-Options nosniff;
    add_header Referrer-Policy strict-origin-when-cross-origin;

    # location /api/... — copy from nginx.personal.conf
}

server {
    listen 80;
    server_name example.com;
    return 301 https://$host$request_uri;
}
```

3. Set `CORS_ALLOWED_ORIGINS=https://example.com` in `.env`.
4. Rebuild the nginx container with the production config.

> HTTPS is not required for local use. If you only need it inside your home network, a self-signed certificate works but the browser will warn.

---

## Full annotated `.env` template

> The single source of truth for environment variables is `.env.example` in the repository root.  
> Below is the full template with English comments from `.env.example`. Replace `change_me_*`, `your_*`, and empty values with your own. For the Personal stack, the key blocks are: **Database Configuration**, **Personal Development Environment**, **Redis**, **MongoDB**, **NLP Service**, **Authentication**, **OAuth**, **SMTP**, **Cloud Backup**.

<details>
<summary>Expand full `.env`</summary>

```env
# Knowledge Graph Environment Configuration
# Copy this file to .env and fill in your actual values
# DO NOT commit .env files with real credentials!

# Database Configuration
POSTGRES_USER=kb_user
POSTGRES_PASSWORD=change_me_in_production
POSTGRES_DB=knowledge_base
DATABASE_URL=postgresql://${POSTGRES_USER}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB}?sslmode=disable

# Personal Development Environment
PERSONAL_POSTGRES_USER=personal
PERSONAL_POSTGRES_PASSWORD=change_me_personal
PERSONAL_POSTGRES_DB=knowledge_personal

# Test Stack (isolated E2E/BDD testing via docker-compose.test.yml)
TEST_POSTGRES_USER=kb_user
TEST_POSTGRES_PASSWORD=kb_password
TEST_POSTGRES_DB=knowledge_test
#APP_ENV=development      # development | test | production
#SKIP_AUTH=true           # ONLY allowed when APP_ENV=test, NEVER for production
#SEED_TEST_USER_PASSWORD=TestPassword123!  # Used by cmd/seed to create the test user when APP_ENV=test
#JWT_SECRET=              # REQUIRED — set a strong random secret for the test stack

# Redis Configuration
REDIS_URL=redis:6379
PERSONAL_REDIS_URL=redis_personal:6379

# NLP Service
NLP_SERVICE_URL=http://nlp:5000
# REQUIRED for dev/personal/deploy: shared secret for backend/worker/CLI -> NLP.
# Leave empty here and fill .env with a random value; the test compose file uses only the non-secret test-nlp-internal-token.
NLP_INTERNAL_TOKEN=
PERSONAL_NLP_SERVICE_URL=http://nlp-personal:5000

# API Configuration
API_PORT=8080
PERSONAL_API_PORT=8081

# CORS Configuration
# Comma-separated list of allowed origins (e.g., http://localhost:3000,https://example.com)
# If not set, defaults to localhost origins for development
CORS_ALLOWED_ORIGINS=http://localhost:3000,http://localhost:3001,http://localhost:5173,http://localhost:18080,http://localhost:18081,http://localhost:18082,http://localhost:18084,http://127.0.0.1:3000,http://127.0.0.1:3001,http://127.0.0.1:5173,http://127.0.0.1:18080,http://127.0.0.1:18081,http://127.0.0.1:18082,http://127.0.0.1:18084
# Allowed HTTP methods (default: GET,POST,PUT,DELETE,OPTIONS)
#CORS_ALLOWED_METHODS=GET,POST,PUT,DELETE,OPTIONS
# Allowed headers (default: Content-Type,Authorization)
#CORS_ALLOWED_HEADERS=Content-Type,Authorization
# Preflight cache duration in seconds (default: 86400 = 24 hours)
#CORS_MAX_AGE=86400

# Frontend
VITE_API_URL=http://localhost:8080
PERSONAL_VITE_API_URL=http://localhost:8081

# =============================================================================
# Optional Configuration Overrides (env > json > default)
# These variables override values from knowledge-graph.config.json
# Uncomment and modify only if you need to change defaults
# =============================================================================

# Server Configuration
#SERVER_PORT=8080
#SERVER_RATE_LIMIT_ENABLED=false
#SERVER_RATE_LIMIT_REQUESTS=1000
#SERVER_RATE_LIMIT_WINDOW_SECONDS=60

# Database Retry Configuration
#DATABASE_RETRY_MAX_ATTEMPTS=3
#DATABASE_RETRY_DELAY_SECONDS=5
#MIGRATIONS_FAIL_ON_ERROR=false

# PostgreSQL Connection Pool (Backend)
#POSTGRES_MAX_OPEN_CONNS=25
#POSTGRES_MAX_IDLE_CONNS=5
#POSTGRES_CONN_MAX_LIFETIME_SECONDS=300
#POSTGRES_CONN_MAX_IDLE_TIME_SECONDS=60
#POSTGRES_POOL_STATS_INTERVAL_SECONDS=300

# PostgreSQL Connection Pool (Graph Service)
#GRAPH_POSTGRES_MAX_CONNS=10
#GRAPH_POSTGRES_MIN_CONNS=2
#GRAPH_POSTGRES_MAX_CONN_LIFETIME_MINUTES=5
#GRAPH_POSTGRES_MAX_CONN_IDLE_TIME_MINUTES=1
#GRAPH_POSTGRES_HEALTH_CHECK_PERIOD_MINUTES=1

# Graph Service Integration
#GRAPH_SERVICE_URL=http://graph-service:9091
#GRAPH_SERVICE_INTERNAL_TOKEN=     # REQUIRED for backend→graph-service private calls
#GRAPH_SERVICE_TRUST_USER_HEADER=false  # Enable only on an internal network whose public proxy strips X-User-Id

# Redis Connection Pool (Both Services)
#REDIS_POOL_SIZE=10
#REDIS_MIN_IDLE_CONNS=3
#REDIS_MAX_CONN_AGE_MINUTES=5
#REDIS_POOL_TIMEOUT_SECONDS=4
#REDIS_IDLE_TIMEOUT_MINUTES=5

# Search Configuration
#SEARCH_FALLBACK_TO_ILIKE=true

# Graph API Limits
#GRAPH_DEFAULT_LIMIT=100
#GRAPH_MAX_LIMIT=1000
#GRAPH_LINK_DEFAULT_LIMIT=500
#GRAPH_LINK_MAX_LIMIT=5000
#GRAPH_LOAD_DEPTH=2

# Pagination
#PAGINATION_DEFAULT_LIMIT=100
#PAGINATION_MAX_LIMIT=300

# Recommendation Algorithm Parameters
#RECOMMENDATION_ALPHA=0.5
#RECOMMENDATION_BETA=0.5
#RECOMMENDATION_GAMMA=0.2
#RECOMMENDATION_DEPTH=3
#RECOMMENDATION_DECAY=0.5
#RECOMMENDATION_TOP_N=50
#RECOMMENDATION_CACHE_TTL_SECONDS=300
#RECOMMENDATION_TASK_DELAY_SECONDS=5
#RECOMMENDATION_BATCH_RATE_LIMIT=10
#RECOMMENDATION_FALLBACK_ENABLED=true
#RECOMMENDATION_FALLBACK_TTL_SECONDS=3600
#RECOMMENDATION_FALLBACK_SEMANTIC_ENABLED=true
#RECOMMENDATION_KEYWORD_ENABLED=true
#RECOMMENDATION_KEYWORD_SIMILARITY_METHOD=jaccard
#RECOMMENDATION_KEYWORD_TVERSKY_ALPHA=0.5
#RECOMMENDATION_KEYWORD_TVERSKY_BETA=0.5

# BFS Algorithm Settings
#BFS_AGGREGATION=max
#BFS_NORMALIZE=true

# Embedding Configuration
#EMBEDDING_SIMILARITY_LIMIT=30

# Asynq Queue Configuration
#ASYNQ_CONCURRENCY=10
#ASYNQ_QUEUE_DEFAULT=1
#ASYNQ_QUEUE_MAX_LEN=10000

# Authentication Configuration (REQUIRED)
#JWT_SECRET=
#JWT_ACCESS_TTL_SECONDS=900
#JWT_REFRESH_TTL_SECONDS=604800
#ARGON2_TIME=3
#ARGON2_MEMORY=65536
#ARGON2_THREADS=4
#API_KEY_ENABLED=true
#STATIC_API_KEY=kg-admin-2024-secret-key
#SKIP_AUTH=true  # ONLY allowed when APP_ENV=test, NEVER for production

# OAuth Configuration (Yandex)
#YANDEX_CLIENT_ID=
#YANDEX_CLIENT_SECRET=
#PKCE_ENABLED=true
#PKCE_CODE_CHALLENGE_LENGTH=128
# When PKCE is enabled, the OAuth flow uses the S256 method (RFC 7636).

# SMTP Configuration (Password Reset)
#SMTP_HOST=
#SMTP_PORT=587
#SMTP_USER=
#SMTP_PASSWORD=
#SMTP_FROM=noreply@example.com
#PASSWORD_RESET_TTL_SECONDS=900

# Password Policy
#PASSWORD_POLICY_MIN_LENGTH=10
#PASSWORD_POLICY_REQUIRE_UPPER=true
#PASSWORD_POLICY_REQUIRE_LOWER=true
#PASSWORD_POLICY_REQUIRE_DIGIT=true
#PASSWORD_POLICY_REQUIRE_SPECIAL=true

# =============================================================================
# MongoDB Configuration
# =============================================================================
# Backend reads MONGO_URL and MONGO_DATABASE (not MONGODB_*).
#MONGO_URL=mongodb://localhost:27017
#MONGO_DATABASE=knowledge_graph

# =============================================================================
# Graph Service Configuration
# =============================================================================
#GRAPH_SERVICE_GRPC_PORT=9090
#GRAPH_SERVICE_HTTP_PORT=9091
#GRAPH_SERVICE_FULL_LIMIT=1000
#GRAPH_SERVICE_DEFAULT_DEPTH=2
#GRAPH_SERVICE_EVENT_CHANNEL=graph:events

# Graph Service Cache Configuration
#GRAPH_SERVICE_CACHE_NOTE_LAYOUT_TTL_SECONDS=300
#GRAPH_SERVICE_CACHE_FULL_LAYOUT_TTL_SECONDS=300
#GRAPH_SERVICE_CACHE_DELTA_TTL_SECONDS=60

# Graph Service Layout Configuration
#GRAPH_SERVICE_LAYOUT_2D_RADIUS=100.0
#GRAPH_SERVICE_LAYOUT_3D_RADIUS=120.0
#GRAPH_SERVICE_LAYOUT_3D_Z_STEP=5.0
#GRAPH_SERVICE_LAYOUT_DEFAULT_NODE_SIZE=1.0

# Graph Service Streaming Configuration
#GRAPH_SERVICE_STREAM_CHUNK_SIZE=100

# Graph Service Event Processing
#GRAPH_SERVICE_EVENT_TRACKING_TTL_HOURS=24
#GRAPH_SERVICE_UNPROCESSED_EVENT_CHECK_INTERVAL_MINUTES=5

# =============================================================================
# NLP Service Configuration
# =============================================================================
# REQUIRED outside the isolated test stack: shared secret expected on X-Internal-Auth.
NLP_INTERNAL_TOKEN=
NLP_MODEL_NAME=paraphrase-multilingual-MiniLM-L12-v2
#NLP_MAX_TEXT_LENGTH=20000

# =============================================================================
# Frontend Configuration
# =============================================================================
# Frontend Test Configuration
#FRONTEND_TEST_DEBOUNCE_TIMEOUT_MS=300
#FRONTEND_TEST_MAX_RETRY_COUNT=3
#FRONTEND_TEST_MOCK_GOTO_DELAY_MS=0

# Frontend Graph Configuration
#FRONTEND_GRAPH_2D_MAX_NODES=500
#FRONTEND_GRAPH_2D_SHADOWS_THRESHOLD=100
#FRONTEND_GRAPH_3D_MAX_NODES=500

# Frontend API Configuration
#FRONTEND_API_DEFAULT_LIMIT=100
#FRONTEND_API_LINK_LIMIT=0

# Frontend Achievements Configuration
#FRONTEND_ACHIEVEMENTS_POLL_INTERVAL_MS=7000

# =============================================================================
# Cloud Backup Configuration (Optional)
# Configure cloud backups (Yandex.Disk)
# =============================================================================
#BACKUP_CLOUD_ENABLED=false
#BACKUP_CLOUD_PROVIDER=yandex  # Options: yandex
#BACKUP_LOCAL_PATH=/backups
#BACKUP_SCHEDULE=0 23 * * 0
#BACKUP_RETENTION_DAYS=14
#BACKUP_DRAFT_TTL_HOURS=168

# Yandex.Disk configuration (OAuth token)
# CRITICAL: Set this in production to enable cloud backups
# SECURITY: Do NOT store the actual token in this file!
# Set BACKUP_YANDEX_TOKEN as an environment variable instead:
#
# Windows PowerShell:
#   $env:BACKUP_YANDEX_TOKEN = "your_oauth_token"
#   docker-compose -f docker-compose.personal.yml up -d backup_scheduler
#
# Linux/Mac:
#   export BACKUP_YANDEX_TOKEN="your_oauth_token"
#   docker-compose -f docker-compose.personal.yml up -d backup_scheduler
#
#BACKUP_YANDEX_TOKEN=your_oauth_token  # <-- NOT RECOMMENDED
#BACKUP_YANDEX_FOLDER=/KnowledgeGraphBackups
#BACKUP_YANDEX_MAX_BACKUPS=10

# =============================================================================
# CI/CD Configuration
# =============================================================================
#CI_INTEGRATION_TEST_MIGRATE_ALL=true
#CI_INTEGRATION_TEST_TRUNCATE_LIST=notes,links,embeddings,recommendations


```

</details>

---

## Full deployment checklist

Print/copy and check off:

### 1. Environment

- [ ] Docker Desktop + WSL2 installed and running.
- [ ] Repository cloned: `git clone ... && cd knowledge-graph && git checkout ai-agents`.
- [ ] `.env` created from `.env.example`.
- [ ] `JWT_SECRET` filled (32+ chars).
- [ ] `NLP_INTERNAL_TOKEN` filled with one random value shared by NLP, backend, worker, and CLI.
- [ ] PostgreSQL passwords (`POSTGRES_PASSWORD`, `PERSONAL_POSTGRES_PASSWORD`) filled.
- [ ] `MONGO_URL` and `MONGO_DATABASE` filled (if external Mongo).
- [ ] `REDIS_URL` / `PERSONAL_REDIS_URL` filled (if external Redis).
- [ ] `CORS_ALLOWED_ORIGINS` includes `http://127.0.0.1:18084` and `http://localhost:18084`.

### 2. NLP model

- [ ] `huggingface_cache` folder is present.
- [ ] Model `paraphrase-multilingual-MiniLM-L12-v2` downloaded (folder `models--sentence-transformers--...` inside).

### 3. Start

- [ ] `docker compose -f docker-compose.personal.yml up -d --build`.
- [ ] All containers `Up (healthy)`:
  - `kg-postgres-personal`
  - `kg-redis-personal`
  - `kg-mongo-personal`
  - `kg-nlp-personal`
  - `kg-graph-service-personal`
  - `kg-backend-personal`
  - `kg-worker-personal`
  - `kg-frontend-personal`
  - `kg-nginx-personal`
- [ ] `curl http://127.0.0.1:18085/health` → OK.
- [ ] `curl http://127.0.0.1:9092/health` → OK.
- [ ] `curl http://127.0.0.1:5001/health` → OK.
- [ ] `curl http://127.0.0.1:18084` → HTML.

### 4. First user

- [ ] Opened `http://127.0.0.1:18084`.
- [ ] Registration succeeded, user appears in `users` table.
- [ ] Created the first note.
- [ ] After 5–30 seconds, recommendations appeared in the note.

### 5. Backup (optional)

- [ ] `BACKUP_ENABLED=true`.
- [ ] The synced backup folder exists (`~/Desktop/my items` by default, see `KG_BACKUP_DIR`).
- [ ] Manual test backup: `.\scripts\devops\backup-personal.ps1`.

---

## Troubleshooting by service

### `vitest is not recognized` / frontend does not build locally

The frontend is built inside Docker. A local `npm install` is not required. For tests inside the container:

```powershell
docker exec -it kg-frontend-personal sh
npm run build
```

### NLP does not start: `Model not found`

- Check `huggingface_cache/models--sentence-transformers--...`.
- See logs: `docker logs -f kg-nlp-personal`.
- If the folder is empty, download the model again as described in [NLP model](#nlp-model-and-huggingface_cache).
- If the logs say `NLP_INTERNAL_TOKEN must be set and non-empty`, fill the same random token for NLP, backend, worker, and CLI in `.env`; restarting alone intentionally cannot repair this fail-closed state.

### Frontend says `Could not load knowledge-graph.config.json`

- Make sure `knowledge-graph.config.json` is in the repository root.
- Rebuild the image: `docker compose -f docker-compose.personal.yml up -d --build frontend-personal`.

### Note detail does not show links

Graph service caches layouts in Redis. If you see nothing after an update:

```powershell
docker exec -i kg-redis-personal redis-cli --scan --pattern "graph-service:*" | ForEach-Object { docker exec -i kg-redis-personal redis-cli del $_ }
```

### E2E fails with `ERR_CONNECTION_REFUSED http://localhost:5173`

Playwright takes `baseURL` from `FRONTEND_URL`. On Windows `localhost` resolves to `::1`, so use `127.0.0.1`:

```powershell
$env:FRONTEND_URL = "http://127.0.0.1:3002"
```

### E2E picks an old `auth` from the wrong path

Run from `frontend/`. Relative paths `tests/setup/.auth/` resolve from the process working directory.

### Backend does not start: `migrations failed`

- Check `DATABASE_URL` / `PERSONAL_DATABASE_URL`.
- Make sure Postgres responds:

```powershell
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT 1;"
```

- If the schema is very old, you may drop the dev database, but **NEVER** Personal data.

### Graph service crashes on start

- Check `POSTGRES_URL` and `REDIS_URL` inside the container:

```powershell
docker logs -f kg-graph-service-personal
```

- Common error: `JWT_SECRET` is empty → `unauthorized` on all private endpoints.

### Worker is idle

- Check logs: `docker logs -f kg-worker-personal`.
- Make sure Redis sees the queue:

```powershell
docker exec -i kg-redis-personal redis-cli llen asynq:{default}
```

If the queue grows but the worker does not pick tasks, check `ASYNQ_CONCURRENCY` and `REDIS_URL`.

### PostgreSQL: `password authentication failed`

- Are `.env` and `docker-compose.personal.yml` using different passwords? They must match.
- If you changed the password in `.env` but the `pgdata_personal` volume was created with the old one, change the password via psql or delete the volume (with a backup) and recreate.

### MongoDB: `connection refused`

- Make sure `MONGO_URL` points to the right host. Inside Docker — `mongodb://kg-mongo-personal:27017`, outside — `mongodb://127.0.0.1:27018`.
- Check Mongo is up: `docker ps | grep mongo`.

### Backup: `BACKUP_YANDEX_TOKEN not set`

- Either set the token in the environment or disable cloud:

```env
BACKUP_CLOUD_ENABLED=false
```

- Check the backup folder is accessible to the container (host side: `~/Desktop/my items`):

```powershell
docker exec -i kg-backup-scheduler ls -la /backups
```

### Everything starts, but the frontend is blank/white

- Frontend logs: `docker logs -f kg-frontend-personal`.
- Make sure `knowledge-graph.config.json` is mounted:

```powershell
docker exec -i kg-frontend-personal cat /app/knowledge-graph.config.json | head
```

- Rebuild frontend: `docker compose -f docker-compose.personal.yml up -d --build frontend-personal`.

---

## Working inside the Docker network

Docker Compose creates a dedicated bridge network. Services inside it talk to each other by name: `backend_personal`, `postgres_personal`, `redis_personal`, `mongo_personal`, `graph-service-personal`, `nlp-personal`.

### Find the network name

```powershell
docker network ls
docker network inspect knowledge-graph_default
```

> The network is usually `knowledge-graph_default` (for Personal it may be `knowledge-graph_personal_default` if the project name is set via `docker compose --project-name`).

### Enter a running container

```powershell
# PostgreSQL shell
docker exec -it kg-postgres-personal bash

# Redis shell
docker exec -it kg-redis-personal sh

# Backend shell
docker exec -it kg-backend-personal sh

# Frontend shell
docker exec -it kg-frontend-personal sh
```

### Run a PostgreSQL query

```powershell
docker compose -f docker-compose.personal.yml exec -T postgres_personal psql -U personal -d knowledge_personal -c "SELECT id, email, role_id FROM users;"
```

Or with `docker exec`:

```powershell
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT * FROM notes LIMIT 5;"
```

### Redis

```powershell
docker compose -f docker-compose.personal.yml exec -T redis_personal redis-cli ping
docker compose -f docker-compose.personal.yml exec -T redis_personal redis-cli --scan --pattern "graph-service:*"
```

### MongoDB

```powershell
docker compose -f docker-compose.personal.yml exec -T mongo_personal mongosh knowledge_graph --eval "db.users.countDocuments()"
```

If `mongosh` is not available in the container, open a shell:

```powershell
docker exec -it kg-mongo-personal mongosh
use knowledge_graph
db.users.find().limit(5)
```

### Run a query from the host through the published port

If the clients are installed on the host, you can connect through forwarded ports:

```powershell
psql -h 127.0.0.1 -p 5433 -U personal -d knowledge_personal -c "SELECT 1;"
redis-cli -h 127.0.0.1 -p 16380 ping
mongosh "mongodb://127.0.0.1:27018/knowledge_graph"
```

> PostgreSQL will prompt for a password. For automation: `set PGPASSWORD=change_me_personal` (Windows) or `export PGPASSWORD=...`.

### Start a temporary container inside the network

```powershell
docker run --rm --network knowledge-graph_default -it nicolaka/netshoot
```

Inside it:

```bash
ping backend_personal
dig postgres_personal
curl http://backend_personal:8080/health
curl http://graph-service-personal:9091/health
```

### Start a debug container with clients

```powershell
docker run --rm --network knowledge-graph_default -it alpine sh
# inside:
apk add --no-cache postgresql-client redis mongodb-tools
psql -h postgres_personal -U personal -d knowledge_personal -c "SELECT 1;"
redis-cli -h redis_personal ping
mongosh mongodb://mongo_personal:27017/knowledge_graph --eval "db.users.countDocuments()"
```

### Copy files into or out of a container

```powershell
# host → container
docker cp ./my-script.sql kg-postgres-personal:/tmp/

# run the script inside the container
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -f /tmp/my-script.sql

# container → host
docker cp kg-postgres-personal:/tmp/result.csv .\result.csv
```

### Reach backend / graph service from inside the network

```bash
docker run --rm --network knowledge-graph_default curlimages/curl http://backend_personal:8080/health
docker run --rm --network knowledge-graph_default curlimages/curl http://graph-service-personal:9091/health
```

---

## Updating code

```powershell
git pull origin ai-agents

# Rebuild and restart Personal
docker compose -f docker-compose.personal.yml down
docker compose -f docker-compose.personal.yml up -d --build
```

Data in the named volumes is preserved.

---

## Moving Personal data to another machine

### SQL backup (recommended)

```powershell
.\scripts\devops\backup-personal.ps1 -Mode daily
```

A file `backup-personal-daily-<timestamp>.sql.gz` is created in the synced folder (`~/Desktop/my items` by default). Copy it to the new machine and restore:

```powershell
docker cp backup-personal-daily-....sql.gz kg-postgres-personal:/tmp/
docker exec -i kg-postgres-personal gunzip -c /tmp/backup-personal-daily-....sql.gz | psql -U personal -d knowledge_personal
```

### Docker volume dump

```powershell
# Stop the stack
docker compose -f docker-compose.personal.yml down

# Backup the volumes
docker run --rm -v pgdata_personal:/data -v "${PWD}:/backup" alpine tar cvf /backup/pgdata_personal.tar /data
docker run --rm -v redisdata_personal:/data -v "${PWD}:/backup" alpine tar cvf /backup/redisdata_personal.tar /data
docker run --rm -v mongodbdata_personal:/data -v "${PWD}:/backup" alpine tar cvf /backup/mongodbdata_personal.tar /data
```

On the new machine, restore:

```powershell
docker run --rm -v pgdata_personal:/data -v "${PWD}:/backup" alpine sh -c "cd / && tar xvf /backup/pgdata_personal.tar"
# same for redis and mongo
```

---

## Updating between releases

### Safe update process

1. Pin the current version:

```powershell
git log --oneline -1
```

2. Back up Personal **before** the update:

```powershell
.\scripts\devops\backup-personal.ps1 -Mode pre-upgrade
```

3. Pull the new code:

```powershell
git pull origin ai-agents
```

4. Rebuild and restart the stack:

```powershell
docker compose -f docker-compose.personal.yml down
docker compose -f docker-compose.personal.yml up -d --build
```

5. Verify that migrations ran:

```powershell
docker logs -f kg-backend-personal
```

Look for `Migrations applied successfully`. If you see `ERROR: Failed to run migrations`, follow the section below.

6. Run health checks:

```powershell
curl http://127.0.0.1:18085/health
curl http://127.0.0.1:18082/health
```

7. Do a smoke test: log in, open a note, open the graph.

### Database migrations

The backend automatically runs migrations from `backend/migrations` on startup. If a migration fails, the backend exits with `log.Fatalf`, but with `MIGRATIONS_FAIL_ON_ERROR=false` it may continue. The default in `.env` is `MIGRATIONS_FAIL_ON_ERROR=false` — **do not rely on this in production**.

To check migration status manually:

```powershell
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT id, version, applied_at FROM schema_migrations ORDER BY version;"
```

> If the table has a different name, look in `backend/migrations/*.sql`. It is usually `schema_migrations` created by `golang-migrate`.

### If a migration fails

1. Read the backend log:

```powershell
docker logs kg-backend-personal | Select-String -Pattern "migration|migrations|ERROR"
```

2. For the **dev** stack you can drop and recreate the database:

```powershell
docker compose down -v
docker compose up -d --build
```

> **Never** do this for Personal — that is your data.

3. For **Personal**, restore from the backup:

```powershell
docker cp "$env:USERPROFILE/Desktop/my items/backup-personal-pre-upgrade-....sql.gz" kg-postgres-personal:/tmp/
docker exec -i kg-postgres-personal gunzip -c /tmp/backup-personal-pre-upgrade-....sql.gz | psql -U personal -d knowledge_personal
```

4. To roll back one migration, use `golang-migrate` (not part of the stack, but available on Docker Hub):

```powershell
docker run --rm --network knowledge-graph_default -v ${PWD}/backend/migrations:/migrations migrate/migrate -path /migrations -database "postgresql://personal:password@postgres_personal:5432/knowledge_personal?sslmode=disable" down 1
```

### Updating from release to release (main)

If you work with `main` instead of `ai-agents`, usually:

```powershell
git fetch origin
git checkout main
git pull origin main
docker compose -f docker-compose.personal.yml down
docker compose -f docker-compose.personal.yml up -d --build
```

But **always** back up first and check `CHANGELOG.md` / `docs/AI_HANDOFF.md` for breaking changes.

---

## Port conflicts

If `docker compose up` fails with `Bind for 0.0.0.0:18082 failed: port is already allocated`, the port is taken. First, find out by what.

### Windows

```powershell
# Find PID
netstat -ano | findstr 18082
# or
Get-Process -Id (Get-NetTCPConnection -LocalPort 18082).OwningProcess

# Make sure it is not your Personal stack
Get-Process -Id <PID>
```

### Linux / macOS

```bash
lsof -i :18082
ss -ltnp | grep 18082
```

### What may own the port

- A previously started Dev/Personal/Test stack.
- Another Docker container.
- A local service (IIS, SQL Server, PostgreSQL, Redis, Mongo).
- Antivirus / VPN / corporate proxy.

### Quick fix: change ports in `.env`

Find the port variables in `.env` and `docker-compose.personal.yml`:

```env
PERSONAL_API_PORT=18085
PERSONAL_VITE_API_URL=http://localhost:18085
```

and in `docker-compose.personal.yml`:

```yaml
nginx_personal:
  ports:
    - "127.0.0.1:18082:8080"  # API
    - "127.0.0.1:18084:8081"  # frontend
backend_personal:
  ports:
    - "127.0.0.1:18085:8080"  # backend direct
postgres_personal:
  ports:
    - "127.0.0.1:5433:5432"
redis_personal:
  ports:
    - "127.0.0.1:16380:6379"
mongo_personal:
  ports:
    - "127.0.0.1:27018:27017"
graph-service-personal:
  ports:
    - "127.0.0.1:9092:9091"
nlp-personal:
  ports:
    - "127.0.0.1:5001:5000"
```

For example, change `18082` → `28082`, `18084` → `28084`, `18085` → `28085`, `5433` → `15433`, `16380` → `26380`, `27018` → `37018`, `9092` → `19092`, `5001` → `15001`. Keep the `127.0.0.1:` prefix on direct service/data ports; removing it publishes the port on every host interface.

> Important: change ports in both `.env` and `docker-compose.personal.yml`, otherwise `VITE_API_URL` / `PERSONAL_VITE_API_URL` will point to the wrong place.

After changing:

```powershell
docker compose -f docker-compose.personal.yml down
docker compose -f docker-compose.personal.yml up -d --build
```

### Running multiple stacks at the same time

Dev, Personal, and Test can run simultaneously, but each needs its own port range. The project already separates them. If you changed ports manually, check the table at the top of this doc and make sure there are no duplicates.

### Check

```powershell
docker ps --format "table {{.Names}}\t{{.Ports}}"
```

---

## Backup, restore, and verification

### Recommended strategy

- **Daily** — automatic PostgreSQL SQL backup (`backup-scheduler`).
- **Before each update** — manual `pre-upgrade`.
- **Weekly** — full Docker volume dump to an external drive.
- **After restore** — smoke test.

### SQL backup

```powershell
.\scripts\devops\backup-personal.ps1 -Mode daily
```

The file appears in the synced folder as `~/Desktop/my items/backup-personal-daily-<timestamp>.sql.gz`.

The backup contains:

```sql
-- public schema + data
-- pg_dump -F p --no-owner
```

Check the size:

```powershell
Get-ChildItem "$env:USERPROFILE/Desktop/my items" | Sort-Object Length -Descending | Select-Object -First 5
```

### Restoring PostgreSQL from SQL backup

1. Stop the stack:

```powershell
docker compose -f docker-compose.personal.yml down
```

2. (Optional) recreate the volume if it is damaged:

```powershell
docker volume rm pgdata_personal
```

> Only do this if you are sure the backup is valid.

3. Start only PostgreSQL:

```powershell
docker compose -f docker-compose.personal.yml up -d postgres_personal
```

4. Copy and unpack the backup:

```powershell
docker cp "$env:USERPROFILE/Desktop/my items/backup-personal-daily-....sql.gz" kg-postgres-personal:/tmp/backup.sql.gz
docker exec -i kg-postgres-personal gunzip -c /tmp/backup.sql.gz | psql -U personal -d knowledge_personal
```

5. Verify:

```powershell
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT COUNT(*) FROM notes;"
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT COUNT(*) FROM users;"
```

6. Start the rest of the stack:

```powershell
docker compose -f docker-compose.personal.yml up -d
```

### Docker volume dump

Full image of Personal volumes:

```powershell
$timestamp = Get-Date -Format "yyyyMMdd_HHmmss"
docker run --rm -v pgdata_personal:/data -v "${PWD}:/backup" alpine tar czf /backup/pgdata_personal_$timestamp.tar.gz -C / data
docker run --rm -v redisdata_personal:/data -v "${PWD}:/backup" alpine tar czf /backup/redisdata_personal_$timestamp.tar.gz -C / data
docker run --rm -v mongodbdata_personal:/data -v "${PWD}:/backup" alpine tar czf /backup/mongodbdata_personal_$timestamp.tar.gz -C / data
```

### Restoring from a volume dump

```powershell
docker run --rm -v pgdata_personal:/data -v "${PWD}:/backup" alpine sh -c "cd / && tar xzf /backup/pgdata_personal_....tar.gz"
docker run --rm -v redisdata_personal:/data -v "${PWD}:/backup" alpine sh -c "cd / && tar xzf /backup/redisdata_personal_....tar.gz"
docker run --rm -v mongodbdata_personal:/data -v "${PWD}:/backup" alpine sh -c "cd / && tar xzf /backup/mongodbdata_personal_....tar.gz"
```

### Smoke test after restore

```powershell
# 1. All containers Up (healthy)
docker compose -f docker-compose.personal.yml ps

# 2. Health endpoints
foreach ($p in 18082,18084,18085,9092,5001) { curl "http://127.0.0.1:$p/health" }

# 3. Login + note count
curl -X POST http://127.0.0.1:18082/api/v1/auth/login -H "Content-Type: application/json" -d '{"email":"you@example.com","password":"..."}'
curl http://127.0.0.1:18082/api/v1/notes
```

### Backup storage

- Keep at least the last 3 SQL backups.
- Copy the backup folder (`~/Desktop/my items`) to an external drive / Yandex Disk.
- For Yandex:

```env
BACKUP_CLOUD_ENABLED=true
BACKUP_CLOUD_PROVIDER=yandex
BACKUP_YANDEX_TOKEN=   # via env, not .env
```

---

## WSL2 and Docker Desktop: Windows pitfalls

### Why `localhost` fails but `127.0.0.1` works

Windows prefers IPv6 (`::1`) for `localhost`. Node, Playwright, Go, and some Docker proxies may not listen on `::1`, or they resolve `localhost` to `::1` while the server is on `127.0.0.1`. Always use `127.0.0.1`.

- Playwright: `$env:FRONTEND_URL = "http://127.0.0.1:3002"`
- Frontend Vite: `VITE_API_URL` and `PERSONAL_VITE_API_URL` should point to `127.0.0.1`.
- Backend health: `curl http://127.0.0.1:18085/health`.

### WSL2 disk grows

Docker Desktop with WSL2 stores data in `ext4.vhdx`. Over time it grows.

Check size:

```powershell
Get-ChildItem "$env:LOCALAPPDATA\Docker\wsl" -Recurse | Select-Object Name, @{N="SizeGB";E={[math]::Round($_.Length/1GB,2)}}
```

Clean up:

```powershell
wsl --shutdown
docker system prune -a
# Inside WSL:
wsl -d docker-desktop-data -e sh -c "fstrim -av"
```

> `docker system prune -a` removes unused images and volumes. Make sure Personal is **stopped** or its volumes may be affected.

### Docker Desktop does not restart WSL

After `wsl --shutdown` or a Docker Desktop update:

```powershell
wsl --list --verbose
wsl --terminate docker-desktop
wsl --terminate docker-desktop-data
```

### Docker Desktop uses Hyper-V or WSL2

In Docker Desktop settings:

- Settings → General → Use the WSL2 based engine (recommended).
- Settings → Resources → WSL integration → enable for your distribution.

### Antivirus and firewall

- Windows Defender Controlled Folder Access may block Docker bind-mounts (`${KG_BACKUP_DIR}`/`~/Desktop/my items`, `./huggingface_cache`).
- McAfee / Symantec / Kaspersky may scan the VHD and crash.
- Add `D:\knowledge-graph` to exclusions.

### Windows ↔ WSL paths

Bind-mounts in `docker-compose.personal.yml` point to `./huggingface_cache` and `${KG_BACKUP_DIR}` (default `~/Desktop/my items`). Docker Desktop on WSL2 normalizes paths, but on Hyper-V this may break.

### `wsl --shutdown` is safe

```powershell
wsl --shutdown
```

This is a safe command — it stops WSL but does not delete data. After `docker compose up` everything will come back.

---

## Log journal: common messages and what they mean

### How to read logs

```powershell
# see the last 100 lines
docker logs --tail 100 kg-backend-personal

# follow in real time
docker logs -f kg-backend-personal

# all services at once
docker compose -f docker-compose.personal.yml logs -f

# logs with timestamps
docker logs -t --tail 50 kg-graph-service-personal
```

### Backend

| Message | Meaning | What to do |
|---|---|---|
| `Migrations applied successfully` | All good. | — |
| `ERROR: Failed to run migrations` | A migration failed. | Check `version`, `error`, fix or roll back. |
| `server error` / `500` | Handler error. | Check the stack trace. |
| `JWT token is missing` | Request without token. | Check `Authorization` in `.env`/curl. |
| `connect: connection refused` | Backend cannot reach Postgres/Redis/Mongo. | Check `DATABASE_URL`, `REDIS_URL`, `MONGO_URL`. |
| `failed to connect to `host=postgres_personal`:` | Postgres is not reachable. | Check `docker ps`. |

### Graph service

| Message | Meaning | What to do |
|---|---|---|
| `Graph service started` | All good. | — |
| `JWT verification failed` | `JWT_SECRET` does not match the backend. | Sync `JWT_SECRET`. |
| `connection refused redis` | Cannot see Redis. | Check `REDIS_URL`. |

### Worker

| Message | Meaning | What to do |
|---|---|---|
| `worker started` | All good. | — |
| `asynq: ready` | Connected to queue. | — |
| `error processing task` | A task failed. | Check payload, NLP, DB. |

### NLP

| Message | Meaning | What to do |
|---|---|---|
| `Model loaded` | All good. | — |
| `Model not found` | No cache. | Download the model. |
| `CUDA out of memory` | Not enough VRAM. | Reduce batch, do not use GPU. |
| `NLP_INTERNAL_TOKEN must be set and non-empty` | Required internal auth secret is missing or blank. | Set one random `NLP_INTERNAL_TOKEN` for NLP/backend/worker/CLI in `.env`. |

### PostgreSQL

| Message | Meaning | What to do |
|---|---|---|
| `database system is ready to accept connections` | All good. | — |
| `password authentication failed` | Wrong password. | Check `.env` and `docker-compose.personal.yml`. |
| `could not create lock file` | No write permissions. | Check volume permissions. |

### Redis

| Message | Meaning | What to do |
|---|---|---|
| `Ready to accept connections` | All good. | — |
| `MISCONF Redis is configured to save RDB snapshots` | Redis cannot save dump. | Check permissions on `/data`. |

### MongoDB

| Message | Meaning | What to do |
|---|---|---|
| `Waiting for connections` | All good. | — |
| `Unrecognized option: --auth` | Possible typo in compose. | Check `docker-compose.personal.yml`. |

---

## Hardening and security

### Secrets

- `JWT_SECRET` — at least 32 random characters. Do not use `change_me_*`.
- `POSTGRES_PASSWORD` / `PERSONAL_POSTGRES_PASSWORD` — strong, not committed.
- `GRAPH_SERVICE_INTERNAL_TOKEN` — enable if backend and graph-service are on the same network.
- `NLP_INTERNAL_TOKEN` — random shared secret for NLP and its backend/worker/CLI clients; required outside the isolated test stack and never committed.
- `BACKUP_YANDEX_TOKEN` — pass via env, not `.env`.
- `SMTP_PASSWORD` — use App Password, not the main password.

```powershell
# generate JWT_SECRET
[Convert]::ToBase64String((1..32 | ForEach-Object { Get-Random -Maximum 256 } | ForEach-Object { [byte]$_ }))
```

### SKIP_AUTH

`SKIP_AUTH=true` **only** for local testing. For Personal and production:

```env
SKIP_AUTH=false
```

### CORS

In production, specify exact origins:

```env
CORS_ALLOWED_ORIGINS=https://example.com,https://app.example.com
```

Do not leave `http://localhost:*` in production.

### HTTPS

- Local can use HTTP.
- In production always HTTPS + HSTS + CSP.
- See `Production: HTTPS and SSL` section.

### Network access

- Do not expose Postgres/Redis/Mongo/NLP ports externally.
- In `docker-compose.personal.yml` use `127.0.0.1:5433:5432`, not `5433:5432`; the same loopback rule applies to MongoDB and NLP.
- nginx is the only public entry point.

### Docker

- Update base images (`FROM ...`) regularly.
- Run containers as non-root where possible:

```yaml
services:
  nlp:
    user: "1000:1000"
```

- Limit resources:

```yaml
services:
  backend:
    deploy:
      resources:
        limits:
          cpus: '2'
          memory: 2G
```

### Backups and integrity

- Backups to a different disk.
- Periodically test restore on a test stack.
- Encrypt sensitive backup tokens.

---

## Performance tuning

### Docker Desktop

Open Settings → Resources and set limits:

- **CPU**: 4+ cores.
- **Memory**: 8 GB minimum, 16 GB recommended.
- **Swap**: 2 GB.
- **Disk image location**: SSD.

### Compose limits

```yaml
services:
  backend:
    deploy:
      resources:
        limits:
          cpus: '2'
          memory: 2G
        reservations:
          cpus: '0.5'
          memory: 512M
  nlp:
    deploy:
      resources:
        limits:
          cpus: '2'
          memory: 4G
```

> The NLP model uses 1–2 GB RAM. Leave headroom for Postgres and Redis.

### PostgreSQL

Add in `docker-compose.personal.yml` or an external `postgresql.conf`:

```env
POSTGRES_INITDB_ARGS="--encoding=UTF-8"
POSTGRES_EXTRA_ARGS="-c shared_buffers=512MB -c work_mem=64MB -c maintenance_work_mem=256MB -c max_connections=50"
```

or mount `postgresql.conf`:

```yaml
services:
  postgres_personal:
    volumes:
      - ./postgres/postgresql.conf:/etc/postgresql/postgresql.conf
    command: postgres -c config_file=/etc/postgresql/postgresql.conf
```

Check usage:

```sql
SELECT * FROM pg_stat_activity;
SELECT pg_size_pretty(pg_database_size('knowledge_personal'));
```

### Redis

Add persistence:

```yaml
services:
  redis_personal:
    command: redis-server --appendonly yes --maxmemory 512mb --maxmemory-policy allkeys-lru
```

### NLP

- First start is slow — cache `huggingface_cache`.
- For CPU inference disable GPU:

```env
NLP_USE_GPU=false
```

- If embedding takes too long, reduce `RECOMMENDATION_TOP_N` in `knowledge-graph.config.json`.

### Frontend

- In production use `npm run build` (already inside Docker).
- `knowledge-graph.config.json` controls graph limits:
  - `frontend.graph.2d.max_nodes` — reduce if FPS drops.
  - `frontend.graph.2d.fog` — adaptive fog helps on weaker hardware.

### Load monitoring

```powershell
docker stats
# or
docker exec -i kg-postgres-personal psql -U personal -d knowledge_personal -c "SELECT COUNT(*) FROM notes;"
```

### Signs of resource shortage

- `OOMKilled` in `docker ps` — increase the RAM limit.
- `context deadline exceeded` — backend cannot keep up, check CPU/DB.
- `Graph not responding` — graph-service lacks RAM or Redis is stuck.

---

## Do not touch

- **Do not delete** Personal named volumes `pgdata_personal`, `redisdata_personal`, `mongodbdata_personal` without a backup.
- **Do not commit** `.env` and `huggingface_cache`.
- **Do not run** E2E/BDD against the Personal stack: use the isolated test stack for that.
- **Do not edit** `docker-compose.personal.yml` unless you are sure about ports and volumes — first read [`docs/operations/DOCKER.md`](docs/operations/DOCKER.md).

---

## Related documents

- [`docs/operations/DEPLOYMENT_EN.md`](docs/operations/DEPLOYMENT_EN.md) — production and Kubernetes.
- [`docs/operations/TESTING.md`](docs/operations/TESTING.md) — test stack, regression, Playwright.
- [`docs/operations/BACKUP.md`](docs/operations/BACKUP.md) — Personal backups.
- [`docs/operations/CONFIGURATION_EN.md`](docs/operations/CONFIGURATION_EN.md) — environment variables and runtime config.
- [`docs/operations/DOCKER.md`](docs/operations/DOCKER.md) — port and volume map.
- [`docs/architecture/GRAPH_SERVICE_AUTH.md`](docs/architecture/GRAPH_SERVICE_AUTH.md) — graph service authentication.
