# Карта скиллов Knowledge Graph

Оригиналы хранятся здесь, в `.devin/skills/`; `.agents/skills/` и `.claude/skills/` — указатели. Согласованность проверяет `python scripts/ai/check-skills.py`. Правила написания новых скиллов — в `docs/AI_AGENT_PROTOCOL.md`, раздел «Как писать скиллы».

## Процессные

- [kg-work](kg-work/SKILL.md) — прочитать доску и сделать свою часть: ревью или своя очередь
- [kg-new-chat](kg-new-chat/SKILL.md) — пора ли новая сессия и как передать дела
- [collab](collab/SKILL.md) — мнение перед работой, таблица «спросить или решать», формат ревью с приоритетами
- [verify-by-spec](verify-by-spec/SKILL.md) — доказательное тестирование по спецификации
- [kg-board](kg-board/SKILL.md) — сводка доски из `origin/ai-agents`: очереди, просрочка, архив
- [kg-check](kg-check/SKILL.md) — проверка обвязки: входные точки, хуки, карта скиллов
- [kg-check-harness](kg-check-harness/SKILL.md) — проверка обвязки агентов: входные точки, config.yml, гитхуки, сводка доски, карта скиллов
- [kg-harness](kg-harness/SKILL.md) — DeepSeek Harness desktop на машине владельца: плагины, ловушки запуска, crash-логи

## Проектные ловушки

- [knowledge-graph](knowledge-graph/SKILL.md) — базовый workflow Devin, производная норм
- [kg-graph-3d](kg-graph-3d/SKILL.md) — подсистема 3D и её ловушки
- [kg-regression](kg-regression/SKILL.md) — тест-стек и полный регрессионный цикл
- [kg-backup](kg-backup/SKILL.md) — сохранность данных Personal-стека
- [kg-layers](kg-layers/SKILL.md) — границы слоёв

## Оценка

- [ux-principles](ux-principles/SKILL.md) — оценка интерфейсов и потоков по Шнайдерману, Рамсу, Нильсену
