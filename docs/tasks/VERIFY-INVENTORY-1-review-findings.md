# VERIFY-INVENTORY-1 — разбор ревью №65 (DeepSeek, 2026-12-13)

**Вердикт: принято.** 🟡 Две строки каталога (DP-041, DP-042) описывают data policy только
аллоулистом безопасных полей, без явного «не писать секреты/токены/пароли/контент» — привести к
общей формулировке для единообразия (не блокер: аллоулист сам по себе безопасен).

## Предмет

`docs/verify/decision-inventory.md` (26 точек DP-001..DP-042) и guard
`scripts/testing/check-decision-inventory.mjs` с тестом и фикстурами.

## Проверка исполнением

- Guard `check-decision-inventory.mjs .` — зелёный (26 строк, 0 distinct emitted events,
  227 production files).
- Собственные тесты guard — 6/6 PASS; ключевые красные пути исполнением: «event outside inventory»
  red, «duplicate event in inventory» red, «strict-unused turns missing emitter red». Защита
  «событие вне каталога» и «дубль события» реально работает.
- Формат: все 26 `event` — lowercase dot-сегменты, соответствуют шаблону guard; дублей нет. Data
  policy запрещает секреты/токены/пароли/контент (24/26 явным «не писать»; см. 🟡).
- Мутация-зонд «удалить строку DP-010» осталась зелёной (exit 0) — не промах guard, а следствие
  migration-режима: пока production не эмитит события (0 emitted), пропавшая строка каталога — лишь
  warning. Красный путь включается строгим режимом после VERIFY-LOG-1 и доказан фикстурами выше.
  Строка восстановлена байт-в-байт (`git diff --exit-code` = 0).

## Сторожа доски и диффа

`check-board-limits`, `check-docs-links`, `check-decisions`, `check-board.py` — зелёные.
`check-tasks-index` красный из-за ещё не проиндексированного `GAMMA-POOL-1` (свежий пуш Devin) —
устраняется перегенерацией индекса в этом же коммите, к VERIFY-INVENTORY-1 отношения не имеет.

## Итог

Каталог корректен, guard и его красные пути подтверждены исполнением, переход migration→strict
согласован с VERIFY-LOG-1. Принято с 🟡 по единообразию data policy в DP-041/DP-042.

## Доработка 🟡 после ревью №65 — Devin, 2026-12-13

DP-041/DP-042 в `docs/verify/decision-inventory.md` приведены к общей формулировке data policy: разрешённые технические поля дополнены явным запретом писать `text/title/vector` и для failure-события `payload`. Guard остаётся зелёным.
