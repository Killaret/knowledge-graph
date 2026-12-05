# kg-personal-guard

DeepSeek Harness bundle для Knowledge Graph. Перехватывает `bash`, `pwsh` и ввод persistent-терминала `terminal_send` через `tools/pre-execute` и делегирует решение существующему `scripts/devops/guard-personal-data.py`: политика деструктивных команд и проверки backup не дублируются в JavaScript. Persistent-варианты shell-инструментов (`dsh-tool-bash-persistent`/`dsh-tool-pwsh-persistent`) регистрируются под теми же именами `bash`/`pwsh` и покрыты тем же перехватом.

Что перехватывается:

- `bash`/`pwsh`: строка `arguments.command`;
- `terminal_send`: строка `arguments.text` — именно она исполняется в живой оболочке терминала.

Известная граница: команда, собранная в терминале по кускам из нескольких `terminal_send` с безобидными фрагментами, не видна целиком ни одному вызову — это ограничение построчного анализа, общее для любой текстовой проверки.

## Установка

Установка — только в стабильное место, не в worktree: профиль линкует bundle по пути, и ссылка на удалённый/перемотанный worktree молча убивает защиту (ревью В2). Штатный путь — `install.ps1` из этого каталога при полностью остановленном Harness:

```powershell
powershell -ExecutionPolicy Bypass -File harness/kg-personal-guard/install.ps1
```

Скрипт копирует bundle в `%LOCALAPPDATA%\kg-personal-guard` вместе со снапшотом политики (`scripts/devops/guard-personal-data.py` + `backup-policy.env`) и регистрирует копию в профиле через встроенный `dsh plugin add`. Снапшот не обновляется сам — после изменения bundle или Python-политики скрипт перезапускают.

Конфигурация пользовательским слоем профиля `cordis.patch.yml`:

```yaml
- id: kg-personal-guard
  config:
    repoRoot: C:/Users/89209/AppData/Local/kg-personal-guard
```

`repoRoot` должен указывать на стабильную копию — тогда политика не зависит от `workdir` вызываемой команды (ревью В3). Без него пакет ищет `scripts/devops/guard-personal-data.py` от `workdir` вверх, затем от собственного расположения — поведение, пригодное только для разработки самого bundle.

`backupDir` и `backupMaxAgeHours` в пользовательском слое обычно **не задают**: тогда действует `backup-policy.env` из снапшота — единственный источник истины о пороге и каталоге бэкапов, общий со всеми остальными потребителями политики. Задавать их имеет смысл только для временной переустановки (например, тестовый стенд): они переводятся в `KG_BACKUP_DIR` и `KG_BACKUP_MAX_AGE_HOURS` подпроцесса и перекрывают файл. Расхождение этих ключей с `backup-policy.env` — дефект ревью №41: сторож смотрел в `Desktop/my items`, тогда как бэкапы лежат в `Desktop/my items/backups`, и свежий бэкап не разблокировал команды. Опциональные ключи `pythonCommand` (по умолчанию `python`) и `timeoutMs` (по умолчанию 15000) тоже доступны.

## Наблюдаемость

`runtimeState` модуля — диагностическая поверхность: `applyCount` (сколько раз `apply` отработал в этом процессе), `lastConfigKeys` (какие ключи конфигурации реально доехали), `registeredListener` (ссылка на точную функцию, ушедшую в `ctx.on`). Через experimental inspector host-process это позволяет проверить, что сторож загружен, а не предполагать.

Каждый вызов `tools/pre-execute` добавляет одну JSON-строку в `guard-log.jsonl` (по умолчанию `%LOCALAPPDATA%/kg-personal-guard/guard-log.jsonl`, ключ конфига `logFile`): `ts`, `tool`, `intercepted` (извлечена ли команда), `decision`, `reason` (усечённая, только при отказе). Полный текст команд в журнал не пишется. Запись fail-safe: ошибки проглатываются и не влияют на решение. По журналу видно, доходит ли конкретный инструмент (например, `terminal_send`) до слушателя в реальном pipeline и что решил сторож.

Тесты: `npm test` в этом каталоге.
