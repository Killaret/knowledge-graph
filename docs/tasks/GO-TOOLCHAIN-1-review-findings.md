# GO-TOOLCHAIN-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-06 (ревью №55)

Работа: Devin — `661747b` (пин `go 1.26` + `GOTOOLCHAIN: local` в трёх workflows + норма/документы), `eb47a25` (бампы `x/*`), `a02b95c` (закрытие с доказательствами); точечные блокеры по пути `8d617d7` (Dockerfile 1.26), `a06e9ab` (LICENSES.md testcontainers/mongodb), `65f648c` (TS6 `baseUrl`), `0e4c099` (перегенерация индекса).
**Вердикт: принято.** Все пять критериев приёмки закрыты исполнением.

### Проверено исполнением, не по описанию

- **Критерий 1 — CI зелёный на 1.26.** `gh run view 47628875996` → `success` целиком: Backend Checks (`Set up Go` + `golangci-lint` + `Run backend tests` — success), Graph Service Checks, Backend Integration Tests, Config & Migration, NLP, Frontend, Docker Compose. Вопрос шага 4 закрыт: golangci-lint v2.12.2 разбирает модули `go 1.26`, поднимать не нужно.
- **Критерий 2 — CI ловит рассинхрон.** Воспроизведено локально: `GOTOOLCHAIN=go1.25.0 go build ./...` (backend) → `go: go.mod requires go >= 1.26.0 (running go 1.25.0; GOTOOLCHAIN=go1.25.0)`, exit 1. Контроль: `GOTOOLCHAIN=local go build ./...` в `backend` и `services/graph-service` → exit 0 (локальный go1.26.1 ≥ 1.26.0). Механизм тот же, что в CI: `GOTOOLCHAIN: local` в env трёх workflows (`_core-checks.yml:12`, `ci.yml:18`, `main.yml:10`) не даёт setup-go молча докачать тулчейн новее пина.
- **Критерий 3 — образы на 1.26.** `FROM golang:1.26-alpine AS builder` в обоих Dockerfile (`backend/Dockerfile:1`, `services/graph-service/Dockerfile:1`). Лог регрессии Devin (`go-toolchain-regression.log`): builder'ы на `golang:1.26-alpine@sha256:ecb67f98…`, сервисы healthy, все Go-слои PASS (Backend unit/integration, Graph-service integration, PGVECTOR, Redis/Mongo).
- **Критерий 4 — x/* и check-all.** `backend/go.mod`: `go 1.26.0`, без строки `toolchain`, `x/text 0.43` / `x/net 0.61` / `x/crypto 0.58` (транзитивно `x/mod 0.41`, `x/sync 0.24`, `x/sys 0.49`, `x/tools 0.51`); `services/graph-service/go.mod` — те же `x/*` transitively. `go mod verify` → «all modules verified» в обоих. Собственный `check-all.ps1` без `-Quick`: все Go-фазы зелёные — Backend unit (coverage 70.14%), Backend integration, Graph-service unit/integration, frontend unit 1700/1700, NLP 137 passed, BDD TypeScript. `golangci-lint` SKIP локально (не установлен; в CI зелёный — критерий 1).
- **Критерий 5 — норма и производные.** `.windsurfrules` (стек :21 + пример Dockerfile :463), `SKILL.md:18`, `MASTER_PROMPT.md:20`, `MASTER_PROMPT_RU.md:22`, `README.md`/`README.ru.md`, `BOOTSTRAP.md:34`, `ARCHITECTURE_SUMMARY.md:41,129`, `REGRESSION_TEST_PLAN.md:24,74,649` — все называют 1.26. Поиск `go 1.25|Go 1.25|golang:1.25|go-version.*1.25`: ноль в живых конфигах; остатки — `GORM v1.25` (версия библиотеки), тестовые HTML-фикстуры, историческая хроника (`AI_LOG`, `DECISIONS`, `PROJECT_REVIEW` §9, разборы).

### Мелочи (не блокеры)

- 🟡 `docs/PROJECT_REVIEW_AI_AGENTS.md:38` («Технологический стек», §2) всё ещё пишет «Go 1.25 — основной язык (`backend/go.mod`)». Постановка шага 6 сказала «Историю … не трогать», и §9 «Что было исправлено» — действительно история, но §2 — текущее состояние стека, а не хроника. Поправить отдельно, не в этой задаче.
- 🟡 В доказательствах «82 PASS» — двойной счёт: в `check-all` 41 фаза PASS (43 фазы минус 1 SKIP и 1 FAIL), и та же сводка повторяется в финальном блоке. На вердикт не влияет.

### Вне задачи (найдено во время прогона)

Во время моего `check-all` Devin запушил PERF-AUDIT-1 (`246198c`, статус «в работе») с двумя красными сторожами, не связанными с GO-TOOLCHAIN-1: task-index (индекс не перегенерирован под новый файл) и SPEC-AUDIT-1 register (`PERF-AUDIT-1-operability-and-performance.md` отсутствует в реестре) — ловушка TASKS-INDEX-3. Task-index закрыт перегенерацией в этом коммите; SPEC-AUDIT register — за Devin, отдельной правкой.

### Принято

Пять критериев приёмки закрыты исполнением: CI на 1.26 зелёный, мутация рассинхрона красная, образы на golang:1.26-alpine, бампы `x/*` с чистыми `go mod verify` и зелёными Go-фазами check-all, норма и производные согласованы.
