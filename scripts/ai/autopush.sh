#!/bin/sh
# Автопуш и перемотка рабочих папок агентов в origin/$BASE_BRANCH.
#
# Запускается планировщиком Windows — задача «kg-autopush», раз в минуту,
# через autopush-runner.sh и run-hidden.vbs. Установка/проверка задач:
#   powershell -File scripts/ai/install-autopush-tasks.ps1
#
# Проходит по управляемым папкам агентов: канонической папке Devin,
# knowledge-graph-review* и kg-deepseek*/kg-devin*. Если HEAD папки впереди
# origin/$BASE_BRANCH и origin/$BASE_BRANCH — его предок, пушит
# HEAD:refs/heads/$BASE_BRANCH (только fast-forward; non-ff сначала пытается
# безопасно перебазировать, живую или грязную сессию не трогает). Причина отказа
# пишется в .autopush.log папки (файл под .gitignore `*.log`).
#
# Общий журнал прогонов — D:\knowledge-graph\.git\autopush.log (не в репозитории):
# каждый запуск пишет heartbeat-строку, чтобы было видно, что задача идёт;
# файл обрезается до последних 2000 строк (~33 часа прогонов раз в минуту).
#
# Авторство коммитов не меняется. После пуша чистые отставшие папки перематываются
# до origin/$BASE_BRANCH скриптом ff-agent-folders.sh: сторожа, доска и скиллы в
# папках агентов остаются актуальными без ручной синхронизации. Папка, которая не
# перематывается дольше суток, попадает в журнал и в список застрявших.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"
OWNER_REPO="${KG_AUTOPUSH_REPO:-D:/knowledge-graph}"
STATE_DIR="${KG_AUTOPUSH_STATE_DIR:-$OWNER_REPO/.git}"

# Прогон из планировщика без окна: git не должен спрашивать логин — сбой сразу в журнал.
# GIT_ASK_YESNO=false — вопросы вида «Deletion of file failed. Should I try again?»
# получают отказ сразу, прогон не висит.
export GIT_TERMINAL_PROMPT=0 GCM_INTERACTIVE=never GIT_ASK_YESNO=false

TS() { date -u +%Y-%m-%dT%H:%M:%SZ; }
MAINLOG="$STATE_DIR/autopush.log"
mlog() { echo "$(TS) $1" >> "$MAINLOG"; }
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd)

# Управляемые папки. KG_AGENT_DIRS — испытание/особый запуск, элементы через пробел
# или перевод строки; в боевом списке owner-папки D:\knowledge-graph нет намеренно.
agent_dirs() {
    if [ -n "${KG_AGENT_DIRS:-}" ]; then
        for d in $KG_AGENT_DIRS; do
            [ -d "$d" ] && printf '%s\n' "${d%/}"
        done
        return 0
    fi
    for d in \
        "D:/knowledge-graph-ai-agents" \
        /d/knowledge-graph-review*/ \
        /d/kg-deepseek*/ \
        /d/kg-devin*/; do
        [ -d "$d" ] || continue
        printf '%s\n' "${d%/}"
    done | awk '!seen[$0]++'
}

git -C "$OWNER_REPO" fetch -q origin 2>/dev/null || true

# --- папка владельца D:\knowledge-graph — только если она сама стоит на BASE_BRANCH ---
# В действующей модели owner-папка стоит на main, поэтому блок обычно пропускается:
# main остаётся ручной интеграционной веткой владельца. Блок сохранён для будущего
# перехода BASE_BRANCH=main и не меняет main, пока BASE_BRANCH=ai-agents.
AN="$OWNER_REPO"
ASTATE="$STATE_DIR/autopush-analyst.state"
alog() {
    last=$(cat "$ASTATE" 2>/dev/null || echo "")
    [ "$1" = "$last" ] || { echo "$1" > "$ASTATE"; mlog "project: $1"; }
}

# Брошенная операция git (cherry-pick, merge, rebase) старше 30 мин — снять,
# сохранив копию правок. Иначе папка владельца стоит, а автопуш пишет об этом один раз и молчит.
HEAL="${KG_AUTOPUSH_HEAL:-$SCRIPT_DIR/heal-analyst-folder.sh}"
if [ -f "$HEAL" ]; then
    hmsg=$(sh "$HEAL" "$AN" 2>/dev/null)
    case "$hmsg" in ''|*"— ждём") ;; *) mlog "project: $hmsg" ;; esac
fi

