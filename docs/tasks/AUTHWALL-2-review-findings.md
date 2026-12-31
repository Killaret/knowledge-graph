# AUTHWALL-2 — разбор ревью №113 (реализация, DeepSeek, 2027-01-01)

**Вердикт: принято.**

**Предмет:** `bfa921e` (реализация), `0869676` (старт), `0386fd1` (handoff);
проверка на `HEAD = 0386fd1`. Personal-стек не поднимался и не изменялся;
live-проверки — на изолированном `kg-devin-authwall2` (`3202/20083`).

## Критерии приёмки

| AC | Вердикт | Независимое подтверждение |
|---|---|---|
| 1. Ручная короткая заметка/правка — `is_imported=false`, `content_status=NULL` | выполнен | live API: `POST /notes` с `metadata.source_url`, `is_imported:true` и `content_status:"unavailable"` сохранился как `is_imported=false`, `content_status=null`; unit/integration notehandler |
| 2. Thin import — `needs_review`; пустой/authwall/owner-annotation — `unavailable`; исключение из embeddings/gamma; verify возвращает и пересчитывает | выполнен | classifier unit; worker и embedding integration; live: thin import → `needs_review`, после `reviewed=true` статус `null` и в БД появилась строка `note_embeddings`; до verify embedding не создаётся |
| 3. После импорта UI показывает N и now/later; список с причиной/чекбоксом; общий контракт для Go и Java | выполнен | live real-auth 3/3; `ImportBatch` возвращает top-level `needs_review`; async/status refs и bookmarklet содержат `is_imported/content_status/reason`; скриншоты просмотрены |
| 4. При изменении статусной заметки UI спрашивает и по умолчанию сохраняет; API без решения статус не снимает; verify пересчитывает | выполнен | live: сохранение с изменённым title/текстом без `reviewed` сохранило `needs_review`; `reviewed:false` → `unavailable`, `reviewed:true` → `null`; `reviewed` внутри import item проигнорирован; unit/интеграционные тесты редакторов и handler |
| 5. `authwall-mark`: dry-run/hash/Personal guard; успешный проход на копии воспроизводит hash, переклассифицирует 32 thin, не меняет контент/metadata/ручные связи | выполнен | CLI-пробы отказов; независимо восстановленная копия backup: hash `7ce3e84629eb305756fe490f4cee91c3123b1473bc78dc0f2fbd13eee9051b3d`, 32 `needs_review` / 19 `unavailable` / 66 без статуса; apply: 51 статус, 51 embedding удалён, контент/metadata и 258 связей (16 ручных) не изменились |
| 6. Обязательные мутации красные | выполнен | шесть независимых мутаций ниже — все красные, файлы восстановлены |
| 7. Миграция, API/OpenAPI, документация обновлены | выполнен | миграция 043 применена на копии; констрейнт допускает `unavailable` и `needs_review`; OpenAPI/API_EN/архитектура/операционные документы обновлены в составе `bfa921e` |

## Что проверено исполнением

- `cd backend && go test ./...` — exit 0, все пакеты зелёные.
- `cd frontend && npm run test:unit` — **181/181 файлов, 1900/1900 тестов**.
- `npm run check` — 0 ошибок, 0 предупреждений (только прежнее
  SvelteKit-уведомление о `tsconfig`/`paths`); `npm run lint` — exit 0;
  `npm run check:circular` — циклов нет (267 файлов).
- `python scripts/verify/test_preflight.py` — **22/22 OK**.
- Целевые интеграционные тесты с real PostgreSQL:
  `TestMigration043_*` и `TestEmbeddingRepository_ContentReviewStatusesExcluded` —
  ok (31.9s); `TestAuthwallMarkIntegration_ReclassifiesThinAndPurgesEmbeddings` —
  ok (17.5s); worker `ExcludedContentStatusesExcludedFromGamma` и
  `ComputeEmbeddingSkipsExcludedContentStatuses` — ok (24.9s);
  `TestNoteHandlerIntegrationSuite/TestReviewedDecision` — ok (17.6s).
- Live real-auth `tests/authwall-2-live.spec.ts` на изолированном стенде —
  **3/3 passed (14.3s)**: mass import notice/count, verify/reject, standalone
  edit с default preserve и explicit verify, bookmarklet review list.
- Скриншоты `docs/agents/screenshots/authwall-2/` просмотрены:
  notice с числом 2 и последствием для automatic links; список из двух строк с
  reason/open/reviewed; завершение проверки; редактор с default «leave» и
  выбранным verify; bookmarklet review list.

