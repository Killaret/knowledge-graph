# OWNER-NOTES-1 — отчёт проверки учебных заметок в Personal

**Дата проверки:** 2027-01-01, время в артефактах UTC.  
**Исполнитель:** Devin.  
**Постановка:** [`../../tasks/OWNER-NOTES-1-personal-learning-notes.md`](../../tasks/OWNER-NOTES-1-personal-learning-notes.md).  
**Источник содержания:** `docs/architecture/OWNER_LEARNING_NOTES.md` (374 строки; разбит без пропусков на 7 смежных тематических частей).

## Краткий итог

- Создано **7** учебных заметок через штатный `POST /api/v1/notes` Personal backend; все ответы — HTTP 201. Прямых SQL-вставок не было; SQL использовался только для чтения состояния при проверке.
- Производные прошли штатной цепочкой: у каждой новой заметки есть embedding модели `paraphrase-multilingual-MiniLM-L12-v2`, 5 keyword-строк, один current `nlp_artifacts` с совпадающим `source_hash`; embedding обновлён не раньше артефакта. `derivatives_complete=true`.
- Между новыми заметками создано **12** живых gamma-связей; все 7 заметок находятся в одной gamma-компоненте. Компонента большая (115 узлов), то есть это не изолированный остров, но новые заметки образуют связную тематическую группу внутри общего графа.
- Существующие заметки и связи, созданные до cutoff, не изменились: MD5-сверка набора строк `notes` и `links` до/после совпала.
- Все 7 заметок открыты и прочитаны в UI владельца; `all_notes_readable=true`. Скриншот первой заметки: [`ui-note-1-top.png`](ui-note-1-top.png).
- Отчёт и артефакты не содержат значений секретов или JWT; токен для API/UI создавался только в памяти процесса.

## Границы прогона и безопасность данных

- Personal-стек поднимался по прямому разрешению владельца. Финальный рабочий запуск выполнялся из каталога владельца `D:\knowledge-graph` на `main` (`f0af62b9dd9aeaf12ff1c8b3bf20e7c239539e52`), а не из `ai-agents`: это исключило применение более новых миграций ветки агентов к Personal.
- Контроль после прогона: последняя применённая миграция Personal — **041** от `2026-12-27 23:05:09.711247`; миграции 042–044 из `ai-agents` не применялись. Доказательство: [`migration-state.json`](migration-state.json).
- Для запуска использовался runtime-only override [`docker-compose.personal.loopback-override.yml`](docker-compose.personal.loopback-override.yml): host-порты Postgres/Mongo/NLP/frontend ограничены loopback. Файл не записывался в каталог владельца и не меняет данные.
- При первом запуске backend/worker не проходили SASL auth: `.env` не совпадал с паролем существующего тома `pgdata_personal`. Том не сбрасывался; конфигурация была выровнена с уже принятому томом credential, значение не печаталось. Отдельно локальный NLP token в env `ai-agents` был ротирован после диагностической экспозиции в транскрипте; owner-main Personal на использованном коммите этот token не использует. Свидетельство без значений: [`credential-repair.json`](credential-repair.json).

## Бэкапы

Перед записью:

- `D:\kg-backups\personal-volumes-raw-2027-01-01-212715-pgdata_personal.tar.gz`
- `D:\kg-backups\personal-volumes-raw-2027-01-01-212715-mongodbdata_personal.tar.gz`
- `D:\kg-backups\personal-volumes-raw-2027-01-01-212715-redisdata_personal.tar.gz`

Проверка свежести до создания: `check-backup-before-create.log`; исходный raw-прогон: `backup-raw.log`.

После создания штатный worker Personal дополнительно записал событийную пару дампов:

- `D:\kg-backups\backup-personal-auto-2027-01-01-200832.sql.gz`
- `D:\kg-backups\backup-personal-auto-2027-01-01-200832.mongo.gz`

Проверка после создания: `check-backup-after-create.log`.

## Числа до/после

