# VERIFY-MASTER-1 — этап 1: разведка реализации и gap analysis

Дата разведки: 2026-12-13. Исполнитель: Devin. Основание: [`../tasks/VERIFY-MASTER-1-evidence-testing-master.md`](../tasks/VERIFY-MASTER-1-evidence-testing-master.md), этап 1.

Это **не прогон приёмки** и не доказательство инвариантов. Документ отвечает на более ранний вопрос: что уже есть в реализации, стенде и тестовых слоях, чего не хватает для доказательного тестирования 1.0 и где норма расходится с поведением. Живой стенд на этом шаге не поднимался; выводы основаны на чтении кода, эксплуатационных документов, существующих тестов и принятых частей SPEC-AUDIT-1.

## 1. Входные материалы и правила сверки

Нормативная рамка:

- [`../tasks/VERIFY-PLAN-1-testing-types-and-architecture.md`](../tasks/VERIFY-PLAN-1-testing-types-and-architecture.md) — три контура (регрессия/приёмка/качество), опрос видов тестирования и архитектура уровней.
- [`../tasks/VERIFY-PLAN-2-expansion-options-detail.md`](../tasks/VERIFY-PLAN-2-expansion-options-detail.md) — сравнение вариантов расширения тестирования; принятые решения 137 влияют на требования к harness/inventory.
- [`../tasks/VERIFY-PLAN-3-invariant-areas.md`](../tasks/VERIFY-PLAN-3-invariant-areas.md) — карта областей O1–O12 и окон доказательства.
- [`../tasks/VERIFY-BACKEND-1-backend-invariant-areas.md`](../tasks/VERIFY-BACKEND-1-backend-invariant-areas.md) — backend-разложение O1–O12.
- [`../tasks/VERIFY-FRONTEND-1-frontend-evidence-track.md`](../tasks/VERIFY-FRONTEND-1-frontend-evidence-track.md) — frontend-разложение и UX-инварианты.
- [`../tasks/VERIFY-INVENTORY-1-decision-inventory.md`](../tasks/VERIFY-INVENTORY-1-decision-inventory.md) — будущий нормативный инвентарь точек решений.
- [`../tasks/VERIFY-LOG-1-system-event-journal.md`](../tasks/VERIFY-LOG-1-system-event-journal.md) — будущий системный журнал.
- [`../tasks/VERIFY-HARNESS-1-run-harness.md`](../tasks/VERIFY-HARNESS-1-run-harness.md) — будущие писатели и harvest.
- [`../tasks/VERIFY-ENV-1-test-environment-preflight.md`](../tasks/VERIFY-ENV-1-test-environment-preflight.md) — будущий preflight и контур копии.
- [`../tasks/VERIFY-PROFILE-1-profile-consolidation.md`](../tasks/VERIFY-PROFILE-1-profile-consolidation.md) — консолидация профиля.

Фактическая база сравнения:

- принятые этапы A–B и начатый этап C [`../tasks/SPEC-AUDIT-1-register.md`](../tasks/SPEC-AUDIT-1-register.md);
- код `backend/`, `services/graph-service/`, `nlp-service/`, `frontend/src/`;
- эксплуатационные документы `docs/operations/TESTING.md`, `BACKUP.md`, `REGRESSION_TEST_PLAN.md`, `VERIFY_BY_SPEC.md`, `VERIFY_PROFILE_KG.md`;
- существующие скрипты `scripts/testing/` и `scripts/verify/`.

Метки покрытия SPEC-AUDIT:

- **подтверждено SPEC-AUDIT** — поведение уже разобрано и принято в реестре;
- **не покрыто SPEC-AUDIT** — этап C–E ещё не дошёл до постановки или разбор не начат;
- **требует прямой разведки кода** — VERIFY нужен ответ независимо от SPEC-AUDIT.

## 2. Краткий вывод

Продуктовые механизмы в большинстве областей существуют: заметки, связи, гамма-связи, поиск, удаление/восстановление, напоминания, NLP-очередь, graph-service, кэш, SSE, тестовый стек и многослойные тесты реально присутствуют. Часть из них уже имеет сильные подтверждения в SPEC-AUDIT.

Главный разрыв не в том, что система «ничего не делает», а в том, что она **не оставляет проверяемого следа решений**. Сейчас нельзя восстановить по одному correlation id цепочку «HTTP-запрос → постановка задачи → NLP → артефакт → автосвязи → событие графа → SSE → UI». Логи есть, но это разнородный человекочитаемый текст без обязательного конверта события; таблицы и коллекции есть, но нет канонического системного журнала `event_log`; тесты есть, но они проверяют преимущественно конечные эффекты и не пишут машинно проверяемый журнал прогона с окнами/писателями.

