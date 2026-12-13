# MAIN-CI-1 — красный Full Test Suite на main после мержа ai-agents

Состояние зафиксировано при доставке `ai-agents` → `main` 2026-11-15 (Devin, по поручению владельца).

## Что сделано при доставке

- PR #180 (`merge/ai-agents-2026-11-15` → `main`) влит — снапшот `ai-agents` по `a26b66c`
  (всё, прошедшее ревью-цикл; 44 коммита `ai-agents` новее — на ревью, на main не готовы).
- После мержа два тестовых разрыва чинены отдельным PR #181 (`faaa7be`):
  - `graph-service` integration-фикстура: `SELECT due_at/done_at` приехал в COMET-1 stage E,
    `CREATE TABLE notes` в тесте — нет (фикстура чинена на `ai-agents` в `2fe5c94`, сюда перенесены
    только строки схемы). `ERROR: column "due_at" does not exist` во всех `GetNotes_*` → зелёный.
  - `home-page.svelte.test.ts` «switches views and toggles layout provider»: приведён к контракту
    FREEZE-3D-1 — заглушка `isGraph3DEnabled() → true` для включённого кейса + отдельный `it`
    «выключено → "3d" читается как "graph"» (как в `graph.svelte.test.ts`, предписано ревью №8).
  - Локальные прогоны до пуша: vitest 37/37, `go test -tags=integration` 7/7.

## Текущее состояние CI на main (`faaa7be`)

Зелёное: Frontend Tests, все Core Checks (Frontend/Backend/Graph Service/NLP/Integration),
CodeQL, Dependency Graph, Config & Migration, Stacks Identity.

Красное:

1. **Production Deployment** — шаг «Publish verified images to Docker Hub»: `docker login`
   возвращает `unauthorized: incorrect username or password`. Секреты `DOCKER_USERNAME`/
   `DOCKER_PASSWORD` отклонены Docker Hub. Образы собираются и верифицируются — падение только
   на публикации. Фикс — за владельцем (креды в секретах репозитория).
2. **Full Test Suite → Run all Playwright tests** — 14 failed из 109 (`[chromium-skip-auth]`):
   - `auth-functional.spec.ts` ×2 (test_user UI, доступ без аутентификации)
   - `freeze-3d-1.spec.ts` (топ-бар без 3D-тогла, `/graph/3d` отдаёт 2D)
   - `ghost-form-types.spec.ts` (debris кликабельна при 720px)
   - `comet-1.spec.ts` (reminder, .ics, archive suggestion)
   - `note-health-1.spec.ts` (нижний HUD без декоративного блока)
   - `notes.spec.ts` «open 3D graph for a note with links»
   - `mass-import.spec.ts` (preview+import batch URLs)
   - `promises.spec.ts` ×5 (P-01, P-04, P-05/P-11, P-06, P-03/P-08)
   - `ux3-blackhole.spec.ts`
   Типичная ошибка: `expect(locator).toBeVisible()` / `toContainText` — `graph-canvas` и др.

## Важно: сьют был красным и до мержа

«Main Branch CI/CD → Full Test Suite» падал на `21694e5` 2026-09-30 — последнем коммите main
до сегодняшнего дня (все 7 прогонов того дня красные). Мерж не создал красноту: набор упавших
тестов мог измениться, но сьют не был зелёным. Отдельные провалы (`freeze-3d-1`, `notes` 3D)
похожи на протухшие под FREEZE-3D-1 спеки; `promises` ×5 и `auth` ×2 требуют разбора —
не исключены реальные регрессии из 288 коммитов.

## Стороннее наблюдение

- Security Audit на main: 23 npm-уязвимости (7 high) — зона DEPENDABOT-2/-3.
- `notes.spec.ts` 3D и `freeze-3d-1.spec` частично пересекаются с доработкой FREEZE-3D-1
  (бэклог Devin) — при доработке сверить.

## Что нужно

