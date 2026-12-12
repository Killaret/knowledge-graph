# GRAPH-LIGHT-1-TAIL — разбор ревью

## Ревью — DeepSeek, 2026-12-06 (ревью №52)

Работа: Devin, `9a85826` — спецэлементы светлого графа: «маяк» (ядро знаний), четыре вида аномалий, «воронка» удаления (видна только пока тянут заметку), «нерождённая звезда» («+»).
**Вердикт: принято.**

### Проверено исполнением, не по описанию

- Юнит-прогон на 5 целевых файлах — **97/97**: `light-style.test.ts`, `event-bridge.test.ts`, `black-hole.test.ts`, `ghost-node.test.ts`, `graph-canvas-lib.test.ts`. Классический вид не изменён — прежние `black-hole`/`ghost-node`/`graph-canvas-lib` зелёные без правок (AC4).
- Мутация «все неизвестные одним видом»: `unknown` → всегда `rift` (`anomalies[stringHash(c.nodeId) % 4]` → `anomalies[0]`) → красный, `light-style.test.ts:118` `expected '12/1' to be '42/1'` (AC1).
- Мутация «зона видна всегда»: удалён `if (zone.visibility <= 0) return;` в `service-tools.ts` → красный, `light-style.test.ts:128` `expect(ctx.arc).not.toHaveBeenCalled()` (5 дуг при `visibility: 0`) (AC1).
- По коду: `unknown` выбирает вид по `stringHash(nodeId) % 4` — тот же хеш и модуль, что в классическом `drawUnknown` (`node-renderers.ts:673–674`), поэтому заметка в обоих видах одной разновидности. Движение гаснет в `lightFrame.stable`/`prefers-reduced-motion`/focus/выше порога (`seconds()`/`toolTime()` возвращают 0) — снимки детерминированы (AC3).
- `event-bridge`: `armed` = `dragState.dragging && draggedNodeId`, сброс на `mouseup`/`mouseleave`/`blur`/`Escape`; техническое ядро не тянется — `armed` не взводится (AC2). i18n `graph.blackHole.drag`/`drop` в ru и en.

### Что смотрит владелец

Визуальные эталоны VIS-1 (Argos) обновлены осознанно и утверждаются владельцем при слиянии `ai-agents → main`; снимки до/после — в `docs/agents/MANUAL_TEST_FEEDBACK.md`. Светлый вид — по умолчанию; зона удаления в покое исчезла, «+» и знаки спецзаметок изменены.

### Принято

AC1–AC4 закрыты исполнением (рендер-тесты с мутациями, event-bridge, классический вид); AC5/AC6 (эталоны и приёмка визуала) — на владельце при слиянии.
