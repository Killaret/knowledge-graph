# Testing Guide

This document describes the testing infrastructure and procedures for Knowledge Graph.
For a compact command reference see [`TESTING_COMMANDS.md`](TESTING_COMMANDS.md); project-wide
command list lives in [`COMMANDS.md`](../../COMMANDS.md).

## Overview

Knowledge Graph uses three Docker stacks:
- **Dev stack** (docker-compose.yml) - Development environment (frontend dev server 5173, backend 9000, nginx API 18080/frontend 18081)
- **Personal stack** (docker-compose.personal.yml) - Personal environment (frontend 3001, backend direct 18085, nginx API 18082/frontend 18084)
- **Test stack** (docker-compose.test.yml) - Isolated testing environment (frontend 3002, backend 18083, postgres 127.0.0.1:15434, redis 127.0.0.1:16381, mongo 127.0.0.1:27019, nlp 127.0.0.1:15002, graph-service 127.0.0.1:29091)

## Test Stack

The test stack is fully isolated from dev and personal stacks:
- Separate PostgreSQL database (knowledge_test)
- Separate Redis instance
- Separate MongoDB instance
- Separate NLP service
- Separate backend and frontend containers
- Separate volumes (test_postgres_data, test_mongodb_data)

### Services

| Service | Container Name | Port | Purpose |
|---------|---------------|------|---------|
| postgres-test | kg-test-postgres | 127.0.0.1:15434 | Test database |
| redis-test | kg-test-redis | 127.0.0.1:16381 | Test cache/queue |
| mongo-test | kg-test-mongo | 127.0.0.1:27019 | Test drafts |
| nlp-test | kg-test-nlp | 127.0.0.1:15002 | Test NLP service |
| backend-test | kg-test-backend | 18083 | Test backend API |
| graph-service-test | kg-test-graph-service | 29090/29091 | Test graph analytics service |
| nginx-test | kg-test-nginx | 18086 | Test public API/graph-service perimeter |
| frontend-test | kg-test-frontend | 3002 (override with `FRONTEND_PORT`) | Test frontend |
| import-fixture | kg-test-import-fixture | container-only | Deterministic HTTP pages for live import tests |

### Configuration

- **SKIP_AUTH: true** - Authentication bypassed for skip-auth testing (default)
- **SKIP_AUTH: false** - Required for `@auth-real` Playwright/BDD tests
- **REDIS_FLUSH_ON_STARTUP: true** - Redis cleared on startup
- **Database: knowledge_test** - Separate test database
- **TEST_NLP_INTERNAL_TOKEN: test-nlp-internal-token** - deterministic non-secret token source for the isolated contour; compose renders it as `NLP_INTERNAL_TOKEN` inside test NLP/backend/worker, and verification scripts use the same value

### The `@live-stack` tag

Tests that cannot pass without the full isolated contour (graph-service, NLP worker
pipeline) are tagged `@live-stack` in their title (Playwright) or as a cucumber tag.
The tag excludes nothing locally or on the test stack — the full suite always runs
them. The only consumer of the tag is the temporarily narrowed GitHub Actions
`full-tests` job (decision 134): it does not start graph-service/NLP, so it runs
Playwright with `--grep-invert "@live-stack"` and cucumber with
`CUCUMBER_EXCLUDE_LIVE_STACK=true` (see `cucumber.mjs`). When writing a test that
reads graph-service endpoints directly, depends on gamma auto-links, or exercises
the NLP pipeline end-to-end, tag it `@live-stack` so the narrowed CI contract stays
honest. The narrowing lifts when CLOUD-CI-1 cloud live-stack CI lands.

### Test Stack URLs

- **Frontend:** `http://127.0.0.1:<FRONTEND_PORT>` (default 3002; browser API calls are proxied through `/api` and `/graph-service/api`)
- **Backend API:** http://127.0.0.1:18083 (direct access for health/setup)
- **Graph Service (HTTP):** http://127.0.0.1:29091
- **nginx public perimeter:** http://127.0.0.1:18086
- **NLP direct diagnostics:** http://127.0.0.1:15002 (compute endpoints require `X-Internal-Auth: test-nlp-internal-token`)

`import-fixture` is intentionally reachable only inside Docker as `http://import-fixture`.
The live AUTHWALL-2 import test uses it to exercise the production fetch/extraction path
without depending on the public internet. The fixture sits on a public-looking
Docker-only `/24` (`11.0.0.0/24`, fixture `11.0.0.10`) because the production SSRF guard
correctly refuses RFC1918/container-private addresses; that subnet is confined to the
isolated bridge network and must not be reused for real services.

### Health Checks

- **Backend:** `curl http://127.0.0.1:18083/health`
- **Graph Service:** `curl http://127.0.0.1:29091/health`
- **nginx public perimeter:** `curl http://127.0.0.1:18086/health`
- **NLP:** `curl http://127.0.0.1:15002/health` (open health endpoint)

Protected NLP checks must prove both directions: no token returns `401`, while the test token returns `200`:

```bash
curl -s -o /dev/null -w '%{http_code}\n' \
  -H 'Content-Type: application/json' \
  -d '{"text":"health diagnostic"}' \
  http://127.0.0.1:15002/embed
# expected: 401

curl -s -o /dev/null -w '%{http_code}\n' \
  -H 'Content-Type: application/json' \
  -H 'X-Internal-Auth: test-nlp-internal-token' \
  -d '{"text":"health diagnostic"}' \
  http://127.0.0.1:15002/embed
# expected: 200
```

When verifying network exposure, do not use `host.docker.internal` as the “external” probe on Docker Desktop: it can reach loopback-published ports and therefore proves nothing. Probe a real non-loopback IPv4 address of the host (for example the LAN address from `ipconfig`); `127.0.0.1` must connect and the non-loopback address must not.

## Isolated Testing Model

**⚠️ IMPORTANT:** Knowledge Graph uses an isolated testing model to ensure accurate test results and prevent resource conflicts.

### Overview

The isolated testing model ensures that:
- **Only the test stack runs during testing** - dev and personal stacks are stopped
- **No resource conflicts** - Eliminates Docker API instability from running multiple stacks
- **Accurate test results** - Tests run on clean, isolated environment
- **State verification** - Automatic comparison of dev stack state before/after testing
- **Resource efficiency** - Optimizes resource usage during testing

### Testing Process

1. **Pre-test snapshot** - Capture dev stack state (containers, health, API)
2. **Stop dev/personal stacks** - Free up resources for testing
3. **Run tests on isolated test stack** - Clean environment, no conflicts
4. **Stop test stack** - Complete cleanup with volume removal
5. **Restore dev/personal stacks** - Bring back development environments
6. **Post-test comparison** - Verify dev stack state unchanged
7. **Dev/Personal identity check** - Verify stacks are identical

### Benefits

- **Docker stability** - Prevents Docker API instability from running multiple stacks
- **Resource efficiency** - Only test stack uses resources during testing
- **Accurate results** - Tests run on clean, isolated environment
- **State verification** - Automatic comparison of dev stack state before/after testing
- **No conflicts** - Eliminates port and resource conflicts between stacks
- **Identity verification** - Automatic comparison of dev and personal stacks

