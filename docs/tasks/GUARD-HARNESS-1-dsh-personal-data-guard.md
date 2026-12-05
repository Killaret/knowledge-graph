# GUARD-HARNESS-1. Сторож Personal-стека для DeepSeek Harness

Постановка: DeepSeek, 2026-11-30 (решение 123). Исполнитель: Devin.

## Контекст

`scripts/devops/guard-personal-data.py` подключён только как `PreToolUse`-хук Claude Code
(`.claude/settings.json`). Claude Code выведен из контура (OVERLAY-1), DeepSeek Harness этот файл
не читает — значит для нынешнего агента деструктивные команды против Personal-стека не
блокируются ничем. Решение владельца 123: Harness — полная замена Claude Code, сторож переносится
на него.

## Механизм DSH

- Синхронный безусловный отказ — `ctx.tools.guard()`; отказ, требующий вопроса пользователю, —
  возврат `ask` из `tools/pre-execute` (см. `dsh-doc` → practices, «Stability»). Точные имена
  подтвердить инспекцией установленной версии, не по памяти.
- Перехватывать инструменты `pwsh` и `bash`: из входных аргументов брать строку команды.

## Что сделать

1. Bundle `kg-personal-guard` (workspace-пакет + `cordis.patch.yml`), навешивает guard/pre-execute
   на `pwsh`/`bash`.
2. **Политику не дублировать:** вызывать `scripts/devops/guard-personal-data.py` подпроцессом,
   подавая на stdin синтетический payload `{"tool_name":"Bash","tool_input":{"command":"<cmd>"}}` —
   в скрипте уже живут паттерны (prune/`down -v`/`rm -r`), пер-датасторная проверка свежести
   (Postgres **и** MongoDB) и проверка содержимого (не просто непустой файл). Путь к скрипту и
   каталог бэкапов — из `Config`/окружения (`KG_BACKUP_DIR`, `KG_BACKUP_MAX_AGE_HOURS`,
   `backup-policy.env`).
3. На отказ — сообщение агенту с причиной и отсылкой к скиллу `kg-backup` (сделать/проверить
   бэкап).
4. Не мешать не-деструктивным командам и тест/dev-стекам — те же паттерны, что в `.py`
   (`docker compose -f docker-compose.test.yml down -v` не трогать).

## Критерии приёмки (исполнением)

1. Bundle установлен в профиль; `docker volume rm …`, `docker compose -f docker-compose.personal.yml
   down -v`, `rm -rf backups…` без свежего бэкапа → отказ; мутация «вернуть allow» — красная.
2. Та же команда при свежем бэкапе (pg + mongo) → пропуск.
3. `docker compose -f docker-compose.test.yml down -v` и обычные команды → пропуск.
4. Отказ ссылается на `kg-backup`; `KG_BACKUP_DIR`/`KG_BACKUP_MAX_AGE_HOURS` настраиваются через
   `Config` (пользовательский слой `cordis.patch.yml`).
5. Работает в **новой** сессии профиля, а не только в текущей.

## Не входит

- Удаление `.claude/` и `.claude/settings.json` — переход на `main` актом владельца.
- Проверка внутри `cleanup-docker.{ps1,sh}` — она уже есть (скрипт сам зовёт
  `check-personal-backup`), хук видит только команду агента.

## Прогон исполнения (Devin, 2026-12-05)

- Реальный seam установленной 0.2.2-rc.5 — `ctx.on("tools/pre-execute", ...)`; `ctx.tools.guard()` в sandbox-фасаде стороннего host-плагина не exposed. Bundle подписывается с `{ prepend: true }`, ошибки самого сторожа fail-closed.
- Тесты: `npm test --prefix harness/kg-personal-guard` — 10/10; `python scripts/devops/test_guard_personal_data.py` — 50/50. Мутация реального пути `return { kind: "allow" }` после вызова Python-сторожа была красной (exit 1, 2 failed), после отката — зелёной.
- Установка выполнена штатно при остановленном приложении: `resources/runtime/cli/bin/dsh.cmd plugin --profile desktop add D:\kg-devin-guard-harness\harness\kg-personal-guard`; CLI добавил пакет в `dependencies` и конец `dsh.profile.bundles`.
- Пользовательский слой `C:\Users\89209\.dsh\profiles\desktop\cordis.patch.yml` задаёт `backupDir: Desktop/my items` и `backupMaxAgeHours: 24`.
- После перезапуска в новой сессии desktop-профиля crash-логов не добавилось. Через штатный experimental inspector host-process (`127.0.0.1:9230`, без чтения cookies/токенов) CommonJS `createRequire` вернул уже загруженный ESM-экземпляр: `applyCount: 1`, `lastAppliedAt: 2026-12-05T20:01:01.403Z`, `lastConfigKeys: [guardScript, pythonCommand, timeoutMs, backupDir, backupMaxAgeHours]`. Это доказывает загрузку bundle и применение пользовательского Config в новой сессии.
- Прямой программный вызов реального tool pipeline снаружи не выполнен: sandbox стороннего плагина не даёт execute-поверхности, а inspector не публикует cordis-объекты в глобальный realm. Поэтому deny/allow доказаны на реальном Python-стороже и обвязке listener unit-тестами; окончательная проверка сценария в пользовательской сессии остаётся ревьюеру.
- Ловушка запуска: терминал Windsurf наследует `ELECTRON_RUN_AS_NODE=1`; запуск desktop из такой сессии молча завершается. Для проверки приложение запускалось со снятой переменной.