Триаж 14 упавших E2E на тест-стеке: для каждого — протухший контракт или дефект продукта;
дефект → отдельная строка/доработка по обычному циклу.

## Триаж Devin, 2026-12-05 (статический; динамическая сверка заблокирована)

Источник: GitHub run `46375745099`, head SHA `1dc2805`, artifact `full-test-results`
(локально разобран в `D:\kg-build-cache\main-ci-1-artifacts\run-46375745099`). Итог прогона:
14 failed / 11 skipped / 84 passed. Дополнительная важная проверка: текущий run main
`47565889874` уже не доходит до Playwright — `Core Checks / Frontend Checks` падает на
`Check SPEC-AUDIT-1 register`, поэтому Full Test Suite пропущен; это отдельный свежий
блокер CI, не входящий в исходные 14.

Живой тест-стек в момент триажа занят параллельной сессией `devin-20261205-release-pack`
из `D:\kg-devin-release-1` (marker `2026-12-05T19:28:32Z`, TTL до ~20:58Z; контейнеры
`kg-test-*` принадлежат compose-project `kg-devin-release-1`). В ней активно проверяется
COMET-1, поэтому стек не останавливался и COMET-1 здесь не изменялся и не динамически
перепроверялся. Ниже — классификация по CI-артефактам, снапшотам/trace и коду.

| Тест | Класс | Доказательство и вывод |
|---|---|---|
| `auth-functional.spec.ts:12` доступ без аутентификации | **протухший/сломанный тестовый контракт CI** | Тест не вызывает `setupSkipAuth(page)`. CI запускает Vite dev-server без `VITE_SKIP_AUTH=true`; trace показывает запрос `/graph-service/api/v1/graph/public`, снапшот — публичную ветку с Sign in/Register и 0 nodes. Это не SKIP_AUTH-режим, который тест заявляет. |
| `auth-functional.spec.ts:23` UI как `test_user` | **протухший/сломанный тестовый контракт CI** | Та же причина: браузер не переведён в skip-auth, UI не персональный. Не доказан дефект продукта. |
| `freeze-3d-1.spec.ts:11` | **среда CI / тестовый контракт, не дефект FREEZE-3D** | В CI-job нет graph-service; Vite proxy `/graph-service/api` указывает на `127.0.0.1:9091`, в логе повторяется `ECONNREFUSED 127.0.0.1:9091`. Для неавторизованного/public графа backend-fallback не используется, поэтому `/graph` показывает `Failed to load graph data`, а canvas не монтируется. Тест также не включает skip-auth. На нормальном тест-стеке graph-service есть (`29091`), а frontend собран с `VITE_SKIP_AUTH=true`. |
| `ghost-form-types.spec.ts:13` | **дефект продукта / регрессия IMP-3** | Независимое от graph-service измерение: `box.y + box.height = 760` при viewport 720. Форма реально выходит за низ экрана; CSS `max-height: calc(100vh - 160px)` не учитывает фактический верхний offset (~200px в cockpit layout). Нужна отдельная доработка IMP-3-tail: ограничить форму фактическим доступным пространством/центрированием и повторить e2e. |
| `mass-import.spec.ts:13` | **протухший контракт после IMP-7** | Тест использует уникальные `https://example.com/mass/<ts>` URL, которые гарантированно дают HTTP 404. После IMP-7 error-строка importable только при явном `title_only`; снапшот показывает две строки `HTTP 404`, disabled inputs и кнопку `Import 0 note(s)`. Продукт ведёт себя по новому контракту; тест должен либо использовать reachable fixture URLs, либо явно включать title-only. |
| `note-health-1.spec.ts:11` | **протухший/сломанный тестовый контракт CI** | Нижний HUD существует только в authenticated-ветке `CosmicCockpitLayout` (`CockpitPanel position="bottom"`); public-ветка его не рендерит. Тест не включает skip-auth, поэтому в CI видит public UI. Не доказан дефект NOTE-HEALTH-1. |
| `notes.spec.ts:259` 3D graph | **протухший контракт после решения 82 / FREEZE-3D-1** | 3D intentionally disabled: `/graph/3d` должен redirect на 2D и `view-toggle-3d` отсутствует. Старый тест всё ещё ждёт `graph-3d-viewer` и не помечен `@3d` (иначе был бы исключён через `grepInvert`). Нужно удалить/переписать под redirect-contract или пометить `@3d`, если 3D когда-либо разморозят. |
| `promises.spec.ts:71` P-01 | **среда CI, не продукт** | Тест сам создаёт заметку, но читает graph-service напрямую по `GRAPH_SERVICE_URL || http://127.0.0.1:29091`. Workflow не поднимает graph-service и не задаёт `GRAPH_SERVICE_URL`; внутри runner на `29091` никого нет. |
| `promises.spec.ts:85` P-03/P-08 | **среда CI, не продукт** | Кроме отсутствующего graph-service, auto-link требует NLP pipeline/worker. CI job задаёт `NLP_SERVICE_URL: ""` и не поднимает NLP/worker-контур тест-стека; gamma-link не может появиться по определению среды. |
| `promises.spec.ts:125` P-04 | **среда CI, не продукт** | Тот же прямой опрос graph-service на `127.0.0.1:29091`; сервиса в job нет. |
| `promises.spec.ts:141` P-05/P-11 | **среда CI, не продукт** | Тот же прямой опрос graph-service; delete/restore не проверяются, потому что чтение графа недоступно. |
| `promises.spec.ts:164` P-06 | **тестовый контракт CI** | Тест блокирует graph-service в браузере, но не включает skip-auth. Созданная через backend SKIP_AUTH заметка персональная; неавторизованная главная страница показывает community/public ветку, поэтому title не виден. На тест-стеке frontend собран с `VITE_SKIP_AUTH=true`. |
| `ux3-blackhole.spec.ts:29` | **среда CI / тестовый контракт** | Тесту нужен живой canvas с simulation nodes и seeded graph. В CI graph-service отсутствует, страница уходит в public/empty/error состояние, `graph-canvas` не появляется. Не доказан продуктовый дефект UX-3. |
| `comet-1.spec.ts:29` | **исключён из этой сессии** | Пользователь explicitly запретил трогать COMET-1 при живой параллельной сессии; она жива и использует тест-стек. Статически видно лишь, что тест тоже не вызывает `setupSkipAuth(page)` перед открытием UI, а CI не имеет `VITE_SKIP_AUTH`; окончательную классификацию оставить за владельцем COMET-1/следующей динамической сверкой. |