### When to Use Isolated Testing

- **Full regression testing** - Before production deployment
- **E2E and BDD testing** - Always use isolated test stack
- **Integration testing** - When testing with real databases
- **Performance testing** - When measuring system performance

### When to Use Concurrent Stacks

- **Manual testing** - When testing features across dev/personal stacks
- **Feature development** - When working on features in dev stack
- **Personal use** - When using personal stack for daily work

## Automated Testing Scripts

### check-stacks-health
Checks the health of specified stack(s).

**Windows:**
```powershell
.\scripts\ci\check-stacks-health.ps1 -Stack <dev|personal|test|all>
```

**Linux/Mac:**
```bash
./scripts/ci/check-stacks-health.sh --stack <dev|personal|test|all>
```

**Parameters:**
- `-Stack` / `--stack`: Specify which stack to check (default: all)
  - `dev` - Check only dev stack
  - `personal` - Check only personal stack
  - `test` - Check only test stack
  - `all` - Check all stacks (default)

**Checks (for each stack):**
- Containers running
- Health endpoint
- API endpoint

### start-test
Starts the isolated test stack.

**Windows:**
```powershell
.\scripts\testing\start-test.ps1

The stack no longer needs a secret supplied by hand. `JWT_SECRET` is resolved in this
order: an existing process variable wins, then `.env.test` if you created one, then a
built-in default for the test contour. Copy `.env.test.example` if you want your own;
the real `.env.test` is git-ignored. Before this (ENV-1) the backend and worker
crash-looped with `FATAL: JWT_SECRET must be set` on any machine without the variable,
while compose only warned about defaulting to a blank string.

`TEST_NLP_INTERNAL_TOKEN` follows the same test-only model: an explicit process or `.env.test`
value wins, otherwise `docker-compose.test.yml` uses the deterministic non-secret
`test-nlp-internal-token`. The variable is intentionally distinct from the dev/personal
`NLP_INTERNAL_TOKEN` in the root `.env`: test compose never inherits that real secret.
The value authenticates backend/worker/verification scripts to test NLP compute endpoints
and is not valid outside the disposable test contour. If an old `.env.test` still has
`NLP_INTERNAL_TOKEN`, rename that key to `TEST_NLP_INTERNAL_TOKEN`; the old key is
intentionally ignored so the test contour cannot inherit the dev/personal secret.

`SKIP_AUTH` defaults to `true` on the test stack, which bypasses JWT validation on both
the backend and graph-service. That is convenient for UI work and **wrong for testing
anything about authentication**: under it every request is the seed user and no caller
is anonymous. Set `SKIP_AUTH=false` on *both* services when checking anonymous access
or view modes — restarting only the backend leaves graph-service still bypassing.
```

**Linux/Mac:**
```bash
./scripts/testing/start-test.sh
```

**Actions:**
- Checks every existing `kg-test-*` container's `com.docker.compose.project.working_dir` label before destructive cleanup.
- Refuses to touch containers owned by another worktree and prints their owner and start time.
- Stops and removes the current worktree's previous test stack (with volumes).
- Builds and starts test stack.
- Waits for all containers to be healthy.
- Displays test stack URLs.

On Windows only, `start-test.ps1 -Force` explicitly takes over a foreign/stale stack. Use it only after an explicit confirmation from the stack owner — the owning agent or the human, for example in a board reply — never on a guess that the stack looks idle (on 2026-09-27 a review stack was taken over mid-review this way); the shell script deliberately has no force option. Worktree map and session start: [`../agents/WORKTREES.md`](../agents/WORKTREES.md).

#### Rebuilding after frontend changes

If a test stack is already running and only frontend source changed, rebuild and restart without destroying data:

```powershell
docker compose -f docker-compose.test.yml up -d --build --wait
```

This rebuilds the `kg-test-frontend` image with the current `frontend/` source and re-runs health checks.

### stop-test
Stops and destroys the test stack.

**Windows:**
```powershell
.\scripts\testing\stop-test.ps1
```

**Linux/Mac:**
```bash
./scripts/testing/stop-test.sh
```

**Actions:**
- Stops test stack
- Removes volumes (complete cleanup)

### seed-test-data
Seeds the test database with test data.

**Windows:**
```powershell
.\scripts\testing\seed-test-data.ps1
```

**Linux/Mac:**
```bash
./scripts/testing/seed-test-data.sh
```

**Creates:**
- Test user (login: testuser, password: TestPassword123!)
- 5 test notes (star, planet, comet, galaxy, asteroid)
- 2 test links between notes

### Backend CLI commands against the test stack

The recompute/backfill commands ship only in the `cli` image, not in `server`/`worker`. Run them from the host with `go run` and the test stack's host ports (PostgreSQL 15434, Redis 16381, MongoDB 27019):

```powershell
$env:DATABASE_URL = "postgresql://kb_user:kb_password@127.0.0.1:15434/knowledge_test?sslmode=disable"
$env:REDIS_URL     = "127.0.0.1:16381"
$env:MONGO_URL     = "mongodb://127.0.0.1:27019"
$env:MONGO_DATABASE = "knowledge_test"
cd backend

go run ./cmd/nlp-artifacts-recompute --dry-run   # counts only, nothing enqueued
go run ./cmd/nlp-artifacts-recompute            # enqueues nlp:normalize for missing/stale artifacts
go run ./cmd/quality-recompute --dry-run        # same pattern for NOTE-QUALITY-1 assessments
```

`nlp-artifacts-recompute` skips notes whose current artifact already matches the source hash — a second run enqueues nothing. Both commands are explicit operator actions: they do not read `nlp.pipeline.enabled`, while `quality-recompute` enqueues nothing when `nlp.quality.enabled` is off. Workers on the test stack pick the enqueued tasks up.

For the REFETCH-1 legacy-import batch driver (preview/apply with owner-confirmed manifest hashes), see [REFETCH_BATCH.md](REFETCH_BATCH.md). It is an operator tool for a live Personal stack, not a test-stack command.

### Local Core Checks

Runs the same command-bearing checks as the five jobs in `.github/workflows/_core-checks.yml` without managing dev or personal stacks. Both scripts read the same phase manifest and report unavailable tools as `[SKIP]` with a reason.

```powershell
.\scripts\testing\check-all.ps1
.\scripts\testing\check-all.ps1 -Quick
.\scripts\testing\check-all.ps1 -Strict   # exit 1 when any phase is skipped
```

```bash
./scripts/testing/check-all.sh
./scripts/testing/check-all.sh --quick
./scripts/testing/check-all.sh --strict  # exit 1 when any phase is skipped
```

The quick mode skips backend and graph-service integration tests explicitly. The strict mode makes a run exit non-zero when any phase is skipped, for wrappers that only read the exit code. A summary containing skipped phases says `COMPLETE WITH SKIPS`, not that all checks passed. A docker-dependent phase skipped because the daemon does not answer names the probe and its output (`docker info failed (exit N): <tail>`) and is retried once before being believed — a bare "Docker daemon is unavailable" skip without that detail is a defect (CHECK-ALL-2). `check-core-workflow-sync.mjs` fails when a command-bearing workflow step and `core-checks.tsv` diverge. The scripts remove the `backend/cover.out` file they produce; generated config drift remains in the working tree and is reported as a failure.