Поэтому этап 1 подтверждает правильность мастер-плана: первым инфраструктурным блоком должны идти **VERIFY-LOG-1, VERIFY-INVENTORY-1, VERIFY-HARNESS-1 и VERIFY-ENV-1**. Без них невозможно доказать даже уже существующее поведение на полном уровне.

## 3. Что уже есть в тестовой и доказательной инфраструктуре

### 3.1 Существующие слои тестирования

| Слой | Что есть сейчас | Оценка для VERIFY |
|---|---|---|
| Go unit/integration | 165 файлов `*_test.go` в `backend/`; testify, testcontainers, miniredis; отдельные integration-тесты worker/graph/repository | Сильная база для регрессии, но не пишет журнал доказательств |
| Frontend unit | 201 файл `*.spec/test` в `frontend/src`/`frontend/tests`; Vitest + Testing Library | Закрывает компонентную логику; визуальные инварианты полного уровня ещё не сведены к единой измерительной модели |
| Playwright e2e | проекты skip-auth/real-auth/visual; команды `test`, `test:realauth`, `test:visual*` в `frontend/package.json` | Есть вход для UI-доказательств, но наблюдения не записываются в `run-*.jsonl` по схеме |
| BDD | Cucumber-команды `test:bdd*` | Полезен как регрессионный слой, но не является доказательным контуром сам по себе |
| NLP pytest | `nlp-service/tests`, структурный чанкер и API-флаги | Даёт хорошие доказательства на уровне сервиса; сквозная цепочка из backend не восстанавливается |
| Визуальная регрессия | Playwright screenshots + Argos | Механизм есть, но live-проверка токена/окружения ещё не выполнена и не включена в preflight как обязательное доказательство |
| Полный цикл | `scripts/testing/run-full-test-cycle.*`, `check-all.*`, `start-test.*`, `seed-test-data.*` | Есть операционная дисциплина, но нет нормативного preflight-отчёта для прогона 1.0 |
| CI | `.github/workflows/_core-checks.yml`, `main.yml`, `frontend-tests.yml`, `ci.yml`: Go unit/integration, frontend unit/coverage, NLP pytest, BDD/e2e подмножества | Даёт регрессионную зелень, но машинно не отвечает на вопрос «какое поведение доказано каким наблюдением» |
| Lighthouse/performance tooling | команда `test:lighthouse`, отдельные скрипты измерения кадров графа | Точечные инструменты есть, но они не связаны с P-01–P-03 и журналом прогона |
| Проверяющие скрипты verify-by-spec | `scripts/verify/check-run.py`, `reread.py`, `run-schema.json`; в `docs/operations/VERIFY_BY_SPEC.md` зафиксированы 85 тестов скриптов | Проверяющая сторона уже есть; отсутствует производящая сторона — писатели наблюдений и harvest |

Важно: `check-run.py` и `reread.py` уже являются зрелой частью контура. Их не нужно переписывать. Нужно построить вокруг них производство журнала и наблюдений.

### 3.2 Тестовый стенд

Синтетический контур уже частично существует:

- `docker-compose.test.yml` поднимает изолированные `kg-test-*` сервисы на портах 15434/16381/27019/15002/18083/29090/29091/3002;
- `scripts/testing/start-test.sh` проверяет владение стеком, выполняет `down -v`, `up -d --build --wait`, ждёт healthcheck и печатает `docker compose ps`;
- `scripts/testing/seed-test-data.sh` создаёт фиксированного пользователя, заметки и связи, пишет `seed-report.json`.

Но это пока не preflight в смысле VERIFY-ENV-1:

1. нет единого машинно читаемого `preflight` результата со статусом всех обязательных проверок;
2. нет доказательного списка режимов: `SKIP_AUTH`, `NLP_PIPELINE_ENABLED`, `NLP_QUALITY_ENABLED`, `EMBED_CHUNKING`, `BACKUP_ENABLED`, лимиты графа, версии образов;
3. нет канарейки как обязательного первого случая «создание → очередь → NLP → артефакт → автосвязь → граф»;
4. `start-test.sh` в финальном выводе печатает `http://localhost:3002`, хотя проектная ловушка Windows требует `127.0.0.1`;
5. `docker-compose.test.yml` по умолчанию ставит `SKIP_AUTH=true` и `BACKUP_ENABLED=false`; это допустимо для части регрессии, но прогон 1.0 требует явного режима `SKIP_AUTH=false` и отдельного контура копии;
6. `HF_HUB_OFFLINE=0` в test-compose допустим для пустого кэша по текущему правилу, но для доказательного прогона нужен явный выбор режима и фиксация, загружена ли модель из кэша или сети;
7. очистка seed данных ограничена перечисленными таблицами (`notes`, `note_embeddings`, `note_keywords`, `links`); нужно сверить полный список таблиц состояния, чтобы старые suppression/draft/notification/outbox/quality данные не влияли на следующий прогон.

