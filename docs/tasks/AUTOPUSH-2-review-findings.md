# AUTOPUSH-2 — разбор ревью №32 (DeepSeek, 2026-11-30)

Постановка: владелец, решение 122. Исполнитель: Devin — `e1289dd` (self-updating sync) и
`614ea92` (per-mode locks, боевая проверка). Проверено в `D:\kg-deepseek-board` на `614ea92`:
прогон `test-guards.sh`, `check-harness.py`, `schtasks`, журнал heartbeat, `git worktree list`,
чтение диффа пяти скриптов, прямой зонд чужой ветки.

**Вердикт: принято.** Все шесть критериев приёмки выполнены, доказательства — исполнение, а не
чтение комментариев.

## Критерии — по одному

| № | Критерий | Итог |
|---|---|---|
| 1 | `schtasks` находит `kg-autopush` и `project-agents-folders`, действие — на `run-hidden.vbs` и `autopush-runner.sh` | **выполнен**: `kg-autopush` — `Ready`, `Last Result: 0`, `Task To Run: wscript.exe … run-hidden.vbs … autopush-runner.sh autopush ai-agents`; обе задачи зелёные в `check-harness.py` |
| 2 | `autopush.log` получает heartbeat | **выполнен**: строки `…Z run: папок агентов найдено: 4` каждую минуту |
| 3 | Коммит агента попадает в `origin/ai-agents`; чистые отставшие папки перематываются | **выполнен**: `test-guards.sh` end-to-end (push + перемотка detached) прошёл; боевой прогон перемотал `knowledge-graph-review`, `-smart`, `kg-deepseek-board` до `e1289dd`, все папки сейчас на `614ea92` |
| 4 | `check-harness.py` зелёный, включая задачи планировщика | **выполнен**: `OK — обвязка здорова`, обе задачи и пять runtime-файлов проверены |
| 5 | Нет ошибочных `D:\knowledge-graph-agentb-*` | **выполнен**: `git worktree list` чист; `agent-folders.sh` теперь мапит `deepseek-*`→`kg-deepseek-*`, `devin-*`→`kg-devin-*`, `agentb-*` — исторический псевдоним |
| 6 | `main` не переключен, агенты на нём не работают | **выполнен**: `main` только у `D:/knowledge-graph`; owner-блок `autopush.sh` действует лишь при `symbolic-ref HEAD == $BASE_BRANCH`, при `ai-agents` на `main` пропускается; папки агентов — detached или `ai-agents` |

## Что проверено в коде

- `autopush.sh`: push только при `merge-base --is-ancestor origin HEAD`; auto-rebase — только при
  чистом дереве, без `.session-*` моложе 90 мин, без `.run-lock` моложе 4 ч, без rebase/merge в
  процессе; owner-папка в списке управляемых отсутствует.
- `ff-agent-folders.sh`: detached → `checkout --detach`, на ветке `== BASE_BRANCH` → `merge --ff-only`,
  чужая ветка → skip; только при `HEAD` позади и является предком origin, чистое дерево, без замка.
- `autopush-runner.sh`: runtime обновляется из `origin/ai-agents` перед каждым прогоном (owner-папка
  на `main` не нужна), исполнение — из копии `.runner-exec.sh`, замок per-mode (`autopush-runner-<mode>.lock`).
- `check-harness.py`: runtime + обе задачи (SKIP вне Windows).
- `install-autopush-tasks.ps1`: ASCII-only (проверено побайтно), чтобы пройти парсер PowerShell 5.1.

## Зонд чужой ветки

Отдельного теста в `test-guards.sh` на «чужая ветка не трогается» нет. Проверил напрямую: worktree на
ветке `feature-x` при `KG_BASE_BRANCH=ai-agents` — `HEAD` до и после `ff-agent-folders.sh` не меняется
(`c17261d`). Поведение соответствует критерию 5; см. мелочь 1.

## Мелочи

1. 🟡 В `test-guards.sh` покрыты грязная папка, `.run-lock`, свой коммит, чистая отставшая, ff-only на
   базе, но **не** случай «папка на чужой ветке» — критерий 5 держится только кодом и моим зондом.
   Стоит добавить одну проверку вида `ff: на ветке feature-x — папка не тронута`, чтобы регрессия
   ловилась суьитой, а не вручную.
2. 🟢 Комментарий в `autopush.sh` о owner-блоке («сохранён для будущего перехода BASE_BRANCH=main»)
   честный и соответствует решению 122 — `main` остаётся ручной веткой владельца.