### run-full-test-cycle
Orchestrates the complete testing cycle with **full stack isolation**.

**⚠️ IMPORTANT:** This script uses an isolated testing model where dev and personal stacks are stopped during testing to prevent resource conflicts and ensure accurate test results.

**Windows:**
```powershell
.\scripts\testing\run-full-test-cycle.ps1
```

**Linux/Mac:**
```bash
./scripts/testing/run-full-test-cycle.sh
```

**Isolated Testing Model Steps (25 total):**
1. **Capture dev stack state snapshot** - Save container state, health endpoint, and API response
2. **Stop dev stack** - `docker compose down`
3. **Stop personal stack** - `docker compose -f docker-compose.personal.yml down`
4. **Check stacks identity** - Verify dev/personal/test consistency
5. **Start test stack** - `start-test.ps1`
6. **Seed test data** - `seed-test-data.ps1`
7. **Docker build verification** - Check Docker images
8. **NLP service tests** - Verify NLP health and functionality
9. **Backend unit tests** - `go test ./...`
10. **Backend and graph-service integration tests** - `go test -tags=integration ./...` in `backend` and `services/graph-service` (requires Linux/WSL Docker)
11. **Backend API verification** - Test critical endpoints
12. **Asynchronous tasks verification** - Check worker and Redis
13. **PGVECTOR verification** - Verify pgvector extension
14. **Redis & MongoDB verification** - Check data layer
15. **Frontend unit tests** - `npm run test:unit`
16. **Manual testing instructions** - Display URLs and credentials
17. **Public graph verification** - Manual verification
18. **CI/CD verification** - Manual verification
19. **Documentation verification** - Verify `docs/AGENTS.md`, `.windsurfrules` and architecture docs are updated if boundaries changed
20. **Stop test stack** - `stop-test.ps1`
21. **Cleanup temporary files** - `cleanup-test-artifacts.ps1` (removes `coverage.out`, `*.cov`, `frontend/coverage`, `backend/.coverage_tmp`, `*.log`)
22. **Start dev stack** - `docker compose up -d --wait`
23. **Start personal stack** - `docker compose -f docker-compose.personal.yml up -d --wait`
24. **Compare dev stack state / identity / health** - Compare with pre-test snapshot, verify dev/personal identity, check health

**Automatic State Verification:**
- **Pre-test snapshot:** Captures dev stack state before testing
- **Post-test comparison:** Compares dev stack state after testing
- **Dev/Personal identity:** Verifies dev and personal stacks are identical
- **Failure handling:** Stops with exit code 1 if differences found

**Benefits of Isolated Testing:**
- **Resource efficiency** - Only test stack uses resources during testing
- **No conflicts** - Eliminates port and resource conflicts between stacks
- **Accurate results** - Tests run on clean, isolated environment
- **State verification** - Automatic comparison of dev stack state before/after testing
- **Docker stability** - Prevents Docker API instability from running multiple stacks

**Temporary Files and Snapshots:**
- All temporary snapshots are saved to `scripts/testing/temp/snapshots/YYYYMMDD_HHMMSS/`.
- Includes: container state, health endpoint, API response.
- Post-test snapshots are saved to the same directory for comparison.
- Argos visual screenshots are saved to `frontend/argos-screenshots/` (see docs/operations/ARGOS.md).
- These directories are ignored by Git — only source changes are committed.

## Checks at the End of the Cycle

Автоматического коммита в регрессионном цикле **нет**. Он был удалён по решению владельца (см. [`AI_HANDOFF.md`](../AI_HANDOFF.md), раздел «Решения владельца»); коммит делает агент или человек осознанно.

**When all checks pass:**
- Dev stack state unchanged (pre-test vs post-test)
- Dev and personal stacks identical
- Dev and personal stacks healthy

**When checks fail:**
- Dev stack state changed → warning
- Dev/Personal not identical → exit code 1
- Stacks not healthy → exit code 1

**Manual investigation required:**
- Check snapshot differences in `scripts/testing/temp/snapshots/YYYYMMDD_HHMMSS/`
- Review diff output for dev/personal differences
- Fix issues before re-running test cycle

## Manual Testing

### Test Environment

After starting the test stack, access the test environment at:
- **Frontend:** http://127.0.0.1:3002
- **Backend API:** http://127.0.0.1:18083

### Test User Credentials

- **Login:** testuser
- **Password:** TestPassword123!

### Manual Test Checklist

Follow the manual test checklist at `docs/archive/MANUAL_TEST_CHECKLISTS_RU.md` for detailed testing procedures.

### Manual Regression Scenarios — Auth-state UI and GraphLoader

When verifying the `GraphPageShell`, `GraphLoader`, `readonly NoteCard`, and shared auth-conditional flows, run the test stack and walk through these focused scenarios:

| Scenario | Steps | Expected result |
|----------|-------|-----------------|
| Public graph page | Open `http://127.0.0.1:3002/graph` in incognito. | Graph loads; top bar shows **Login / Register** buttons; no edit/delete controls. |
| Graph page login | Click **Login** in the floating panel, enter credentials, submit. | Panel closes; top bar switches to user actions; edit/delete available. |
| Home page — anonymous | Open `http://127.0.0.1:3002/` in incognito. | Notes list and graph are derived from public graph; `NoteCard` hover shows no edit/delete. |
| Home page — authenticated | Log in on `/`. | List/graph loads from `getNotes()` + `getGraphWithPreload()`; full CRUD available. |
| Note detail — anonymous | Open a public note's detail URL directly while logged out. | Page shows note body, connected notes, but no **Edit / Delete / Create child** buttons. |
| Note detail — anonymous 404 | Open a private or nonexistent note detail URL directly while logged out. | The concealed 404 state stays on screen (no timed redirect) and offers explicit **Log in** with return to the same URL plus **Go home**. |
| Note detail — authenticated | Open the same note after logging in. | Edit, delete, and create-child actions visible and functional. |
| Import page guard | Visit `/import` or `/import/bookmarks` in incognito. | Browser redirects to `/auth/login?redirect=...`. |
| Auth pages guard | Visit `/auth/login` while authenticated. | Redirect to `/`. |
| Graph switch full/local | On `/graph` toggle `?full=false` (local/centered) and `?full=true` (full). | Both modes load without console errors; local mode uses first note as center. |
| Graph loader fallback | Delete or seed to a state with notes but no graph-service layout, then reload `/`. | UI still shows nodes built from notes; no blank graph. |
| Smoke real-auth | Register a new user, log in, open profile, graph, create note, log out. | Full cycle works without 401 loops. |

> **Console checks:** during every scenario open DevTools → Console and ensure there are no red TypeScript/runtime errors, no `api/auth/refresh` 401 loops, and no duplicate API calls.

### Test Coverage