### 3.3 Контур копии реальных данных

Сейчас контура «восстановленная копия личных данных» как тестового стенда нет. Есть сильная backup-подсистема Personal-стека:

- worker пишет SQL+Mongo backup после изменения заметок;
- cron/host scripts делают daily/weekly;
- BACKUP-5 добавил холодные raw volume snapshots;
- `docs/operations/BACKUP.md` содержит ручные процедуры восстановления PostgreSQL/Mongo и известную ловушку `mongorestore`, где `0 document(s) restored successfully` не является доказательством.

Этого недостаточно для O1/O12: нет автоматизированного сценария «восстановить копию в изолированный стенд, прогнать миграции, проверить счётчики, выполнить smoke, не трогая Personal-стек». Именно этот контур должен появиться в VERIFY-ENV-1.

## 4. Подтверждённые разрывы инфраструктуры доказательств

Эти разрывы не зависят от продуктовых областей и блокируют почти все O1–O12.

| ID | Разрыв | Доказательства текущего состояния | Тип действия |
|---|---|---|---|
| G-INF-1 | Нет сквозного correlation id | Backend не читает/не выдаёт `X-Request-ID`; локальные `requestId` во frontend — только защита от race condition. Частный прецедент есть: document import использует `correlation_id` (`backend/internal/application/import/document.go`), но он ограничен этой подсистемой и не связывает HTTP → NLP → gamma → graph. События Redis имеют `event_id`, `note_id`, `user_id`, но не HTTP/causal correlation id (`backend/internal/infrastructure/events/publisher.go`) | инфраструктурная задача VERIFY-LOG-1 |
| G-INF-2 | Нет канонической кросс-слоевой модели системного журнала `event_log` | Уже существует сильный частный механизм: транзакционный `graph_outbox` (миграция 036) пишет graph-события в одной транзакции с note/link и relayer доставляет их at-least-once. Но он покрывает только graph events, не хранит stable `event_id` (`event_id` генерируется заново при publish), не содержит request/causal id и не является общим журналом решений NLP/queue/API/config | VERIFY-LOG-1, использовать graph_outbox как входной прецедент |
| G-INF-3 | Логи не являются журналом решений и частично небезопасны | У backend есть structured `[API_LOG]` JSON middleware (`middleware/logging.go`) с method/path/status/latency/user, но без `request_id` и без модели решений; остальные backend/graph-service используют преимущественно `log.Printf` с человекочитаемыми строками, NLP — Python `logger.*`. Отдельный дефект: middleware логирует тела JSON-запросов до 10 КБ без редактирования, включая auth payloads и содержимое заметок — подтверждено временным probe-тестом и зарегистрировано как FB-22 | VERIFY-LOG-1 + отдельный security fix FB-22 |
| G-INF-4 | Нет нормативного инвентаря точек решений | постановка VERIFY-INVENTORY-1 существует, но самого inventory в `docs/verify` нет; точки ветвления разбросаны по коду и старым постановкам | VERIFY-INVENTORY-1 |
| G-INF-5 | Нет писателей журнала прогона | `run-schema.json` и `check-run.py` есть, но e2e/unit/integration тесты не пишут записи `start/case` с `obs/ref` | VERIFY-HARNESS-1 |
| G-INF-6 | Нет harvest по журналу прогона | нет инструмента, который после прогона собирает docker logs/DB/Mongo/Redis/graph snapshots в воспроизводимый пакет | VERIFY-HARNESS-1 |
| G-INF-7 | Профиль ещё не консолидирован | `docs/operations/VERIFY_PROFILE_KG.md` до сих пор является полным самостоятельным профилем; решение ревью требует сделать его указателем на производные документы, но это не выполнено | VERIFY-PROFILE-1 |
| G-INF-8 | Нет preflight-инвариантов стенда | `start-test` проверяет health, но не выпускает нормативный отчёт и не доказывает режим/состав/свежесть данных | VERIFY-ENV-1 |
| G-INF-9 | Нет контура копии реальных данных | backup-документация и скрипты есть, а isolated copy restore workflow как тестовый контур отсутствует | VERIFY-ENV-1 |
| G-INF-10 | Нет измерителя производительности конвейера и графа | нормативные P-01–P-03 определены, но нет единого инструмента, который собирает timings по `request_id`/note_id и складывает в журнал | VERIFY-HARNESS-1 + VERIFY-LOG-1 |
| G-INF-11 | Существующий API request log является частичным прецедентом, но не окном `ЖУРНАЛ` | `[API_LOG]` machine-readable, но пишется в stdout контейнера, не переживает прогон как независимая таблица/артефакт, не связан с downstream событиями и не имеет правил redaction; он не может быть принят как готовый писатель системного журнала | учесть в VERIFY-LOG-1 |

