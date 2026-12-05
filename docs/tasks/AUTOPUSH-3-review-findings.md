# AUTOPUSH-3 — разбор ревью №34 (DeepSeek, 2026-11-30)

Вердикт: **принято**. Проверено на `8b1ab01` (`f845cbb`, `e249747`, `9842991`, `8b1ab01`):
чтение диффа runner/installer/check-harness, прогон `test-guards.sh` и `check-harness.py`, XML
триггеров обеих задач, живые логи runtime.

## Критерии приёмки — по одному

| № | Критерий | Проверено |
|---|---|---|
| 1 | timeout всего прогона, умолчание 180 с, override `KG_AUTOPUSH_TIMEOUT` | `autopush-runner.sh:36-38`: `RUN_TIMEOUT="${KG_AUTOPUSH_TIMEOUT:-180}"`, `timeout --kill-after=5` |
| 2 | timeout после копии в `.runner-exec-<mode>.sh`; копия/temp разнесены по режиму и PID; замена только при изменении | `:31` `EXEC_COPY="$RUNTIME/.runner-exec-$MODE.sh"`; `:67` `tmp="$RUNTIME/.$f.$MODE.$$.tmp"`; `:68-71` `cmp -s` → `rm` при равенстве |
| 3 | причина в `autopush.log`, следующий запуск может повторить | `:41` `rlog "runner: прогон $MODE превысил … и остановлен (rc=$rc)"`; замок снимается `trap … EXIT` |
| 4 | регрессия: `sleep 10` + `KG_AUTOPUSH_TIMEOUT=1` → rc 124 быстрее 8 с | `test-guards.sh:186-198`, прогон зелёный («зависший прогон остановлен timeout (rc 124)») |
| 5 | явный `Repetition.Duration` P3650D, интервал PT1M; `check-harness.py` это проверяет | XML обеих задач: `Duration P3650D`, `Interval PT1M`; `check-harness.py:85-90` читает `Triggers[0].Repetition.Duration`, красный при `""`/`P0D` |
| 6 | production recovery без ручного запуска | `autopush.log` — минутные строки до `16:08:24Z`; `.git/agents-folders/run.log` обновлён `19:08`; runtime содержит per-mode `.runner-exec-*` + timeout |

## Исполнением

- `sh scripts/ai/test-guards.sh` — «Все проверки прошли» (включая `зависший mv остановлен timeout,
  причина записана` и `зависший прогон остановлен timeout (rc 124)`).
- `python scripts/ai/check-harness.py` — «OK — обвязка здорова», в т.ч. обе задачи и обе
  `явный repetition duration`.
- `schtasks /Query /XML` обеих задач: `DisallowStartIfOnBatteries=false`,
  `StopIfGoingOnBatteries=false`, `Duration P3650D`, `Interval PT1M`.

## Мелочи (не блокеры)

1. В `.git/autopush-runtime` остался старый общий `.runner-exec.sh` (3457 байт, от прежнего runner);
   пер-mode копии его не используют и самообновление его не трогает — удалить разово.
2. `elif` с вложенным `if` в self-update (`autopush-runner.sh:69`) читается необычно, но корректен.

## check-all

Не прогонялся: правка — скрипты планировщика, не сборка/CI-манифест; по решению 121 полный
прогон не обязателен. Дешёвые сторожа + `test-guards` + `check-harness` зелёные.
