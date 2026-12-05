# BACKUP-5-PS1. Em-dash в backup-personal-volumes-raw.ps1 роняет PS1 ASCII guard

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат

## Дефект

`scripts/devops/backup-personal-volumes-raw.ps1` (BACKUP-5, коммит `23905f9`) содержит четыре
em-dash `—` в комментариях и строках `Write-Host` без UTF-8 BOM — строки 4, 30, 55, 57. Сторож
`scripts/testing/check-ps1-ascii.py` ловит первый не-ASCII байт (byte 226) и краснеет, а с ним —
фаза `PS1 ASCII encoding guard` в `check-all` и в CI Core Checks на `ai-agents`.

## Воспроизведение

```
python scripts/testing/check-ps1-ascii.py
# Non-ASCII bytes found in .ps1 files without UTF-8 BOM:
#   scripts\devops\backup-personal-volumes-raw.ps1 at byte 226 (BOM=False)
```

## Что сделать

Один из двух вариантов (на выбор исполнителя):

1. Сохранить файл с UTF-8 BOM (покрывает все четыре `—`), **или**
2. Заменить все четыре `—` на ASCII `-`.

Второй файл BACKUP-5 — `scripts/devops/backup-personal-volumes-raw.sh` — проверить тем же сторожем:
он вне `scripts/` (не `.ps1`), поэтому сторож его не видит, но чинить нужно только `.ps1`.

## Критерии приёмки

1. `python scripts/testing/check-ps1-ascii.py` — зелёный (exit 0).
2. Фаза `PS1 ASCII encoding guard` в `check-all` — PASS.
3. Мутация «вернуть не-ASCII без BOM» красная — сторож ловит дефект.

## Связи

- BACKUP-5: `23905f9` — `scripts/devops/backup-personal-volumes-raw.ps1` (+ `.sh`, `start-personal.ps1`, `docs/operations/BACKUP.md`).
- [`CHECK-ALL-1-runner-cannot-report-failure.md`](CHECK-ALL-1-runner-cannot-report-failure.md) — назначение сторожа `check-ps1-ascii.py` (после того, как `phase-tracking.ps1` не мог краснеть из-за em-dash без BOM).
- Находка записана в ревью FREEZE-3D-1 №41 (`docs/tasks/FREEZE-3D-1-review-findings.md`) и в `docs/AI_LOG.md` как «PS1 ASCII красный вне задачи».