The manual test checklist covers:
- **Pre-testing setup** - Stack health checks, test stack startup, data seeding
- **Smoke tests** - Public access, authentication, profile, graph, note creation, logout
- **Public graph verification** - Public note/link creation, API access without auth, frontend public access
- **Canvas features** - Ghost node, black hole, drag-and-drop links, hotkeys, tooltips, new indicators
- **Note cards** - Visual style, batch operations, undo, sorting, dust style, card tooltips
- **General UX** - Galactic lexicon, browser console, language switch
- **Post-testing cleanup** - Test stack destruction, stacks health verification, defect reporting

## Automated Tests

### Current Test Statistics

**Latest Test Results (run 2026-08-13):**

| Layer | Category | Total | Passed | Failed | Skipped | Status |
|-------|----------|-------|--------|--------|---------|--------|
| Backend | Unit Tests | 1089 | 1085 | 0 | 4 | ✅ Excellent |
| Backend | Integration Tests | - | - | - | - | ⚠️ Not run — requires Linux/WSL Docker (`-tags=integration`) |
| Frontend | Unit Tests | 923 | 923 | 0 | 0 | ✅ Good |
| Frontend | E2E Tests | - | - | - | - | ⚠️ Run separately with `npm run test` |
| Frontend | BDD Tests (skip-auth) | 5 | 5 | 0 | 0 | ✅ Good |
| Frontend | BDD Tests (real-auth) | 9 | 9 | 0 | 0 | ✅ Good |
| NLP | API + Utils Tests | 46 | 46 | 0 | 0 | ✅ Excellent |
| **NLP Total** | - | **46** | **46** | **0** | **0** | ✅ **Excellent** |

**Notes:**
- Backend unit tests (`go test ./...`) pass with 1085 passing, 4 skipped, 0 failures.
- Integration tests are excluded by default; run `go test -tags=integration ./...` in `backend` and `services/graph-service` on Linux/WSL or in CI. The `graph-service-checks` CI job runs them after the unit tests.
- Frontend unit tests (`npm run test:unit`) pass with 923 passing, 0 skipped, 0 failures.
- Frontend E2E and BDD tests are not part of `npm run test:unit`; they require the isolated test stack.
- **Latest run (2026-08-10):** real-auth E2E `27/27` passed, skip-auth E2E `75 passed / 11 skipped`, BDD `5 scenarios / 43 steps` passed, visual `13/13` passed.

### Current Code Coverage

**Latest Coverage Results (run 2026-09-21):**

| Layer | Metric | Value | Target | Status |
|-------|--------|-------|--------|--------|
| Backend | Statements | **70.86%** | 70% (min 70%) | ✅ Above minimum |
| Frontend | Statements | **82.21%** | 70% (min 70%) | ✅ Above minimum |
| Frontend | Branches | **70.7%** | 70% (min 70%) | ✅ Above minimum |
| Frontend | Functions | **82.38%** | 70% (min 70%) | ✅ Above minimum |
| Frontend | Lines | **84.01%** | 70% (min 70%) | ✅ Above minimum |

**Backend unit-coverage denominator:** measured over packages that contain unit-testable code. CLI main entrypoints (`cmd/authwall-inventory`, `cmd/authwall-mark`, `cmd/cli`, `cmd/embed-recompute`, `cmd/gamma-links-regenerate`, `cmd/keyword-recompute`, `cmd/nlp-artifacts-recompute`, `cmd/quality-recompute`, `cmd/refetch-batch`, `cmd/rotate-api-keys`, `cmd/seed`, `cmd/checkmigrations`, `cmd/worker`), test helpers (`internal/testutil`, `internal/domain/cache/cachetest`), and `scripts` are excluded from the threshold because they are covered by integration/E2E tests or are part of the test infrastructure. `internal/infrastructure/graph` is a handwritten gRPC client and is **not** excluded — its absence from unit coverage is real, not generated code.

### Backend Tests

**Unit tests:**
```bash
cd backend
go test ./...
```

**Integration tests:**
```bash
cd backend
go test -tags=integration ./...
```

### Graph Service Tests

**Unit tests:**
```bash
cd services/graph-service
go test ./...
```

**Integration tests** (testcontainers, requires Docker; run in CI and `check-all`):
```bash
cd services/graph-service
go test -tags=integration -p=1 -count=1 ./...
```

### Frontend Tests

**Unit tests:**
```bash
cd frontend
npm run test:unit
```

**E2E tests:**
```bash
cd frontend
npm run test
```

**BDD tests:**
```bash
cd frontend
npm run test:bdd

# Skip-auth stack (default)
npm run test:bdd:skipauth

# Real-auth stack (SKIP_AUTH=false)
npm run test:bdd:realauth
```

### NLP Tests

```bash
cd nlp-service
pytest tests/ -v
```

### Visual Regression / Argos

Visual regression tests are located in `frontend/tests/visual/visual-regression.spec.ts` and use `@argos-ci/playwright`. The reporter uploads screenshots to Argos automatically when `CI` or `ARGOS_UPLOAD_LOCAL` is set.

### CSP Policy Check

All Playwright projects run with `bypassCSP: true` (Argos injects a stabilization script), so they cannot see a broken Content-Security-Policy. The dedicated `csp` project (`frontend/tests/csp/csp-policy.spec.ts`) runs without the bypass and fails on any CSP console violation while walking the key screens. The policy itself is emitted by SvelteKit via `kit.csp` in `frontend/svelte.config.js` — do not duplicate the header in nginx. Set `CSP_REPORT_ONLY=true` at build time to emit the policy as `Content-Security-Policy-Report-Only` for measuring new directives.

```bash
cd frontend
FRONTEND_URL=http://127.0.0.1:3002 npx playwright test --project=csp
```

**Run locally (test stack):**
```powershell
# Windows
./scripts/testing/start-test.ps1
./scripts/testing/seed-test-data.ps1 -NoteCount 20 -LinkCount 10 -Seed 42

cd frontend
$env:FRONTEND_URL = "http://127.0.0.1:3002"
npm run test:visual:upload   # requires ARGOS_TOKEN env variable
```

```bash
# Linux/Mac
SKIP_AUTH=true ./scripts/testing/start-test.sh
NOTE_COUNT=20 LINK_COUNT=10 SEED=42 ./scripts/testing/seed-test-data.sh

cd frontend
FRONTEND_URL=http://127.0.0.1:3002 ARGOS_UPLOAD_LOCAL=true npm run test:visual
```

**Configuration:**
- `ARGOS_TOKEN` — required for upload.
- `FRONTEND_URL` — defaults to `http://127.0.0.1:3002` (test stack).
- `ARGOS_REFERENCE_BRANCH` — baseline branch (`main`).
- `ARGOS_UPLOAD_LOCAL` — set to `true` to upload from a local run.

**Determinism helpers:**
- Tests append `?stableRender=true` to disable animated variations.
- `page.addInitScript` injects a seeded `Math.random` LCG and `__SKIP_AUTH__`.
- `data-visual-test="transparent"` masks dynamic timestamps and indicators.
- `data-testid="graph-canvas"` exposes `data-test-stable="true"` after the force simulation settles.

**CLI upload manually (legacy — not required with the Playwright reporter):**
```bash
cd frontend
npx argos upload ./argos-screenshots --token $ARGOS_TOKEN
```

