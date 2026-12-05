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
    backupDir: Desktop/my items
    backupMaxAgeHours: 24
    pythonCommand: python
    timeoutMs: 15000
```

`repoRoot` должен указывать на стабильную копию — тогда политика не зависит от `workdir` вызываемой команды (ревью В3). Без него пакет ищет `scripts/devops/guard-personal-data.py` от `workdir` вверх, затем от собственного расположения — поведение, пригодное только для разработки самого bundle.

`backupDir` и `backupMaxAgeHours` переводятся в `KG_BACKUP_DIR` и `KG_BACKUP_MAX_AGE_HOURS` только для подпроцесса сторожа.

## Наблюдаемость

`runtimeState` модуля — диагностическая поверхность: `applyCount` (сколько раз `apply` отработал в этом процессе), `lastConfigKeys` (какие ключи конфигурации реально доехали), `registeredListener` (ссылка на точную функцию, ушедшую в `ctx.on`). Через experimental inspector host-process это позволяет проверить, что сторож загружен, а не предполагать.

Тесты: `npm test` в этом каталоге.
