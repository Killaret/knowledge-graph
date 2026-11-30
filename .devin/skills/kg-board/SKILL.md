---
name: kg-board
description: "Сводка доски из origin/ai-agents — «что на доске», «чья очередь», «что просрочено», поиск по архиву доски: node scripts/testing/board-status.mjs, очереди по держателям, сроки, предупреждения давности."
triggers:
  - user
  - model
---

# Skill: kg-board — сводка доски

Команда: `node scripts/testing/board-status.mjs .` — доска читается из `origin/ai-agents` после fetch, не из рабочей копии. Флаги: `--no-fetch` (офлайн), `--today=YYYY-MM-DD` (дата для проверок давности), `--archive <слова>` (поиск по архиву доски), `--board=<файл>` (другая доска).

Первая строка — источник и хеш; предупреждение «fetch не удался» означает устаревший origin. Дальше: держатели строк с просрочкой по срокам решения 112, очереди бэклога по держателям, давность маркеров «Прочитано». Лимиты доски и словарь статусов проверяет `node scripts/testing/check-board-limits.mjs .`; целостность — `python scripts/ai/check-board.py`.

Правила доски — `docs/AI_AGENT_PROTOCOL.md` и шапка `docs/AI_HANDOFF.md`; скилл их не дублирует.
