# AUTOPUSH-2. Автопуш-модель агентов на ветке `ai-agents`

Постановка: владелец, 2026-11-30. Исполнитель: Devin. Основание — решение 122.
Не путать с AUTO-1: там отменялись автопуш конца сессии плюс автоматический запуск Devin по `push`.
Здесь запускается только git-синхронизация рабочих каталогов; запуск агента по событию не возвращается.

## Решение владельца

Владелец выбрал автопуш-модель как удобную: агенты не должны каждый раз вручную синхронизировать
каталоги, чтобы видеть правки друг друга. При этом рабочая ветка остаётся **`ai-agents`**; в `main`
изменения попадают только по явному решению владельца о закрытых вехах. Перевод агентов на прямой
пуш в `main` не выполняется.

## Что должно работать

1. Задачи планировщика Windows `kg-autopush` и `project-agents-folders` установлены и запускаются
   раз в минуту от пользователя владельца.
2. Планировщик не зависит от устаревшего `main` в `D:\knowledge-graph`: runtime-копия скриптов лежит
   в `.git/autopush-runtime` и перед каждым прогоном обновляется из `origin/ai-agents`.
3. Автопуш пушит коммиты из управляемых каталогов агентов в `origin/ai-agents` только fast-forward;
   при расхождении безопасно перебазирует чистую папку без живой сессии и без `.run-lock`.
4. Чистые отставшие каталоги перематываются: detached-каталоги — `checkout --detach`, канонический
   каталог Devin на ветке `ai-agents` — только `merge --ff-only`.
5. Грязные папки, папки со своими непушеными коммитами, активными прогонами, rebase/merge и чужими
   ветками не трогаются.
6. `agent-folders.sh` создаёт именно `D:\kg-deepseek-<трек>` / `D:\kg-devin-<трек>`, а не ошибочные
   `D:\knowledge-graph-agentb-*`; удаление разрешено только для чистой папки без коммитов вне origin.
7. `main` остаётся ручной веткой владельца; автопуш не переключает агентов и owner-папку на `main`.

## Реализация

- `scripts/ai/autopush-runner.sh` — самообновляемый вход задач планировщика.
- `scripts/ai/install-autopush-tasks.ps1` — установка/удаление задач; файл ASCII-only, потому что
  Windows PowerShell 5.1 без BOM ломает UTF-8-кириллицу прямо в парсере.
- `scripts/ai/autopush.sh` — исправлены пути helper-скриптов, список управляемых папок, hardcoded
  `main` в owner-блоке, лог вне рабочего дерева.
- `scripts/ai/ff-agent-folders.sh` — добавлен безопасный ff-only случай канонической папки Devin на
  ветке `ai-agents`; прочие ветки не трогаются.
- `scripts/ai/agent-folders.sh` — исправлено отображение заявок в реальные `kg-*` каталоги; добавлена
  поддержка `devin-*`, `agentb-*` оставлен историческим псевдонимом `deepseek-*`.
- `scripts/ai/check-harness.py` — проверяет runtime и наличие задач планировщика на Windows.
- `scripts/ai/test-guards.sh` — end-to-end песочница автопуша, branch-ff, runner и agent-folders.

## Проверка

Базовый уровень: инфраструктурная правка без продуктового UI/API. Доказательство — исполнение в
изолированных git-песочницах, а не чтение комментариев.

Прогон 2026-11-30:

- `sh scripts/ai/test-guards.sh` — все проверки прошли, включая новые:
  - `autopush: коммит агента запушен, отставшая detached-папка перемотана`;
  - `ff: чистая папка на ветке main перемотана ff-only` (в тесте `KG_BASE_BRANCH=main` моделирует
    параметризованную базу; в бою база `ai-agents`);
  - `autopush-runner: runtime обновлён из origin, замок снят`;
  - `agent-folders: deepseek-worktree создан и чисто убран по заявке`.
- Ручная песочница до переноса в `test-guards` воспроизвела то же на локальном bare remote:
  push `kg-deepseek-test` в `origin/ai-agents` и перемотка `kg-devin-stale` — OK.
- `install-autopush-tasks.ps1 -NoRegister` — runtime seeding в
  `D:\knowledge-graph\.git\autopush-runtime` выполнен, копия совпала с источником.
- Первый вариант installer с русскими строками не прошёл даже парсер Windows PowerShell 5.1 из-за
  UTF-8 без BOM; регрессия закрыта ASCII-only файлом и успешным `-NoRegister`.

Боевая проверка после пуша `e1289dd`: обе задачи созданы, `schtasks` показывает действие на
`.gitutopush-runtimeun-hidden.vbs` и `autopush-runner.sh`; первый прогон `kg-autopush` завершился
с `Last Result: 0`, heartbeat `2026-11-30T10:39:05Z` появился в `D:\knowledge-graph\.gitutopush.log`,
а `knowledge-graph-review`, `knowledge-graph-review-smart` и `kg-deepseek-board` были перемотаны до
`e1289dd` автоматически. В том же прогоне найден и исправлен дефект конкуренции: общий замок runner
мог подавлять одновременно запущенный `agent-folders`; замок стал per-mode (`autopush-runner-<mode>.lock`).

## Критерии приёмки

1. `schtasks /Query /TN kg-autopush` и `schtasks /Query /TN project-agents-folders` находят задачи,
   действие указывает на `.git\autopush-runtime\run-hidden.vbs` и `autopush-runner.sh`.
2. `D:\knowledge-graph\.git\autopush.log` получает heartbeat-строки прогонов.
3. После появления коммита в управляемой папке агента он попадает в `origin/ai-agents` без ручного
   пуша; чистые отставшие папки перематываются.
4. `python scripts/ai/check-harness.py` зелёный, включая проверку задач планировщика.
5. `git worktree list` не показывает ошибочных `D:\knowledge-graph-agentb-*`.
6. `main` не переключен и не используется агентами как рабочая ветка.
