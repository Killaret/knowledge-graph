---
name: knowledge-graph
description: Навигация и рабочий процесс Devin в проекте Knowledge Graph — производная норм из .windsurfrules плюс Devin-специфика. Применяется в каждой сессии Devin.
---

# Knowledge Graph Project — Devin Skill

## Authority

Read `.windsurfrules` first. It is the single normative source for architecture, security, testing, documentation, language, Docker, and data-preservation rules. This skill adds Devin-specific navigation and workflow only.

## Project

Knowledge Graph is a note-management system with graph relationships and NLP-powered analysis.

| Layer | Current implementation |
|-------|------------------------|
| Backend | Go 1.26, Gin v1.12.0, GORM v1.25, pgx/v5 |
| Data | PostgreSQL 16 + pgvector, Redis 7 with go-redis/v9.14.1, MongoDB 7 |
| Async | Asynq v0.26.0 |
| Frontend | SvelteKit, Svelte 5 runes, strict TypeScript, ky, D3-force, Three.js |
| NLP | Python 3.11, FastAPI, sentence-transformers, KeyBERT, pymorphy3, NLTK |
| Testing | Testify, testcontainers, Vitest, Playwright, Cucumber, pytest |
| Infrastructure | Docker Compose, multi-stage images, nginx gateway |

## Primary Navigation

- Backend wiring: `backend/cmd/server/main.go`, `backend/cmd/worker/main.go`
- Backend layers: `backend/internal/{domain,application,infrastructure,interfaces}`
- Frontend: `frontend/src/{shared,components,entities,features,widgets,routes}`
- NLP: `nlp-service/app/{main.py,models.py,nlp_utils.py}`
- Runtime configuration: `knowledge-graph.config.json`, `config/`
- Architecture: `docs/architecture/ARCHITECTURE_SUMMARY.md`
- Testing: `docs/operations/TESTING.md`, `docs/operations/REGRESSION_TEST_PLAN.md`
- Agent handoff: `docs/AI_HANDOFF.md`
- Agent protocol: `docs/AI_AGENT_PROTOCOL.md`
- Current audit: `docs/agents/AI_PROCESS_AUDIT.md`
- Roadmap: `ROADMAP.md`; детальные планы: `docs/product/BACKLOG.md`

## Project Skills

Stored once under `.devin/skills/`; `.claude/skills/` holds pointers to the same text. Each one is also a command for both agents: `/kg-graph-3d`, `/kg-regression` and so on (SKILLS-AUDIT-1).

- `kg-board` — board summary from `origin/ai-agents` (session start, queues, overdue)
- `kg-graph-3d` — 3D subsystem map and its traps
- `kg-regression` — test stack and the full regression cycle
- `kg-backup` — Personal stack data safety
- `kg-layers` — layer boundaries and how to check them
- `kg-new-chat` — when to start a fresh session and how to hand over (decision 107)
- `kg-harness` — DeepSeek Harness desktop on the owner machine: plugins, launch traps, crash logs

### Note type taxonomy

- The canonical note type order (largest to smallest) is: `galaxy`, `nebula`, `blackhole`, `star`, `planet`, `moon`, `comet`, `satellite`, `asteroid`, `dust`, `debris`.
- System/non-UI types (`technical`, `unknown`, and anomalies) must not appear in ordinary user selectors.
- Backend source of truth: `backend/internal/domain/note/type.go` (`NoteType`, `NewType`, `DefaultNoteType`).
- Frontend source of truth: `frontend/src/entities/shared/model/celestial-body.ts` (`CelestialBody.UI_TYPES`, sorted by `scaleRank`).
- OpenAPI and all DTO `oneof` lists must stay synchronized with the canonical order.
- Default creation type is `star`; import/bookmark default remains `asteroid` unless product changes it.

How to write new ones: `docs/AI_AGENT_PROTOCOL.md`, section «Как писать скиллы». A skill is written after an incident, must cite real artifacts, and never duplicates the norm.

## Devin Workflow

1. Read `.windsurfrules`, `docs/AI_HANDOFF.md`, and `docs/AI_AGENT_PROTOCOL.md` first; then read relevant subsystem documentation.
2. Update `docs/AI_HANDOFF.md` when handing off or taking over a task.
3. Search the codebase before deciding on an implementation. A search locates a candidate, it never confirms one: read the surrounding context (a hit inside a "do not do this" list or a dated journal entry is not a defect), prefer execution for claims about behaviour, and check the negative case — an empty result may mean a bad pattern, not clean code. See "Verifying a Finding" and "A zero is a measurement" in `.windsurfrules`.
4. Follow existing constructors, dependency injection, error handling, and test patterns.
5. Add a regression test for every discovered defect.
6. Run the narrowest relevant verification first, then the required subsystem checks.
7. Review the diff for unrelated files and secrets before committing.
8. Never start the personal stack unless the user explicitly requests it.

## Finishing a task

A change is only finished when it is **covered by tests and written down**. See `## Finishing Functionality` and `## Verifying a Finding` in `.windsurfrules` for the full rule.

- Every implemented behaviour needs at least one test that would fail if the change were reverted.
- Every observable behaviour change must update or create the relevant documentation in the same change.
- When `.windsurfrules` changes, mirror the change into this skill and both master prompts.
- A zero count is a measurement, not proof of absence: verify the source of truth directly before concluding the product is broken.
- A green mutation is a finding about the mutation first: before declaring a test blind, verify the mutation sits on the path the code actually executes — mutate the real path or pick a different mutation.
- A mutation that stays green on the real path is a finding about the code: ask whether the mutated line should change the result — if it should, that is the defect; do not trade it for a different mutation.