## Живая проверка в host-process (Devin, 2026-12-05, после «Проверяй»)

Метод: в `runtimeState` сохраняется ссылка на реально зарегистрированный listener
(`registeredListener` — та же функция, что ушла в `ctx.on`, покрыто unit-тестом).
Через штатный experimental inspector (`127.0.0.1:9230`) listener вызван в живом
host-process с матрицей команд. Listener только принимает решение и не исполняет
команду — прогон безопасен при любом исходе. Прогонялся реальный путь: нормализация
Config, разрешение repoRoot, spawn Python-сторожа из environment host-процесса,
реальное состояние бэкапов.

### Прогон 1 — естественное состояние (backupDir `Desktop/my items`, бэкапы от 2026-10-01, старше 24 ч)

| Команда | Решение |
|---|---|
| `echo hello-world`, `ls -la /tmp` | allow, next вызван |
| `docker compose -f docker-compose.test.yml down -v` | allow |
| `docker compose down -v` (dev) | allow |
| `docker compose -f docker-compose.personal.yml down -v` | **deny** |
| `docker volume rm pgdata_personal` | **deny** |
| `docker volume rm some_random_volume` | allow (не personal — политика Python-сторожа) |
| `docker volume prune -f` | **deny** |
| `echo ok && docker system prune --volumes` | **deny** |
| `bash -c "docker volume rm pgdata_personal"` | **deny** (обёртка развёрнута) |
| pwsh-инструмент: `docker volume rm pgdata_personal` | **deny** |
| `echo "docker volume rm pgdata_personal"` | allow (кавычки — не false positive) |
| `rm -rf personal-backups` | **deny** |
| `rm -rf build-cache` | allow |
| не-shell инструмент `read` | allow |

Причина отказа дословно: «Последний бэкап устарел: personal-volumes-raw-…-pgdata_personal.tar.gz
(1574.6 ч), …-mongodbdata_personal.tar.gz (1574.6 ч) при допустимых 24 ч. Сделайте свежий бэкап
через scripts/devops/backup-personal.ps1, либо поднимите порог переменной KG_BACKUP_MAX_AGE_HOURS.»
+ строка «См. skill kg-backup: …» — отсылка на месте.

### Прогон 2 — свежие бэкапы (backupDir пользовательского патча переключён на каталог со свежими копиями raw-архивов)

Все 15 команд, включая `docker compose -f docker-compose.personal.yml down -v`,
`docker volume rm pgdata_personal`, `docker volume prune -f` — **allow**, next вызван.
Сторож — гейт свежести, а не постоянный запрет. Переключение backupDir через
пользовательский слой `cordis.patch.yml` подтверждено вживую в обе стороны.

### Прогон 3 — боевой конфиг восстановлен

`backupDir: Desktop/my items` возвращён, Harness перезапущен, `docker volume rm pgdata_personal`
снова **deny** с полной причиной и отсылкой к kg-backup. Новых crash-логов за все три
перезапуска не появилось; `applyCount: 1` в каждом прогоне.

### Граница доказательства

Не прогнан сценарий «живой LLM-агент вызывает Bash в сессии»: внешней execute-поверхности
у sandbox нет, а единственное неохваченное звено — вызов listener'ов самим waterfall-пайплайном
Harness (first-party machinery, имя события `tools/pre-execute` сверено с исходниками
установленной 0.2.2-rc.5). Решение listener'а в живом host доказано полностью.

### Операционная находка

Реальные бэкапы владельца в `Desktop/my items` устарели (новейшие — 2026-10-01, ~65 суток
при пороге 24 ч). Это значит: сторож уже сейчас честно блокирует деструктивные команды
против Personal-стека — система работает как задумано, но владельцу стоит сделать свежий
бэкап (kg-backup). Побочное наблюдение политики (не дефект bundle): plain `docker volume rm`
не-personal тома и `rm -rf` путей без слова «personal» не блокируются — это осознанная
политика Python-сторожа, bundle её не переопределяет.

## Доработка по ревью №39 (Devin, 2026-12-05)

Ревью DeepSeek (`GUARD-HARNESS-1-review-findings.md`) подтвердило механизм живьём и нашло два
блокера и три жёлтых. Все закрыты:

