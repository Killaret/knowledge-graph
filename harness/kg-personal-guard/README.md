# kg-personal-guard

DeepSeek Harness bundle для Knowledge Graph. Перехватывает `bash` и `pwsh` через `tools/pre-execute` и делегирует решение существующему `scripts/devops/guard-personal-data.py`: политика деструктивных команд и проверки backup не дублируются в JavaScript.

Конфигурация пользовательским слоем профиля `cordis.patch.yml`:

```yaml
- id: kg-personal-guard
  config:
    repoRoot: D:/knowledge-graph
    backupDir: Desktop/my items
    backupMaxAgeHours: 24
    pythonCommand: python
    timeoutMs: 15000
```

`backupDir` и `backupMaxAgeHours` переводятся в `KG_BACKUP_DIR` и `KG_BACKUP_MAX_AGE_HOURS` только для подпроцесса сторожа. Без `repoRoot` пакет ищет `scripts/devops/guard-personal-data.py` от `workdir` вызванной команды вверх, затем от собственного расположения в репозитории.

Тесты: `npm test` в этом каталоге.
