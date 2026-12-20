# SKILLS-DEDUP-1. Дубли команд в Devin и недоступность kg-work/collab/ux-principles для модели

**Статус:** на ревью у DeepSeek
**Исполнитель:** Devin
**Заказчик:** владелец, прямое поручение в чате 2026-12-13 («чини config.json сам, и триггеры тоже сам»)

## Жалоба владельца

1. В пикере команд Devin Desktop каждая проектная команда видна дважды: `/claude:kg-chat` и `/devin:kg-chat` и т.п.
2. Devin периодически отвечает, что `kg-work` «не зарегистрирован».
3. `/kg-new-chat` вместо передачи дел начинает проверять обвязку целиком — «как будто вообще другая команда».

## Диагноз (воспроизведено)

### 1. Дубли — импорт совместимости `.claude/skills`

Проект держит три контура скиллов: канон в `.devin/skills/`, указатели в `.agents/skills/` и `.claude/skills/`.
Devin сканирует все три: `.agents` и `.devin` — нативные площадки (между собой дедуплицируются —
доказательство: `knowledge-graph` живёт ровно в этих двух местах и виден ровно один раз), а `.claude/skills`
подхватывается импортом совместимости `read_config_from.claude` (default `true`) как отдельное пространство
имён. Поведение задокументировано в changelog Devin: «When the same skill name is loaded from more than one
location, each copy now surfaces with a location prefix (`/agents:foo`, `/claude:foo`)».

Контур `.claude/skills` нужен DeepSeek Harness (сторож `check-skills.py`, раздел 4б), удалять нельзя.
Побочный эффект: голых команд `/kg-work` в пикере нет вовсе — а именно голую `/kg-work` скилл kg-new-chat
велит вводить первой фразой новой сессии.

### 2. «Не зарегистрирован» — triggers без model

Воспроизведено исполнением из живой сессии: вызов `skill(kg-work)` → `Skill "kg-work" not found`.
Причина: у `kg-work`, `collab`, `ux-principles` во frontmatter `triggers: [user]` без `model`.
Документированная семантика Devin: `user` — только слэш-команда, `model` — агент может вызвать сам;
без ключа — оба. Остальные девять скиллов имеют `user`+`model` или не имеют ключа вовсе. При этом
`collab` («применяется при каждом нетривиальном взаимодействии») и `ux-principles` («применяется при
оценке UI») по описанию задуманы автономно вызываемыми — конфигурация противоречит замыслу. Нормы проекта
про `triggers` нет — поле добавлялось ad hoc.

### 3. kg-new-chat «проверяет обвязку» — следствие п. 2

Шаг 3.1 передачи дел kg-new-chat говорит «закоммитить и запушить по kg-work, шаг 5». Модель вызывает
`kg-work` → «not found» → импровизирует, читая файлы обвязки и сторожа, — со стороны выглядит как полная
проверка обвязки. Второй возможный канал: сходство имён `kg-chat`/`kg-new-chat` при model-триггере обоих.
Транскрипт той сессии не сохранён — механизм записан как гипотеза; оба канала закрываются этой правкой.

## Решение

1. `.devin/config.json` — `read_config_from.claude: false`. Влияние только на Devin: DeepSeek Harness этот
   файл не читает. Потери проверены: `CLAUDE.md` — указатель на AGENTS.md (импортируется по agents_standard),
   MCP-серверов в `.claude/settings.json` нет, permissions оттуда Devin не импортирует, хук
   `guard-personal-data` в Devin не срабатывает и сейчас (matcher `Bash`, а инструмент шелла в Devin — `exec`,
   подтверждено таблицей матчеров в документации lifecycle-hooks). После правки в пикере остаются голые
   `/kg-work`, `/kg-chat` и т.д. без префиксов.
2. `triggers` += `model` у `kg-work`, `collab`, `ux-principles` — канон `.devin/skills/` и оба контура
   указателей (строгая сверка frontmatter в check-skills обязывает держать их одинаковыми).

## Проверка

- YAML обоих вариантов frontmatter парсится (`yaml.safe_load`) — до правки.
- Скрипт правки прогнан на песочнице: 9 файлов, вставка только во frontmatter, повторный прогон идемпотентен.
- `python scripts/ai/check-skills.py` после правки — зелёный.
- Мутация: удаление `- model` из одного указателя — check-skills красный (строгая сверка triggers); восстановлено.
- `python scripts/ai/check-harness.py` — зелёный.
- `.devin/config.json` парсится `json.load`.
- Живая приёмка — владельцем в новой сессии Devin: в пикере нет `/claude:*` дублей, `skill(kg-work)` вызывается.

## Попутная находка

FB-23 в DEFECT-BACKLOG-1: в Devin `guard-personal-data` не срабатывает никогда (matcher `Bash` ≠ `exec`),
а deny-лист `.devin/config.json` не покрывает `docker compose ... down -v` — условная защита Personal-стека
в контуре Devin отсутствует. Не исправлялось — зафиксировано в реестре.
