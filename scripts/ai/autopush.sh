#!/bin/sh
# Автопуш коммитов DeepSeek в origin/$BASE_BRANCH (housekeeping-12;
# переименовано из autopush-agentc.sh при выводе DeepSeek, hk-56).
#
# Запускается планировщиком Windows — задача «kg-autopush», раз в минуту:
#   wscript.exe //B //Nologo D:\knowledge-graph\scripts\run-hidden.vbs D:/knowledge-graph/scripts/autopush.sh
# (run-hidden.vbs — запуск без окна консоли, housekeeping-14)
#
# Проходит по папкам D:\kg-deepseek*: если HEAD
# папки впереди origin/$BASE_BRANCH и origin/$BASE_BRANCH — его предок, пушит
# HEAD:refs/heads/$BASE_BRANCH (только fast-forward, non-ff отклонит сам Git). Если main
# ушёл вперёд или пуш не прошёл — ничего не делает, причина пишется в
# .autopush.log папки (файл под .gitignore `*.log`); сессия видит отказ там и
# делает rebase по протоколу.
#
# Общий журнал прогонов — D:\knowledge-graph\.git\autopush.log (не в репозитории):
# каждый запуск пишет heartbeat-строку, чтобы было видно, что задача идёт;
# файл обрезается до последних 2000 строк (~33 часа прогонов раз в минуту).
#
# Авторство коммитов не меняется. Папки Devin не пушатся (Devin пушит сам), но вместе с папками
# DeepSeek перематываются до origin/$BASE_BRANCH, если они чистые и отстали (ff-agents-folders.sh,
# housekeeping-24): сторожа и скиллы в папке агента — всегда актуальные, даже если агента
# запустили без work-entry. Папка, которая не перематывается дольше суток, попадает в журнал
# и в список застрявших (housekeeping-25).

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца

# Прогон из планировщика без окна: git не должен спрашивать логин — сбой сразу в журнал.
# GIT_ASK_YESNO=false — вопросы вида «Deletion of file failed. Should I try again?»
# получают отказ сразу, прогон не висит.
export GIT_TERMINAL_PROMPT=0 GCM_INTERACTIVE=never GIT_ASK_YESNO=false

TS() { date -u +%Y-%m-%dT%H:%M:%SZ; }
MAINLOG="D:/knowledge-graph/.git/autopush.log"
mlog() { echo "$(TS) $1" >> "$MAINLOG"; }

# Перемотка D:\knowledge-graph заменяет этот файл, пока bash его исполняет — сначала
# продолжаем из копии во временном файле (housekeeping-16).
SELF_REAL=$(cd "$(dirname "$0")" && pwd -W 2>/dev/null)/$(basename "$0")
if [ "$SELF_REAL" = "D:/knowledge-graph/scripts/autopush.sh" ]; then
    SELF_TMP="${TMPDIR:-/tmp}/autopush-$$.sh"
    cp "$0" "$SELF_TMP" && exec sh "$SELF_TMP"
fi
trap 'rm -f "${TMPDIR:-/tmp}/autopush-$$.sh"' EXIT

git -C "D:/knowledge-graph" fetch -q origin 2>/dev/null || true

# --- папка аналитика D:\knowledge-graph — синхронизация в обе стороны (housekeeping-16) ---
# Журнал пишется только при смене состояния — файл-флаг хранит последнее сообщение.
AN="D:/knowledge-graph"
ASTATE="D:/knowledge-graph/.git/autopush-analyst.state"
alog() {
    last=$(cat "$ASTATE" 2>/dev/null || echo "")
    [ "$1" = "$last" ] || { echo "$1" > "$ASTATE"; mlog "project: $1"; }
}

# брошенная операция git (cherry-pick, merge, rebase) старше 30 мин — снять, сохранив копию правок
# (housekeeping-28): иначе папка аналитика стоит, а автопуш пишет об этом один раз и молчит
HEAL="D:/knowledge-graph/scripts/heal-analyst-folder.sh"
if [ -f "$HEAL" ]; then
    hmsg=$(sh "$HEAL" "$AN" 2>/dev/null)
    case "$hmsg" in ''|*"— ждём") ;; *) mlog "project: $hmsg" ;; esac
fi

