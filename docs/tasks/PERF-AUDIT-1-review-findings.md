# PERF-AUDIT-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-12 (ревью №58)

Работа: Devin — `cc1f9ac` (NLP event-loop starvation), `cdea864` (backend `/health` timeout+concurrency),
`2db3d05` (passive canvas + замер graph loading). Постановка:
[`PERF-AUDIT-1-operability-and-performance.md`](PERF-AUDIT-1-operability-and-performance.md).

**Вердикт: принято.** Все пять пунктов «Что осталось сделать» закрыты; три кодовых изменения проверены диффом и
мутациями — 5/5 красных, 0 промахов.

## Проверено исполнением, не по описанию

- **NLP event-loop starvation (`cc1f9ac`).** `nlp-service/app/main.py` вынес CPU-heavy работу
  (`extract_keywords`/`embed`/`normalize`/`similarity`) в `ThreadPoolExecutor(max_workers=1)` через
  `run_in_executor`; `/health` остаётся на event loop. Мутация «вернуть синхронный `extract_keywords`» →
  `test_health_stays_responsive_while_keywords_are_computed` красный (`0.356 с` против порога `0.25 с`).
- **Backend `/health` timeout+concurrency (`cdea864`).** `health.go`: проверки Postgres/Redis/NLP параллельны,
  общий deadline `2 с`; NLP optional (не роняет весь статус в 503). Мутации: `2с→30с` →
  `TestHealthHandler_HangingNLPStaysWithinHealthcheckBudget` красный (`/health` 4,0 с); последовательность
  (NLP ждёт Redis) → `TestHealthHandler_ChecksDependenciesConcurrently` красный.
- **Passive canvas (`2db3d05`).** `animation.ts` останавливает rAF-цикл на `document.hidden` и возобновляет на
  visible; `GraphCanvas.svelte` ставит/снимает d3-симуляцию без `alpha(1)` reheat. Мутации: `isHidden()=false` →
  `animation.test.ts` 2 красных; убрать `simulation.stop()` → `GraphCanvas.events.spec.ts` красный.

## Прогоны

- `python -m pytest tests/test_api.py -q -k health_stays_responsive` — зелёный; `go test ./cmd/server/...` —
  зелёный; `npx vitest run src/entities/graph-canvas/lib/animation.test.ts` — 9/9;
  `GraphCanvas.events.spec.ts` — 18/18.
- Полный unit 1715/1715 и svelte-check 0/0 — по разбору Devin, подтверждены фокусными прогонами выше.

## Runtime-свидетельства (живой стек, по документу — не повторялись)

Проверены по разбору, не перегонялись (нужен общий тест-стек): `/health` под 44,5-с NLP-нагрузкой — 245/245 пар
200/healthy, backend max 137,2 мс, NLP max 95,1 мс; `docker pause kg-test-nlp` → backend `/health` 3×200 за
~2,01 с с `nlp=unhealthy`, общий status healthy, восстановление 17,9 мс; smoke 5 портов 200. Замер graph loading
600 notes/900 links: full graph 500/799 за 163,3 мс (cold), cap `GRAPH_FULL_LIMIT=500` уже ограничивает — пагинация
graph endpoint сейчас не оправдана; остаточный риск (getNotes читает все страницы) вынесен в кандидаты с условием
браузерного замера.

## Мелочи

Нет.

Сторожа перед выставлением: `check-tasks-index`, `check-review-numbers`, `check-board-limits`, `check-docs-links`,
`check-decisions` — зелёные.