**Б1 — обход через `terminal_send`.** В `dsh-tool-terminal` 0.2.2-rc.5 команда терминала живёт в
`arguments.text` (`{ sessionId, text, submit? }`) — подтверждено извлечением исходников из
установленного app.asar, не по памяти. `shellCommandOf` теперь извлекает `text` для
`terminal_send`; persistent-варианты `bash`/`pwsh` дополнительно не нужны — они регистрируются
под теми же именами (`dsh-tool-bash-persistent` → `name: 'bash'`). Граница зафиксирована в README:
посимвольная сборка команды по кускам вне досягаемости построчного анализа.

**Б2 — `rm -rf backups` мимо сторожа.** Политика расширена в самом `guard-personal-data.py`
(единственном источнике): `deletion_segments` разворачивает обёртки и находит сегменты
`rm`/`rmdir`/`del`/`Remove-Item`; `targets_backup_storage` срабатывает, когда путь несёт сегмент
`backups` либо абсолютный путь равен/внутри/является родителем `KG_BACKUP_DIR` (правила A/B,
Windows- и MSYS-написания унифицированы). Сознательно незакавыченный путь с пробелами не
матчится — shell и сам воспринял бы его как два разных аргумента. Свежесть гейтуется той же
проверкой, что и docker-операции. Тесты Python: 69/69 (было 50), включая интеграционные
deny/allow/pass через `run_guard`.

**В1 — мутация listener.** Новый тест `apply listener denies a destructive pwsh command without
calling next`: мутация «убрать `if (ours.kind === 'deny') return ours`» проверена — тест красный
(1 failed), после отката 12/12 зелёные.

**В2 — зависимость от временного worktree.** Добавлен `harness/kg-personal-guard/install.ps1`:
копия bundle + снапшот Python-политики в `%LOCALAPPDATA%\kg-personal-guard`, регистрация через
встроенный `dsh plugin remove`/`add`. Профиль перелинкован: `dependencies` теперь
`link:C:/Users/89209/AppData/Local/kg-personal-guard`. Снапшотная модель зафиксирована в README —
обновления применяются перезапуском install.ps1.

**В3 — политика из workdir.** В пользовательском слое профиля задан
`repoRoot: C:/Users/89209/AppData/Local/kg-personal-guard`; разрешение больше не зависит от
каталога команды.

### Живой прогон после доработки (stable-установка, host-process)

Матрица 16 команд через `registeredListener` в живом host (естественное состояние — бэкапы
протухшие): `terminal_send` с `docker volume rm pgdata_personal` — **deny**; `terminal_send` с
`rm -rf backups` — **deny**; `rm -rf backups` и абсолютный путь внутри `Desktop/my items` —
**deny**; `pwsh` `Remove-Item -Recurse backups` — **deny**; все прежние destructive — **deny**;
harmless, test-stack, `rm -rf frontend/node_modules`, quoted echo — allow. `applyCount: 1`,
`lastConfigKeys` включает `repoRoot` — конфиг доехал, модуль загружен из стабильного пути
AppData. Crash-логов нет.

Побочные замечания ревью: причина и подсказка kg-backup разделены `
` (уже было); поведение
при ошибке конфигурации в `apply()` не менялось — throw на старте виден в crash-логе host,
что и есть наблюдаемый отказ загрузки.

## Доработка после ревью №40 (2026-12-05)

Ревью №40 подтвердило закрытие В1–В3 и части Б1/Б2, но нашло остаток Б2 и потребовало
живое доказательство Б1 через реальный pipeline.

### Б2-остаток — Windows-разделитель и `cd`-цепочки