### Сводная классификация

- **Дефект продукта:** 1 — `ghost-form-types` (регрессия IMP-3, 760px при viewport 720px).
- **Протухшие/сломанные тестовые контракты:** 6 — auth ×2, note-health, notes-3D, mass-import, P-06 (плюс COMET-1 подозрителен на ту же auth-проблему, но не классифицирован здесь).
- **Дефект среды CI/несоответствие live-stack tests:** 7 — freeze-3d-1, ux3, promises P-01/P-03/P-04/P-05. Эти тесты написаны для изолированного тест-стека с graph-service/NLP/worker и `VITE_SKIP_AUTH=true`, а GitHub job запускает только backend+frontend dev-server.
- **Не классифицировано в этой сессии:** 1 — COMET-1 из-за живой параллельной сессии.

### Что делать дальше

1. После освобождения тест-стека прогнать целевые группы на нём без COMET-1: auth/freeze/note-health/ux3/promises/mass-import/ghost-form. Ожидаемый результат по этой классификации: всё, кроме ghost-form и заведомо stale notes-3D/mass-import, должно пройти или дать новые, уже реальные сигнатуры.
2. Завести/оформить отдельную доработку по ghost-form overflow (IMP-3-tail).
3. Контракт CI решён владельцем 2026-12-06: live-stack контур переносится на облачный сервер. Реализация — [`CLOUD-CI-1-cloud-live-stack-ci.md`](CLOUD-CI-1-cloud-live-stack-ci.md), решение 126.
4. Починить/перемаркировать stale specs: notes-3D (`@3d` или redirect-contract), mass-import (reachable fixtures или explicit title-only), auth-like specs (единый skip-auth setup в браузерном контексте).
5. Отдельно разобрать свежий блокер `Check SPEC-AUDIT-1 register` на main — сейчас он мешает даже дойти до Full Test Suite.