Вывод: эти разрывы не требуют нового решения владельца — они уже прямо следуют из принятого этапа 0. Нужно реализовывать инфраструктуру.

## 5. Разведка по областям O1–O12

Обозначения вердиктов здесь не являются приёмкой. Они означают только состояние разведки:

- **есть в коде** — механизм найден;
- **подтверждено SPEC-AUDIT** — уже разобрано и принято;
- **пробел наблюдаемости** — механизм есть, но доказательство полного уровня невозможно без журнала/писателей;
- **разрыв системы** — спецификация требует поведение, а реализация его не имеет или имеет заглушку;
- **требуется живой прогон** — статическая разведка не может ответить.

### O1. Данные, backup, миграции

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Backup production/personal | есть в коде и эксплуатации | SQL+Mongo producers, cloud upload, raw volume snapshots описаны в `BACKUP.md`; worker-triggered backup реально существует |
| Backup в тестовом контуре | осознанно выключен | `docker-compose.test.yml` задаёт `BACKUP_ENABLED=false`; это не дефект, но для O1 нужен отдельный контур копии |
| Восстановление | ручная процедура есть | автоматизированного restore-test с проверкой счётчиков и smoke нет |
| Проверка целостности backup | частично есть | guard/check принимают файл только при признаках данных; но это не полный restore drill |
| Миграции | применяются стеком | drift-checker является заглушкой: `backend/cmd/checkmigrations/main.go` печатает placeholder и всегда `Exit(0)` |
| Защита personal данных | есть | `guard-personal-data.py`, BACKUP-нормы, запрет destructive операций |

**Разрыв системы:** `checkmigrations` не выполняет заявленную функцию. Это не просто пробел наблюдаемости: спецификация предполагает проверку миграционного drift, а инструмент — placeholder.

**Разрыв контура:** нет автоматизированного «copy contour». Для прогона 1.0 нужен сценарий восстановления копии, который доказывает количество заметок/связей/артефактов и не трогает personal volumes.

### O2. Создание и импорт

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Создание/обновление заметок | подтверждено SPEC-AUDIT этапом B | NOTE-CREATE/NOTE-UPDATE приняты; есть unit/integration/e2e coverage |
| Валидация и отказы | подтверждено SPEC-AUDIT | adversarial coverage по длинам, enum, ownership уже частично есть |
| Импорт document | частично подтверждено | IMPORT-1/IMPORT-2 разобраны; есть fetcher/service/queue |
| Ветвления import | требует прямой инвентаризации | тип источника, HTTP-ошибки, content type, truncation, oversized document, дубликаты, post-processing — точки решений есть, но не сведены в нормативный inventory |
| Наблюдаемость цепочки | пробел | внутри document import есть собственный `correlation_id`, но он не распространён на HTTP middleware, NLP worker, gamma, graph/outbox и UI; сквозная связка HTTP → import task → NLP → artifact отсутствует |

**Разрыв системы/риск:** уже найденный дефект F-3 — после import не всегда запускается refresh рекомендаций. Он подтверждает, что наличие тестов на создание не закрывает побочные эффекты. Для VERIFY это пример того, почему инвентарь точек решений обязателен.

**Вопрос к спецификации:** какие именно ветки import относятся к release-1.0 — только успешный URL/document import и явные отказы, или также редкие сетевые/форматные отказы внешних источников?

### O3. Связи: ручные и автоматические

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Ручные связи | подтверждено SPEC-AUDIT | LINKS/LINK-PAIR/LINK-TYPES разобраны на этапе C; ручное поверх gamma повышает строку, повторная ручная — 409 |
| Автосвязи gamma | подтверждено SPEC-AUDIT | min score, degree ≤2, suppressions, regenerate, closure view, UI distinction уже имеют сильные доказательства |
| Отказ/suppression | подтверждено SPEC-AUDIT | симметричный отказ, снятие suppression при ручном создании, каскад при удалении |
| Timing автосвязей | пробел наблюдаемости | worker создаёт gamma после embedding, но нет структурных timestamps решения и измерителя полного пути |
| Идемпотентность | частично доказана unit/integration | для полного уровня нужны repeated runs/restart cases в доказательном журнале |

**Основной разрыв:** не продуктовый, а доказательный. `graph_outbox` уже доказывает transactional записываемость note/link graph events, но цепочки `note save → embedding task → gamma decision → link row → graph event` по одному correlation id нет; stable `event_id` тоже не сохраняется в outbox.