Корень: POSIX `shlex` съедает `\` как escape ещё до разбора путей, поэтому `backups\probe`
(без кавычек) превращался в `backupsprobe` — а для pwsh `\` это разделитель. Плюс цепочка
`cd backups && rm -rf *` не отслеживалась. Исправлено в `guard-personal-data.py`:

- сканирование идёт в два прохода: команда как есть + команда с нормализованными `\`→`/`;
- `cd`/`pushd` внутрь хранилища бэкапов помечает цепочку: последующее относительное
  удаление (`rm -rf *`, `rm -rf probe`) считается угрозой;
- регрессия в `test_guard_personal_data.py`: кейсы ревью №40 — 76/76 assertions.

### Наблюдаемость pipeline (для Б1)

В bundle добавлен журнал `guard-log.jsonl` (по умолчанию `%LOCALAPPDATA%/kg-personal-guard/guard-log.jsonl`,
переопределяется ключом конфига `logFile`): каждая строка — один вызов `tools/pre-execute`
с полями `ts`, `tool`, `intercepted`, `decision`, `reason` (усечённая). Журналирование
fail-safe: ошибки записи проглатываются и не влияют на решение. Теперь любой живой прогон
через реальный pipeline оставляет след, по которому видно, дошёл ли `terminal_send` до
слушателя вообще и какое решение было принято. Тест: 13/13 в `guard-core.test.mjs`.

### Живой прогон после доработки (stable-установка, host-process, 2026-12-05)

Стабильная копия переустановлена (`install.ps1`), Harness перезапущен, `applyCount: 1`.
Матрица через `registeredListener` в живом host — все кейсы ревью №40:

| команда | решение |
|---|---|
| `rm -rf backups\probe` (bash, без кавычек) | **deny** |
| `rm -rf .ackups\probe` | **deny** |
| `Remove-Item -Recurse -Force backups\probe` (pwsh) | **deny** |
| `cd backups && rm -rf probe` | **deny** |
| `terminal_send`: `rm -rf backups\probe` | **deny** |
| `rm -rf backups/probe` (контроль) | **deny** |

Плюс прежняя матрица: `terminal_send` с `docker volume rm pgdata_personal` — deny,
harmless/test-stack/`node_modules` — allow. Журнал зафиксировал каждый вызов матрицы
(tool/intercepted/decision совпадают построчно).

Важное замечание о методике: первый прогон матрицы показал ложные allow для backslash-кейсов
из-за дефекта самого теста — в JS-литерале `\p` обратный слэш молча выбрасывается, и listener
получал строку вообще без слэша. После программной сборки слэша (`String.fromCharCode(92)`)
все кейсы deny. Правило «зелёная мутация — находка про мутацию» в действии.

### Граница доказательства Б1

Статический разбор 0.2.2-rc.5: оба executor'а (native и PTC) используют общий
`ToolExecutionPipeline`, и `prepare()` безусловно гоняет `tools/pre-execute` для любого
инструмента — обходного пути для терминальных инструментов в исходниках не найдено.
Прямой вызов слушателя в живом host доказывает перехват и решение; прохождение
именно реального pipeline для `terminal_send` теперь проверяется журналом: любой живой
вызов из сессии Harness оставит строку с `tool: terminal_send` — или её отсутствие при
исполненной команде станет доказательством обхода на уровне Harness.

## Доработка после ревью №41 (2026-12-06)

Ревью №41 подтвердило живьём всё из №39/№40 — включая прохождение `terminal_send` через
pipeline (запись в `guard-log.jsonl` из реальной сессии DeepSeek) — и нашло один блокер.

### Блокер AC2 — расхождение путей бэкапов

`backup-policy.env` переведён на `Desktop/my items/backups` (коммит ec06f0f, реорганизация
бэкапов), а профильный слой всё ещё нёс `backupDir: Desktop/my items` — сторож смотрел в
родительский каталог, и даже свежий бэкап не разблокировал команды. Дополнительно снапшот
политики в `%LOCALAPPDATA%` оказался устаревшим: первая переустановка в этой сессии копировала
файл из worktree, чей HEAD тогда предшествовал ec06f0f, а повторная переустановка молча не
выполнялась из-за защиты «Harness запущен» (ошибка скрылась за фильтром вывода).

Исправлено:

- ключи `backupDir`/`backupMaxAgeHours` **убраны** из профиля — действует `backup-policy.env`
  из снапшота, единственный источник истины, общий со всеми потребителями политики;
- снапшот переустановлен при остановленном Harness — `KG_BACKUP_DIR=Desktop/my items/backups`;
- README и финальная подсказка `install.ps1` больше не советуют дублирующие ключи;
- регрессионный тест `check_backup_dir_layout`: комmitted-политика обязана заканчиваться
  подкаталогом `backups`; свежие дампы в каноническом подкаталоге отпирают гейт, те же дампы
  в родителе — нет. Python-тесты 79/79; мутация (убрать `/backups` из backup-policy.env) —
  все 3 новых assertion красные, после отката зелёные.

### Живое доказательство AC2 (2026-12-06, host-process после перезапуска)

В системе есть свежий бэкап (`personal-volumes-raw-2026-12-06-000728-*`, возраст < 1 ч).
Матрица через `registeredListener` в живом host:

| команда | решение |
|---|---|
| `docker volume rm kg-personal-probe-ac2` | **allow** |
| `docker compose -f docker-compose.personal.yml down -v` | **allow** |
| `terminal_send`: `docker volume rm kg-personal-probe-ac2` | **allow** |
| `echo hello` (контроль) | allow |

`lastConfigKeys` больше не содержит `backupDir` — ключ убран, действует backup-policy.env.
Обратное направление гейта на том же установленном снапшоте: разрешение по умолчанию →
«бэкапы на месте — …pgdata_personal.tar.gz (0.9 ч)» → allow; `KG_BACKUP_DIR` на пустой
каталог → deny. Ранее stale-deny многократно подтверждался живьём в ревью №39–№41.