## Динамическая сверка Devin, 2026-12-06

Стек пересобран и поднят из `D:\knowledge-graph-ai-agents` после освобождения COMET-1: все `kg-test-*` healthy, seed 20/10/42 зелёный (`Graph service: 20 nodes, 41 links`). Перед этим найден инфраструктурный блокер воспроизведения: `go.mod` уже требовал Go 1.26, а оба Dockerfile оставались на `golang:1.25-alpine` с `GOTOOLCHAIN=local`; сборка graph-service падала до старта. Починено в `8d617d7` как точечный блокер MAIN-CI-1; полная GO-TOOLCHAIN-1 (CI, нормы, документы) остаётся отдельной строкой бэклога.

Первый авторитетный прогон на чистом стеке (`chromium-skip-auth`, без COMET-1): **18 passed / 1 failed** для auth ×6, freeze-3d-1, ghost-form-types, mass-import, note-health-1, promises ×7 и ux3. Единственным красным остался UX-3. После исправления UX-3 финальный прогон той же целевой матрицы: **19 passed / 0 failed за 46.2s** (18 рабочих тестов + setup). Отдельно focused notes/3D после переписывания под FREEZE-3D-1: **2 passed** включая setup. Это подтвердило статическую классификацию auth/freeze/note-health/promises как следствия среды CI, а не регрессии продукта.

Итоговая реклассификация после динамической сверки: **3 дефекта продукта** (ghost-form, mass-import, UX-3) подтверждены и исправлены; auth/freeze/note-health/promises подтверждены средой CI; notes-3D и auth-like contracts исправлены как протухшие; COMET-1 оставался вне этой сессии. Из первоначальной статической таблицы изменились два класса: mass-import оказался не только протухшим контрактом, но и backend-дефектом `IsNew`; UX-3 оказался не только средой CI, но и реальным frontend-proxy/CSRF дефектом удаления.

Подтверждённые продуктовые дефекты и состояние:

1. **ghost-form overflow — исправлен.** Форма получает canvas-relative координаты и измеренный `max-height` от фактического canvas rect (`e821b34`); unit mutation/прогон зелёный, e2e `ghost-form-types` в финальной матрице зелёный.
2. **mass-import preview — исправлен.** При extraction error backend не заполнял `IsNew`, поэтому IMP-7 title-only fallback был недоступен. Мутация «вернуть HEAD» краснит новый Go-тест (`Should be true`), после исправления `go test ./internal/application/import` зелёный; e2e `mass-import` в финальной матрице зелёный (`6a8df23`).
3. **UX-3 black-hole delete — исправлен.** Первоначальный вывод «DELETE не уходит» был неточным: запрос уходил, но SvelteKit 3 отбрасывал его до `/api` proxy с `403 Cross-site DELETE form submissions are forbidden`. Причина — bodyless DELETE без `content-type` считается simple form request; прямой DELETE в backend давал 204, через frontend без `content-type` — 403, с `content-type: application/json` — 204. Центральный ky client теперь помечает bodyless mutation (`POST/PUT/PATCH/DELETE`) как `application/json` (`fd76c0d`). Регрессионный unit-тест был красным до правки (`expected null to be application/json`) и зелёным после; solo e2e UX-3 — 2 passed, финальная матрица зелёная. Доказательство на стенде: backend `API_LOG` содержит `DELETE /api/v1/notes/19538f73-fe34-4b90-ad79-cd488c14fb76` со `status_code:204`, а в Postgres `deleted_at is not null = t` для этой seeded node.
4. **CI contract вынесен в CLOUD-CI-1 по решению владельца 126:** GitHub `full-tests` не поднимает graph-service/NLP/worker, поэтому live-stack тесты там красны даже после исправления браузерного skip-auth. Владелец выбрал облачный сервер; дальнейшая реализация и интеграция статуса ведутся по [`CLOUD-CI-1-cloud-live-stack-ci.md`](CLOUD-CI-1-cloud-live-stack-ci.md).

