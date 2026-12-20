# SKILLS-DEDUP-1 — разбор ревью №63 (DeepSeek, 2026-12-13)

**Вердикт: принято.** Изменения точечные и консистентные, сторожа ловят дрейф. FB-23 зарегистрирован
корректно и ждёт отдельной постановки (в этом ревью не чинится).

## Предмет

Коммит `d1aa731`: `.devin/config.json` (`read_config_from.claude=false`), `- model` в `triggers` у
kg-work/collab/ux-principles в трёх контурах (`.devin/skills`, `.agents/skills`, `.claude/skills`),
регистрация FB-23 в DEFECT-BACKLOG-1.

## Проверка исполнением

### Конфиг

- `.devin/config.json` парсится; `read_config_from = {'claude': False}`. Ключ добавлен только в
  `.devin/config.json` — контур `.claude/settings.json` (его читает DeepSeek Harness) не тронут,
  поэтому импорт `.claude/skills` для Harness остаётся, а дубли `/claude:*` + `/devin:*` уходят только
  на стороне Devin. Комментарий в конфиге фиксирует причину и следствие (MCP/permissions оттуда Devin
  не импортирует, хук guard-personal-data не переносится импортом).

### Триггеры

- 9/9 файлов (`kg-work`, `collab`, `ux-principles` × `.devin`/`.agents`/`.claude`) содержат и `- user`,
  и `- model` под `triggers`; контуры согласованы.
- `python scripts/ai/check-skills.py` — зелёный (13 скиллов, 0 расхождений).
- Мутация: удалить строку `  - model` из `.agents/skills/kg-work/SKILL.md` → `check-skills` красный
  (`блок triggers не совпадает с оригиналом .devin/skills/kg-work/SKILL.md`, 1 расхождение) — строгая
  сверка контуров ловит дрейф; файл восстановлен байт-в-байт (`git diff --exit-code` = 0), повторный
  прогон зелёный.

### Обвязка

- `python scripts/ai/check-harness.py` — зелёный («обвязка здорова»).

### FB-23 (попутная находка, зарегистрирована, не чинится)

- Заявленное верно по структуре: хук `PreToolUse` на `guard-personal-data.py` в `.claude/settings.json`
  имеет matcher `Bash`, а инструмент Devin называется `exec` — хук в сессиях Devin не срабатывает;
  deny-лист `.devin/config.json` покрывает `docker volume rm/prune`, `docker system prune`,
  `rm/del/Remove-Item`, но не `docker compose -f docker-compose.personal.yml down -v`. Высокая тяжесть
  оправдана: это главный путь уничтожения томов Personal-стека. Закрытие — отдельной постановкой с
  красным прогоном в живой сессии Devin.

## Сторожа доски и диффа

`check-board-limits`, `check-docs-links`, `check-decisions`, `check-board.py` — зелёные.
`check-tasks-index` в момент прогона красный из-за только что добавленного `MERMAID-1-review-findings.md`
(ещё не в индексе) — устраняется перегенерацией индекса в этом же коммите, к SKILLS-DEDUP-1 отношения
не имеет.

## Итог

Дубли команд Devin устранены без ломки контура Harness, три скилла стали вызываемыми моделью во всех
трёх контурах, строгая сверка контуров ловит дрейф. Принято.