if git -C "$AN" rev-parse -q --verify HEAD >/dev/null 2>&1 \
    && [ "$(git -C "$AN" symbolic-ref -q --short HEAD 2>/dev/null)" = "$BASE_BRANCH" ]; then
    ahead=$(git -C "$AN" rev-list --count "origin/$BASE_BRANCH..HEAD" 2>/dev/null || echo "")
    behind=$(git -C "$AN" rev-list --count "HEAD..origin/$BASE_BRANCH" 2>/dev/null || echo "")
    if [ "$ahead" != "" ] && [ "$ahead" != "0" ] && [ "$behind" != "" ] && [ "$behind" != "0" ]; then
        # Разошлись: локальный коммит + чужой коммит в origin → rebase, только fast-forward-пуш.
        # При грязном дереве — ждём, конфликт — откат.
        if [ -z "$(git -C "$AN" status --porcelain 2>/dev/null)" ]; then
            if git -C "$AN" rebase -q "origin/$BASE_BRANCH" >/dev/null 2>&1; then
                alog "ok: $BASE_BRANCH перебазирован на origin/$BASE_BRANCH, пуш следующим прогоном"
            else
                git -C "$AN" rebase --abort >/dev/null 2>&1 || true
                alog "rebase отказан (конфликт) — разбор за владельцем"
            fi
        else
            alog "$BASE_BRANCH и origin/$BASE_BRANCH разошлись, дерево грязное — ждёт владельца"
        fi
    elif [ "$behind" != "" ] && [ "$behind" != "0" ]; then
        if out=$(git -C "$AN" merge --ff-only -q "origin/$BASE_BRANCH" 2>&1); then
            alog "ok: $BASE_BRANCH перемотан до origin/$BASE_BRANCH"
        else
            alog "перемотка отказана: $(echo "$out" | tail -1)"
        fi
    elif [ "$ahead" != "" ] && [ "$ahead" != "0" ]; then
        if out=$(git -C "$AN" push origin "$BASE_BRANCH" 2>&1); then
            alog "ok: коммиты $BASE_BRANCH запушены"
        else
            alog "push коммитов $BASE_BRANCH отказан: $(echo "$out" | tail -1)"
        fi
    else
        alog "ok: синхронно"
    fi
fi

DIRS=$(agent_dirs)
folders=$(printf '%s\n' "$DIRS" | sed '/^$/d' | wc -l)
mlog "run: папок агентов найдено: $folders"

printf '%s\n' "$DIRS" | while IFS= read -r d; do
    [ -n "$d" ] || continue
    [ -d "$d" ] || continue
    LOG="${d}.autopush.log"

    # Нечего пушить — HEAD не впереди origin/$BASE_BRANCH.
    if [ -z "$(git -C "$d" log --oneline "origin/$BASE_BRANCH..HEAD" 2>/dev/null)" ]; then
        continue
    fi

    # Fast-forward возможен, только если origin/$BASE_BRANCH — предок HEAD.
    if ! git -C "$d" merge-base --is-ancestor "origin/$BASE_BRANCH" HEAD 2>/dev/null; then
        # Auto-rebase — только если в папке нет живой сессии или прогона тестов,
        # дерево чистое и rebase не в процессе. Конфликт — откат, сессия разберёт сама.
        busy=0
        for mk in "$d"/.session-*; do
            [ -f "$mk" ] || continue
            mt=$(stat -c %Y "$mk" 2>/dev/null || echo 0)
            [ $(( $(date +%s) - mt )) -lt 5400 ] && busy=1
        done
        if [ -f "$d/.run-lock" ]; then
            mt=$(stat -c %Y "$d/.run-lock" 2>/dev/null || echo 0)
            [ $(( $(date +%s) - mt )) -lt 14400 ] && busy=1
        fi
        if [ "$busy" = 0 ] \
            && [ -z "$(git -C "$d" status --porcelain 2>/dev/null)" ] \
            && [ ! -d "$(git -C "$d" rev-parse --git-path rebase-merge 2>/dev/null)" ] \
            && [ ! -d "$(git -C "$d" rev-parse --git-path rebase-apply 2>/dev/null)" ]; then
            if git -C "$d" rebase -q "origin/$BASE_BRANCH" >/dev/null 2>&1; then
                echo "$(TS) auto-rebase на origin/$BASE_BRANCH выполнен" >> "$LOG"
                mlog "$(basename "$d"): auto-rebase ok"
            else
                git -C "$d" rebase --abort >/dev/null 2>&1 || true
                echo "$(TS) auto-rebase не прошёл (конфликт) — нужен rebase вручную по протоколу" >> "$LOG"
                mlog "$(basename "$d"): non-ff, конфликт при rebase"
                continue
            fi
        else
            echo "$(TS) origin/$BASE_BRANCH ушёл вперёд — нужен rebase по протоколу («Рабочие папки и ветки»)" >> "$LOG"
            mlog "$(basename "$d"): non-ff, пропуск"
            continue
        fi
    fi

    if out=$(git -C "$d" push origin "HEAD:refs/heads/$BASE_BRANCH" 2>&1); then
        sha=$(git -C "$d" rev-parse --short HEAD)
        echo "$(TS) pushed $sha -> origin/$BASE_BRANCH" >> "$LOG"
        mlog "$(basename "$d"): pushed $sha"
    else
        echo "$(TS) push не прошёл: $(echo "$out" | tail -1)" >> "$LOG"
        mlog "$(basename "$d"): push FAILED"
    fi
done

# Перемотка чистых отставших папок агентов до origin/$BASE_BRANCH. Условия и замок
# прогона .run-lock — в самом скрипте. В журнал — только сделанное и сбои.
FF="${KG_AUTOPUSH_FF:-$SCRIPT_DIR/ff-agent-folders.sh}"
if [ -f "$FF" ]; then
    set --
    for d in $DIRS; do
        [ -n "$d" ] && set -- "$@" "$d"
    done
    FF_STATE="$STATE_DIR/ff-stuck" sh "$FF" "$@" 2>/dev/null \
        | while IFS= read -r line; do
        case "$line" in *перемотана*|*"не прошла"*|*застряла*) mlog "$line" ;; esac
    done
fi

# Общий журнал — только последние 2000 строк.
if [ -f "$MAINLOG" ] && [ "$(wc -l < "$MAINLOG")" -gt 2000 ]; then
    tail -2000 "$MAINLOG" > "$MAINLOG.tmp" && mv "$MAINLOG.tmp" "$MAINLOG"
fi
