---
name: "kg-harness"
description: "DeepSeek Harness desktop на машине владельца — «harness не запускается», «молча закрывается», «установи/обнови плагин harness», «crash-лог desktop»: профиль desktop, встроенный dsh CLI, ловушка ELECTRON_RUN_AS_NODE, трей вместо выхода, порядок добавления плагинов."
triggers:
  - user
  - model
---

# DeepSeek Harness desktop на машине владельца

Harness — второй агент контура (OVERLAY-1): этот скилл про уход за его установкой на машине.
Проверка обвязки в репозитории (входные точки, указатели скиллов, гитхуки) — не здесь, а в
`kg-check-harness` / `scripts/ai/check-harness.py`. Повод — миграция
2026-11-29 с npm-сборки на desktop: ловушка `ELECTRON_RUN_AS_NODE` стоила разбора молчаливого выхода,
а порядок установки плагинов в desktop-профиль нигде, кроме upstream-документации, не записан.

Выведено из: `C:\Users\89209\AppData\Local\Programs\DeepSeek Harness\` (установка),
`C:\Users\89209\.dsh\profiles\desktop\package.json` (профиль), upstream `apps/desktop/README.md` и
`apps/desktop/docs/diagnostics/README.md` репозитория `deepseek-ai/deepseek-harness`. При их изменении
скилл проверить.

## Что где лежит

| Что | Путь |
|---|---|
| Приложение | `C:\Users\89209\AppData\Local\Programs\DeepSeek Harness\DeepSeek Harness.exe` |
| Встроенный CLI | `...\DeepSeek Harness\resources\runtime\cli\bin\dsh.cmd` |
| Профиль desktop | `C:\Users\89209\.dsh\profiles\desktop\` |
| Состав плагинов (источник истины) | `...\profiles\desktop\package.json` → `dsh.profile.bundles` |
| Crash-логи | `C:\Users\89209\AppData\Roaming\@deepseek-ai\dsh-desktop\logs\crash-*.log` |
| Общая SQLite истории | `C:\Users\89209\.dsh\sessions\sessions.sqlite` |
| Креды (общие) | `C:\Users\89209\.dsh\.credentials.yaml` |

## Ловушка 1: молчаливый выход — ELECTRON_RUN_AS_NODE

Терминалы, порождённые из Windsurf (и любого Electron-приложения), наследуют
`ELECTRON_RUN_AS_NODE=1`. С ним `DeepSeek Harness.exe` стартует как голый Node без скрипта и
**молча завершается через секунды**: ни окна, ни ошибки, ни логов. Проверка `--version` в таком
терминале печатает версию Node (`v24.x`), а не приложения — это и есть признак переменной.

Переменной нет ни в пользовательском, ни в машинном окружении Windows — она живёт только внутри
процессов IDE. Ярлыки «Пуск»/рабочий стол работают нормально. Запуск из агентской сессии — со
снятием переменной:

```powershell
Remove-Item Env:ELECTRON_RUN_AS_NODE -ErrorAction SilentlyContinue
Start-Process 'C:\Users\89209\AppData\Local\Programs\DeepSeek Harness\DeepSeek Harness.exe'
```

Встроенный `dsh.cmd` выставляет переменную сам и от неё не страдает — ему она нужна.

## Ловушка 2: плагины desktop-профиля ставит только встроенный CLI

npm-установленный `dsh` desktop-профиль менять **не может** (и с 2026-11-29 npm-версии на машине
нет — не восстанавливать: web-сборка удалена по решению владельца, desktop её заменил). Порядок
из upstream README:

1. Запустить desktop один раз — профиль инициализируется.
2. **Полностью** выйти (см. ловушку 3).
3. `"<install>\resources\runtime\cli\bin\dsh.cmd" plugin --profile desktop add <pkg@version>`.
4. Открыть desktop снова.

Официальные experimental bundles добавляются не пакетной командой, а правкой массива
`dsh.profile.bundles` в `profiles\desktop\package.json` при выключенном приложении. После любых
правок — перезапуск и проверка отсутствия новых crash-логов.

## Плагин-сторож Personal-стека

`kg-personal-guard` живёт в репозитории (`harness/kg-personal-guard`) и ставится в профиль как bundle. В установленной 0.2.2-rc.5 sandbox-фасад стороннего host-плагина не даёт `ctx.tools.guard()`; рабочий supported seam — `ctx.on("tools/pre-execute", ...)`. Решение о команде делегируется `scripts/devops/guard-personal-data.py`, а не дублируется в JavaScript. Перед установкой/обновлением профиль останавливается полностью, как в разделе ниже.

## Ловушка 3: закрытие окна — не выход

На Windows приложение живёт в трее: крестик прячет окно, хост продолжает работать. Полный выход —
меню трея «Quit DeepSeek Harness». Из скрипта — `Stop-Process` по имени `DeepSeek Harness`, но это
force-kill: **немедленный** перезапуск после него может упасть с `fetch failed` / `ECONNRESET`
(инцидент миграции: первый запуск с плагинами сразу после kill). Лечится просто повторным запуском
через полминуты — это гонка освобождения блокировок, а не поломка профиля.

## Диагностика

Фатальные ошибки shell/host/renderer пишутся в `crash-<время>-<источник>.log` в каталоге логов
(таблица выше): источник, хвост stderr хоста до 64 Ki символов, версии. Файл может быть усечён
дедлайном записи в одну секунду — нулевой размер означает обрезку, а не отсутствие ошибки. Диалог
recovery в самом приложении умеет «Disable third-party plugins, back up profile patch, and
restart» — штатное восстановление после неудачного плагина, руками профиль чинить не надо.

## Общее и раздельное

`$DSH_HOME` (`~/.dsh`) общий для всех профилей и сборок: SQLite истории, креды, `cordis.patch.yml`
верхнего уровня, skills. Профили (`profiles\desktop`, `profiles\web`) — раздельные: состав плагинов,
`node_modules`, lockfile. Desktop-сборка — самодостаточная (свой Node/pnpm в `resources\runtime`),
системный Node ей не нужен. Совместимость плагинов проверять по версии harness — на 2026-11-29 это
`0.2.2-rc.5`; поле `engines.dsh` пакета обязано её покрывать.
