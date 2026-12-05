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