See `docs/operations/ARGOS.md` for the full visual regression workflow.

## Test Data Isolation

The test stack ensures complete isolation:
- Separate database (knowledge_test vs knowledge_base/knowledge_personal)
- Separate volumes (test_postgres_data vs postgres_data)
- Separate container names (kg-test-* vs kg-*)
- Separate ports (3002/18083 vs 5173/9000/18080/18081 and 3001/18085/18082/18084)

## Cleanup

After testing, always run the cleanup scripts to ensure complete isolation:

```powershell
.\scripts\testing\stop-test.ps1
python .\scripts\cleanup\cleanup-test-artifacts.py
```

or

```bash
./scripts/testing/stop-test.sh
python ./scripts/cleanup/cleanup-test-artifacts.py
```

This ensures:
- Test containers are stopped
- Test volumes are removed
- Temporary artifacts (`coverage.out`, `*.cov`, `frontend/coverage`, `backend/.coverage_tmp`, `*.log`) are removed
- No data leakage to dev/personal stacks

## Troubleshooting

### Dev stack 502 error (FIXED)

**Issue:** Dev nginx returns 502 Bad Gateway for API requests

**Root Cause:** Incorrect container names in nginx.conf

**Fix:** Updated nginx.conf to use correct container names (kg-backend, kg-frontend, kg-graph-service)

**Verification:**
```bash
curl http://127.0.0.1:9000/health
curl http://127.0.0.1:9000/api/v1/notes?limit=1
```

**Status:** ✅ Resolved - Dev stack API is now accessible

### Test stack won't start

**Check Docker:**
```bash
docker ps
docker compose -f docker-compose.test.yml ps
```

**Check logs:**
```bash
docker compose -f docker-compose.test.yml logs
```

**Common issues:**
- Port conflicts (3002, 18083, 15434, 16381, 27019, 15002)
- Docker Desktop not running
- Insufficient resources

### Test data seeding fails

**Check backend health:**
```bash
curl http://127.0.0.1:18083/health
```

**Check API:**
```bash
curl http://127.0.0.1:18083/api/v1/notes
```

**Common issues:**
- Backend not ready
- Network issues
- Invalid test data

### Dev/personal stacks affected

**Verify isolation:**
```bash
docker ps --filter "name=kg-"
```

**Check for test containers:**
```bash
docker ps --filter "name=kg-test"
```

**If test containers exist:**
```bash
docker compose -f docker-compose.test.yml down -v
```

### Real-auth smoke test notes

**Expected non-blocking errors in `smoke-real-auth.spec.ts`:**
- `400` on `POST /api/v1/auth/refresh` before login — the browser has no refresh cookie yet.
- `404` on `GET /api/v1/notes/00000000-0000-0000-0000-000000000001` — graph-service may include a default `Knowledge Core` node whose ID does not exist in the `notes` table.

**Strict mode violation for `data-testid="graph-stats"`:**
- During the `/auth/login` → `/` transition, the old `AuthCard` background graph can briefly remain in the DOM alongside the main graph, causing two `graph-stats` elements.
- `tests/smoke-real-auth.spec.ts` uses `.first()` to handle this, matching the pattern in `tests/type-filters.spec.ts` and `tests/home-page.spec.ts`.

### Manual checklist E2E flakiness

**Issue:** `manual-checklist-section-3.spec.ts` (especially the drag-and-drop link test) and `manual-checklist-section-5.spec.ts` were flaky in the real-auth suite.

**Root cause:**
- `CosmicCockpit` panels can be left open/pinned by earlier tests in the same Playwright worker. Even though the panel `pinned` state is not persisted across page reloads, the `cockpit-settings` key in `localStorage` can carry configuration, and the edge handles still trigger hover/toggle. Open panels cover the canvas and intercept `page.mouse` events.
- The drag-and-drop test moved the virtual cursor from `(0,0)`, crossing the top cockpit edge and often landing inside a panel.
- `logout and re-login preserves graph data` compared exact node/link counts before and after logout. The graph-service cache is eventually consistent and other `@auth-real` tests create/delete notes in the shared test DB, so the counts can drift by a small amount.

**Fix:**
- In both manual checklist `beforeEach` hooks, clear the `cockpit-settings` `localStorage` key via `page.addInitScript()` so the Svelte cockpit store starts with a clean state on the next navigation.
- In the drag-and-drop test, filter simulation nodes to a `120px` margin inside the canvas, move the cursor to the canvas center with `steps: 1` before positioning on the source node, and drag from the center outward.
- In the `logout and re-login` test, wait for the graph service to settle before capturing each stats snapshot, then assert that the absolute difference between before and after counts is `<= 2` instead of exact equality.

### Multiple stacks cause Docker/Playwright failures

**Issue:** Docker becomes unstable, test stack containers fail health checks, or Playwright reports `ECONNREFUSED ::1:18083` / `net::ERR_CONNECTION_REFUSED`.

**Root Cause:** Running dev, personal, and test stacks simultaneously exhausts Docker resources and creates port/network conflicts. On Windows, Node/Playwright resolves `localhost` to `::1` first, but Docker Desktop binds published ports to `127.0.0.1` by default.

**Fix:**
1. Stop dev and personal stacks before E2E/BDD/regression:
   ```bash
   docker compose down
   docker compose -f docker-compose.personal.yml down
   ```
2. Start only the isolated test stack.
3. Use `127.0.0.1` URLs for Playwright/BDD:
   ```powershell
   $env:FRONTEND_URL = "http://127.0.0.1:3002"
   $env:BACKEND_URL = "http://127.0.0.1:18083"
   ```
4. The test frontend image is built with `VITE_API_URL=/api` by default, so browser API calls go through the SvelteKit proxy. Only rebuild with a different `VITE_API_URL` if you need to bypass the proxy:
   ```bash
   docker compose -f docker-compose.test.yml build --build-arg VITE_API_URL=http://127.0.0.1:18083 frontend-test
   ```

   On Windows Git Bash, prefix manual `docker build --build-arg VITE_API_URL=/api ...` commands with `MSYS_NO_PATHCONV=1` (or use the compose files, where the value is already encoded). Otherwise MSYS rewrites `/api` into a Windows path such as `C:/Program Files/Git/api`; the image still builds, but browser API calls become `file:///...` URLs and the graph page reports "Failed to load graph data".

### Dev/personal PostgreSQL password mismatch

**Issue:** Backend fails with `password authentication failed for user "kb_user"` or `"personal"` after restoring dev/personal stacks.

**Root Cause:** Dev/personal `postgres` services load `env_file: .env`. If `.env` is missing or its `POSTGRES_PASSWORD` / `PERSONAL_POSTGRES_PASSWORD` does not match the password used when the `postgres_data` / `pgdata_personal` volume was initialized, authentication fails.

**Fix:** Ensure `.env` contains:
```env
JWT_SECRET=your-dev-jwt-secret
POSTGRES_PASSWORD=<password matching postgres_data volume>
PERSONAL_POSTGRES_PASSWORD=<password matching pgdata_personal volume>
NLP_INTERNAL_TOKEN=<one random value shared by NLP, backend, worker, and CLI>
```