### O4. Поиск и «похожие»

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Поиск заметок | подтверждено SPEC-AUDIT этапом B | API/search/UX частично разобраны |
| Похожие/рекомендации | есть в коде | recommendation service, gamma generator, refresh service; часть постановок подтверждена, RECO-1 осознанно после 1.0 |
| Метаморфические инварианты | не покрыто как доказательный слой | нет систематического набора «переименование/перестановка/перезапуск не меняет результат так, как запрещено» |
| Реальная модель/корпус | не покрыто SPEC-AUDIT полностью | MODEL-1/2/3 и W-1 ещё не разобраны на этапе C |

**Требуется решение/инвентаризация:** какие рекомендательные поведения входят в 1.0, если RECO-1 отложен, а gamma/link refresh уже работает. Нужна граница «обязательное поведение 1.0» против «улучшение качества после 1.0».

### O5. Удаление и восстановление

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Мягкое удаление/восстановление | подтверждено SPEC-AUDIT этапом B | NOTE-DELETE и COMET-CLEANUP имеют принятые пакеты |
| Каскады связей/suppressions | частично подтверждено | LINKS-2/LINK-PAIR содержат проверки |
| Half-state/транзакционность | частично подтверждено для graph events | integration-тесты `graph_outbox` уже доказывают для note/link graph events, что write+outbox row делят транзакцию и rollback не оставляет событие; остальные side effects (Mongo, Redis queue, notifications) не покрыты единой моделью half-state |
| Наблюдаемость причин | пробел | удаление как доменное решение оставляет graph event через outbox, но не actor/request_id/reason и не остальные side effects |

**Разрыв не подтверждён:** нельзя на основании чтения сказать, что удаление неатомарно. Но для полного уровня это обязательный класс случаев, и текущая система журналов не даёт доказать отсутствие half-state вторым окном.

### O6. Граф: загрузка, навигация, живость

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Graph-service full/delta/SSE | есть в коде | `GetFullGraph`, `GetDelta`, snapshot cache, SSE pubsub, fallback HTTP/gRPC реализованы |
| Живость обновлений | частично покрыта тестами | pubsub и frontend tests есть; e2e SSE fallback существует как регрессионная тема |
| Производительность загрузки | не доказана | нет нормативного измерителя первой загрузки на 300+ заметках и повторной загрузки/кэша |
| Инвалидация кэша | есть механизм | события Redis инвалидируют кэш, но нет сквозного evidence trail |
| UI визуальные инварианты | частично переведены в тесты | viewport/labels/hover/tooltips имеют unit/e2e проверки, но полный измеряемый журнал ещё не построен |

**Разрыв контура:** P-01/P-03 нельзя доказать текущими слоями. Нужны измерения на реальном стенде, причём не один раз, а с зафиксированным окружением, данными, канарейкой и повторными наблюдениями.

**Вопрос владельцу уже зафиксирован в норме:** P-03 60 секунд против текущего профильного таймаута ожидания 120 секунд. Это не разрыв реализации, пока не проведён measurement run.

### O7. Кластеры

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Семантические кластеры P11-4 | не реализованы | постановка в бэклоге; этап C ещё не разбирал P11-4 |
| «Clusters» в analytics | есть, но это другое | backend analytics возвращает connected components как `clusters`; это не семантическая кластеризация P11-4 |
| UI placeholder | есть | cockpit HUD показывает default/static cluster, что не является реализацией кластерной модели |

**Разрыв системы подтверждён:** семантической кластеризации нет. Это осознанный бэклог, но для нормативной карты O7 это прямой разрыв release-1.0.

**Вопрос владельцу:** не создаёт ли endpoint analytics с полем `clusters` ложное впечатление готовности P11-4? Возможно, нужно явно документировать «connected components ≠ semantic clusters» или переименовать пользовательское представление до выпуска.

### O8. Напоминания и кометы

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| due_at/remind_before | есть в домене и API | домен отклоняет `remind_before` без `due_at`; note handler сохраняет поля |
| ICS/VALARM | есть | `application/comet/ics.go` генерирует VCALENDAR/VALARM; unit-тесты проверяют наличие/отсутствие VALARM |
| Планирование reminder | есть | `EnqueueCometRemind` вызывается при создании/обновлении; stale tasks по изменённому remind_at пропускаются |
| Отмена/завершение | частично подтверждено | reminder tests фиксируют no-op для устаревших/завершённых состояний |
| Сквозное доказательство времени | пробел | для полного уровня нужны контролируемые сдвиги времени/БД и журнальные наблюдения доставки/отмены |

**Основной разрыв:** не сам механизм, а невозможность сейчас доказать temporal behaviour единым журналом. Текущие unit-тесты доказывают локальную логику, но не заменяют полный контур с очередью и окружением.

