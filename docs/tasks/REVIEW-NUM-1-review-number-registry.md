# REVIEW-NUM-1. Общий счётчик номеров ревью — реестр и сторож против коллизий

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат

## Проблема

Параллельные сессии DeepSeek берут «следующий номер» ревью независимо друг от друга и коллизируют:
номера **№41 и №42 использованы дважды** — FREEZE-3D-1/DEPENDABOT-4 (одна сессия) и GUARD-HARNESS-1
(параллельная). Номер ничем не сторожится; на доске и в журнале остаются два разных ревью под одним
номером.

## Что сделать

1. Канонический реестр `docs/agents/REVIEW_INDEX.md`: таблица «номер → задача → дата → автор ревью».
   Новая сессия читает реестр, берёт следующий свободный номер и дописывает строку **тем же коммитом**,
   что и разбор ревью. Обе параллельные сессии считают от одного источника — причина уходит.
2. Сторож `scripts/testing/check-review-numbers.mjs`:
   - каждый номер в реестре встречается ровно один раз;
   - каждый заголовок `ревью №N` в `docs/tasks/*-review-findings.md` есть в реестре и наоборот;
   - дубликат номера у разных задач — ошибка.
3. Фаза `review-numbers` в `core-checks.tsv` + шаг в `_core-checks.yml`, синк зелёный.
4. Норма в `docs/AI_AGENT_PROTOCOL.md` (раздел «Обмен состоянием», рядом с правилами доски): номер
   берётся из реестра, а не по «последний увиденный + 1».
5. Разовое приведение истории: №41/№42 развести задним числом (одной стороне — новые номера), чтобы
   сторож был зелёным на текущем дереве. Кому какие номера — решает владелец или DeepSeek в момент
   исполнения; история git не переписывается, правится только текущая редакция docs.

## Критерии приёмки

1. Сторож красный на фикстуре «две задачи, один номер»; мутация «убрать проверку дубликата» — красная.
2. Сторож зелёный на текущем дереве после разведения исторической коллизии.
3. Фаза в `check-all` и CI, `check-core-workflow-sync` зелёный.
4. Реестр и норма согласованы: новая сессия берёт номер, не читая всю доску.

## Связи

- Причина — параллельные ревью №41/№42: `docs/tasks/FREEZE-3D-1-review-findings.md`,
  `docs/tasks/GUARD-HARNESS-1-review-findings.md`.
- Прецедент «сторож + список признанных исторических нарушений» — `scripts/testing/check-commit-authorship.mjs`
  и `scripts/testing/authorship-corrections.txt`.

## Исполнение — Devin, 2026-12-06

Решение владельца о разведении коллизии получено в живой сессии: **GUARD-HARNESS-1 сохраняет
№41/№42**; FREEZE-3D-1 перенумерован в **№45**, DEPENDABOT-4 — в **№46**. Правка коснулась
текущей редакции разборов, архива доски, индекса задач и ссылок постановок; история git
не переписывалась. Исторические строки `AI_LOG.md` не переписывались: журнал append-only,
поэтому перенумерация фиксируется новой записью журнала и реестром.

Создано:

- канонический реестр `docs/agents/REVIEW_INDEX.md`, следующий свободный номер — 47;
- сторож `scripts/testing/check-review-numbers.mjs` и фикстурный регрессионный тест
  `scripts/testing/check-review-numbers.test.mjs`;
- машинно-проверяемый список доисторических исключений
  `scripts/testing/review-number-legacy-exceptions.txt` для task-local коллизий №3/№4 от
  2026-11-15; новые исключения без решения владельца не добавляются;
- фазы `review-numbers` и `review-numbers-tests` в `core-checks.tsv` и `_core-checks.yml`;
- норма в `docs/AI_AGENT_PROTOCOL.md`: номер берётся из реестра тем же коммитом, что и разбор,
  а не по «последний увиденный + 1».

Доказательства исполнения:

```text
node scripts/testing/check-review-numbers.mjs .
# Review number registry OK: 42 registry rows, 42 canonical headings, 5 legacy exception headings.

node scripts/testing/check-review-numbers.test.mjs
# check-review-numbers fixtures OK: duplicate rejected, positive fixture accepted

node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml
# Workflow sync OK: 42 local phases match 42 CI steps.
```

Мутация реального пути «убрать проверку дубликата» (`if (rows.length <= 1) continue` →
`if (true) continue`) прогнана временно и возвращена: фикстурный тест стал красным, потому что
ожидаемая диагностика `duplicate review №1` исчезла; после восстановления тест снова зелёный.
