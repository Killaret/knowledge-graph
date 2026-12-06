# PERF-AUDIT-1. Работоспособность и производительность приложения

Статус: **в работе, Devin**. Начато 2026-12-06 по просьбе владельца разобраться,
насколько приложение работоспособно и что можно оптимизировать. Это не закрытое
ревью: runtime-проверка изолированного стека ещё не завершена.

## Проверенная базовая работоспособность

Прогоны в `D:\knowledge-graph-ai-agents` на ветке `ai-agents`:

- backend: `go test ./...` — зелёный; `go vet ./...` и сборка `cmd/server`,
  `cmd/worker`, `cmd/cli` — зелёные;
- graph-service: `go test ./...` — зелёный;
- frontend: `npm run check` — 0 ошибок; `npm run build` — успешно;
  `vitest` — 166 файлов, 1700 тестов зелёные;
- NLP: после правки `pytest tests/ -q` — 137 passed.

Первый прогон NLP дал 4 падения `TestLongParagraphScaling` с превышением лимитов
на 7–13%. Прогон шёл параллельно с backend/frontend-тестами, сборками и запуском
Docker. Полный повтор без параллельной нагрузки зелёный (137 passed, 23,3 с), поэтому
регрессия чанкера сейчас **не подтверждена**; это повышенная чувствительность
порогов к нагруженной машине, а не доказанный дефект.

## Исправлено в этой сессии

### NLP-HEALTH-CPU — event loop starvation в nlp-service

Коммит: `6cba024 fix(nlp): keep health responsive during CPU-heavy inference`.

До правки endpoint'ы FastAPI были `async`, но выполняли CPU-heavy работу
(`extract_keywords`, `embed`, `normalize`, `similarity`) прямо в event loop.
Один длинный inference блокировал `/health` и объяснял наблюдавшиеся на тестовом
стенде ответы backend `/health` почти ровно по 5 секунд при нагруженном NLP.

После правки CPU-heavy работа уходит в отдельный `ThreadPoolExecutor(max_workers=1)`:
event loop остаётся отзывчивым, а обращения к модели по-прежнему сериализованы.

Проверка:

- `pytest tests/test_api.py -q` — 30 passed;
- `pytest tests/ -q` — 137 passed;
- regression `test_health_stays_responsive_while_keywords_are_computed` зелёный;
- mutation check: при возврате выполнения в event loop тест красный
  (`0.354 с` вместо порога `0.25 с`).

Документация обновлена: `docs/architecture/ARCHITECTURE_EN.md`, раздел NLP Service.

## Подтверждённые риски и кандидаты на следующие правки

1. **Backend `/health` всё ещё последовательно ждёт зависимости.**
   `NLPClient.HealthCheck` имеет timeout 5 с, а Docker healthcheck backend — тоже
   5 с. При недоступном/зависшем NLP backend может считаться unhealthy, хотя NLP
   помечен optional. Кандидат: параллельные проверки с общим коротким deadline или
   отдельный короткий timeout для optional-зависимости. Нужен regression-test до правки.

2. **Тестовый стенд тяжёлый для Docker Desktop на Windows.**
   Во время первого runtime-прогона Docker Desktop перестал отвечать на IPC `/ping`;
   named pipe Linux engine исчезал. Причина не доказана. После перезапуска Docker
   daemon отвечает, но контейнеры тестового стека отсутствуют. Нельзя называть это
   дефектом приложения до повторения и замера памяти/CPU.

3. **Canvas графа продолжает rAF-loop даже при скрытой вкладке.**
   Тяжёлая отрисовка уже пропускается в стабильном состоянии, но сам цикл не имеет
   passive-режима по `document.hidden`. Кандидат на экономию CPU/battery: останавливать
   loop на hidden и перерисовывать при возвращении. Нужен unit-тест цикла и аккуратная
   интеграция с `scheduleRedraw`.

4. **Загрузка графа потенциально широкая.**
   `graphLoader` в personal mode сначала загружает все notes, затем graph/full graph.
   Для текущего масштаба это может быть допустимо, но при росте пользователя — риск
   по памяти и latency. Требуется runtime-замер на seeded dataset, прежде чем менять API.

## Что осталось сделать

1. Заново поднять изолированный стек `scripts/testing/start-test.ps1` только после
   проверки, что нет активного чужого прогона.
2. Замерить `/health` backend и NLP после пересборки образа с коммитом `6cba024`:
   ожидание — backend health перестаёт стабильно занимать ~5 с под NLP-нагрузкой.
3. Пройти smoke runtime: frontend `127.0.0.1:3002`, backend `127.0.0.1:18083`,
   nginx `127.0.0.1:18086`, NLP `127.0.0.1:15002`, graph-service `127.0.0.1:29091`.
4. Исправить backend health timeout/concurrency с regression-test.
5. Только после runtime-подтверждения брать frontend passive-режим и возможную
   пагинацию/ограничение graph loading.

## Не делать

- Не чистить и не пересоздавать Personal-стек и его volumes.
- Не трактовать первые 4 падения chunk-scaling как подтверждённую регрессию без
  повторного одиночного прогона.
- Не цитировать старое несоответствие CI `main` как текущее состояние `ai-agents`:
  для этой ветки локальные unit/build проверки выше зелёные.
