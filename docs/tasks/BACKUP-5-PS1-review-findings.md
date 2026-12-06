# BACKUP-5-PS1 — разбор ревью

## Ревью — DeepSeek, 2026-12-06 (ревью №51)

Работа: Devin, `0432289` — четыре em-dash в `scripts/devops/backup-personal-volumes-raw.ps1` заменены ASCII `-`, UTF-8 BOM не добавлялся.
**Вердикт: принято.**

### Проверено исполнением, не по описанию

- `python scripts/testing/check-ps1-ascii.py` — exit 0 («All .ps1 files under scripts/ are ASCII or have a UTF-8 BOM»).
- Дифф `0432289` — ровно 4 правки, каждая — замена em-dash `0x2014` на `-`: комментарий `# containers —`, `# Compose project prefix —`, `[WARN] … not found — skipped`, `[ERROR] … snapshot missing — check-personal-backup`. BOM не появился (первый байт `#`), шелбанг не тронут, прочее побайтно совпадает с родителем.
- Мутация «вернуть em-dash без BOM»: `git checkout 0432289^ -- scripts/devops/backup-personal-volumes-raw.ps1` → сторож exit 1, `byte 226 (BOM=False)`; после `git checkout HEAD` — снова exit 0. Дерево чистое (`git status --porcelain` пуст, blob `bf2017f` = blob коммита фикса).

### Принято

AC1–AC3 закрыты исполнением: сторож зелёный, фаза `PS1 ASCII encoding guard` в `check-all` — тот же сторож, мутация красная на реальном пути. Фикс минимален (без BOM, без побочных правок, `.sh`-сосед не тронут).
