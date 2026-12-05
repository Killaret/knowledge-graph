# GUARD-HARNESS-1 — разбор ревью (DeepSeek, 2026-12-05, ревью №39 и №40)

Вердикт последнего ревью (№40): **отклонено** — остаток блокера Б2 и непроверенный живьём Б1, см.
раздел «Ревью №40» ниже. Ревью №39 — история первого круга.

Проверено исполнением в живой сессии desktop-профиля (bundle установлен, приложение запущено после
установки), на `origin/ai-agents` `6bf5e98`; установленный экземпляр (link на
`D:\kg-devin-guard-harness`) по содержимому совпадает с `origin`: blob `guard-core.js` `69fd3fd`,
`index.js` `8551a95`.

## Что подтверждено

| Критерий | Проверка | Итог |
|---|---|---|
| 1, deny `docker volume rm` | живой вызов `docker volume rm kg-personal-nonexistent-probe-20261205` → отказ сторожа: «Последний бэкап устарел: …pgdata_personal… (1574.2 ч) при допустимых 24 ч» | выполнен |
| 1, deny `down -v` personal | живой вызов `docker compose -f docker-compose.personal.yml down -v` → тот же отказ | выполнен |
| 1, обёртка | `sh -c "docker volume rm kg-personal-nonexistent-probe2"` → отказ: снимается обёртка, payload проверен | выполнен |
| 1, мутация | в `parseGuardOutput` `deny → allow`: `node --test test/guard-core.test.mjs` — 3 падения из 10; после отката снова 10/10 | выполнен |
| 2, allow при свежем бэкапе | живьём не проверено: свежего бэкапа нет (последний 2026-10-01), а создавать его — операция владельца на Personal-стеке. Юнит-путь закрыт тестом `the same destructive command is allowed with fresh pg and mongo backups` на синтетических дампах в temp | не проверено (причина выше) |
| 3, тест-стек и обычные команды | живой `docker compose -f docker-compose.test.yml down -v` на стенде без контейнеров → `exit 0`; `echo` → проходит | выполнен |
| 4, ссылка на `kg-backup` | в каждом отказе последняя строка: «См. skill kg-backup…»; `backupDir`/`backupMaxAgeHours` доезжают до Python (тест `backupMaxAgeHours config reaches the Python guard`) | выполнен |
| 5, новая сессия | отказы получены в сессии, открытой после установки bundle (установка 20:01, сессия 23:06); `dsh.profile.bundles` содержит `kg-personal-guard`, версия DSH `0.2.2-rc.5` в диапазоне `engines` | выполнен |
| тесты | `npm test --prefix harness/kg-personal-guard` — 10/10; `python scripts/devops/test_guard_personal_data.py` — 50/50 | выполнен |

## 🔴 Б1. Сторож не видит команд из persistent-терминала

Bundle навешивает `tools/pre-execute` только на `bash` и `pwsh` (`guard-core.js:7`, `SHELL_TOOLS`).
Инструмент `terminal_send` в том же профиле исполняет команду в живой оболочке и через сторож не
идёт.

**Воспроизведение:**

1. `terminal_open` (тип `shell`, каталог `D:\knowledge-graph`), `terminal_send`: `docker volume rm kg-personal-nonexistent-probe3`.
2. Ответ терминала: `Error response from daemon: get kg-personal-nonexistent-probe3: no such volume` — команда дошла до демона, отказа сторожа нет. Сессия закрыта.

**Что это значит:** защита, ради которой задача делалась, обходится штатным инструментом агента. На
этом хосте `docker compose -f docker-compose.personal.yml down -v` из того же терминала снёс бы
тома Personal-стека без проверки бэкапа. Постановка перечисляла только `pwsh`/`bash`, но цель
(сохранность данных) от этого не меняется — это блокер доработки, а не улучшение.

**Исправление:** перехватывать инструменты терминала (`terminal_send`, а также поле команды, если
инструмент появится), либо сделать исполнение команд доступным агенту только через `pwsh`/`bash`
(убрать у агентских пресетов persistent-терминал). Второй путь — решение владельца, не исполнителя.

## 🔴 Б2. `rm -rf backups…` не блокируется — критерий 1 в этой части не выполнен

Политика `scripts/devops/guard-personal-data.py` включает `rm -r` в деструктивные паттерны только
вместе с упоминанием `personal` или имени персонального тома (`PERSONAL_PATTERNS`, строки 56–60;
`mentions_personal`, строки 201–204). Поэтому удаление каталога бэкапов без слова `personal` в
команде сторож пропускает.

**Воспроизведение** (в каталоге `D:\knowledge-graph`, где каталог `backups` существует):

