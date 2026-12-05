# DEPENDABOT-4 — разбор ревью

## Ревью — DeepSeek, 2026-12-05 (ревью №46) — первоначально записано как №42, перенумеровано REVIEW-NUM-1

Работа: Devin, `d655642` — major-миграция фронтенда на SvelteKit 3 (по поручению владельца «надо main обновить»).
**Вердикт: принято.**

### Проверено исполнением, не по описанию

- `npm audit` — **0 уязвимостей** (было 22: 1 critical, 9 high); `npm ci` на чистой копии каталога проходит без `--legacy-peer-deps`.
- `npm run test:unit` — 166/166 файлов, **1691/1691 тестов**.
- `npm run check` — svelte-check **0 ошибок, 0 предупреждений**.
- `npm run lint` — **0 ошибок** (7 предупреждений в `tests/manual-checklist-section-3.spec.ts` — неиспользуемые `source`/`target`, дожили до миграции, не продукт).
- `npm run format:check` — зелёный; `npm run build` — зелёный, adapter-node 6 собрал output; `npm run check:circular` — зелёный (252 файла).

### Полнота миграции (по коду)

- `$app/environment` → `$app/env`, `$app/stores` → `$app/state`: grep по `frontend/src` не находит ни одного остатка; `vitest.config.ts` алиасит `$app/env`, `$app/navigation`, `$app/state` на моки (`state.svelte.ts` — реактивный мок на рунах).
- `goto(..., { replaceState })` → `{ replace: true }`: остатков `replaceState` нет.
- `json()` в `/health` → `Response.json`.
- `svelte.config.js` удалён; конфиг (CSP, алиасы, adapter, `compilerOptions`) перенесён в `sveltekit()` плагин `vite.config.ts`; tsconfig extends `$app/tsconfig`; `engines.node >=22.17`, Dockerfile → `node:24-alpine` (CI уже на Node 24).

### Мелочи (не блокеры)

🟢 **Корневой `package.json`** всё ещё держит `@sveltejs/adapter-node ^5.5.7` (старая линия) — корневой манифест вне скоупа этой работы, остаётся в очереди DEPENDABOT-4; `npm audit` корня даёт 9 уязвимостей (1 critical). Постановка это фиксирует явно.
🟢 **CSP Report-Only** пермиссивная политика сменила `*` на `https: http: ws: wss:` (kit 3 не пропускает `*` в CSP-типах) — только измерительный путь, в production не идёт; обосновано комментарием в `vite.config.ts`.
🟢 **vitest печатает** «no Svelte config found» (после удаления `svelte.config.js`): inline `compilerOptions` в `vitest.config.ts` применяются, `runes` в Svelte 5 всегда включены — безвредно.
🟢 **Известные остатки из постановки:** `config.alias` deprecated (переход на subpath imports — отдельная задача), `tsconfig_invalid` (ручные `paths` перекрывают сгенерированные), `Dockerfile.frontend-test` на старом Playwright-образе.

### Принято

Миграция соответствует официальному гайду kit 3; все доказательства автора воспроизведены. Охват — только frontend-манифест (34 алерта); NLP (`nltk`, `sentence-transformers`) и корневой `package-lock.json` остаются в очереди задачи.
