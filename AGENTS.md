# Knowledge Graph — входная инструкция для агентов

Указатель, а не свод правил. Правила живут в перечисленных ниже файлах и дублировать
их здесь нельзя: копия разойдётся с оригиналом. Этот файл читается обоими агентами
нативно (Devin и DeepSeek Harness оба загружают `AGENTS.md` в контекст).

## Читать перед любой работой

1. [`.windsurfrules`](.windsurfrules) — единственный нормативный источник: архитектура,
   безопасность, тестирование, язык, Docker, сохранность данных. Имя файла историческое,
   правила распространяются на всех агентов.
2. [`docs/AI_AGENT_PROTOCOL.md`](docs/AI_AGENT_PROTOCOL.md) — распределение ролей и
   порядок передачи работы.
3. [`docs/AI_HANDOFF.md`](docs/AI_HANDOFF.md) — что сейчас в работе и чья очередь.
4. [`docs/DECISIONS.md`](docs/DECISIONS.md) — решения владельца.
5. [`docs/PROJECT_REVIEW_AI_AGENTS.md`](docs/PROJECT_REVIEW_AI_AGENTS.md) — состояние
   проекта, недавние правки, известные риски.

По теме задачи дополнительно: [`docs/architecture/ARCHITECTURE_SUMMARY.md`](docs/architecture/ARCHITECTURE_SUMMARY.md),
[`docs/operations/TESTING.md`](docs/operations/TESTING.md),
[`docs/operations/REGRESSION_TEST_PLAN.md`](docs/operations/REGRESSION_TEST_PLAN.md),
[`docs/operations/BACKUP.md`](docs/operations/BACKUP.md).

Актуальный аудит обвязки — [`docs/agents/AI_PROCESS_AUDIT.md`](docs/agents/AI_PROCESS_AUDIT.md).
Устройство обвязки и вводный курс по ней — [`docs/agents/SCAFFOLDING.md`](docs/agents/SCAFFOLDING.md).

## Участники

| Участник | Доступ | Роль |
|---|---|---|
| Человек | всё | Решения по продукту, приоритеты, merge/push; пишет код как третий автор |
| Devin (Cognition) | локальный, полный | Реализация, верификация, ревью чужой работы |
| DeepSeek (Harness) | локальный, полный | Реализация, верификация, ревью чужой работы; стратегия и анализ |

Разделяет агентов не возможность, а **позиция в задаче**: кто пишет — тот не проверяет.

## Обязательное в этом репозитории

- **Коммиты** — каждый агент под своим именем, точные подписи — в
  [протоколе](docs/AI_AGENT_PROTOCOL.md). Чужая работа коммитится с подписью настоящего
  автора; трейлер `Co-Authored-By` авторства не заменяет.
- **Ветки** — одна ветка, один агент. Перед началом работы `git status`: правящиеся
  файлы чужие.
- **Свидетельства** — при ручной проверке заполняется поле «Screenshot / Logs» в
  [`docs/agents/MANUAL_TEST_FEEDBACK.md`](docs/agents/MANUAL_TEST_FEEDBACK.md).
- **Personal-стек** — не запускается без явной просьбы. Деструктивные команды против
  его томов блокируются хуком у Devin и обязаны проверяться вручную у DeepSeek —
  свежий непустой бэкап или отказ, см. скилл `kg-backup`.
- **Изменил норму — обнови производные.** `.windsurfrules` →
  `.devin/skills/knowledge-graph/SKILL.md` и оба мастер-промпта в `.devin/prompts/`.

## Команда входа

`/kg-work` — прочитать [`docs/AI_HANDOFF.md`](docs/AI_HANDOFF.md) и сделать свою часть.
Режим выбирается автоматически: есть непроверенная работа другого агента — ревью,
нет — своя очередь. Замечания пишутся в [`docs/tasks/`](docs/tasks), а не в чат.
Скилл общий для обоих агентов и лежит в [`.agents/skills/kg-work/`](.agents/skills/kg-work/SKILL.md).

## Проектные скиллы

Общие скиллы — в [`.agents/skills/`](.agents/skills) (читаются обоими агентами):

- `kg-work` — точка входа, режимы, закрытие сессии
- `kg-graph-3d` — подсистема 3D и её ловушки
- `kg-regression` — тест-стек и полный цикл
- `kg-backup` — сохранность данных Personal-стека
- `kg-layers` — границы слоёв

Devin-специфичный — `.devin/skills/knowledge-graph/` (навигация, task routing).

Правила написания новых — в [протоколе](docs/AI_AGENT_PROTOCOL.md), раздел
«Как писать скиллы». Коротко: скилл пишется задним числом, обязан ссылаться на
реальные артефакты и не дублирует норму.

## Команды

Канонический список — [`COMMANDS.md`](COMMANDS.md) и раздел Common Commands в
[`.windsurfrules`](.windsurfrules).