| Метрика | До | После | Δ |
|---|---:|---:|---:|
| notes total | 121 | 128 | +7 |
| notes live | 117 | 124 | +7 |
| links total/live | 258 | 272 | +14 |
| links live gamma | 242 | 256 | +14 |
| links live user | 16 | 16 | 0 |
| embedding rows | 121 | 128 | +7 |
| keyword rows | 835 | 870 | +35 |
| notes with keywords | 121 | 128 | +7 |
| mongo `nlp_artifacts` current | 118 | 125 | +7 |
| mongo `nlp_artifacts` total | 232 | 239 | +7 |

Первичные снимки: [`snapshot-before.json`](snapshot-before.json), [`snapshot-after.json`](snapshot-after.json), полная сверка — [`verification.json`](verification.json).

## Новые заметки и производные

| # | Заголовок | id | символов | emb | kw | artifact current/hash | chunks |
|---:|---|---|---:|---:|---:|---|---:|
| 1 | Учебная архитектура: Clean Architecture — слои, правило зависимостей, порты и адаптеры | `161a540e-1e47-4eb9-966a-c57169e9b136` | 3981 | 1 | 5 | 1/1 | 22 |
| 2 | Учебная архитектура: DDD — стратегический и тактический уровни | `7843625f-d36f-4624-8e14-41d53b676481` | 2424 | 1 | 5 | 1/1 | 11 |
| 3 | Учебная архитектура: как DDD и Clean Architecture связаны + куда что класть | `99e39b3c-529c-4fd0-86d8-d8b4ca8d3f30` | 2345 | 1 | 5 | 1/1 | 12 |
| 4 | Учебная архитектура: GRASP — девять принципов назначения ответственности | `b011fb8b-7e8e-4ccc-9c9d-9d9356732a38` | 3232 | 1 | 5 | 1/1 | 12 |
| 5 | Учебная архитектура: SOLID и родственные архитектурные стили | `80f94eb6-c7c8-445d-938f-49b0ef9205ec` | 1786 | 1 | 5 | 1/1 | 8 |
| 6 | Учебная архитектура: паттерны проектирования и их место в проекте | `eaca103d-a776-475b-ade5-ff920238598e` | 2521 | 1 | 5 | 1/1 | 12 |
| 7 | Учебная архитектура: частые ошибки, самопроверка и применение к проекту | `8bd1be3b-0fe0-4fcb-aa70-d0d6bcdd286a` | 3896 | 1 | 5 | 1/1 | 16 |

Создание через API: [`creation-result.json`](creation-result.json), краткий лог `create-run.log`. Проверка производных: `verify-final.log`.

## Связи и кластер

- Gamma-связей между новыми заметками: **12**.
- Все новые заметки в одной gamma-компоненте: **true**; новых узлов в largest component: 7/7; размер компоненты — 115 узлов.
- Парный cosine между новыми заметками: 21 пара, min 0.605, median 0.747, mean 0.756, max 0.890; все пары ≥ 0.605, 15/21 ≥ 0.7, 8/21 ≥ 0.8.
- Есть также 2 gamma-связи от новых заметок к уже существующим. Идентификаторы старых заметок в отчёте намеренно заменены на `<preexisting-note>`, чтобы не разглашать личный граф; веса и время сохранены в `verification.json`.

| source part | target part | weight | created_at |
|---:|---:|---:|---|
| 2 | 3 | 0.929 | 2027-01-01T20:07:53.67423+00:00 |
| 1 | 3 | 0.906 | 2027-01-01T20:07:53.674254+00:00 |
| 7 | 6 | 0.886 | 2027-01-01T20:09:10.903494+00:00 |
| 5 | 6 | 0.869 | 2027-01-01T20:09:02.350314+00:00 |
| 1 | 5 | 0.862 | 2027-01-01T20:08:19.224191+00:00 |
| 5 | 7 | 0.825 | 2027-01-01T20:09:10.903501+00:00 |
| 1 | 6 | 0.822 | 2027-01-01T20:09:02.350319+00:00 |
| 1 | 2 | 0.804 | 2027-01-01T20:07:52.806409+00:00 |
| 4 | 6 | 0.791 | 2027-01-01T20:09:05.862526+00:00 |
| 5 | 3 | 0.786 | 2027-01-01T20:08:19.224198+00:00 |
| 5 | 4 | 0.735 | 2027-01-01T20:09:05.86253+00:00 |
| 2 | 6 | 0.695 | 2027-01-01T20:09:05.050343+00:00 |

