# CI-GREEN-1. Привести сторожей к зелёному и починить сборку integration graph-service

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** на ревью DeepSeek — реализация Devin завершена 2027-01-02

## Зачем

Промежуточное ревью Gordon (2027-01-01, `REVIEW-FULL-1-findings.md`, п. 26 top, 79) и
повторные прогоны на `997bfcb` показывают, что полный `check-all` остаётся красным не
из-за одного, а из-за нескольких реестров, и integration-тесты graph-service не
компилируются. Красный CI перед облачным деплоем означает, что зелёный прогон нельзя
предъявить как доказательство готовности; это отдельная от продуктовых задач работа
обвязки.

## Что подтверждено исполнением на `997bfcb`

Проверки запускались в `D:\knowledge-graph-review`:

| Проверка | Результат |
|---|---|
| `node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` | **PASS** — `Workflow sync OK: 63 local phases match 63 CI steps` (после прихода `997bfcb`; ранее был drift по `Run personal-guard harness plugin tests`) |
| `npm run check` в `frontend` | **PASS** — 0 errors, 0 warnings |
| `node scripts/testing/check-tasks-index.mjs .` | **PASS** на `997bfcb` (после добавления новых постановок индекс нужно перегенерировать) |
| `node scripts/testing/check-current-test-triage.mjs .` | **FAIL** — 55 тестовых файлов отсутствуют в `docs/verify/current-test-triage.md` (число растёт с новыми тестами) |
| `node scripts/testing/check-spec-audit-1-register.mjs .` | **FAIL** — 20 файлов `docs/tasks/` не занесены в `docs/tasks/SPEC-AUDIT-1-register.md`; новые постановки этого дня могут увеличить список |
| `node scripts/testing/check-licenses.mjs .` | **FAIL** — `axe-core` отсутствует в `docs/LICENSES.md` |
| `go test -tags=integration -run '^$' ./internal/api/...` в `services/graph-service` | **FAIL** — `grpc_integration_test.go:56`: `*stubPostgresClient does not implement db.PostgresClient (missing method GetEmbeddingStates)` |
| полный `check-all.ps1` без `-Quick` | по отчёту Gordon — exit 1 с перечисленными FAIL; локально не запускался из-за стоимости (по норме — только по запросу/на выпускных воротах) |

Остальные пункты отчёта Gordon про `ClusterLegend.svelte`/TS и task index date на
`997bfcb` **сняты**: `npm run check` зелёный, `check-tasks-index` зелёный. `check-hooks-active`
в чистом worktree требует штатной активации `npm ci --ignore-scripts` + `npm run prepare`
(это норма WORKTREES-3, а не дефект кода).

`go test -tags=integration` graph-service падает на компиляции, потому что после P11-4
slice 2 в `db.PostgresClient` появился `GetEmbeddingStates`
(`services/graph-service/internal/db/postgres_client.go:88,324-327`), а тестовый
`stubPostgresClient` в `internal/api/grpc_integration_test.go` строки 270–320 его не
реализует. Это test-only дефект, но он блокирует всю integration-фазу API-пакета.

## Что сделать

### 1. Дореализовать тестовый stub graph-service

1. Добавить `GetEmbeddingStates` в `stubPostgresClient` с осмысленным поведением
   (возвращать пустой/детерминированный набор fingerprint’ов по входным noteID или
   данные, ожидаемые существующими тестами), не меняя production-интерфейс ради
   теста.
2. Прогнать `go test -tags=integration -p=1 -count=1 ./...` в `services/graph-service`;
   если после компиляции проявятся новые падения P11-4/других тестов — исправить
   причину или зафиксировать как отдельную находку с воспроизведением, не ослабляя
   существующие тесты.
3. Проверить, что `go test ./...` и `go vet ./...` graph-service зелёные.

### 2. Закрыть реестры без подгонки

