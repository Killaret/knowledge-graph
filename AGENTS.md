# Knowledge Graph — точка входа для агентов

Указатель, а не свод правил. Правила живут в перечисленных ниже файлах и дублировать их здесь нельзя: копия разойдётся с оригиналом.

## Читать перед любой работой

1. [`.windsurfrules`](.windsurfrules) — единственный нормативный источник: архитектура, безопасность, тестирование, язык, Docker, сохранность данных. Имя файла историческое, правила распространяются на всех агентов.
2. [`docs/AI_AGENT_PROTOCOL.md`](docs/AI_AGENT_PROTOCOL.md) — распределение ролей и порядок передачи работы.
3. [`docs/AI_HANDOFF.md`](docs/AI_HANDOFF.md) — что сейчас в работе и чья очередь.
4. [`docs/DECISIONS.md`](docs/DECISIONS.md) — решения владельца: что решили, когда и где разбор.
5. [`docs/PROJECT_REVIEW_AI_AGENTS.md`](docs/PROJECT_REVIEW_AI_AGENTS.md) — состояние проекта, недавние правки, известные риски.

Пункты 2–5 живут в ветке `ai-agents` и читаются в каталоге DeepSeek `D:\knowledge-graph-review` после синхронизации с `origin/ai-agents` (карта — [`docs/agents/WORKTREES.md`](docs/agents/WORKTREES.md), решение 111). Сессия открыта в каталоге владельца на `main` — доска там может отставать: сказать об этом и читать из своего каталога.

По теме задачи дополнительно: [`docs/architecture/ARCHITECTURE_SUMMARY.md`](docs/architecture/ARCHITECTURE_SUMMARY.md), [`docs/operations/TESTING.md`](docs/operations/TESTING.md), [`docs/operations/REGRESSION_TEST_PLAN.md`](docs/operations/REGRESSION_TEST_PLAN.md), [`docs/operations/BACKUP.md`](docs/operations/BACKUP.md), [`docs/operations/ARGOS.md`](docs/operations/ARGOS.md).

Актуальный аудит обвязки и цепочки верификации — [`docs/agents/AI_PROCESS_AUDIT.md`](docs/agents/AI_PROCESS_AUDIT.md).

## Роль DeepSeek

DeepSeek: постановки задач, документация, конфигурация агентов, верификация на живом стеке и ревью чужих изменений. Реализацию кода ведёт Devin. Подробности и исключения — в протоколе.

## Обязательное в этом репозитории

- **Коммиты** — каждый агент под своим именем, точные подписи — в [протоколе](docs/AI_AGENT_PROTOCOL.md). Чужая работа коммитится **с подписью настоящего автора**, а не под своей с трейлером `Co-Authored-By`: трейлер говорит «участвовал», а не «написал». Подпись из этого файла подставлять нельзя — этот файл читают все агенты.
- **Ветки** — ветка `ai-agents` общая; одна сессия — один каталог, захват через `session-claim` и маркер держателя на доске (модель — [`docs/agents/WORKTREES.md`](docs/agents/WORKTREES.md), WORKTREES-3). Перед началом работы `git status`: правящиеся файлы чужие.
- **Пуш** — свою работу коммитить и пушить в `ai-agents` без вопроса владельцу (решение 109); условия — [`docs/agents/WORKTREES.md`](docs/agents/WORKTREES.md), раздел «Ветки». `main`, слияния и `--force` — только владелец.
- **Свидетельства** — при ручной проверке заполняется поле «Screenshot / Logs» в [`docs/agents/MANUAL_TEST_FEEDBACK.md`](docs/agents/MANUAL_TEST_FEEDBACK.md).
- **Personal-стек** — не запускается без явной просьбы. Команды, способные уничтожить его тома, блокируются хуком [`scripts/devops/guard-personal-data.py`](scripts/devops/guard-personal-data.py), пока нет свежего бэкапа.
- **Изменил норму — обнови производные.** `.windsurfrules` → `.devin/skills/knowledge-graph/SKILL.md` и оба мастер-промпта в `.devin/prompts/`.

## Слэш-команды проекта

- `/kg-work` — прочитать [`docs/AI_HANDOFF.md`](docs/AI_HANDOFF.md) и сделать свою часть. Режим выбирается автоматически: есть непроверенная работа Devin — ревью, нет — своя очередь. Замечания пишутся в [`docs/tasks/`](docs/tasks), а не в чат.
- `/kg-backup`, `/kg-graph-3d`, `/kg-layers`, `/kg-new-chat`, `/kg-regression` — проектные скиллы ниже, по имени. Те же команды есть у Devin (SKILLS-AUDIT-1).

Префикс `kg-` обязателен для новых команд: без него имя сталкивается со встроенными.

## Проектные скиллы

Хранятся в одном экземпляре в [`.devin/skills/`](.devin/skills), в `.agents/skills/` и `.claude/skills/` — указатели на них.

- `kg-graph-3d` — [подсистема 3D и её ловушки](.devin/skills/kg-graph-3d/SKILL.md)
- `kg-regression` — [тест-стек и полный цикл](.devin/skills/kg-regression/SKILL.md)
- `kg-backup` — [сохранность данных Personal-стека](.devin/skills/kg-backup/SKILL.md)
- `kg-layers` — [границы слоёв](.devin/skills/kg-layers/SKILL.md)
- `kg-new-chat` — [пора ли новая сессия и передача дел](.devin/skills/kg-new-chat/SKILL.md)
- `kg-board` — сводка доски из `origin/ai-agents`
- `kg-check` — [проверка обвязки агентов](.devin/skills/kg-check/SKILL.md)
- `kg-check-harness` — [проверка обвязки агентов](.devin/skills/kg-check-harness/SKILL.md)
- `kg-harness` — [установка и плагины DeepSeek Harness desktop](.devin/skills/kg-harness/SKILL.md)
- `kg-work` — [прочитать доску и сделать свою часть](.devin/skills/kg-work/SKILL.md)
- `knowledge-graph` — [базовый workflow Devin](.devin/skills/knowledge-graph/SKILL.md)
- `verify-by-spec` — [доказательное тестирование по спецификации](.devin/skills/verify-by-spec/SKILL.md)
- `collab` — [формат взаимодействия и ревью](.devin/skills/collab/SKILL.md)
- `ux-principles` — [оценка интерфейсов и потоков](.devin/skills/ux-principles/SKILL.md)

Правила написания новых — в [протоколе](docs/AI_AGENT_PROTOCOL.md), раздел «Как писать скиллы». Коротко: скилл пишется задним числом, обязан ссылаться на реальные артефакты и не дублирует норму.

## Команды

Канонический список — [`COMMANDS.md`](COMMANDS.md) и раздел Common Commands в [`.windsurfrules`](.windsurfrules). Разрешения на прогон тестов уже выданы в [`.claude/settings.json`](.claude/settings.json).
