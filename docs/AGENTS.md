# AI-Assisted Development in Knowledge Graph

## Source of Truth

The authoritative rules for AI-assisted development are in [`.windsurfrules`](../.windsurfrules). This document is a short operational reference and must not override those rules.

## Active Tools and Roles

| Role | Tool | Scope |
|------|------|-------|
| Implementation agent | Devin | Implementation, verification, review of the other agent's work, audits |
| Implementation agent | DeepSeek (Harness) | Implementation, verification, review; strategic analysis |
| Browser advisor (no repo access) | any model via `.devin/prompts/` | Architecture, roadmap, prompt design — proposals verified against the code before adoption |
| Runtime semantic analysis | Python NLP service | Embeddings, keyword extraction, similarity, recommendations |

Cursor, Continue/Koda, GitHub Copilot, Windsurf, and Claude Code are not used in this repository anymore; their configuration was removed in AGENTS-1 (2026-11-28).

## Instruction Files

| File | Purpose |
|------|---------|
| [`.windsurfrules`](../.windsurfrules) | Normative project rules |
| [`../AGENTS.md`](../AGENTS.md) | Entry instruction read natively by both agents |
| [`.agents/skills/`](../.agents/skills) | Shared skills (kg-work, kg-backup, kg-regression, kg-graph-3d, kg-layers) |
| [`.devin/skills/knowledge-graph/SKILL.md`](../.devin/skills/knowledge-graph/SKILL.md) | Devin-specific navigation and workflow |
| [`.devin/prompts/MASTER_PROMPT.md`](../.devin/prompts/MASTER_PROMPT.md) | Master prompt for browser chats without repository access |
| [`.devin/prompts/ANALYSIS_PROMPT.md`](../.devin/prompts/ANALYSIS_PROMPT.md) | Strategic analysis prompt for architecture and roadmap |
| [`ARCHITECTURE_SUMMARY.md`](architecture/ARCHITECTURE_SUMMARY.md) | Architecture reference |
| [`TESTING.md`](operations/TESTING.md) | Test environments and commands |
| [`REGRESSION_TEST_PLAN.md`](operations/REGRESSION_TEST_PLAN.md) | Canonical regression sequence |
| [`../ROADMAP.md`](../ROADMAP.md) | Current roadmap |

## Shared Prompts

The `.devin/prompts/` directory contains reusable prompts for all AI agents:

- [`.devin/prompts/MASTER_PROMPT.md`](../.devin/prompts/MASTER_PROMPT.md) — paste at the start of implementation or review chats (English).
- [`.devin/prompts/MASTER_PROMPT_RU.md`](../.devin/prompts/MASTER_PROMPT_RU.md) — Russian master prompt for Russian-language chats.
- [`.devin/prompts/ANALYSIS_PROMPT.md`](../.devin/prompts/ANALYSIS_PROMPT.md) — strategic analysis and roadmap discussions.
- [`.devin/prompts/README.md`](../.devin/prompts/README.md) — how to use and maintain the prompts.

## Required Workflow

1. Read `.windsurfrules` and the relevant subsystem documentation.
2. Inspect existing implementation and nearby tests before changing code.
3. Follow Clean Architecture on the backend and FSD/Svelte 5 runes on the frontend.
4. Add regression coverage for discovered defects.
5. Run relevant tests after changes.
6. Use only the isolated test stack for E2E and BDD.
7. Never start the personal stack unless explicitly requested.
8. Never delete personal stack volumes without explicit approval and the required backup.

## Priority

1. Security
2. Correctness and data integrity
3. Performance
4. Convenience