### O9. Изоляция и доступ

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| JWT/auth middleware | есть | backend и graph-service имеют auth-путь, тесты unauthorized/not found |
| Безопасность логов | разрыв системы | текущее `[API_LOG]` middleware глобально логирует JSON body до 10 КБ без redaction; auth passwords/reset payloads и текст заметок могут попадать в docker logs — зарегистрировано как FB-22 |
| Владение объектами | подтверждено частично | SPEC-AUDIT этап B разобрал ownership в ряде CRUD поверхностей |
| Public/private graph | есть в коде | graph-service фильтрует user/public; backend API также различает режимы |
| SKIP_AUTH | есть как тестовый режим | test-compose ставит `SKIP_AUTH=true`; для прогона 1.0 нормативно `false` |
| graph-service trust header | риск конфигурации | test-compose включает `GRAPH_SERVICE_TRUST_USER_HEADER=true`; это удобно для изолированного стенда, но не должно маскировать реальный auth path |

**Разрыв контура:** требуется явное разделение случаев. Security/isolation proofs не должны идти в skip-auth режиме, иначе зелень будет относиться не к той системе.

**Вопрос владельцу:** допускается ли synthetic skip-auth контур для UX/performance случаев, если все isolation cases идут отдельным real-auth прогоном? Норма уже говорит `SKIP_AUTH=false` для прогона 1.0, но операционно удобно иметь два набора случаев.

### O10. NLP-конвейер и очередь

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Асинхронная очередь | есть | asynq client/server/worker; типы задач embedding/import/backup/comet/linkweight/recommendation/quality |
| NLP service | есть | `/embed`, `/similar`, `/normalize`, `/health`; модель preload/offline-first |
| Артефакты | есть | Mongo `nlp_artifacts`, `quality_log`; backend читает/пишет через порты |
| Feature flags | есть | `NLP_PIPELINE_ENABLED`, `NLP_QUALITY_ENABLED`, `EMBED_CHUNKING` |
| End-to-end timing | пробел | нет структурных timestamps и correlation id от HTTP до artifact/link/quality |
| Деградация при NLP down | частично покрыта | очередь/retries есть, но полный доказательный сценарий требует живой поломки |

**Разрыв наблюдаемости:** это центральная область P-03. Сейчас можно увидеть отдельные эффекты в БД/Mongo/Redis, но нельзя автоматически собрать causal chain. Поэтому нельзя честно ответить ни «60 секунд выполняется», ни «не выполняется».

### O11. Конфигурация и выключатели

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Тройка конфигурации | есть | JSON + env + defaults; registry генерация существует |
| Feature flags | есть | pipeline/quality/chunking/graph settings/backup |
| Канарейка после изменения | отсутствует | нет обязательного механизма, подтверждающего, что новая конфигурация вступила в силу до измерения случаев |
| Restart semantics | частично документирована | известна ловушка половинчатого рестарта, но preflight не доказывает состав одной командой |

**Разрыв контура:** нужен нормативный preflight/mode snapshot и canary cases для каждого выключателя. Иначе тест может измерять прошлый режим.

### O12. Стенд и окружение

| Пункт | Состояние | Разрыв/комментарий |
|---|---|---|
| Synthetic test stack | есть | изолированные контейнеры, healthchecks, seed |
| Copy-of-real-data contour | отсутствует | backup/restore материалы есть, автоматизированного стенда нет |
| Preflight | частичный операционный | healthcheck есть; доказательного preflight report нет |
| Очистка/идемпотентность | частичная | `down -v` и seed truncate; полный inventory таблиц состояния не подтверждён |
| Внешние зависимости | частично контролируются | HF cache/offline режим, но в test-compose `HF_HUB_OFFLINE=0` |
| Безопасность personal stack | есть | guard/personal backup нормы сильные |

**Разрыв системы/контура:** O12 — это не «приложение», но без него доказательный прогон невозможен. Он должен быть реализован как самостоятельная поверхность VERIFY-ENV-1.

## 6. Разрывы типа A: спецификация требует, реализация не делает

Это кандидаты на задачи исправления **системы/инфраструктуры**. Они не требуют спорить со спецификацией.

