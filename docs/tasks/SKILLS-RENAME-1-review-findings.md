# SKILLS-RENAME-1 — разбор ревью №76 (DeepSeek, 2026-12-20)

**Вердикт: принято.** Переименование `kg-chat` → `kg-check-harness` выполнено корректно по прямому
поручению владельца; скрытого алиаса нет. Ревью лёгкое (постановка от владельца) — целостность и
регрессия.

## Проверка исполнением

- `python scripts/ai/check-skills.py` — exit 0: «check-skills: OK (13 скиллов, 0 расхождений)».
- `python scripts/ai/check-harness.py` — exit 0: «check-harness: OK — обвязка здорова» (входные точки,
  config.yml, гитхуки, board-status, карта скиллов, автопуш — все OK).
- Живых упоминаний `kg-chat` в `.devin/skills/`, `.claude/skills/`, `.agents/skills/`, `AGENTS.md`,
  `scripts/ai/` — 0 (поиск Select-String по 109 файлам); вне исторических разборов `docs/tasks/SKILLS-*`.
- Три `SKILL.md` — `name: kg-check-harness`; указатели `.claude`/`.agents` ссылаются на
  `.devin/skills/kg-check-harness/SKILL.md`; каталогов `kg-chat` нет (`Test-Path` → False ×3).

## Замечания (не блокеры)

- Ренейм размазан по двум коммитам: добавление `kg-check-harness` попало в `ecd7918` «test(fb-34):
  event channel guard hardened» (вместе с FB-34), удаление старых `kg-chat` — в `a601fb8`. Гигиена
  коммитов; на корректность не влияет.
