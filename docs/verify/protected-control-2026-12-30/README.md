# Живой контроль защищённой проекции VERIFY-PROFILE-1/Б1

Дата: 2026-12-30. Стенд: изолированный `kg-test-*`, контур `synthetic`, backend
`http://127.0.0.1:18083`. Исполненный код — коммит `469ce9a39a96a6e5b32bf64f25ca4a26b945b7e1`.
Каталог создан `scripts/verify/protected_control.py`; Personal/dev стеки не использовались.

Это доказательство именно детектора решения 160, а не выпускной вердикт продукта: scanner
`scripts/verify/anomalies.py` проверен в обе стороны на живом стеке.

## Предусловие

`preflight/preflight.json`: стенд готов, 9/9 проверок зелёные. После подготовки harness ждал
затихания защищённой проекции по содержательному хешу: 5 стабильных чтений, 6 попыток
(`setup-and-cleanup.json`). Снимки сняты только read-only `SELECT` через `psql` с
`PGOPTIONS=-c default_transaction_read_only=on`.

Манифест: `ownership-manifest.json`, sha256
`f435e76279b8dff6cc2b0be9589adf8733af6f3cd86c4b77c517c3b8bd27fcc4`. В нём только два заранее
сгенерированных id owned-заметок:

- `a36848da-42d8-4aa1-99d6-3c313dbd36fe`
- `c12f8e80-d66f-4ff9-886d-672f1065eafe`

Контрольная чужая заметка `6dce2c12-446a-4275-b505-3e5f44ebac61` создана до снимка «до» и в
манифест намеренно не входит.

## Green: owned-объекты и производный фон не краснят scanner

Файлы: `green/run.jsonl`, `green/protected-before.jsonl`, `green/protected-after.jsonl`,
`green/derivative-background.json`, `green/anomalies.json`, `green/anomalies-reread.json`.

Owned-заметки созданы через `POST /api/v1/import/batch` уже после before-снимка. Фон реально
отработал и зафиксирован read-only probe, а не счётчиком из памяти harness:

- `note_embeddings`: 2 строки, модель `paraphrase-multilingual-MiniLM-L12-v2`;
- gamma-связь между owned-заметками: 1 строка, `source_type='gamma'`, weight
  `0.9798606318110796`;
- ожидание: 3 попытки, 2.139 секунды.

Сканер сравнил green before (107 заметок и 54 ручные связи) с after; owned-заметки появились
только после before и потому видны как добавленные, но разрешены манифестом. Производные таблицы
в проекцию не входят, поэтому:

- первый прогон scanner по CLI refs: rc=0, unexpected=0;
- повторный прогон без CLI, уже по самодостаточному журналу: rc=0, unexpected=0;
- `protected.status=checked`, `differences=0`.

## Red: изменение объекта вне манифеста краснит scanner

Файлы: `red/run.jsonl`, `red/protected-before.jsonl`, `red/protected-after.jsonl`,
`red/red-mutation-response.json`, `red/anomalies.json`, `red/anomalies-reread.json`.

`red/protected-before.jsonl` имеет тот же `projection_sha256`, что и green after:
`26363abf390fa310f6e0420ec3e0ec8bda33e83bcd22e91d760af98bcf51540b` — красная фаза начинается из
доказанного зелёного состояния. Чужая заметка изменена через `PUT /api/v1/notes/<id>` (HTTP 200,
ответ в `red-mutation-response.json`).

Результат обоих прогонов scanner — rc=1. Аномалия одна и машиночитаемая:

```text
type=protected-change
object_type=notes
object_id=6dce2c12-446a-4275-b505-3e5f44ebac61
action=modified
fields=[content]
ref=red/protected-after.jsonl:41
```

`protected.status=checked`, `differences=1`, `unexpected=1`. Gamma/embedding фон не дал ни одной
лишней protected-аномалии.

В JSONL-снимках видны soft-deleted scratch-строки более ранних прогонов этого же изолированного
kg-test. Это не скопированные устаревшие идентификаторы текущего контроля: они физически были в
тестовой БД, не входили в текущий манифест и не изменялись между before/after, поэтому не дали
protected diff. Активные id текущего прогона перечислены выше и в `summary.json`.

## Воспроизводимость журнала

В каждой фазе scanner сначала выполнен с CLI overrides, потому что after-снимка ещё не было в
старте; затем финальный контрольный случай дописан в `run.jsonl` с каноническими refs
`verify/protected-snapshot/before|after`, и scanner перечитан уже без overrides.
`anomalies-reread.json` — доказательство самодостаточного журнала.

`schema-check.json`: обе журнальные цепочки соответствуют `run-schema.json` v2, записей вне
схемы — 0. Относительные `value` в refs разрешаются от каталога соответствующего `run.jsonl`.

Кириллица в evidence проверена как UTF-8: preflight и docker/psql output не проходят через
Windows locale codec (`preflight-command.json`, `preflight/preflight.json`).

Хеши артефактов в журнале равны sha256 байтов файлов каталога: JSON/JSONL evidence пишется LF,
а `.gitattributes` закрепляет ту же нормализацию, поэтому refs не расходятся после checkout на Windows.

## Очистка

После снятия всех доказательств три scratch-заметки удалены через API со статусом 204
(`setup-and-cleanup.json`). Удаление не участвует в сравниваемых парах и не отменяет доказательство:
первичные JSONL-снимки сохранены в этом каталоге.
