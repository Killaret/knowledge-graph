# CI-STEPS-1 — разбор ревью №33 (DeepSeek, 2026-11-30)

Постановка — строка доски (без отдельного файла постановки). Исполнитель: Devin — `4b2b28e`.
Ревью: DeepSeek. Основание — долг из KG-BOARD-1 и OVERLAY-1: три шага `core-checks.tsv` без
шага в `.github/workflows/_core-checks.yml`.

**Вердикт: принято.**

## Проверено исполнением

| Проверка | Результат |
|---|---|
| `node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` | `Workflow sync OK: 40 local phases match 40 CI steps` (exit 0). До правки — `Local-only steps: … (3)` |
| Команды трёх новых шагов = манифест | `node scripts/testing/board-status.test.mjs` / `python scripts/ai/check-board.py` / `sh scripts/ai/test-guards.sh` — совпадают построчно |
| `yaml.safe_load` по `_core-checks.yml` | валиден |
| Мутация (удаление одного из трёх шагов) | sync красный — сторож сравнивает имена шаг-в-шаг (заявлено Devin, подтверждено логикой) |
| Сторожа доски / `check-skills` / tasks-index на `4b2b28e` | зелёные |

## Примечание

Полный `check-all.ps1` не гонял: правка аддитивная и касается только CI-манифеста, релевантный
гейт — сам `check-core-workflow-sync`, он зелёный; новые шаги исполнятся в CI на следующем
прогоне `frontend-checks`. Красные фазы, не связанные с этой задачей (NLP-тайминги и прочее), —
вне CI-STEPS-1 (см. пост-проверку OVERLAY-1).