| Приоритет | Разрыв | Область | Предлагаемое размещение |
|---|---|---|---|
| P0 | Нет кросс-слоевого системного журнала `event_log`, stable event/correlation id, обязательного конверта решений | все | VERIFY-LOG-1; использовать `graph_outbox` и `[API_LOG]` как частичные прецеденты |
| P0 | `[API_LOG]` логирует секреты и пользовательский контент без redaction | O9/все | отдельный security fix FB-22; норма redaction должна войти в VERIFY-LOG-1 |
| P0 | Нет inventory точек решений | все | VERIFY-INVENTORY-1 |
| P0 | Нет писателей журнала прогона и harvest | все | VERIFY-HARNESS-1 |
| P0 | Нет preflight/canary/stand report | O12 | VERIFY-ENV-1 |
| P0 | Нет copy contour восстановления backup | O1/O12 | VERIFY-ENV-1 |
| P1 | `checkmigrations` — placeholder вместо проверки drift | O1 | отдельный defect/task или внутри VERIFY-ENV-1, по решению владельца |
| P1 | Нет measurement instrumentation P-01–P-03 | O6/O10 | VERIFY-HARNESS-1 + VERIFY-LOG-1 |
| P1 | Нет семантической кластеризации P11-4 | O7 | существующий бэклог P11-4 |
| P1 | Импорт не всегда вызывает refresh рекомендаций — дефект F-3 | O2/O4 | существующий defect backlog |
| P2 | `VERIFY_PROFILE_KG.md` не консолидирован как указатель | доказательная норма | VERIFY-PROFILE-1 |
| P2 | Нет полного inventory очистки synthetic state | O12 | VERIFY-ENV-1 |
| P2 | Вывод `localhost` в `start-test` противоречит операционной ловушке Windows | O12 | мелкая правка tooling/documentation output |

## 7. Разрывы типа B: поведение есть, спецификация молчит или требует уточнения

Вопросы владельцу, которые нужно задать до или во время реализации инфраструктуры:

1. **Граница рекомендаций для 1.0.** Gamma links и refresh работают, RECO-1 отложен. Что именно обязано быть доказано как «похожие» в релизе 1.0: только gamma/manual recommendation paths или ещё качество/порядок рекомендаций?
2. **Analytics `clusters`.** Endpoint возвращает connected components под именем `clusters`. Оставить как technical analytics, переименовать для пользователя или явно документировать, что это не P11-4 semantic clusters?
3. **Два контура auth.** Разрешается ли использовать synthetic skip-auth контур для UX/performance cases при условии, что security/isolation cases идут real-auth прогоном? Или весь журнал прогона 1.0 обязан быть только `SKIP_AUTH=false`?
4. **Offline NLP в тестовом стенде.** Для доказательного прогона требуем ли строго `HF_HUB_OFFLINE=1` при наличии кэша, или допускаем `0` как контролируемый режим bootstrap?
5. **Backup restore matrix.** Какие producer types обязаны быть доказаны в copy contour: worker SQL+Mongo, daily/weekly SQL+Mongo, raw volumes, агентская память AGMEM — все или только пользовательские данные Knowledge Graph?
6. **Импорт внешних источников.** Какие failure modes import входят в 1.0: только deterministic unit-level validation или ещё живые сетевые отказы/редиректы/content-type edge cases?
7. **Таймаут ожидания NLP в harness.** P-03 — hard 60 секунд, но текущий профиль предлагал poll timeout 120 секунд. Оставить 120 как harness timeout, а 60 как invariant threshold, или синхронизировать?
8. **Очистка synthetic contour.** Должен ли seed truncating все user-visible state tables быть нормой, даже если это замедлит подготовку, или достаточно fresh `down -v` перед каждым доказательным прогоном?

## 8. Разрывы типа C: первичный инвентарь точек ветвления

Это ещё не нормативный inventory VERIFY-INVENTORY-1. Это входной список, который надо сверить с реализацией и превратить в канонический реестр.

### 8.1 HTTP/API слой backend

- `POST/PUT/PATCH /notes`: обязательные поля, длина title/content, enum type, ownership, `due_at`/`remind_before`, public/private, repeated submit, validation error shape.
- `DELETE /notes/:id`: soft delete ownership, already deleted, restore permission, cascade side effects.
- `POST /notes/:id/restore`: восстановление deleted/not-found/foreign note.
- import routes: источник URL/document, unsupported type, fetch failure, redirect/content-type/size/truncation, duplicate source, post-processing queue.
- `POST /links`: manual over gamma, duplicate manual, reverse pair, invalid type, target/source missing, ownership, suppression removal.
- `DELETE /links`: manual vs gamma suppression, reverse symmetry, repeated delete, note deletion cascade.
- search/similar routes: query empty/max length, unicode, owner filter, public/private, deleted exclusion, no embedding fallback.
- auth/user/settings/API keys: invalid/expired token, foreign object, revoke/reactivate, validation errors.
- notifications/comet routes: mark read ownership, reminder delivery state, ICS export preconditions.
- backup/admin routes if exposed: enabled/disabled, auth scope, enqueue failure.

### 8.2 Application/domain

- note entity validation: title/content/type/due_at/remind_before/done_at combinations.
- soft-delete state machine: active → deleted → restored; repeated transitions.
- import document pipeline: fetch, normalize, truncation, type inference, failure persistence.
- recommendation/gamma: threshold, degree cap, existing manual link, suppression pair, deleted target, self-link, batch ordering.
- refresh service: affected notes selection, debounce/dedupe, batch failure.
- comet reminder: due/remind merge on update, stale task, completed note, deleted note, duplicate task.
- quality gates: enabled/disabled, missing artifact, missing embedding, manual/auto trigger, gate verdicts.
- analytics: empty graph, disconnected graph, weighted/unweighted links, deleted exclusion.

