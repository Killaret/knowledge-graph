# SKILLS-TEXT-1. Остатки ролей и ссылок в скиллах после OVERLAY-1

Постановка: DeepSeek, 2026-11-30, по пост-проверке OVERLAY-1 (ревью №24) —
[`OVERLAY-1-review-findings.md`](OVERLAY-1-review-findings.md), раздел «Пост-проверка». Исполнитель: Devin. Ревью: DeepSeek.

Три точечные правки, оставшиеся после приёмки набора скиллов:

1. `.devin/skills/kg-backup/SKILL.md:44` — «У Claude Code стоит хук `PreToolUse`, вызывающий
   `scripts/devops/guard-personal-data.py`». Claude Code выведен из контура (OVERLAY-1); назвать
   сторожа без привязки к нему: «к командам, способным уничтожить данные, подключён сторож
   `scripts/devops/guard-personal-data.py` — он отказывает без свежего бэкапа». Подключение самого
   сторожа к DeepSeek Harness сюда не входит (решение владельца).
2. `.devin/skills/kg-new-chat/SKILL.md:12` — в списке источников назван
   `.claude/commands/kg-work.md`, удалённый в `67ecbc3`; оставить живой источник `../kg-work/SKILL.md`.
3. `scripts/ai/session-claim.sh:190,202,212` — «сказать владелецу» → «сказать владельцу»
   (падеж; три вхождения после механической замены «аналитик» → «владелец»).

## Критерии приёмки

1. `python scripts/ai/check-skills.py` — код 0.
2. `Select-String` по `scripts/` и `.devin/skills/` не находит «владелецу» и живых ссылок на
   `.claude/commands/`.
3. `sh scripts/ai/test-guards.sh` — зелёный (затронут `session-claim.sh`, его сообщения в песочнице).
4. Канон скилла в одном экземпляре, нормы не дублируются.

## Не входит

- Подключение `guard-personal-data.py` к DeepSeek Harness — решение владельца.
- `SKILLS-GUARD-1` — сторож расхождений скиллов, решение владельца.
