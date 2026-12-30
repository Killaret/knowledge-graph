# VERIFY-BY-SPEC — доказательное тестирование в Knowledge Graph

Указатель и операционная памятка. Норма — в скилле [`.devin/skills/verify-by-spec/SKILL.md`](../../.devin/skills/verify-by-spec/SKILL.md) и его справочниках `references/step-*.md`; здесь — только где что лежит в этом репозитории и как прогонять.

## Где что лежит

| Что | Где |
|---|---|
| Скилл (норма метода) | `.devin/skills/verify-by-spec/SKILL.md` |
| Справочники шагов 2–5 и 7, аудит, источники | `.devin/skills/verify-by-spec/references/` |
| Проверяющий скрипт журнала прогона | `scripts/verify/check-run.py` |
| Скрипт перечитки наблюдений по `ref` | `scripts/verify/reread.py` |
| Схема журнала прогона (JSONL) | `scripts/verify/run-schema.json` |
| Тесты скриптов (189 штук) | `scripts/verify/test_*.py` |
| Профиль системы Knowledge Graph (канонический) | [`.devin/skills/verify-by-spec/references/profile-knowledge-graph.md`](../../.devin/skills/verify-by-spec/references/profile-knowledge-graph.md); [`VERIFY_PROFILE_KG.md`](VERIFY_PROFILE_KG.md) — исторический указатель |

## Прогон проверок

```
cd scripts/verify && python -m unittest discover
```

189 тестов зелёные — обязательное условие после любой правки `check-run.py`/`reread.py`/`anomalies.py`/`protected_snapshot.py`/`protected_control.py`. Правило скрипта меняется вместе с тестом на него, и не тем, чей прогон он оценивает.

## Когда применяется

По решению 118 доказательное тестирование бэкенда — **после выпуска 1.0** (VERIFY-SPEC-1, VERIFY-BACKEND-1 в бэклоге). До нормы приёмки скилл применяется там, где зелёный прогон предлагается как доказательство критерия приёмки: ручная сверка поведения на тест-стеке, ревью чужого прогона, разбор «проверено», которое не воспроизводится.

## Минимум для прогона трека

1. Постановка трека содержит критерии приёмки (AC) — дальше по шагам скилла: инварианты с ревью второй стороны, доказательства, случаи, журнал.
2. Окна наблюдения и метки писателей — из канонического [профиля KG](../../.devin/skills/verify-by-spec/references/profile-knowledge-graph.md), не изобретаются под трек.
3. Журнал прогона пишется по `scripts/verify/run-schema.json` до assert, не после.
4. Вывод делает `python scripts/verify/check-run.py <инварианты.md> <run.jsonl>`, а не зелень тестового раннера.
5. «Не доказано», «не проверено», «вопрос к спецификации» — нормальные итоги, за них прогон не отклоняется. Отклоняется подгонка.
