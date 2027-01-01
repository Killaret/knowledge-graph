# OWNER-NOTES-1 — отчёт исполнителя: учебный архитектурный кластер в Personal

**Исполнитель:** Devin  
**Дата:** 2027-01-01  
**Постановка:** [`OWNER-NOTES-1-personal-learning-notes.md`](OWNER-NOTES-1-personal-learning-notes.md)  
**Полный доказательный пакет:** [`../verify/owner-notes-1-2027-01-01/verification.md`](../verify/owner-notes-1-2027-01-01/verification.md)

## Краткий итог

В Personal владельца добавлены 7 подробных учебных заметок из
`docs/architecture/OWNER_LEARNING_NOTES.md`: Clean Architecture, DDD, связь DDD и Clean
Architecture, GRASP, SOLID/стили, паттерны, ошибки/самопроверка. Создание выполнено только
через штатный `POST /api/v1/notes` Personal backend; прямых SQL-вставок не было. Все ответы
создания — HTTP 201.

Штатная цепочка производных завершилась: у всех 7 заметок есть embedding модели
`paraphrase-multilingual-MiniLM-L12-v2`, keywords и current `nlp_artifacts` с совпадающим
`source_hash`. Между новыми заметками появилось 12 живых gamma-связей; все 7 входят в одну
gamma-компоненту. Существующие заметки и связи до cutoff не изменились по count+MD5 сверке
полного набора полей.

## Сверка критериев

| Критерий постановки | Итог | Доказательство |
|---|---|---|
| Подробные учебные заметки есть в Personal; существующие не изменены/не удалены | выполнено | 7 × HTTP 201; notes 121→128 total, live 117→124; hash-control старых rows `true` — [`verification.json`](../verify/owner-notes-1-2027-01-01/verification.json) |
| У всех новых заметок embeddings, keywords, актуальные артефакты; цепочка штатная | выполнено | у каждой: 1 embedding row, 5 keyword rows, artifact current/hash = 1/1, `embedding_after_artifact=true`; `derivatives_complete=true` |
| Между новыми заметками автосвязи/связная группа, либо честное объяснение отсутствия | выполнено | 12 direct gamma links; largest component содержит 7/7 новых; cosine по 21 паре min 0.605 |
| Сверка чисел до/после, бэкап и отчёт без секретов | выполнено | snapshot before/after, raw backup до записи и worker backup после записи; секреты в артефактах отсутствуют |
| Новые заметки читаются в UI владельца | выполнено | positive UI 7/7 readable; invalid-token control 7/7 unreadable, exit 2 — [`ui-check.json`](../verify/owner-notes-1-2027-01-01/ui-check.json), [`ui-check-negative.json`](../verify/owner-notes-1-2027-01-01/ui-check-negative.json) |

## Важные границы прогона

1. **Стек поднят из owner-main, не из `ai-agents`.** Финальный рабочий запуск выполнялся из
   `D:\knowledge-graph` на `main` (`f0af62b9dd9aeaf12ff1c8b3bf20e7c239539e52`), чтобы не
   применять более новые миграции ветки агентов. После прогона последняя применённая
   миграция Personal — 041; 042–044 не применялись
   ([`migration-state.json`](../verify/owner-notes-1-2027-01-01/migration-state.json)).
2. **Backup до записи есть.** Перед созданием сняты raw snapshots всех трёх Personal-томов в
   `D:\kg-backups\personal-volumes-raw-2027-01-01-212715-*`; после создания worker записал
   событийную пару `backup-personal-auto-2027-01-01-200832.{sql,mongo}.gz`.
3. **Credential repair без сброса данных.** Первый запуск показал SASL auth failure: `.env`
   не совпадал с уже существующим `pgdata_personal`. Том не удалялся и не пересоздавался;
   конфигурация выровнена с принятому томом credential, значение не печаталось. Отдельно
   NLP token в env `ai-agents` ротирован после диагностической экспозиции в транскрипте;
   owner-main Personal на использованном коммите этот token не использует. Подробности без
   значений — [`credential-repair.json`](../verify/owner-notes-1-2027-01-01/credential-repair.json).
4. **Runtime hardening не меняет репозиторий владельца.** Для запуска использовался
   loopback-only override
   [`docker-compose.personal.loopback-override.yml`](../verify/owner-notes-1-2027-01-01/docker-compose.personal.loopback-override.yml);
   он лежит только в доказательном каталоге.
5. **Кластер не назван изолированным островом.** Автосвязи и связная группа есть, но gamma-компонента
   включает 115 узлов общего графа; это честно зафиксировано вместо подгонки формулировки.

## Новые заметки

| # | id | Тема |
|---:|---|---|
| 1 | `161a540e-1e47-4eb9-966a-c57169e9b136` | Clean Architecture — слои, правило зависимостей, порты и адаптеры |
| 2 | `7843625f-d36f-4624-8e14-41d53b676481` | DDD — стратегический и тактический уровни |
| 3 | `99e39b3c-529c-4fd0-86d8-d8b4ca8d3f30` | связь DDD и Clean Architecture, карта «куда что класть» |
| 4 | `b011fb8b-7e8e-4ccc-9c9d-9d9356732a38` | GRASP — девять принципов назначения ответственности |
| 5 | `80f94eb6-c7c8-445d-938f-49b0ef9205ec` | SOLID и родственные архитектурные стили |
| 6 | `eaca103d-a776-475b-ade5-ff920238598e` | паттерны проектирования и их место в проекте |
| 7 | `8bd1be3b-0fe0-4fcb-aa70-d0d6bcdd286a` | частые ошибки, самопроверка и применение к проекту |

## Проверка отчёта ревьюеру

Начинать с [`../verify/owner-notes-1-2027-01-01/verification.md`](../verify/owner-notes-1-2027-01-01/verification.md):
там числа до/после, все 12 связей с весами, hash-control существующих rows, UI positive/negative,
перечень первичных JSON и скриншот. Операционный скрипт создания/verify —
[`owner_notes_ops.py`](../verify/owner-notes-1-2027-01-01/owner_notes_ops.py); он не печатает секреты
и не пишет в БД напрямую.

Personal-стек оставлен запущенным для ручной проверки владельцем.
