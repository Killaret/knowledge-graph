# CI-GREEN-1. Привести сторожей к зелёному и починить сборку integration graph-service

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; закрыть до публичного пробного деплоя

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

## Связи

- [`OPS-GRAPH-1-http-lifecycle-and-config-bounds.md`](OPS-GRAPH-1-http-lifecycle-and-config-bounds.md) —
  отдельный код graph-service, не смешивать с тестовым stub.
- [`P11-4-slice2-implementation-report.md`](P11-4-slice2-implementation-report.md) —
  источник нового метода `GetEmbeddingStates`.
- [`VERIFY-TESTS-1-current-test-triage.md`](VERIFY-TESTS-1-current-test-triage.md) —
  правила ведения `current-test-triage`.
- [`SPEC-AUDIT-1-specs-vs-code.md`](SPEC-AUDIT-1-specs-vs-code.md) — реестр SPEC-AUDIT.
