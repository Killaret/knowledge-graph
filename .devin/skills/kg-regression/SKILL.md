---
name: "kg-regression"
description: "Тест-стек и регрессия — «прогони e2e», «визуальные тесты», «полный цикл», check-all, start-test, порты 3002/18083: порядок, ловушки Playwright на Windows, чтение отчёта."
triggers:
  - user
  - model
---

# Регрессия и тест-стек

Использовать при запуске E2E, BDD, визуальных тестов, полного цикла, а также при правках `scripts/testing/`.

Выведено из: `scripts/testing/run-full-test-cycle.ps1`, `scripts/testing/check-all.ps1`, `scripts/testing/core-checks.tsv`, `scripts/testing/lib/phase-tracking.ps1`, `.github/workflows/_core-checks.yml`, `.windsurfrules` (раздел Testing Requirements), `docs/operations/TESTING.md`, `docs/tasks/A-3-review-findings.md`. При их изменении скилл проверить.

## Железное правило

E2E, BDD и визуальные тесты гоняются **только** на изолированном тест-стеке. Dev и personal стеки перед этим останавливаются: одновременная работа трёх стеков даёт конфликты портов и нестабильность Docker.

Personal-стек не поднимается без явной просьбы владельца.

## Порядок

```powershell
$env:SKIP_AUTH='false'   # визуальные эталоны строятся без обхода авторизации (VIS-1)
.\scripts\testing\start-test.ps1
.\scripts\testing\seed-test-data.ps1 -NoteCount 20 -LinkCount 10 -Seed 42 -PublicPercent 50
cd frontend; npx playwright test --project=visual --project=visual-real-auth
.\scripts\testing\stop-test.ps1
```

Полный цикл одной командой — `.\scripts\testing\run-full-test-cycle.ps1`. Он сам останавливает и восстанавливает стеки, снимает снимки состояния в `scripts/testing/temp/snapshots/<прогон>/` и печатает пофазный отчёт.

## Порты тест-стека

| Служба | Адрес |
|---|---|
| Frontend | 3002 |
| Backend | 18083 |
| PostgreSQL | 127.0.0.1:15434 |
| Redis | 127.0.0.1:16381 |
| MongoDB | 127.0.0.1:27019 |
| NLP | 127.0.0.1:15002 |
| Graph service | 29090 gRPC, 29091 HTTP |
| nginx public perimeter | 18086 |

База — `knowledge_test`, контейнеры с префиксом `kg-test-`. NLP `/health` открыт, но вычислительные `/embed`, `/extract_keywords`, `/normalize`, `/similarity` требуют `X-Internal-Auth: test-nlp-internal-token` (SEC-ACCESS-1); прямой curl без заголовка обязан получать 401, а не считаться поломкой стека.

`start-test.ps1` и `start-test.sh` перед `down -v` проверяют label `com.docker.compose.project.working_dir` у каждого существующего `kg-test-*`. Чужой worktree блокирует запуск с именем владельца и временем старта. На Windows осознанный захват возможен только через `start-test.ps1 -Force` после проверки процесса другого агента; shell-скрипт force не поддерживает.

**На Windows в Playwright и BDD использовать `http://127.0.0.1:3002`, не `localhost`.** Node резолвит `localhost` в `::1`, и соединение уходит в никуда. Прямой адрес бэкенда `http://127.0.0.1:18083` нужен только для настройки и health-проверок; приложение ходит через прокси `/api` на том же origin.

**`host.docker.internal` не доказывает доступность внешнего интерфейса.** На Docker Desktop он достаёт даже до публикации `127.0.0.1:<port>`, поэтому проверку сетевого закрытия делать по реальному IPv4 хоста из `ipconfig`/`socket.gethostbyname_ex` (например LAN-адрес): loopback обязан соединяться, не-loopback адрес — нет. Урок SEC-ACCESS-1, 2027-01-01.

## Ловушки запуска Playwright вручную

Штатные `npm run test:*` подставляют окружение сами. При прямом вызове `npx playwright test` его нет, и обе ловушки срабатывают молча.

**`FRONTEND_URL` обязателен.** `playwright.config.ts` берёт `baseURL` из него, а без переменной откатывается на `http://localhost:5173` — адрес vite-dev, которого при работе через стек не существует. Симптом: `net::ERR_CONNECTION_REFUSED at http://localhost:5173/...` в тесте, который вчера проходил. Запускать так:

```bash
FRONTEND_URL=http://127.0.0.1:3002 BACKEND_URL=http://127.0.0.1:18083 npx playwright test --project=<имя>
```

**Относительные пути в конфиге разрешаются от каталога процесса, а не от каталога конфигурации.** `tests/setup/.auth/testuser.json` в `auth.setup.ts` и в проекте `visual-real-auth` — относительный. Запуск из `frontend/` пишет и читает верный файл; запуск из корня репозитория создаёт `<корень>/tests/setup/.auth/` — вне `frontend/`, вне его `.gitignore`, и проект этого файла не увидит.

Симптом коварный: прогон проходит, а тест работает со **старым** состоянием, потому что новое ушло в другое место. Проверять по времени изменения файла, а не по факту `1 passed`.

## Как читать отчёт цикла

Фазы регистрируются через общую библиотеку `scripts/testing/lib/phase-tracking.ps1` (для шелла — `phase-tracking.sh`). В отчёте три состояния: `[PASS]`, `[FAIL]`, `[SKIP]`. Пропуск не роняет цикл, любой ненулевой код выхода — роняет.

Автокоммита в цикле нет и быть не должно: он был удалён по решению владельца после того, как рапортовал об успехе при упавших тестах.

