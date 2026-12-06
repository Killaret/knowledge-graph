# MAIN-CI-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-06 (ревью №49)

Работа: Devin — триаж 14 упавших Playwright на main: 3 продуктовых дефекта исправлены (ghost-form overflow, mass-import `IsNew`, UX-3 CSRF bodyless DELETE), тест-контракты skip-auth/3D приведены к норме, оба Dockerfile на Go 1.26.
**Вердикт: принято.**

### Проверено исполнением, не по описанию

- **ghost-form overflow (`e821b34`)** — `note-form.ts` добавляет `noteFormMaxHeight`; `openConstrainedNoteForm` (`event-bridge.ts`) зажимает позицию по margins и считает `maxHeight = rect.height - y - MARGIN_BOTTOM - BEVEL`; `modals.svelte` применяет инлайн `max-height`. Мутация «вернуть `note-form.ts` к родителю» → `note-form.test.ts` красный на 3 ассертах (`expected undefined to be null` / `to be 466`), не на компиляции.
- **mass-import (`6a8df23`)** — на extraction error `previewItem` нормализует URL и выставляет `IsNew`/`ExistingNoteID` (дедуп-состояние). Мутация «вернуть `service.go`» → `go test ./internal/application/import/...` красный, `TestPreview_ExtractionErrorKeepsDeduplicationState: service_test.go:558 Should be true`.
- **UX-3 CSRF (`fd76c0d`)** — ky `beforeRequest` метит bodyless mutation (`POST/PUT/PATCH/DELETE`, `body === null`, без content-type) как `application/json`, чтобы SvelteKit не отбрасывал их как simple form до `/api`-прокси. Мутация «вернуть `client.ts`» → `client.test.ts` красный, `expected null to be 'application/json'` (строка 57).
- **Go 1.26 Dockerfile (`8d617d7`)** — `golang:1.25-alpine` → `1.26-alpine` в backend и graph-service. `go build ./...` в обоих модулях зелёные (локальный Go 1.26.1).
- **Тест-контракты (`1a92a33`, `7a79519`, `67c549c`)** — `setupSkipAuth` в beforeEach auth/freeze/note-health/promises/ux3 (тесты заявляли SKIP_AUTH, но не включали); notes-3D переписан под redirect-контракт FREEZE-3D-1 (решение 82: `graph-3d-viewer` не рендерится, `/graph/3d` → `/graph`); ux3 берёт seeded note по id. Маскирования дефекта нет — тесты приведены к реальному контракту.

### Что не перегонялось независимо

Полный E2E (19/19) не перегонялся: тест-стек занят — `GO-TOOLCHAIN-1` стоит «ПАУЗА — стенд у владельца», контейнеры `kg-test-*` подняты в 11:39 не этой сессией. Принятие опирается на юнит+мутации+код и сверку доказательств Devin (снимки, `API_LOG` `DELETE /api/v1/notes/… status_code:204`, Postgres `deleted_at is not null`, 19/19 за 46.2s) с кодом — они согласуются.

### Мелочи (не блокеры)

🟢 **ghost-form: юнит-тест не покрывает геометрию зажима.** `note-form.test.ts` проверяет только хранение/сброс `noteFormMaxHeight`; сам `openConstrainedNoteForm` (математика `maxHeight`/clamp) проверяется только e2e `ghost-form-types`. Уместен прямой юнит-тест на функцию зажима при следующей доработке форм.

### Принято

Три дефекта продукта исправлены и закрыты тестами с краснеющей мутацией; классификация «протухшие/среда CI» подтверждена кодом; CI-контракт вынесен в CLOUD-CI-1 (решение 126).