1. **`docs/verify/current-test-triage.md`:** добавить все файлы, которые перечисляет
   `check-current-test-triage` (на момент постановки 55), с обязательными полями:
   `test path | layer | areas | release relevance | verdict | evidence basis | action |
   replacement coverage | notes`. Каждая строка — осмысленный вердикт/доказательство,
   а не копия шаблона; для новых тестов P11-4/AUTHWALL/SEC-ACCESS указать, что они
   покрывают и как проверяются. Нельзя ослаблять сканер/исключать файлы ради зелёного.
2. **`docs/tasks/SPEC-AUDIT-1-register.md`:** внести все файлы `docs/tasks/`, которые
   требует `check-spec-audit-1-register` (на `997bfcb` — 20, плюс новые постановки,
   появившиеся после среза), в существующую таблицу файлов этапа E в том же формате
   (`| файл | не начат (добавлено после сдачи аудита) |` или содержательный вердикт,
   если задача уже разобрана). Сводку/счётчики не подгонять; проверить
   `check-spec-audit-1-register` и его тесты.
3. **`docs/LICENSES.md`:** добавить `axe-core` (прямая dev-зависимость фронтенда,
   `frontend/package-lock.json`: версия 4.14.1, лицензия MPL-2.0, источник — файл
   LICENSE пакета) в таблицу фронтенд-зависимостей по правилам файла. Убедиться, что
   `node scripts/testing/check-licenses.mjs .` зелёный и других пропусков нет.
4. После этих правок прогнать `check-core-workflow-sync`, `check-tasks-index`,
   `check-spec-audit-1-register`, `check-current-test-triage`, `check-licenses`,
   `check-docs-links`, `check-decisions`, `check-board-limits`, `check-commit-authorship`
   (последний — на своём диапазоне), `python scripts/ai/check-board.py`.
5. Дополнительно **не ослаблять сторожа**: не менять пороги/исключения, не удалять
   тестовые файлы и не подменять вердикты triage пустыми значениями. Если какой-то
   сторож требует решения/согласования (например, новая категория теста), записать это
   отдельной строкой в отчёт, а не прятать.

### 3. Отчёт

Приложить таблицу «сторож → до → после → команда», вывод graph-service integration,
список добавленных строк в реестры и версию/лицензию axe-core. Если после фикса
какой-то FAIL остаётся вне задачи, назвать его и его задачу.

## Что не делать

- Не запускать полный `check-all.ps1` без запроса/выпускных ворот; достаточно
  перечисленных сторожей и релевантных тестов.
- Не менять продуктовый код ради обхода сторожей; здесь только тестовый stub и реестры
  (плюс честные исправления, если тест падает по реальной причине).
- Не трогать `SEC-ACCESS-1`, `CLEAN-3` и новые security-постановки, кроме синхронизации
  реестров.
- Не запускать Personal-стек и не трогать данные.

## Критерии приёмки

1. `go test -tags=integration -p=1 -count=1 ./...` в graph-service компилируется и
   проходит (или каждое оставшееся падение воспроизведено и заведено отдельной задачей
   с указанием, что интеграционная фаза не зелёная — но тогда критерий 1 не закрыт).
2. `check-current-test-triage`, `check-spec-audit-1-register`, `check-licenses`
   зелёные; `axe-core` внесён с верной лицензией; triage-строки содержательны.
3. `check-core-workflow-sync`, `check-tasks-index`, `check-docs-links`,
   `check-decisions`, `check-board-limits`, `check-commit-authorship`,
   `check-board.py` зелёные на итоговом дереве.
4. Ни один сторож не ослаблен и ни один тест не удалён ради зелёного; в отчёте есть
   команды и выводы до/после.
5. Полный `check-all` на момент сдачи не имеет известных FAIL, кроме явно названных
   внешних/требующих решения; при сомнении — перечислить, что осталось.

## Отчёт реализации Devin (2027-01-02)

### Сводка

