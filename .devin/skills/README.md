# Карта скиллов Knowledge Graph

Оригиналы хранятся здесь, в `.devin/skills/`; `.agents/skills/` и `.claude/skills/` — указатели. Согласованность проверяет `python scripts/ai/check-skills.py`. Правила написания новых скиллов — в `docs/AI_AGENT_PROTOCOL.md`, раздел «Как писать скиллы».

## Процессные

- [kg-work](kg-work/SKILL.md) — прочитать доску и сделать свою часть: ревью или своя очередь
- [kg-new-chat](kg-new-chat/SKILL.md) — пора ли новая сессия и как передать дела
- [collab](collab/SKILL.md) — сводка изменений, мнение перед работой, «спросить или решать», формат ревью
- [verify-by-spec](verify-by-spec/SKILL.md) — доказательное тестирование по спецификации

## Проектные ловушки

- [knowledge-graph](knowledge-graph/SKILL.md) — базовый workflow Devin, производная норм
- [kg-graph-3d](kg-graph-3d/SKILL.md) — подсистема 3D и её ловушки
- [kg-regression](kg-regression/SKILL.md) — тест-стек и полный регрессионный цикл
- [kg-backup](kg-backup/SKILL.md) — сохранность данных Personal-стека
- [kg-layers](kg-layers/SKILL.md) — границы слоёв

## Оценка

- [ux-principles](ux-principles/SKILL.md) — оценка интерфейсов и потоков по Шнайдерману, Рамсу, Нильсену