Коммиты доказательств уже в `ai-agents`: `6a8df23`, `e821b34`, `1a92a33`, `7a79519`, `8d617d7`, `67c549c`, `fd76c0d`. Скриншоты freeze/note-health обновлены авторитетным прогоном.

## Сужение GitHub CI (решение 134, 2026-12-12)

Владелец решил временно сузить контур: GitHub `full-tests` больше не выдаёт себя за
Full Test Suite — переименован в «Partial Test Suite (live-stack e2e deferred to
CLOUD-CI-1)», пять live-stack тестов Playwright и три graph-сценария cucumber помечены
`@live-stack` и исключены из этого job. Полный контур возвращается с CLOUD-CI-1
(решение 126). Разбор среды выше остаётся действующим описанием проблемы; эта строка
закрывает пункт «решить контракт CI» на переходный период.

## Visual Regression в CI — разбор начат, не закончен (2026-12-13, Devin)

После сужения full-tests (решение 134) и фикса гонки компиляции backend прогон
`49034121595` впервые добрался до Visual Regression: **17 passed / 3 failed**.
Сам стек работает — падают только тесты, зависящие от авторизованных контролов
(`visual-authenticated.spec.ts:65` `type-dropdown-toggle`, `:101` select-mode, `:144`).

**Доказательство из артефакта** (`visual-test-results`, error-context.md): снапшот
страницы показывает кнопки «Sign in»/«Register» — страница в **анонимном** состоянии,
хотя `setup-auth` прошёл. Т.е. storageState не даёт живой сессии в visual-real-auth.

**Главная зацепка** — комментарий в самом `frontend/tests/setup/auth.setup.ts`:
«the saved state is one-shot. The backend rotates the refresh token, so a reused file
yields refresh 401 and the app silently falls back to the anonymous view». В CI
`workers: 2` + retries: первый же контекст, обновивший токен, ротирует его на сервере,
и все остальные контексты с исходной копией состояния падают в anonymous — ровно то,
что видно в снапшоте. Открытые вопросы для следующей сессии: (1) почему вообще нужен
refresh при живом access token — есть ли он в storageState и каков его TTL;
(2) проходит ли этот сьют на локальном тест-стеке стабильно или там тоже флаки;
(3) варианты fix: serial workers для visual-real-auth, per-test login вместо общего
state, отключение ротации в тестовом APP_ENV, или auth через API вместо UI-state.

Артефакты прогона сохранены в GitHub (run 49034121595, retention 7 дней),
копия error-context — `/tmp/visart2` на машине владельца (временный каталог).

## Visual Regression — разбор закончен: гипотеза ротации подтверждена, fix реализован (2026-12-13, Devin)

Гипотеза ротации refresh token **подтверждена на живом тест-стеке** и закрыта fix'ом
«auth через API вместо UI-state» (вариант 4 из списка выше). Два других падения из
прогона 49034121595 оказались **независимыми дефектами, не связанными с auth**.

### Воспроизведение и доказательство ротации

Точное воспроизведение CI на изолированном стеке (`SKIP_AUTH=false`, seed 20/10/42,
`workers: 2`): исходный код дал **17/20 с теми же тремя падениями** (`:65` star-filter,
`:101` select-mode, `:144` 3D), error-context — кнопки «Sign in»/«Register» в
auth-проекте. Затем ротация доказана на уровне API напрямую (один логин, один
refresh token):

| проба | результат |
|---|---|
| refresh#1 оригинальным токеном | 200 + новая пара (ротация) |
| refresh#2 **тем же** токеном (старая копия второго контекста) | **401 `token has been revoked`** |
| refresh#3 новым rotated токеном | 200 |

