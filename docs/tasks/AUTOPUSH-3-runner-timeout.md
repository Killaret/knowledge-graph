# AUTOPUSH-3. Timeout зависшего autopush-runner

**Автор:** Devin  
**Исполнитель:** Devin  
**Ревьюер:** DeepSeek  
**Дата:** 2026-11-30

## Дефект

Production-наблюдение 2026-11-30: процесс `project-agents-folders` жил больше трёх часов. Позже обе задачи остановились совсем: `schtasks /SC MINUTE` создал repetition без явного `Duration`, а настройки питания запрещали запуск на батарее. Восстановление после `Set-ScheduledTask` сначала не начиналось: машина была на батарее (`BatteryStatus=1`), `DisallowStartIfOnBatteries=True`. Цепочка `wscript → bash → bash → sh` оставалась в `.runner-exec.sh`, до запуска `agent-folders.sh` дело не дошло; `agents-folders/run.log` остановился. Основной `autopush` работал, но вспомогательный режим не имел внешнего предохранителя: один зависший шаг self-update или целевого скрипта блокировал задачу до ручного вмешательства.

Старый процесс PID 24592 и осиротевший PID 26188 остановлены вручную после воспроизведения защиты в тесте. Это не доказательство исправления: доказательство — timeout в новом runner, устранение shared-файлов и recovery журнала после обновления runtime.

При диагностике найдена более точная первопричина: оба режима использовали один `.runner-exec.sh` и одни `<script>.tmp`; одновременный минутный запуск мог перезаписать исполняемую копию или временный файл другого режима. Кроме того runtime перезаписывал каждый скрипт каждую минуту даже без изменений, из-за чего Windows могла не дать заменить файл, который другой режим исполняет.

## Критерии приёмки

1. Прогон runner целиком ограничен timeout; умолчание — 180 секунд, тестовое переопределение — `KG_AUTOPUSH_TIMEOUT`.
2. Timeout применяется после копирования в `.runner-exec-<mode>.sh`, поэтому защищает self-update и целевой скрипт, но не ломает механизм самообновления. Исполняемая копия и temp-файлы разнесены по режиму/PID; replacement выполняется только при реальном изменении содержимого.
3. При срабатывании timeout runner пишет причину в `autopush.log`, а следующий минутный запуск может повторить работу.
4. Регрессионная проверка: целевой `autopush.sh`, заменённый на `sleep 10`, с `KG_AUTOPUSH_TIMEOUT=1` завершается с rc 124 быстрее 8 секунд.
5. Триггер обеих задач имеет явный `Repetition.Duration` (`P3650D` как практическое «до удаления»), интервал `PT1M`; `check-harness.py` проверяет это и до переустановки красный ровно по двум задачам.
6. Production recovery: после пуша runtime обновляется из `origin/ai-agents`, а `autopush.log` и `agents-folders/run.log` снова получают минутные строки без ручного запуска скрипта из рабочего дерева.

## Проверка

- `sh scripts/ai/test-guards.sh` — зелёный, включая `runtime обновлён из origin, замок снят`, `зависший mv остановлен timeout, причина записана`, `зависший прогон остановлен timeout (rc 124)`.
- Триггер production: `Interval=PT1M`, `Duration=P3650D`; до переустановки `check-harness.py` красный ровно по двум отсутствующим duration.
- Настройки production: `DisallowStartIfOnBatteries=False`, `StopIfGoingOnBatteries=False`; installer теперь создаёт их такими же.
- Production recovery 2026-11-30 19:00 local: обе задачи `LastRunTime=19:00:18`, `LastTaskResult=0`, `NextRunTime=19:01:17`; `autopush.log` получил `16:00:23Z run: папок агентов найдено: 4`, `agents-folders/run.log` — `16:00:22Z run: заявок — create: 0, remove: 0`. Runtime содержит per-mode `.runner-exec-<mode>` и timeout; перед этим автопуш сам перемотал worktree к `5af1877` (`15:59` UTC).