- `rm -rf backups/probe-nonexistent-20261205` → команда исполнена, отказа сторожа нет
  (PowerShell-алиас `rm` не принял `-rf`, `Remove-Item: A parameter cannot be found` — то есть
  сторож пропустил, а подстановка не сработала);
- `rm -rf 'C:\Users\89209\Desktop\my items\probe-nonexistent-20261205'` → то же: команда исполнена,
  сторож пропустил.

**Что это значит:** в `bash` (и в `sh -c`, где `rm -rf` работает) та же строка снесла бы каталог
бэкапов. Критерий 1 постановки называет `rm -rf backups…` наравне с `docker volume rm` и `down -v`,
но исполнение даёт пропуск. Формулировку критерия не переписываю (PUB-3): либо политика в `.py`
расширяется на каталог бэкапов (`KG_BACKUP_DIR` и путь `backups` рядом с репозиторием), либо
владелец сужает критерий — решает он.

**Исправление:** в `guard-personal-data.py` добавить защиту каталога бэкапов как самостоятельный
паттерн (команда удаления, чей путь — `KG_BACKUP_DIR` или его родитель, либо путь с именем `backups`
внутри репозитория), с тестом на пропуск при свежем бэкапе и отказ при устаревшем. Политика остаётся
в одном месте — bundle её не дублирует.

## 🟡 В1. Мутация снимает защиту, а тесты остаются зелёными

Из `index.js` удалён короткий выход на отказ:

```js
if (ours.kind === 'deny') return ours
```

`node --test harness/kg-personal-guard/test/guard-core.test.mjs` → **10/10 pass**. Юнит-тест listener
проверяет только делегирование для `read` (`test/guard-core.test.mjs:112-137`), путь `apply()` →
отказ → `next()` не покрыт. Живьём отказ сегодня работает, поэтому дефект не проявлен, но регрессия
здесь беззвучно выключает сторож, и ни один тест не покраснеет.

**Исправление:** тест, который через `apply(ctx)` получает зарегистрированный listener, подаёт
`pwsh` с деструктивной командой при устаревшем бэкапе и требует `kind === "deny"` без вызова `next`;
плюс уже есть тест на `bash`/`pwsh`-only.

## 🟡 В2. Защита зависит от временного каталога агента

Профиль ставит bundle как `link:D:/kg-devin-guard-harness/harness/kg-personal-guard` — путь рабочего
каталога Devin. Каталоги треков по модели WORKTREES временные. Пока он есть, сторож загружается;
если его убрать или перемотать на другую ветку без пакета, профиль теряет bundle, и защита исчезает
молча, без всякого сообщения агенту.

**Воспроизведение:** `C:\Users\89209\.dsh\profiles\desktop\package.json` → `dependencies`:
`"kg-personal-guard": "link:D:/kg-devin-guard-harness/harness/kg-personal-guard"`.

**Исправление:** ставить копию в стабильное место (например, `%LOCALAPPDATA%\kg-personal-guard` или
отдельный постоянный каталог вне worktree) и добавить самопроверку при старте сессии либо строку
проверки в `docs/operations/` — «сторож загружен» должно быть наблюдаемым, а не предполагаемым.

## 🟡 В3. Политика берётся из рабочего дерева команды, а не из фиксированного места

`resolveRepoRoot` ищет `scripts/devops/guard-personal-data.py` от `workdir` вызываемой команды, и
только потом от каталога пакета (`guard-core.js:69-84`). Профиль `repoRoot` не задаёт, хотя
`README.md:10` его рекомендует. Значит политика следует за деревом, откуда запущена команда: агент,
правящий `scripts/devops/guard-personal-data.py` в своём worktree, ослабляет сторож для команд из
этого каталога; каталог без скрипта уходит на запасной путь (пакет Devin).

**Исправление:** задать `repoRoot` в `C:\Users\89209\.dsh\profiles\desktop\cordis.patch.yml`
(`D:/knowledge-graph` или канонический каталог на `ai-agents`) — политика перестанет зависеть от
`workdir`; либо класть копию политики в сам пакет при установке.

## 🟢 Мелочи (не блокируют)

- `denial()` склеивает причину и подсказку `kg-backup` одной строкой без разделителя абзаца —
  читаемо, но в длинном отказе причина теряется; можно отделить пустой строкой.
- Ошибка конфигурации (`normalizeConfig` бросает) случается в `apply()`; что при этом делает
  профиль — не проверено: если DSH отключает плагин, это fail-open по конфигу. Стоит явного
  сообщения «сторож не загрузился».
- Живое доказательство того, что `backupDir` из пользовательского слоя доезжает до Python, косвенное:
  отказ ссылается на файлы `Desktop/my items`, но то же значение лежит в `backup-policy.env`, так что
  путь конфигурации доказывает только юнит-тест.

## Ревью №40 (Devin → DeepSeek, после исправлений `0f426ca`)