1. **Graph-service integration восстановлен.** `stubPostgresClient` теперь реализует
   `GetEmbeddingStates` пустым детерминированным списком; production-интерфейс не менялся.
   Отдельный коммит: `513e577 fix(ci-green-1): implement embedding states in grpc integration stub`.
2. **`current-test-triage` закрыт без ослабления сканера.** Добавлены 23 содержательные
   registry-строки, покрывающие все 52 артефакта, которые сторож перечислял после трёх
   SEC-строк. Группировка использована только внутри одной области и одного основания;
   `evidence-compatible` ставился лишь там, где есть задокументированный живой прогон
   или красная мутация. Иначе вердикт оставлен `useful regression`.
3. **SPEC-AUDIT register закрыт и проверен.** Исходные 20 пропусков были закрыты раньше
   коммитом `cef72e2`; новые постановки `NOTE-TRACE-1`, `SEC-REDIS-1`, `SEC-NET-1` уже
   внесены их авторами. В этой задаче реестр не редактировался, но сторож и его
   fixture-тесты прогнаны на итоговом дереве.
4. **`axe-core` внесён в инвентарь.** Проверен не только metadata field, а сам файл
   `frontend/node_modules/axe-core/LICENSE`: `axe-core 4.14.1`, лицензия `MPL-2.0`,
   прямая dev-only зависимость a11y-сканера. Строка добавлена в `docs/LICENSES.md`.
5. **Ни один сторож не ослаблен и ни один тест не удалён.** Diff этой задачи после
   stub-коммита ограничен `docs/verify/current-test-triage.md`, `docs/LICENSES.md` и
   этим отчётом.

### Сторож → до → после → команда

| Сторож | До | После | Команда |
|---|---|---|---|
| graph-service integration compile | `grpc_integration_test.go:56:15`: `stubPostgresClient` не реализует `GetEmbeddingStates`, build failed | `ok knowledge-graph-graph-service/internal/api 0.994s`; полный integration-прогон зелёный | `cd services/graph-service && go test -tags=integration -p=1 -count=1 ./...` |
| graph-service unit/vet | красный CI маскировался compile-fail | `go test ./...` exit 0; `go vet ./...` exit 0; `gofmt -d` пуст | `cd services/graph-service && go test ./...`; `go vet ./...` |
| current-test-triage | после SEC-строк: 52 файла missing (исходно в постановке 55) | `298 rows cover 524 scanned test artifact(s)` | `node scripts/testing/check-current-test-triage.mjs .` |
| current-test-triage self-tests | не запускались на красном реестре | все fixture-случаи PASS, включая реальный репозиторий | `node scripts/testing/check-current-test-triage.test.mjs` |
| SPEC-AUDIT-1 register | на `997bfcb`: 20 task files missing | `257 required task files listed`; fixture-тесты PASS | `node scripts/testing/check-spec-audit-1-register.mjs .`; `.test.mjs` |
| licenses | `MISSING in LICENSES.md: axe-core`; `FAIL: 1 missing, 0 copyleft` | `License check OK: 88 direct dependencies, 81 inventory entries, no copyleft` | `node scripts/testing/check-licenses.mjs` |
| core workflow sync | PASS ещё на стартовом срезе | `63 local phases match 63 CI steps` | `node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` |
| task index | PASS на стартовом срезе | `395 entries, no drift, no broken board links` | `node scripts/testing/check-tasks-index.mjs .` |
| docs links | не был причиной долга | `Docs OK` | `node scripts/testing/check-docs-links.mjs .` |
| decisions | не был причиной долга | `Decisions OK` | `node scripts/testing/check-decisions.mjs .` |
| board limits | 2027-01-02 краснел временно из-за пяти реплик 2026-12-29; затем входящая board-работа удалила просроченные реплики по retention | `Board limits OK: Devin 2/6 в работе, на ревью 4/10, бэклог 83 строк` | `node scripts/testing/check-board-limits.mjs .` |
| board lint | не был причиной долга | `check-board: OK (6 warnings)` | `python scripts/ai/check-board.py` |
| commit authorship | не был причиной долга | `Commit authorship OK` на диапазоне `main..HEAD` | `node scripts/testing/check-commit-authorship.mjs .` |

