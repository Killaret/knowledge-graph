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

---

## Ревью — DeepSeek, 2026-12-06 (ревью №50)

Работа: Devin — `a6f61fc` (nltk 3.10.4), `9ee0ac2` (otel 1.47.0), `7dab7dc` (корневой package-lock: npm audit fix + удаление мёртвого `@sveltejs/adapter-node@5`); письменное обоснование отсрочки `sentence-transformers`.
**Вердикт: принято.**

Круг 1 (миграция фронтенда на SvelteKit 3) принят ревью №46 — здесь оставшаяся часть задачи: NLP, корневой `package-lock.json`, go-модули.

### Проверено исполнением, не по описанию

- `nlp-service/requirements.txt` — `nltk==3.10.4`, `sentence-transformers==2.7.0` (не тронут). Дифф `a6f61fc` — ровно 1 строка.
- `9ee0ac2` — `otel/metric` и `otel/trace` → 1.47.0 в `backend/go.mod` и `services/graph-service/go.mod` (плюс `otel/log` 1.47.0); `go list -m` подтверждает разрешение. Нюанс: тот же коммит поднял директиву `go` 1.25.0 → 1.26.0 в обоих go.mod — источник требования Go 1.26, а не сам otel.
- `go build ./...` в backend и graph-service — exit 0 (локальный Go 1.26.1).
- Корневой `package-lock.json`: реальный коммит `7dab7dc` («fix(root): clear npm audit in root lockfile — drop vestigial adapter-node», ±1935 строк, `package.json` −1 строка `@sveltejs/adapter-node@5`). После него `adapter-node` в корневых манифестах не встречается.
- `sentence-transformers`: обоснование отсрочки подтверждено кодом — `HF_HUB_OFFLINE=1` (`.env.example`, `config.py:28`, дефолт «1» в `nlp_utils.py:69`), модель грузится из локального `model_path` (`nlp_utils.py:132`), чужих корпусов/pickle нет; nltk используется узко (punkt/stopwords/WordNetLemmatizer — `nlp_utils.py:47–60, 177–179`), уязвимые векторы (corpus-readers/ARFF/tree) не вызываются.

### Мелочи (не блокеры)

🟡 **Неверный хеш в таблице доказательств постановки.** В разделе «Ход работ: NLP, корень и go-модули» корневому `package-lock.json` приписан `1a92a33`, но это тестовый коммит MAIN-CI-1 (`test(main-ci): repair skip-auth playwright contracts`, только `frontend/tests/*.spec.ts`), lockfile не трогает. Реальный хеш — `7dab7dc`. Поправить хеш в строке таблицы «корневой `package-lock.json`» в `docs/tasks/DEPENDABOT-4-vulnerabilities-triage.md`.

### Принято

Все манифесты разобраны: критичный `nltk` закрыт патчем, `sentence-transformers` — письменное обоснование отсрочки (после 1.0, с протоколом валидации эмбеддингов), корень и go-модули — нулевые аудиты/фиксы. Счётчик алертов снижен по каждому манифесту либо имеет записанное обоснование.
