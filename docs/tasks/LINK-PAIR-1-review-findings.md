# LINK-PAIR-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-12 (ревью №60)

Работа: Devin — `8eb13db` (генератор/отказ/миграция 040), `2867580` (хеш кодовой части после rebase). Постановка: [`LINK-PAIR-1-bidirectional-gamma-links.md`](LINK-PAIR-1-bidirectional-gamma-links.md).

**Вердикт: принято.** Одно живое gamma/`related`-ребро на unordered-пару: генератор читает входящие и исходящие
связи, нормализует пару и пишет новые строки в каноническом направлении (меньший UUID — source); `DeleteAndSuppress`
убирает все живые gamma-строки пары; миграция 040 детерминированно чистит legacy-дубли. AC1–AC5 закрыты исполнением;
AC6/AC7 (Personal-регенерация и пересборка `review.html`) сознательно отложены владельцем — не блокеры.

## Проверено исполнением, не по описанию

- **Unit.** `cd backend && go test ./... -count=1` — все пакеты зелёные (go 1.26.10).
- **Integration (testcontainers).** `TestLinkRepositoryIntegrationSuite/TestDeleteAndSuppress*` и
  `TestMigration040IntegrationSuite` — зелёные; `TestOutbox_DeleteAndSuppressRecordsEvent` — зелёный;
  `TestWorker_ComputeEmbeddingCreatesGammaLinks` и `TestWorker_GammaLinkRemovedWithTarget` — зелёные.
- **Мутации 2/2 красных, 0 промахов.**
  1. Генератор: сравнение существующих строк возвращено на направленное
     (`link.NormalizePair` → `(l.SourceNoteID(), l.TargetNoteID())`) — `TestGammaLinkGenerator_ReverseGammaBlocksCandidate`
     красный (генератор пытается сохранить `0101→0102` при живой `0102→0101`).
  2. Отказ: удаление сужено до `id` из запроса — `TestLinkRepositoryIntegrationSuite/TestDeleteAndSuppress_RemovesReverseGammaRows`
     красный («both live gamma directions of the pair must be removed»).
- **Сторожа:** `check-tasks-index` (266 записей), `check-review-numbers`, `check-board-limits`, `check-board-size`,
  `check-docs-links`, `check-decisions` — зелёные.

## Соответствие критериям приёмки

- **AC1** — `TestGammaLinkGenerator_ReverseGammaBlocksCandidate` + `TestGammaLinkGenerator_BatchCreatesOneEdgePerUnorderedPair`;
  мутация «направленное сравнение» красная.
- **AC2** — `TestDeleteAndSuppress_RemovesReverseGammaRows`: обе gamma-строки удаляются, ровно один suppression на пару;
  мутация «только id» красная.
- **AC3** — `TestDeleteAndSuppress_KeepsManualReverseLink`, `TestDeleteBySourceType`, миграция
  `TestManualOtherTypesSuppressionsAndDeletedRowsUntouched`: ручные `user`-связи и suppressions не трогаются.
- **AC4** — `TestHeaviestReverseGammaSurvives` (survivor — больший weight), `TestEqualWeightsUseSmallestStableID`
  (tie-break — меньший UUID строки); повторный прогон идемпотентен, suppressions не создаются.
- **AC5** — обе мутации воспроизведены и красные (см. выше).
- **AC6/AC7** — отложены владельцем: Personal потушен, регенерация gamma и пересборка `review.html`/`review-pairs.json`
  — отдельная операция на Personal с backup-процедурой (трекается строкой MODEL-2). Механизм подтверждён dev-фикстурой
  Devin и интеграционными тестами.

## Мелочи (не блокеры)

- 🟢 `TestGammaLinkGenerator_ReverseGammaBlocksCandidate` при мутации падает panic'ом testify-mock («unexpected Save»),
  а не чистым ассертом: тест ставит `AssertNotCalled("Save")`, но не заглушает `On("Save").Return(nil)`. Мутация
  ловится верно — заглушка дала бы чистый `assert.Empty(created)`.
- 🟢 Коммит `8eb13db` несёт не связанные с задачей бампы backend-зависимостей (`gzip 1.2.10`, `redis 9.24.1`,
  `x/crypto 0.61`, `x/net 0.65`, `x/text 0.45`, `go 1.26.10`) — след rebase; чище было отдельным `chore(deps)`.
  Unit на этих версиях зелёные.