Вывод: условие кластера выполнено в смысле постановки — автосвязи возникли без ручной подгонки, и все новые заметки связаны в одну компоненту. При этом компонента включает большую часть существующего графа, поэтому отчёт не утверждает, что образовался отдельный изолированный остров.

## Неизменность существующих данных

- Cutoff БД: `2027-01-01 20:07:33.036588+00`.
- Notes created before cutoff: count/hash до = 121/`77c4aa6311440b0a0e7103825862f2b0`, после = 121/`77c4aa6311440b0a0e7103825862f2b0`, unchanged = `true`.
- Links created before cutoff: count/hash до = 258/`7596143b5b94d2e9212c5f92e0a840e2`, после = 258/`7596143b5b94d2e9212c5f92e0a840e2`, unchanged = `true`.

Хеш считается по полям строк, а не только по id; поэтому совпадение означает отсутствие изменения/удаления строк, существовавших до cutoff. Новые строки после cutoff в контроль не включались.

## UI владельца

Проверка выполнена Playwright против `http://127.0.0.1:3001` в `2027-01-01T20:59:06.572Z`; все 7 страниц вернули HTTP 200, содержат заголовок и контрольный текст заметки. `all_notes_readable=true`.

Контроль слепоты: тот же прогон с intentionally invalid token в `2027-01-01T21:02:20.642Z` дал `all_notes_readable=false` и exit code 2: SPA shell отвечает HTTP 200, но `article`, заголовок, контрольный текст и связанные ссылки отсутствуют у всех 7 страниц. Значит положительный результат не является следствием публичной доступности страниц или слепого селектора. Первичный контроль: [`ui-check-negative.json`](ui-check-negative.json).

| # | HTTP | title/content visible | related links visible |
|---:|---:|---|---:|
| 1 | 200 | true | 11 |
| 2 | 200 | true | 10 |
| 3 | 200 | true | 9 |
| 4 | 200 | true | 8 |
| 5 | 200 | true | 11 |
| 6 | 200 | true | 11 |
| 7 | 200 | true | 8 |

Первичный результат: [`ui-check.json`](ui-check.json), лог `ui-check-run.log`, скриншот [`ui-note-1-top.png`](ui-note-1-top.png).

## Артефакты прогона

- [`owner_notes_ops.py`](owner_notes_ops.py) — операционный скрипт создания через API и read-only проверки PostgreSQL/MongoDB.
- [`run_ui_check.py`](run_ui_check.py) — runner браузерной проверки; JWT только в памяти child process.
- [`ui_check.cjs`](ui_check.cjs) — Playwright-сценарий чтения семи страниц.
- [`verification.json`](verification.json) — полная машинная сверка производных, связей и неизменности.
- [`creation-result.json`](creation-result.json) — ответы API и id созданных заметок.
- [`snapshot-before.json`](snapshot-before.json) — снимок счётчиков до записи.
- [`snapshot-after.json`](snapshot-after.json) — снимок счётчиков после производных.
- [`migration-state.json`](migration-state.json) — последние применённые миграции Personal после прогона.
- [`ui-check.json`](ui-check.json) — машинный результат чтения заметок в UI.
- [`ui-check-negative.json`](ui-check-negative.json) — negative control с invalid token: все признаки чтения отсутствуют.
- [`ui-note-1-top.png`](ui-note-1-top.png) — скриншот первой учебной заметки в UI.
- [`docker-compose.personal.loopback-override.yml`](docker-compose.personal.loopback-override.yml) — runtime override для loopback-only публикации портов.
- [`credential-repair.json`](credential-repair.json) — факт credential repair без значений секретов.

`*.log` файлы остаются локальным приложением к прогону на машине владельца; в git они не попадают из-за общего `.gitignore`, но ключевые результаты продублированы в JSON и этом отчёте.

## Остаточное состояние

Personal-стек оставлен запущенным для ручной проверки владельцем. Новые заметки приватные (`is_public=false`), тип `star`; публичный периметр не использовался. Остановка стека не выполнялась, потому что постановка не требовала возвращать машину в исходное состояние, а владельцу нужно увидеть результат в UI.