### 8.3 Infrastructure/queue

- enqueue success/failure for note processing, import, backup, comet, quality.
- worker retry/exhaustion/non-retryable error.
- NLP unavailable/timeout/500/invalid payload.
- Mongo artifact write failure after successful NLP response.
- gamma generation after embedding: no candidates, threshold boundary, cap full, suppression hit.
- outbox/Redis event publish failure or graph-service unavailable.
- backup enabled/disabled and upload/local failure.
- migration apply/failure/drift.

### 8.4 graph-service

- cache hit/miss/stale snapshot/no snapshot → `resync`.
- full graph limit, canonical/non-canonical layout, public/private filter.
- malformed/unknown event, duplicate event, retry unacknowledged event.
- Redis unavailable, PostgreSQL unavailable, snapshot save failure.
- SSE client connect/disconnect/reconnect; fallback polling in frontend.
- auth: internal token, trust user header, JWT, anonymous public view.

### 8.5 NLP service

- model preload success/failure, offline cache present/missing.
- `/embed`: empty/stub/very long text, chunking on/off, aggregation path.
- `/similar`: malformed vectors, dimension mismatch, empty list.
- `/normalize`: fallback/exception, timeout, non-text input.
- quality-relevant signals: keywords absent, embeddings absent, mojibake/truncation.

### 8.6 Frontend/UI

- loading states: first load, partial load, `N из N`, error/retry.
- SSE vs polling fallback; reconnect after hidden tab/network interruption.
- graph viewport fitting, zoom label visibility/overlap, hover dim/restore, tooltip count.
- manual link creation validation/error display.
- note save failure/offline/backend 5xx.
- auth expiry and redirect; public anonymous graph.
- visual evidence: contrast, overlap, viewport bbox, number of visible hints/edges.

## 9. Что именно требует живой разведки после инфраструктуры

Статический анализ не может закрыть следующие вопросы:

1. фактические P-01/P-02/P-03 на synthetic seed 100/300/600 и copy contour;
2. реальная частота retry/failure NLP tasks under degraded service;
3. отсутствие half-state при удалении/import/worker failure;
4. доставка и отмена reminder на живом scheduler/queue;
5. SSE/fallback поведение при реальных reconnects;
6. cache invalidation timing и snapshot/resync consistency;
7. restore drill copy contour;
8. визуальные измерения полного уровня — перекрытия, контраст, viewport, responsive states.

Эти пункты не нужно решать сейчас чтением кода. Они становятся случаями первого measurement run после VERIFY-LOG/HARNESS/ENV.

## 10. Практическая последовательность после этапа 1

Рекомендуемый порядок, без изменения принятой постановки:

1. **VERIFY-LOG-1** — минимальный системный журнал: конверт события, request_id, layer, timestamp, note_id/task_id/event_id, причина/исход.
2. **VERIFY-INVENTORY-1** — инвентарь точек решений на основе раздела 8; он определяет, какие события обязаны быть в журнале.
3. **VERIFY-HARNESS-1** — писатели `run-*.jsonl`, observation windows, canary helper, harvest, timing collector.
4. **VERIFY-ENV-1** — preflight report, synthetic state inventory, mode assertion, copy contour.
5. **VERIFY-PROFILE-1** — консолидировать профиль и сделать `VERIFY_PROFILE_KG.md` указателем.
6. После этого — measurement run и только потом фиксация порогов/инвариантов производительности по решению 135.

Параллельно можно закрывать уже известные продуктовые дефекты из backlog, но не смешивать их с доказательной инфраструктурой в одном коммите.

## 11. Ограничения этой разведки

- живой стек не поднимался, продуктовые тесты не прогонялись; единственное исполнение — временный probe-тест для подтверждения FB-22, после чего файл probe был удалён; это рекогносцировка, а не прогон;
- отсутствие сквозного correlation id и кросс-слоевого `event_log` подтверждено поиском и чтением ключевых путей; при этом `graph_outbox` и `[API_LOG]` являются частичными прецедентами, а формальная регистрация inventory ещё впереди;
- SPEC-AUDIT-1 этапы C–E не завершены, поэтому часть старых постановок помечена как не покрытая, а не как отсутствующая;
- раздел 8 — сырой инвентарь точек ветвления, а не утверждённый нормативный inventory;
- вопросы раздела 7 не блокируют начало VERIFY-LOG/INVENTORY/HARNESS/ENV, но ответы могут повлиять на набор случаев прогона 1.0.