## Best Practices

1. **Always check stacks health before testing** - Ensures dev/personal stacks are stable
2. **Use the full test cycle script** - Automates the entire process
3. **Clean up after testing** - Prevents data leakage
4. **Verify isolation** - Check that test stack doesn't affect dev/personal
5. **Document issues** - Use the reporting section in the manual checklist

## CI/CD Integration

The test stack can be integrated into CI/CD pipelines:

```yaml
- name: Start test stack
  run: ./scripts/testing/start-test.sh

- name: Seed test data
  run: ./scripts/testing/seed-test-data.sh

- name: Run tests
  run: npm run test

- name: Stop test stack
  run: ./scripts/testing/stop-test.sh
```

The pull-request smoke job runs Playwright with `--grep="@smoke|@promise"`. The
`@promise` surface includes the asynchronous auto-link pipeline, so the workflow
also starts the Go worker and `scripts/testing/nlp_embed_stub.py`. The stub is a
small deterministic bag-of-words embedding service: it proves the CI pipeline
contract (note → embedding task → gamma link → graph payload) without loading
the transformer model. Since SEC-ACCESS-1 the stub is fail-closed as well: it
requires `NLP_INTERNAL_TOKEN` at startup and returns 401 on protected compute
endpoints without the same `X-Internal-Auth` value the worker receives. Model
quality and the production NLP service remain part of the isolated test stack
and regression runs, not the PR smoke job.

## Evidence-Testing Harness (VERIFY-HARNESS-1)

The verify-by-spec run harness writes run journals (`run-*.jsonl` per
`scripts/verify/run-schema.json`), harvests primary evidence windows, and proves
itself with a dry pair before any real run.

**Writers.** Go tests use `backend/internal/testutil/verifyrun` (journal writer +
`PollUntil`); Playwright tests use `frontend/tests/verify/` (`runlog.ts` writer,
`runlog.fixture.ts` fixture, `poll.ts` polling helper, `domObs`/`shotObs` UI
observation helpers, `startTraceObs`/`traceObs` trace capture into the run directory
with reproducible relative refs — priming before the case actions, capture after).
Both writers derive `actual` from recorded observations —
there is no API parameter for it — reject writes outside the run directory, treat
a write failure as a run failure, and reject non-dry runs whose `tests` commit ends
in `+wt`. Paths and stand access come only from the run environment, never from code:

| Variable | Meaning |
|---|---|
| `VERIFY_RUN_FILE` | full path of the run journal (writers append) |
| `VERIFY_RUN_DIR` | run artifacts directory (screenshots default to `<dir>/shots`) |
| `VERIFY_RUN_CONFIG` | JSON of the run config for the Playwright fixture (`run`, `tests`, `build`, `order`, `registry`, `changes`, optional `dry`) |
| `VERIFY_PG_CONTAINER` / `VERIFY_MONGO_CONTAINER` / `VERIFY_REDIS_CONTAINER` | storage containers harvest may read read-only |
| `VERIFY_PG_USER` / `VERIFY_PG_DB` / `VERIFY_MONGO_DB` | storage access for harvest read-only queries |

**Harvest.** `python scripts/verify/harvest.py --case <id>/<no> --since <iso> --until <iso>
--out <dir> --containers kg-test-backend,kg-test-nlp` slices container logs into parsed
system events (`*.events.jsonl`) and unparsed tails, reads storages read-only
(`--store 'БД=pg:SELECT …'`, `--store 'MG=mongo:{"collection":…,"op":"find"}'`,
`--store 'RD=redis:GET key'`) — read-only enforcement is two-layered (review 87):
static validation rejects SELECT INTO/mutating functions before touching the stand, and
execution runs in a `default_transaction_read_only=on` session so even a validator miss
fails on the server (proven live on kg-test-postgres: SELECT INTO and nextval/setval error
out) — and writes `index.json` with image versions, collection time, and findings. Access denied,
an empty window, or a broken JSON line is a finding in the index (exit 1), never a silent
"confirmed". `--fixture-logs/--fixture-stores` read fixture directories instead of docker
for dry runs and harvest self-tests.

**Dry pair.** `python scripts/verify/dry-pair.py` regenerates the harness self-proof in
`docs/verify/harness-dry/`: both writers write two journals in different case orders with
`"dry": true`, harvest processes fixture logs, `check-run.py` validates the pair as a
full-level run, and five control mutations (broken JSONL line, missing `ref`, `+wt` without
dry, substituted `actual`, missing mandatory window) must each go red. The committed output
(`check-output.md`, `mutations-output.md`) is the evidence; rerun the driver after changing
any harness component and commit the regenerated artifacts.

**Tests.** `python scripts/verify/test_harvest.py` (20 tests, включая read-only границу
ревью №87: SELECT INTO, мутирующие функции, PGOPTIONS-принуждение; рядом с существующими
`test_check_run.py`/`test_reread.py`), `cd backend && go test ./internal/testutil/verifyrun/`
(17 tests), `cd frontend && npm run test:harness` (25 tsx tests — писатель, измерения,
помощники фикстуры с traces). Счётчики — по состоянию 2026-12-28 после доработки ревью №87,
источник истины — сами раннеры. All four suites run in CI core-checks.

## Evidence-Run Environment (VERIFY-ENV-1)

The evidence-run environment proves the stand itself before any system run: the
first observed object of a run is the stand, and a run against an unproven stand
proves nothing about the system.

**Preflight.** `python scripts/verify/preflight.py --out <dir> [--contour synthetic|copy]
[--expect-skip-auth true]` checks the test stand before the run starts: all ten
`kg-test-*` containers healthy and no personal/dev containers running, host ports
listening, health endpoints of backend/NLP/graph-service answering, the NLP control
embedding (384 dimensions, requested with `X-Internal-Auth`), the seeded `testuser`, version hashes of seed/compose/init
scripts, `SKIP_AUTH=true` on backend+worker, and isolation (`*-test` hosts only,
`APP_ENV=test`). The machine-readable result (`preflight.json`) is a reproducible ref
of the run journal. A red preflight means the run does not start — exit 1, not a
refutation of the system.

**Canary.** `cd backend && go run ./cmd/verify-env --out <run-dir> [--contour synthetic]`
runs preflight as step 0, then proves the enrichment pipeline end-to-end with a control
note: POST via the real API, poll waiting (no timer sleeps — `poll` with `attempts` in
the journal), evidence in at least two independent windows of the profile — ЛОГ
(`worker.embedding.completed` in worker logs) plus MONGO (`nlp_artifacts` with
`status:"current"`) and/or БД (`note_embeddings` row). P-03 timing is measured against
the owner-approved hard invariant: a link after autosync within 60 seconds of note
creation (120 s is only the technical poll ceiling, not the business deadline). The
journal records the contour, compose file, container list, and preflight ref as extra
fields of `start` (the schema permits extras — `check-run.py` is not modified).
The runner refuses a dirty working tree: a non-dry journal must carry a committed
`tests` hash. Invariants live in `docs/verify/env/invariants.md`.

