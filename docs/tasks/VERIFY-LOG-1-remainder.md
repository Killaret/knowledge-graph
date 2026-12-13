# VERIFY-LOG-1. Остаток: durable-ядро + NLP/autosync emitters

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат

## Основание

Родительская постановка — [`VERIFY-LOG-1-system-event-journal.md`](VERIFY-LOG-1-system-event-journal.md);
принятый срез — [`VERIFY-LOG-1-queue-worker-handoff.md`](VERIFY-LOG-1-queue-worker-handoff.md)
(DP-020..024 + import correlation, ревью №71). Эта постановка детализирует остаток по handoff §7–8.

## Этап A — durable ядро (первым, по решению владельца)

1. Миграция PostgreSQL `event_log`: envelope-колонки, индексы, retention.
2. Durable writer/consumer: события `durable=yes` (DP-021/DP-024 и далее) реально пишутся в
   `event_log`; доказательство — `SELECT` после прогона, а не «таблица есть».
3. JSON envelope проходит `scripts/verify/event-schema.json`; `data` не несёт пользовательский
   контент и raw error strings.
4. Минимальный доступ к `event_log` (read API или CLI).

## Этап B — эмиттеры NLP/autosync

5. DP-030..DP-035 (NLP client/model readiness) — emitters по каталогу.
6. DP-040..DP-042 (autosync/gamma) — emitters по каталогу.
7. `error_class` — заранее согласованная таксономия для NLP/external calls; raw error strings не
   используются как классификаторы.

## Решения handoff §6 (зафиксированы)

- **DP-023 counts:** lifecycle-level `success`+`duration_ms` достаточно; type-specific counts
  (`keywords/chunks/links/deleted`) — отдельный срез с явным контрактом outcome metadata.
- **Chained enqueue из worker:** DP-020/DP-021 считаются logical backend-contour; worker-emitted
  enqueue — отдельные строки каталога позже.
- **Batch import:** отдельная точка `import.batch.*` с `task_id`/counts, не подмена `note_id`.
- **Feature-gated skip:** outcome `skipped_by_flag` (новая строка каталога), иначе молчание читается
  как сбой.
- **Invalid payload:** остаётся retryable (поведение не меняется).

## Критерии приёмки

1. Этап A proof: после прогона на тест-стеке `SELECT` из `event_log` возвращает durable-события.
2. `check-decision-inventory.mjs` зелёный: событий вне каталога 0; DP-030..042 получили emitters.
3. Полный backend unit + targeted tests зелёные; мутации (заголовок correlation, подавленная
   emission) красные.
4. Graph-service envelope alignment: `event-schema.json` применяется к `systemlog` в graph-service.
5. Harvest stdout — в VERIFY-HARNESS-1 (не здесь); dry-pair чтение без ручного docker-поиска.

## Не входит

- Полная замена `log.Printf` (вне первой партии).
- Live e2e на Personal (доказательство — unit/integration на miniredis + full backend unit).