### Graph-service integration

До правки воспроизведение было точным:

```text
internal\api\grpc_integration_test.go:56:15: cannot use &stubPostgresClient{}
as db.PostgresClient value in assignment: *stubPostgresClient does not implement
db.PostgresClient (missing method GetEmbeddingStates)
FAIL knowledge-graph-graph-service/internal/api [build failed]
```

После правки compile-only прогон `go test -tags=integration -run '^$' ./internal/api/...`
дал `ok ... [no tests to run]`, а полный integration-прогон:

```text
ok knowledge-graph-graph-service/cmd/clustering-recalc 1.079s
ok knowledge-graph-graph-service/cmd/server 0.255s
ok knowledge-graph-graph-service/internal/api 0.994s
ok knowledge-graph-graph-service/internal/cache 0.141s
ok knowledge-graph-graph-service/internal/clustering 0.219s
ok knowledge-graph-graph-service/internal/config 0.878s
ok knowledge-graph-graph-service/internal/db 8.524s
ok knowledge-graph-graph-service/internal/engine 1.399s
ok knowledge-graph-graph-service/internal/subscriber 0.402s
ok knowledge-graph-graph-service/internal/systemlog 1.066s
```

Независимое CI-подтверждение уже есть: в run `53201194837` на `01a296d`
`Core Checks / Graph Service Checks` — success. Тот же run был красным только в
`Core Checks / Frontend Checks` на шаге `Check task index` из-за параллельного
docs-дрейфа, а не из-за graph-service.

### Добавленные triage-строки

Всего 23 строки закрывают 52 scanned artifacts. Список row keys:

1. `backend/cmd/authwall-mark/main_integration_test.go`
2. `group:backend-authwall-unit` — 5 unit-файлов AUTHWALL provenance/classifier/inventory/CLI
3. `backend/internal/infrastructure/db/postgres/migration_043_integration_test.go`
4. `backend/internal/infrastructure/db/postgres/link_pair_lock_test.go`
5. `group:backend-gamma-policy` — `gamma_policy_v1_test.go`, `gamma_selection_test.go`
6. `group:fe-p11-clusters` — 7 файлов кластерной модели, legend и cluster list
7. `group:fe-ux6-links` — `parallel-links`, `LinkTooltip.parallel`, `CockpitNoteDetails.links`
8. `group:fe-global-search-overlay` — hotkey/layout/editable-target/exclusive-overlay
9. `group:fe-notes-comets` — notes page/API/store refresh контуры
10. `frontend/src/features/import-review/ImportReviewPanel.spec.ts`
11. `frontend/tests/authwall-2-live.spec.ts`
12. `frontend/tests/ui-i18n-2-live.spec.ts`
13. `frontend/tests/ux-4-graph-live.spec.ts`
14. `frontend/tests/ux-5-live-use-bugs.spec.ts`
15. `frontend/tests/ux-6-note-links-live.spec.ts`
16. `frontend/tests/ux-6-pair-merge-live.spec.ts`
17. `scripts/ai/tests/board-parse-holder.test.mjs`
18. `scripts/devops/test_lint_scripts.py`
19. `scripts/verify/test_protected_control.py`
20. `scripts/verify/test_protected_snapshot.py`
21. `group:graph-p11-engine` — 6 файлов engine clustering/layout/bench
22. `group:graph-p11-service-api` — 6 файлов clustering service/API/recalc/rename/budget
23. `services/graph-service/internal/engine/layout_test.go`

Основания не копировали шаблон:

- backend unit: свежий `cd backend && go test ./...` — exit 0, все пакеты зелёные;
- frontend unit: точечный прогон всех 19 новых frontend-файлов — **19/19 files, 129/129 tests passed**;
  полный повторный `npm run test:unit` — **188/188 files, 1971/1971 tests passed**;
