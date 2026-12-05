#!/bin/sh
# Самообновляемый вход задач планировщика kg-autopush/project-agents-folders.
#
# Задача запускает не рабочую копию scripts/ai, а копию в
# D:\knowledge-graph\.git\autopush-runtime. Перед каждым прогоном runner обновляет
# эту копию из origin/$BASE_BRANCH: так автопуш не зависит от того, на каком коммите
# стоит owner-папка на main, и не читает незакоммиченные правки агентов.
#
# Использование: autopush-runner.sh [autopush|agent-folders] [base-branch]

set -u
MODE="${1:-autopush}"
BASE_BRANCH="${2:-${KG_BASE_BRANCH:-ai-agents}}"
export BASE_BRANCH
[ $# -gt 0 ] && shift
[ $# -gt 0 ] && shift
OWNER_REPO="${KG_AUTOPUSH_REPO:-D:/knowledge-graph}"
STATE_DIR="${KG_AUTOPUSH_STATE_DIR:-$OWNER_REPO/.git}"
RUNTIME="${KG_AUTOPUSH_RUNTIME:-$STATE_DIR/autopush-runtime}"

export GIT_TERMINAL_PROMPT=0 GCM_INTERACTIVE=never GIT_ASK_YESNO=false

TS() { date -u +%Y-%m-%dT%H:%M:%SZ; }
rlog() { echo "$(TS) $1" >> "$STATE_DIR/autopush.log"; }

mkdir -p "$RUNTIME" 2>/dev/null || exit 1

# Runner может обновить сам autopush-runner.sh на диске, поэтому текущий прогон
# продолжается из отдельной копии, которую следующий прогон сможет безопасно заменить.
if [ "${KG_AUTOPUSH_RUNNER_COPY:-0}" != "1" ]; then
    EXEC_COPY="$RUNTIME/.runner-exec-$MODE.sh"
    if cp "$0" "$EXEC_COPY" 2>/dev/null; then
        # Внешний предохранитель на весь прогон: зависший fetch/show/mv или целевой
        # скрипт не должен держать задачу планировщика часами. timeout возвращает
        # 124; следующий минутный запуск сможет повторить работу.
        RUN_TIMEOUT="${KG_AUTOPUSH_TIMEOUT:-180}"
        if command -v timeout >/dev/null 2>&1; then
            KG_AUTOPUSH_RUNNER_COPY=1 timeout --kill-after=5 "$RUN_TIMEOUT" sh "$EXEC_COPY" "$MODE" "$BASE_BRANCH" "$@"
            rc=$?
            if [ "$rc" -eq 124 ] || [ "$rc" -eq 137 ]; then
                rlog "runner: прогон $MODE превысил ${RUN_TIMEOUT}s и остановлен (rc=$rc)"
            fi
            exit "$rc"
        fi
        KG_AUTOPUSH_RUNNER_COPY=1 exec sh "$EXEC_COPY" "$MODE" "$BASE_BRANCH" "$@"
    fi
fi

# Не даём двум прогонам планировщика наложиться: mkdir атомарен. Замок старше
# 15 минут считается зависшим (прогон убили на середине) и снимается.
LOCKDIR="$STATE_DIR/autopush-runner-$MODE.lock"
if ! mkdir "$LOCKDIR" 2>/dev/null; then
    mt=$(stat -c %Y "$LOCKDIR" 2>/dev/null || echo 0)
    if [ $(( $(date +%s) - mt )) -gt 900 ]; then
        rmdir "$LOCKDIR" 2>/dev/null || true
        mkdir "$LOCKDIR" 2>/dev/null || exit 0
    else
        exit 0
    fi
fi
trap 'rmdir "$LOCKDIR" 2>/dev/null || true' EXIT

git -C "$OWNER_REPO" fetch -q origin 2>/dev/null || true

for f in autopush.sh ff-agent-folders.sh heal-analyst-folder.sh agent-folders.sh run-hidden.vbs autopush-runner.sh; do
    if git -C "$OWNER_REPO" cat-file -e "origin/$BASE_BRANCH:scripts/ai/$f" 2>/dev/null; then
        tmp="$RUNTIME/.$f.$MODE.$$.tmp"
        if git -C "$OWNER_REPO" show "origin/$BASE_BRANCH:scripts/ai/$f" > "$tmp" 2>/dev/null; then
            if [ -f "$RUNTIME/$f" ] && cmp -s "$tmp" "$RUNTIME/$f"; then
                rm -f "$tmp"
            elif
                if command -v timeout >/dev/null 2>&1; then
                    timeout --kill-after=2 "${KG_AUTOPUSH_MV_TIMEOUT:-10}" mv -f "$tmp" "$RUNTIME/$f" 2>/dev/null
                else
                    mv -f "$tmp" "$RUNTIME/$f" 2>/dev/null
                fi
            then
                chmod +x "$RUNTIME/$f" 2>/dev/null || true
            else
                rm -f "$tmp"
                rlog "runner: не смог заменить $f в runtime — используется прежняя копия"
            fi
        else
            rm -f "$tmp"
            rlog "runner: не смог обновить $f из origin/$BASE_BRANCH — используется прежняя копия"
        fi
    fi
done

case "$MODE" in
    autopush) target=autopush.sh ;;
    agent-folders|folders) target=agent-folders.sh ;;
    *) echo "autopush-runner: неизвестный режим '$MODE' (autopush|agent-folders)" >&2; exit 2 ;;
esac

if [ ! -f "$RUNTIME/$target" ]; then
    echo "autopush-runner: нет $RUNTIME/$target — выполните install-autopush-tasks.ps1" >&2
    exit 1
fi

sh "$RUNTIME/$target" "$@"
exit $?