**Copy contour.** `python scripts/verify/copy_contour.py prepare --source <dump.sql>
--out <dir>` restores an anonymized copy into strictly isolated objects
(`kg-verify-copy-*` container/volume/network, host port 25434) — never into the test
or personal contours. Before restoring, the dump is scanned for personal-data markers;
isolation is verified by `docker inspect` after creation, not by intent. `verify`
re-checks isolation of an existing contour, `scan` scans a dump without restoring,
`teardown` removes only objects with the `kg-verify-copy` prefix. The first proof is
the small anonymized fixture `docs/verify/env/copy-fixture.sql`; never claim a full
copy without the owner's separate word.

Traps caught by live verification (do not re-derive "from memory"): the notes API
answer is wrapped in a `data` envelope (no `id` at the root); in Mongo `note_id` is a
binary UUID and `status` is the string `"current"`, not a boolean; piping a UTF-8 dump
through `subprocess` with `text=True` re-encodes to cp1251 on Windows and silently
corrupts Cyrillic — restore pipes bytes and runs psql with `ON_ERROR_STOP=1` in a
single transaction, because psql otherwise exits 0 after failed statements and a
partial restore reads green.

**Tests.** `python scripts/verify/test_preflight.py` and
`python scripts/verify/test_copy_contour.py` (20 tests together — control failures for
wrong container, unprepared NLP, missing seed, wrong SKIP_AUTH, dev-port detection),
`cd backend && go test ./cmd/verify-env/` (pure canary logic: envelope parsing, event
scanning, verdict rules). All run in CI core-checks.

**Live evidence** (2026-12-28): [docs/verify/env-canary/](../verify/env-canary/README.md) —
confirmed canary journal (P-03 link in 1.8 s against the 60 s budget), the
instrument-lesson journal of the first run (sequential polling produced an invalid
120.8 s measurement — the instrument was broken, not the subject), three live red
mutations, and the copy-contour restore proof.

## Background Anomaly Scanner (VERIFY-PROFILE-1)

`scripts/verify/anomalies.py` scans harvested windows against the VERIFY-INVENTORY-1
decision inventory and the case boundaries of a run journal, producing a machine-readable
anomaly list with refs to primary evidence lines:

```bash
python scripts/verify/anomalies.py --harvest <harvest-dir>     --inventory docs/verify/decision-inventory.md     --journal <run.jsonl> --out anomalies.json
```

Detects: panic/fatal/traceback outside control cases (in control cases they appear as
`expected` rows — visible, not silently swallowed), error/warn noise outside all case
boundaries, decision events missing from the inventory, silence of journal windows
(`ОЧЕРЕДЬ`/`ЛОГ`/`NLP`/`ПЛАН`) a case claims to observe but no collected events confirm,
and protected-projection changes outside the explicit run manifest (`protected-change`
with machine-readable `object_type`/`object_id`/`action`/`fields`). Exit codes:
0 clean / 1 unexpected anomalies present / 2 parse errors — rc=1 is a mechanical
signal for the silence invariant input, **not** a run verdict: the scanner is not a second
verdict and check-run.py rules are unchanged (review №83).

The canonical window set and the anomaly catalog live in the consolidated profile:
`.devin/skills/verify-by-spec/references/profile-knowledge-graph.md` (`docs/operations/VERIFY_PROFILE_KG.md`
is now a pointer with a legacy-name mapping table). The silence-invariant template for
RELEASE-TEST-2 invariants files is in the same profile section.

### Protected projection snapshots (decision 160)

`scripts/verify/protected_snapshot.py` captures the protected user-object projection
read-only from the isolated test database — `notes`, live manual `links` (`gamma` excluded,
legacy `NULL` treated conservatively as manual), and `link_suppressions`:

```bash
python scripts/verify/protected_snapshot.py --out protected-before.jsonl
python scripts/verify/protected_snapshot.py --out protected-after.jsonl
```

The JSONL artifact starts with provenance and a content hash (`projection_sha256`), then one
row per protected object. Every non-empty JSONL line must be a JSON object; valid JSON with
the wrong shape (`null`, an array, a number) is a broken snapshot. The hash ignores capture time
and JSON key order; derived rows such as embeddings/chunks/NLP artifacts/outbox/closure/gamma
links are outside the projection by construction. The ownership manifest is explicit
(`start.ownership_manifest` inline or `start.ownership_manifest_ref` file + sha256), never a
name prefix. Journal refs use canonical `req` values `verify/protected-snapshot/before|after`;
scanner re-reads and re-hashes the files. Missing/broken/mismatched provenance, a manifest ref
without file sha256, or an absent manifest degrades to `protected=not-checked`, not silent green.
JSON/JSONL evidence writers emit LF bytes and `.gitattributes` enforces the same normalization,
so byte-level `sha256` refs survive checkout on Windows.

`python scripts/verify/protected_control.py --out <new-evidence-dir>` is the reference live
control harness for this detector. It requires a clean committed tree, preflights the isolated
kg-test contour, waits for the protected projection to become content-hash quiet after
preparation, uses import-batch client UUIDs for owned notes, stores the read-only embedding/gamma
probe as a journal ref, then proves both directions: the owned/background phase is scanner-green
and mutation of a note outside the manifest is scanner-red. It creates and then best-effort deletes
only its own scratch notes on kg-test; it never touches dev/personal.

Tests: `cd scripts/verify && python test_anomalies.py` (31 tests — the original spec fixtures
plus protected-projection fixtures for manifest-vs-prefix, tampered hashes/files, reversed or
cross-database snapshot pairs, additions/deletions, malformed JSONL shapes and missing snapshots),
`python test_protected_snapshot.py` (15 format/comparison/capture/query tests),
`python test_protected_control.py` (4 journal/encoding contract tests). Earlier live validation of the
event scanner remains at [docs/verify/profile-scan-live/](../verify/profile-scan-live/README.md);
the live protected-control evidence is at
[docs/verify/protected-control-2026-12-30/](../verify/protected-control-2026-12-30/README.md).

## Frontend Evidence Track (VERIFY-FRONTEND-1)

Измеримые инварианты интерфейса: скриншот — приложение в `ref`, «подтверждено» никогда
не стоит на одном изображении. Измерения — `frontend/tests/verify/measure.ts`:

- **геометрия canvas-графа**: подписи узлов не рендерятся в DOM — измерение НЕ
  воспроизводит рендерер в тесте. Light renderer сам оставляет per-frame caption
  probes: preferred collision box до подавления, final box после него и итог
  placement (`right/left/skipped/unmeasured`). `window.__graphCanvas` расширен
  только наблюдательным `getCaptionProbes()`; overlap меряет effective box —
  final у нарисованной подписи и preferred у подавленной, иначе collision
  suppression делала бы контроль совмещения узлов слепым по построению. Caption
  layout измеряется при fog=off через обычный пользовательский top-bar control:
  fog — независимый visibility culling, и run9 показал, что при включённом fog
  probes почти пусты. Контроль AC5 совмещает три реально captioned candidates и
  принимает только перекрытие внутри совмещённой группы: две подписи light
  renderer законно разводит вправо/влево, а у третьей обе стороны заняты;
  фоновые перекрытия pinned technical-узлов из FB-49 не должны делать контроль
  зелёным без мутации. После browser-side мутации координат камера сдвигается
  на 1px, потому что offscreen cache stable-графа не ключируется по позициям
  (в продукте они после stable не меняются) и без смены cache key кадр был бы
  cache hit без пересчёта probes;