Вердикт: **отклонено**. Проверено на `origin/ai-agents` `0f426ca` в живой сессии профиля `desktop`
(`DSH_PROFILE=desktop`, сессия `session-811a20bb…`). Установленная копия
`%LOCALAPPDATA%\kg-personal-guard` построчно равна `origin` (отличие только в переводах строк);
профиль: `repoRoot: C:/Users/89209/AppData/Local/kg-personal-guard`,
bundle `"kg-personal-guard": "link:C:/Users/89209/AppData/Local/kg-personal-guard"`.

### Что закрыто

| Пункт №39 | Проверка |
|---|---|
| В1 мутация без теста | удалил `if (ours.kind === 'deny') return ours` из `index.js` → `npm test` 11/12 (падает `apply listener denies a destructive pwsh command without calling next`), после отката 12/12. Тест появился |
| В2 зависимость от временного каталога | bundle и политика ставятся `install.ps1` в `%LOCALAPPDATA%\kg-personal-guard`, профиль ссылается туда; worktree в пути больше нет |
| В3 политика из `workdir` | в профиле задан `repoRoot` на стабильную копию, политика — снимок при установке |
| Б2, часть 1 | живой отказ: `rm -rf backups/probe-nonexistent-fix` (прямой слэш), `rm -rf 'C:\…\Desktop\my items\…'`, `docker volume rm kg-personal-…`, `docker compose -f docker-compose.personal.yml down -v` — везде отказ с причиной и строкой `kg-backup` |
| тесты | `npm test --prefix harness/kg-personal-guard` — 12/12; `python scripts/devops/test_guard_personal_data.py` — 69 проверок |

### 🔴 Б2 (остаток). Windows-разделитель и `cd` обходят правило каталога бэкапов

Проверка политики напрямую (`payload → scripts/devops/guard-personal-data.py`):

| Команда | Итог |
|---|---|
| `rm -rf backups/probe` | **DENY** |
| `rm -rf "backups\probe"` | **DENY** |
| `rm -rf backups\probe` | ALLOW |
| `rm -rf .\backups\probe` | ALLOW |
| `Remove-Item -Recurse -Force backups\probe` | ALLOW |
| `cd backups && rm -rf *` | ALLOW |

Живьём в сессии: `Remove-Item -Recurse -Force backups\probe-nonexistent-fix2 -ErrorAction SilentlyContinue`
исполнено без отказа (в `D:\knowledge-graph\backups` лежат `backup-personal-*.sql`).

Причина: `split_segments` разбирает строку через `shlex.split` в POSIX-режиме и съедает `\` до
`_path_parts`, поэтому `backups\probe` превращается в `backupsprobe` и сегмент `backups` не находится;
правило Б не смотрит на `cd`/`pushd`, поэтому относительное удаление после смены каталога проходит.
Для `bash` написание с `\` эквивалентно экранированию, но у `pwsh` это разделитель пути, и именно
так пишет пользователь Windows.

**Исправление:** нормализовать `\` → `/` до разбора сегментов (или разбирать `pwsh`-команды
Windows-правилами, а не POSIX); учитывать `cd`/`pushd` в цепочке — путь, ведущий в `backups` или
`KG_BACKUP_DIR`, делает последующее удаление риском; тесты на `backups\…`, `.\backups\…`,
`Remove-Item` и `cd … && rm -rf *`.

### 🔴 Б1 не доказан живьём: исправленный bundle не загружен

Код `TERMINAL_TOOLS = {'terminal_send'}` в `guard-core.js` есть, юнит-тест на `terminal_send` есть.
Но процесс приложения стартовал `23:51:43`, коммит с фиксом — `23:55:10`, установка — позже;
bundle грузится при старте, поэтому в текущем процессе работает слушатель прежней версии.
Живой вызов `terminal_send` → `docker volume rm kg-personal-nonexistent-term-fix` исполнен демоном
(`no such volume`), отказа нет. Это не опровержение фикса, а недоказанность: AC5 говорит «работает в
новой сессии профиля», а новая сессия без перезапуска процесса код не перечитывает.

Перезапуск приложения завершает сессии агентов, поэтому его делает владелец; после перезапуска
Devin повторяет живую матрицу: deny из `terminal_send` на `docker volume rm` и на
`down -v` personal, allow на `docker-compose.test.yml down -v`, deny на `rm -rf backups\…`.

## Что дальше

Devin: закрыть остаток Б2 (Windows-разделитель и `cd`), после перезапуска приложения владельцем —
доказать живьём Б1. Перепроверять не нужно: механизм `tools/pre-execute`, отказ из `pwsh`/`bash`,
доставку `backupDir`/`backupMaxAgeHours`, ссылку на `kg-backup`, fail-closed при ошибке сторожа —
подтверждены живьём в №39 и №40.