if git -C "$AN" rev-parse -q --verify HEAD >/dev/null 2>&1 \
    && [ "$(git -C "$AN" symbolic-ref -q --short HEAD 2>/dev/null)" = "$BASE_BRANCH" ]; then
    ahead=$(git -C "$AN" rev-list --count origin/$BASE_BRANCH..main 2>/dev/null || echo "")
    behind=$(git -C "$AN" rev-list --count main..origin/$BASE_BRANCH 2>/dev/null || echo "")
    if [ "$ahead" != "" ] && [ "$ahead" != "0" ] && [ "$behind" != "" ] && [ "$behind" != "0" ]; then
        # разошлись: коммит аналитика + чужой коммит в main → rebase, только
        # fast-forward-пуш. При грязном дереве — ждём, конфликт — откат.
        if [ -z "$(git -C "$AN" status --porcelain 2>/dev/null)" ]; then
            if git -C "$AN" rebase -q origin/$BASE_BRANCH >/dev/null 2>&1; then
                alog "ok: main перебазирован на origin/$BASE_BRANCH, пуш следующим прогоном"
            else
                git -C "$AN" rebase --abort >/dev/null 2>&1 || true
                alog "rebase отказан (конфликт) — разбор за аналитиком"
            fi
        else
            alog "main и origin/$BASE_BRANCH разошлись, дерево грязное — ждёт аналитика"
        fi
    elif [ "$behind" != "" ] && [ "$behind" != "0" ]; then
        # origin/$BASE_BRANCH впереди → перемотка только fast-forward
        if out=$(git -C "$AN" merge --ff-only -q origin/$BASE_BRANCH 2>&1); then
            alog "ok: main перемотан до origin/$BASE_BRANCH"
        else
            alog "перемотка отказана: $(echo "$out" | tail -1)"
        fi
    elif [ "$ahead" != "" ] && [ "$ahead" != "0" ]; then
        # коммиты аналитика поверх origin/$BASE_BRANCH → пуш
        if out=$(git -C "$AN" push origin main 2>&1); then
            alog "ok: коммиты аналитика запушены"
        else
            alog "push коммитов аналитика отказан: $(echo "$out" | tail -1)"
        fi
    else
        alog "ok: синхронно"
    fi
fi

folders=$(ls -d /d/kg-deepseek*/ /d/kg-devin*/ 2>/dev/null | wc -l)
mlog "run: папок агентов найдено: $folders"

for d in /d/kg-deepseek*/ /d/kg-devin*/; do
    [ -d "$d" ] || continue
    LOG="${d}.autopush.log"

    # нечего пушить — HEAD не впереди origin/$BASE_BRANCH
    if [ -z "$(git -C "$d" log --oneline origin/$BASE_BRANCH..HEAD 2>/dev/null)" ]; then
        continue
    fi

    # fast-forward возможен, только если origin/$BASE_BRANCH — предок HEAD
    if ! git -C "$d" merge-base --is-ancestor origin/$BASE_BRANCH HEAD 2>/dev/null; then
        # auto-rebase — только если в папке нет живой сессии (маркер моложе 90 мин),
        # дерево чистое и rebase не в процессе. Конфликт — откат, сессия разберёт сама.
        busy=0
        for mk in "$d".session-*; do
            [ -f "$mk" ] || continue
            mt=$(stat -c %Y "$mk" 2>/dev/null || echo 0)
            [ $(( $(date +%s) - mt )) -lt 5400 ] && busy=1
        done
        if [ "$busy" = 0 ] \
            && [ -z "$(git -C "$d" status --porcelain 2>/dev/null)" ] \
            && [ ! -d "$(git -C "$d" rev-parse --git-path rebase-merge 2>/dev/null)" ] \
            && [ ! -d "$(git -C "$d" rev-parse --git-path rebase-apply 2>/dev/null)" ]; then
            if git -C "$d" rebase -q origin/$BASE_BRANCH >/dev/null 2>&1; then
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

# --- перемотка чистых отставших папок агентов до origin/$BASE_BRANCH (housekeeping-24, 27.10) ---
# Условия и замок прогона .run-lock — в самом скрипте. В журнал — только сделанное и сбои,
# «отложено» не пишется: оно повторялось бы каждую минуту. Папка, отложенная дольше суток, —
# строка «застряла» раз в сутки (housekeeping-25); список застрявших — в .git/ff-stuck, его
# показывает session-claim.sh при старте сессии.
FF="D:/knowledge-graph/scripts/ff-agents-folders.sh"
if [ -f "$FF" ]; then
    FF_STATE="D:/knowledge-graph/.git/ff-stuck" sh "$FF" /d/kg-deepseek*/ /d/kg-devin*/ 2>/dev/null \
        | while IFS= read -r line; do
        case "$line" in *перемотана*|*"не прошла"*|*застряла*) mlog "$line" ;; esac
    done
fi

# общий журнал — только последние 2000 строк
if [ -f "$MAINLOG" ] && [ "$(wc -l < "$MAINLOG")" -gt 2000 ]; then
    tail -2000 "$MAINLOG" > "$MAINLOG.tmp" && mv "$MAINLOG.tmp" "$MAINLOG"
fi