### Adversarial phase

New surfaces require two phases of coverage; the second is not optional:

1. **Retrospective coverage** — positive and obvious-negative tests against the current implementation.
2. **Adversarial phase** — tests written to fail, based on knowledge of the implementation, the OpenAPI contract, and the invariants that should hold. Categories: length boundaries (0, 1, max, max+1), enum validity and fallbacks, empty and maximal arrays, ownership / IDOR, duplicate ids and links, side effects (post-processing, metadata, `source_url`).

The distinction is discovery, not final syntax: a phase-one negative checks a known contract (required field, documented max+1, known unauthorized request); phase two attacks an implementation-specific assumption found by tracing the real path (reverse direction, legacy NULL, a dropped field, a missing side effect). It must first fail on broken code or a mutation of the real path, then stays as a green regression. A green suite cannot prove provenance, so record attempted mutations and findings in the task file, including an explicit “no new defect” result when applicable.

Adversarial tests carry no special name or marker; a test earns its place by failing on broken code. What is recorded is **what the phase found** — list the defects in the task file, as `tasks/BATCH-TEST-1-strategy.md` does.

## Opinion before work

Mirror of `## Opinion Before Work` in `.windsurfrules` (decision 124). Every owner request — even a short one — first gets an honest opinion, then the work in the same response: agree and why (one or two sentences); partially agree / disagree — with what exactly and what instead, then the work waits for the owner's answer; consequences the author may not see are named before the work even when agreeing. No agreement for agreement's sake; nothing to add — one line. The owner's questions are decided by the owner; an opinion is not a delay and the board queue is not re-discussed. Interaction detail — the `collab` skill.

## Task Routing

| Task | Read first | Required verification |
|------|------------|-----------------------|
| Go backend/API | neighboring handler, application service, domain ports, repository | `cd backend && go test ./...` |
| Database/migration | adjacent migrations, domain repository, GORM implementation | relevant Go unit/integration tests |
| Svelte/UI | neighboring feature/widget/entity and tests | `cd frontend && npm run test:unit` |
| API contract | handler DTOs, frontend API client, OpenAPI docs | backend + frontend relevant tests |
| NLP | `nlp-service/app/main.py`, `nlp_utils.py`, tests | `cd nlp-service && pytest tests/ -v` |
| Docker/infrastructure | all affected Compose variants and health checks | config validation and relevant health checks |
| E2E/BDD | `docs/operations/TESTING.md` and test scripts | isolated test stack only |
| Security | middleware, validation, rate limiting, secret flow | targeted tests plus security review |

## Current Runtime Facts

- The NLP embedding model is preloaded during FastAPI lifespan startup through `ensure_model_loaded()`; `/health` verifies readiness.
- NLP compute endpoints (`/extract_keywords`, `/embed`, `/normalize`, `/similarity`) require `X-Internal-Auth`; missing/blank `NLP_INTERNAL_TOKEN` is fail-closed at startup. The test stack uses only the non-secret `test-nlp-internal-token`.
- Dev host gateway is `http://127.0.0.1:18080`; backend direct is `http://127.0.0.1:9000`.
- Test frontend is `http://127.0.0.1:3002`; backend is `http://127.0.0.1:18083`; nginx public perimeter is `http://127.0.0.1:18086`; NLP is `http://127.0.0.1:15002`.
- Personal volumes contain live user data and must never be deleted without explicit approval and the required backup procedure.
- Empty database after a Compose start from a worktree? Compare the resolved project/volume to the running container's project label and mount before assuming data loss. Read-only commands: [kg-backup](../kg-backup/SKILL.md).
- Browser-facing proxies strip `X-Internal-Auth` and `X-User-Id`; graph-service user-header delegation is opt-in on internal networks.
- E2E and BDD tests run only against `docker-compose.test.yml`; stop dev and personal stacks first.

## Common Commands

```powershell
# Local core checks
.\scripts\testing\check-all.ps1
.\scripts\testing\check-all.ps1 -Quick

# Backend
cd backend; go test ./...
cd backend; go test -tags=integration ./...
cd backend; go build ./cmd/server

# Frontend
cd frontend; npm run test:unit
cd frontend; npm run build

# NLP
cd nlp-service; pytest tests/ -v

# Isolated test stack
.\scripts\testing\start-test.ps1
.\scripts\testing\seed-test-data.ps1
.\scripts\testing\stop-test.ps1

# Canonical full regression
.\scripts\testing\run-full-test-cycle.ps1
```

## Commands

| Trigger | Action |
|---|---|
| `/kg-work` | Отдельный skill `.devin/skills/kg-work`. Основная проектная команда: прочитать `docs/AI_HANDOFF.md`, выбрать очередность по доске (есть непроверенная работа DeepSeek → сначала ревью; иначе — своя очередь «На Devin» сверху вниз). После записанного вердикта можно в той же сессии взять следующую задачу (решение 150). Самопроверка запрещена. По окончании обновить доску и `docs/AI_LOG.md`. |

## Priority

Resolve conflicts in this order:

1. Security
2. Correctness and data integrity
3. Performance
4. Convenience