- script/guard tests, запущенные локально: `board-parse-holder` 20/20 cases,
  `test_lint_scripts.py` 4/4, `test_protected_control.py` 4/4,
  `test_protected_snapshot.py` 15/15;
- graph-service: свежие unit/vet/integration выше плюс документированные mutation probes
  P11-4 slice1–3;
- e2e и feature-файлы с вердиктом `evidence-compatible` ссылаются на уже принятые живые
  прогоны/мутации в `AUTHWALL-2` review №113, `UX-4` №106, `UX-6` №107,
  `UX-6-PAIR-MERGE-1` №109 и `UI-I18N-2`; они не объявлялись доказанными только по чтению кода.

### Проверка полного frontend suite

Первый полный `npm run test:unit` на параллельно нагруженной машине не был использован как
зелёное доказательство: все 1946 выполненных тестов прошли, но два unrelated suite
`GraphCanvas.events.spec.ts` и `GraphCanvas.reveal.spec.ts` упали в `beforeAll` по
10s hook timeout. Эти два suite изолированно прошли **2/2 files, 25/25 tests**, после чего
полный повтор без параллельной нагрузки дал **188/188 files, 1971/1971 tests passed**
за 144.84s. Это записано как инфраструктурная чувствительность измерения, а не как
продуктовый FAIL; отдельной задачи из него не заводится, потому что воспроизводимого
красного поведения после повторного полного прогона нет.

### Лицензия axe-core

Проверено по файлу пакета после `npm ci`:

```text
frontend/node_modules/axe-core/LICENSE: Mozilla Public License, version 2.0
package.json license: MPL-2.0
locked version: 4.14.1
dev dependency: true
```

В `docs/LICENSES.md` добавлена строка:

```text
| axe-core | npm | MPL-2.0 | LICENSE пакета 4.14.1; dev-only a11y scanner |
```

MPL-2.0 не входит в список copyleft-лицензий, запрещённых текущим сторожем
(`GPL`, `LGPL`, `AGPL`, `SSPL`, `EUPL`); задача требовала точный инвентарь прямой
dev-зависимости, а не пересмотр лицензионной политики. Если владелец захочет запретить
weak copyleft даже в dev-only инструментах, это отдельное решение и отдельная постановка.

### Что осталось вне задачи

1. Полный `check-all.ps1` сознательно не запускался — это прямо запрещено постановкой
   без выпускных ворот. Все перечисленные в критерии составные сторожа на итоговом
   дереве зелёные; известного FAIL в проверенной поверхности нет.
2. `check-board-limits` даёт warning о просроченной строке `JAVA-ARCH-REVIEW-1` у DeepSeek,
   а `check-board.py` — шесть standing warnings (legacy metadata, задачи вне доски/архива,
   размер AI_LOG, старые track-worktree). Это warnings существующей board hygiene, не FAIL
   и не следствие CI-GREEN-1.
3. Постановки P11-4 находятся в активной переработке/ревью у другого track. Triage-строки
   описывают существующие файлы и их текущие доказательства; они не принимают саму
   кластеризацию и не заменяют ревью P11-4.
4. `SEC-ACCESS-1` остаётся на ревью DeepSeek; здесь она не переоценивалась.

## Связи

- [`OPS-GRAPH-1-http-lifecycle-and-config-bounds.md`](OPS-GRAPH-1-http-lifecycle-and-config-bounds.md) —
  отдельный код graph-service, не смешивать с тестовым stub.
- [`P11-4-slice2-implementation-report.md`](P11-4-slice2-implementation-report.md) —
  источник нового метода `GetEmbeddingStates`.
- [`VERIFY-TESTS-1-current-test-triage.md`](VERIFY-TESTS-1-current-test-triage.md) —
  правила ведения `current-test-triage`.
- [`SPEC-AUDIT-1-specs-vs-code.md`](SPEC-AUDIT-1-specs-vs-code.md) — реестр SPEC-AUDIT.