При жёсткой остановке причина печатается строкой `Error: <сообщение>` перед итоговым блоком. Если её нет, а фазы все зелёные — смотрите места, где `throw` не сопровождается регистрацией фазы.

## Правка самих скриптов

Логика фаз общая для боевого скрипта и регрессионного теста. Тест `scripts/testing/test-a3-exit-codes.ps1` подключает ту же библиотеку — не копию.

Проверять правки фазовой логики мутацией: временно испортить агрегацию в `lib/phase-tracking.ps1`, прогнать `pwsh -NoProfile -File scripts/testing/test-a3-exit-codes.ps1` и убедиться, что тест упал. Если не упал — тест не измеряет то, что должен.

Подставная упавшая фаза должна отдавать код выхода **2**, а не 1: ошибка, которую этот тест ловит, как раз в том, что проверялась только единица.

## Локальная копия Core Checks

`check-all.ps1` / `check-all.sh` повторяют пять джоб `_core-checks.yml` без управления стеками. Полный режим запускает интеграционные тесты при доступном Docker; `-Quick` / `--quick` регистрирует их как `[SKIP]`. Любой недоступный инструмент также даёт `[SKIP]` с причиной; это не выводится как полностью зелёный прогон. Соответствие команд workflow проверяет `check-core-workflow-sync.mjs` по общему `core-checks.tsv`.

```powershell
.\scripts\testing\check-all.ps1
.\scripts\testing\check-all.ps1 -Quick
```

```bash
./scripts/testing/check-all.sh
./scripts/testing/check-all.sh --quick
```

## Пирамида и команды

| Уровень | Команда |
|---|---|
| Go unit | `cd backend; go test ./...` |
| Go integration | `cd backend; go test -tags=integration ./...` |
| Frontend unit | `cd frontend; npm run test:unit` |
| Frontend покрытие | `cd frontend; npm run test:coverage` |
| E2E | `cd frontend; npx playwright test --project=chromium-skip-auth` |
| BDD | `cd frontend; npm run test:bdd` |
| Визуальные | `cd frontend; npx playwright test --project=visual --project=visual-real-auth` |
| NLP | `cd nlp-service; pytest tests/ -v` |

Найден дефект — регрессионный тест обязателен до закрытия задачи. Уровень выбирается по охвату, тест должен падать до правки. Норма — `.windsurfrules`, блок «Manual Found → Automated Covered».

## Flash-субагенты для детерминированных прогонов

Детерминированные прогоны (unit-сьюты, мутации «сломай → покрасней → восстанови», сторожа вроде `check-ps1-ascii.py`, `npm audit`, `go build`) выносить во flash-субагентов (`deepseek-official/deepseek-flash`), а не считать в контексте ревьюера — меньше токенов и быстрее. Ревьюер оставляет себе чтение диффа, вердикт и находки. Обкатано на ревью №49–52, 2026-12-06.

Ловушки:

- **Flash не видит контекст ревьюера.** Промпт самодостаточный: абсолютный путь репозитория, точные команды, ожидаемый результат и команда восстановления после каждой мутации (`git -C <repo> checkout HEAD -- <file>`).
- **Сериализовать фронтовые vitest-прогоны.** Два субагента, гоняющих `npx vitest` в одном `frontend/`, конфликтуют — запускать по одному.
- **Docker-стек не отдавать flash.** E2E/визуальные прогоны трогают общий `kg-test-*`-стек, который может быть занят владельцем («стенд у владельца», GO-TOOLCHAIN-1); решение трогать стенд — за ревьюером.
- **Мутацию проверять ассертом, не компиляцией.** Требовать от flash строку упавшего ассерта (`expected null to be 'application/json'`, `Should be true`), а не просто «FAIL»: зелёная мутация — находка о самой мутации (kg-work, шаг 3).

### Реализация у Devin — кастомный профиль `kg-runner`

Встроенные профили Devin норме не отвечают: `subagent_general` идёт на той же премиум-модели, что и родитель (по документации — «стоит как ещё одна полная сессия»), а `subagent_explore` не имеет `exec` и сторожа прогнать не может. Дешёвый exec-capable маршрут один — кастомный профиль [`.devin/agents/kg-runner.md`](../../agents/kg-runner.md): `model: swe-2-flash`, инструменты `read/grep/glob/exec`, системный промпт запрещает правки файлов, Docker-стеки и деструктивный git. Каталог `.devin/agents/` разблокирован в `.gitignore` тем же коммитом — без этого профиль не коммитится.

Ловушки (кейс 2026-12-06):

- **Профили подхватываются на старте сессии.** Созданный в середине сессии профиль падает с `Subagent failed to start` — хотя `devin doctor` его видит (`pass custom subagent profiles — 1 profile(s) loaded`). Активируется со следующей сессии; не путать с невалидной моделью: проверка frontmatter — `"<Windsurf>/resources/app/extensions/windsurf/devin/bin/devin.exe" doctor` (бинарь не в PATH git-bash).
- **Идентификатор модели не проверяется ни doctor'ом, ни при старте сессии.** Неразрешённая модель по документации игнорируется в пользу дефолта — первый боевой прогон профиля сверять с ожиданием, а не считать зелёным по умолчанию.
- **Fallback — `subagent_general`.** Пока профиль не активен (или модель недоступна), прогоны делегируются ему с той же дисциплиной: экономии по модели нет, но контекст ревьюера защищён — это самостоятельная ценность, подтверждена на сторожах DOC-AUDIT-2 2026-12-06.

Задание kg-runner — то же, что flash у DeepSeek: самодостаточный промпт, абсолютный рабочий каталог, точные команды по одной, ожидаемый результат, команда восстановления после каждой мутации. Вывод сторожей для review-findings требовать дословно.