- **viewport fit / перекрытие подписей / контраст WCAG / hit-targets / пиксельная
  статистика canvas / undefined-тексты** — чистая математика без браузера проверена
  node-тестами (`npm run test:harness`);
- **готовность страницы** — композиция наблюдаемых состояний, НЕ таймер сплэша и не
  один внутренний callback: `meta.hash` полного графа с `nocache=1` неизменен 5с до
  открытия (фоновые gamma/weight-update закончились), d3-таймер остановлен или остыл
  до alphaMin (`isSimulationRunning`/`simulationAlpha`), reveal завершён, затем позиции
  и transform неизменны 1.6с; SplashScreen — косметический setTimeout без семантики
  готовности;
- **transition-ловушка**: computed style вдоль CSS-перехода — интерполированное значение;
  измерение после мутации — только через poll до стабильного значения.

Доказательный спек `frontend/tests/verify/graph-evidence.spec.ts` исполняется только при
`VERIFY_RUN_FILE` и сам пропускается в обычных сьютах. Живые прогоны и три контрольные
поломки — [docs/verify/frontend-live/](../verify/frontend-live/README.md): инструмент
доказан в обе стороны и поймал FB-49/FB-50 на первых же прогонах.

### A11y как измерительный вид

`node tests/verify/axe-baseline.mjs` — сбор baseline axe-core по ключевым страницам в
`docs/verify/a11y-baseline.json`. Baseline — зафиксированный артефакт **до** гейта:
старые нарушения не валят прогон; новые серьёзные, внесённые изменением, — находки.
Инъекция требует `bypassCSP` (тот же приём, что у Argos в playwright.config — CSP стенда
с nonce). A11y не подменяет ручную проверку клавиатуры/screen reader.

Гейт новых нарушений — `cd frontend && npm run test:a11y` (то же, что
`node tests/verify/axe-check.mjs --out <result.json>`). Сканер и сборщик baseline делят
`tests/verify/a11y-scan.mjs`, поэтому измеряют одинаковое состояние; таймаут готовности —
ошибка скана, а не молчаливый частичный результат. Предлагаемый на ревью DeepSeek контур:
страницы `home-graph` (`/`) и `auth-login` (`/auth/login`), порог — новые нарушения
`serious`/`critical`. Компаратор `tests/verify/a11y-compare.mjs` разрешает только точные
старые triples `(page, rule, target)` из baseline; то же правило на другом узле — новое
нарушение, новый target того же правила — новое нарушение, отсутствующая страница —
сломанное измерение, а не зелёный ноль. Результат машиночитаемый: counts, список
newViolations/missingPages, версия axe и идентификатор baseline. Команда требует поднятый
kg-test на 3002, поэтому не включена в unconditional CI core-checks; её юнит-контракт
исполняется в CI внутри `npm run test:harness`.

### Visual regression / Argos — отдельный контур

Argos остаётся regression-контуром визуальных изменений, не частью вывода check-run.py:
diff — вход в ручной/review-процесс, не автоматическое «release невалиден». В доказательном
треке `toHaveScreenshot` не дублируется. **Отложенность upload проверяема**: первый
live-run с `ARGOS_UPLOAD_LOCAL=true` выполняется вместе с первым полноценным visual-прогоном
release-кандидата в RELEASE-TEST-2; критерий — успешная загрузка сборки в проект Argos и
видимость baseline в веб-интерфейсе, фиксируется строкой в журнале сверки. До этого момента
upload считается непроверенным, а не отсутствующим.

### Ручной поздний трек — не машинное доказательство

Отдельный чек-лист, не претендующий на машинный итог и не смешиваемый с ним:

1. субъективная читаемость графа и удобство сценариев (владелец, живые данные);
2. нестандартные viewport/масштаб браузера (50%/200%, узкое окно, ноутбук/монитор);
3. поведение на реальных пользовательских данных после обезличенной копии;
4. exploratory-проход по изменённым областям релиза;
5. клавиатурная навигация и screen reader — axe их не измеряет.

Результаты — в `docs/agents/MANUAL_TEST_FEEDBACK.md` со скриншотами/логами. Отсутствие
ручного трека не выдаётся за машинное «подтверждено» и наоборот.

## References

- [Manual Test Checklist](../archive/MANUAL_TEST_CHECKLISTS_RU.md)
- [Regression Test Plan](REGRESSION_TEST_PLAN.md)
- [Final Test Report](../archive/FINAL_TEST_REPORT.md)
- [Backend Testing](../../backend/README.md#testing)
- [Frontend Testing](../../frontend/README.md)

## Recent Improvements

### Dev Stack Fix (July 2026)
- **Issue:** Nginx 502 Bad Gateway error on dev stack
- **Resolution:** Updated nginx.conf with correct container names
- **Status:** ✅ Resolved - Dev stack fully operational

### Test Stack Automation (July 2026)
- **New Scripts:** start-test, stop-test, seed-test-data, check-stacks-health, run-full-test-cycle
- **Isolation:** Complete separation from dev/personal stacks
- **Ports:** Frontend 3002, Backend 18083, PostgreSQL 15434, Redis 16381, MongoDB 27019, NLP 15002, Graph service 29091
- **Status:** ✅ Fully automated and verified

### Smoke Tests (July 2026)
- **Coverage:** Public access, authentication, profile, graph, note creation, logout
- **Status:** ✅ All smoke tests passing
- **Documentation:** Added to MANUAL_TEST_CHECKLISTS_RU.md

### Public Graph Verification (July 2026)
- **Feature:** Public notes and links accessible without authentication
- **Testing:** API and frontend verification for public graph access
- **Status:** ✅ Documented in MANUAL_TEST_CHECKLISTS_RU.md

### Regression Test Plan (July 2026)
- **New Document:** REGRESSION_TEST_PLAN.md
- **Coverage:** 20-part comprehensive regression testing plan
- **Includes:** Stacks identity, Docker builds, dependencies, security, infrastructure, all test layers
- **Status:** ✅ Documented and ready for execution

## Current Test Counts

| Category | Files | Tests/Scenarios | Notes |
|----------|-------|-----------------|-------|
| **Go Unit** | 99 | 596 test functions | `backend/**/*_test.go` |
| **Frontend Unit** | 84 | 976+ | `frontend/src/**/*.spec.ts` / `*.test.ts` |
| **Playwright E2E** | 16 | 122 | `frontend/tests/**/*.spec.ts` |
| **BDD (Cucumber)** | 14 | 127 scenarios | `tests/features/*.feature` |
| **NLP Python** | 2 | 46 | `nlp-service/tests/*.py` |

> Run `cd backend && go test ./...`, `cd frontend && npm run test:unit`, `cd frontend && npx playwright test`, `npm run test:bdd`, `cd nlp-service && pytest` to verify.