Это ровно путь CI: `storageState` — одноразовый, первый контекст ротирует токен,
остальные параллельные контексты с исходной копией падают в anonymous.

### Fix: per-test login через API + `__ACCESS_TOKEN__`

- `visual-authenticated.spec.ts`: `beforeEach` вызывает `loginAsTestUser(page, request)`
  (существующий helper, логин через `POST /auth/login`, инъекция access token в
  `window.__ACCESS_TOKEN__` — уже поддерживается `auth.svelte.ts`/`auth-session`).
  Каждый тест получает **свою** сессию, общего refresh-cookie нет — ротация нечего ломать.
- `playwright.config.ts`: у `visual-real-auth` убраны `storageState` и `dependencies: ["setup-auth"]`.
- Удалён `tests/setup/auth.setup.ts` — после снятия dependency он не использовался ни одним
  проектом (chromium-real-auth зависел только от grep `@auth-real`).

**Проверка исполнением (всё на живом стеке):**
- Красная мутация: убранный `loginAsTestUser` → `with star filter` снова падает в anonymous → fix на реальном пути.
- 3/3 полных auth-прогонов (`--grep-invert "3D Graph"`): **11/11** каждый.
- Контроль после удаления setup-auth: **18/18** (весь visual + visual-real-auth без 3D).

### Два оставшихся падения — не auth, отдельные дефекты

**3D (`:144`) — неисправим визуальным fix'ом, дефект среды/конфига.**
`frontend.graph.3d.enabled=false` (FREEZE-3D-1, решение 82): маршрут `/graph/3d`
**намеренно редиректит на `/graph`** до загрузки сцены — подтверждено пробой
(конечный URL `…/graph`, viewer/scene/errorOverlay все `count=0`). При этом
graph-service данные **отдаёт корректно** (`data.nodes:22` в браузере), так что
3D не падает ни из-за auth, ни из-за пустого графа — он падает из-за gate'а заморозки.
Тест `renders 3D view` несовместим с замороженной конфигурацией: его надо либо удалить/заменить
заглушкой до разморозки 3D, либо включать `3d.enabled=true` в тестовой конфигурации.
Решение за владельцем (см. ниже).

**NoteCard timing (`:101`) — flaky, не auth.** После fix'а ротации select-mode-toggle
рендерится (`isAuthenticated() && mode==='personal'` выполняется), но 500 мс
`waitForTimeout` иногда не хватает на холодном стенде. Соло с settle — проходит;
3/3 в полном сьюте — проходит. Хрупкий `waitForTimeout` — отдельный техдолг, не блокер.

### Вторичный инфра-дефект (для полноты)

Первое воспроизведение дало ложные дополнительные падения графа: образ `kg-test-frontend`
был собран в прошлый прогон без `SKIP_AUTH=false` и **закешировал `VITE_SKIP_AUTH=true`**
в собранный бандл — баннер «Auth is disabled» + нестабильный граф. Лечится пересборкой
`frontend-test` с `SKIP_AUTH=false`. Урок: образ фронтенда необходимо пересобирать при
смене `SKIP_AUTH`, т.к. `VITE_*` — build-time. Это не зависит от auth-fix'а, но делает
«зелёный/красный» прогон недетерминированным при переиспользовании образа.

### Что остаётся решить (не входит в этот fix)

- ~~Судьба теста `3D Graph - renders 3D view`~~ — **решено (2026-12-13, владелец):** тест
  заменён на контрактный `3D Graph - frozen gate redirects to 2D (FREEZE-3D-1)`, который
  фиксирует заморозку зелёным сигналом (redirect на `/graph`, отсутствие 3D-артефактов).
  Настоящий WebGL-базлайн вернётся при разморозке 3D. После замены visual-сьют — **19/19**.
- Хрупкий `waitForTimeout(500)` в сценариях list-view (NoteCard, list view) — заменить ожиданием
  на реальный сигнал готовности списка.