### Независимая проверка корпусной копии

Из `backup-personal-daily-2026-12-29-231837-post-ac5.sql.gz` поднята
одноразовая копия в отдельном pgvector-контейнере (Personal-стек и его тома не
затрагивались), применены миграции 042 и 043, после проверки контейнер удалён.

- До записи: 117 живых заметок, 107 imported и 10 manual; независимый запуск
  inventory CLI воспроизвёл заявленный hash и counts `needs_review=32`,
  `unavailable=19`, `NULL=66`, `borderline=4`; gamma-пары
  `flagged×flagged=63`, `flagged×content=77`, `content×content=102`.
- `authwall-mark --apply` с этим hash: `status rows written=51`,
  `embedding rows purged=51`; после записи распределение
  `needs_review=32`, `unavailable=19`, `NULL=66`, embeddings 121 → 70,
  embeddings у помеченных 0.
- Контроль до/после: MD5 контента/metadata `fccc8b2e…` совпал, 258 связей
  (включая 16 ручных) сохранились. Поведение отказа подтверждено отдельно:
  без `--dsn`/`--expect-hash`, при `--apply --dry-run`, при Personal-подобном
  DSN и при установленном `DATABASE_URL` без `--dsn` — rc=1, записи нет.

## Независимые мутации

Все шесть применялись к реальному коду, гонялся целевой тест, затем файл
восстанавливался:

| Мутация | Красное доказательство |
|---|---|
| `thin-body` снова автоматически `unavailable` в `contentstatus.Classify` | `go test ./internal/application/contentstatus` — fail, ожидался `needs_review` |
| Убрать `WithIsImported(true)` в async import | `TestProcessImportTask_AUTHWALL2_ShortImportsNeedReviewAndSkipEmbedding` — fail по `IsImported` |
| Убрать `WithIsImported(true)` в `buildImportNote` (`/import/batch`) | `TestImportBatch_AUTHWALL2_ThinImportNeedsReviewAndSkipsEmbedding` — fail |
| Отключить отказ `authwall-mark` для Personal-подобного DSN | `TestValidateTargetDSN_RejectsPersonalLikeTargets` — fail |
| Убрать `needs_review` из единого embedding-предиката | `TestEmbeddingRepository_ContentReviewStatusesExcluded` — fail на real PostgreSQL |
| Сделать `reviewDecision` по умолчанию `verify` в `EditNoteModal` | `EditNoteModal.spec.ts` — fail на default preserve |

## Неблокирующие границы

- 🟡 **Legacy-backfill эвристичен.** Миграция 043 помечает существующие строки
  с `metadata.source_url` или импортным заголовком как `is_imported=true`:
  старая ручная API-заметка с `source_url` до миграции будет считаться
  импортной. Это осознанный одноразовый backfill, в комментарии миграции и
  отчёте он назван; для новых заметок происхождение уже явное, runtime-эвристики
  нет. Владельцу стоит помнить о границе для старых данных.
- 🟡 **`authwall-mark` — одноразовый migration step.** При повторном запуске с
  новым hash он перезапишет и явные пользовательские решения по статусам
  (например, уже проверенную заметку снова поставит в `needs_review` или
  `unavailable`). Это прямо записано в `docs/operations/AUTHWALL.md` как
  граница инструмента; для штатного review flow он не предназначен.
- 🟡 **Graph-service читает embeddings без status-предиката.**
  `services/graph-service/internal/db/postgres_client.go:265` не дублирует
  исключение `unavailable`/`needs_review`; штатный конвейер (импорт, worker,
  `authwall-mark`, backend-предикат) не оставляет embeddings у помеченных
  заметок, поэтому на текущем flow это защита глубины, а не наблюдаемый
  дефект. При появлении stale-строки semantic-рекомендации graph-service могут
  её увидеть; перенос предиката в graph-service — отдельная доработка.
- 🟡 **Служебные действия Cockpit** (`archiveComet` → type `debris`, refetch
  apply) не показывают вопрос о проверке, но статус при них не снимается;
  молчаливого снятия нет. Вопрос задаётся в основных редакторах заметки.

Все четыре границы вынесены в отдельную постановку
[`AUTHWALL-2-FIX-1`](AUTHWALL-2-FIX-1-followup-boundaries.md) (бэклог после 1.0).

**Итог:** `AUTHWALL-2` принят (ревью №113).
