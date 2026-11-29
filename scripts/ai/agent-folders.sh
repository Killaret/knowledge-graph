#!/bin/sh
# Заявки сессий DeepSeek на создание/уборку своих папок (housekeeping-13;
# переименовано из agentc-folders.sh при выводе DeepSeek, hk-56).
#
# Запускается планировщиком Windows — задача «project-agents-folders», раз в
# минуту:
#   wscript.exe //B //Nologo D:\knowledge-graph\scripts\run-hidden.vbs D:/knowledge-graph/scripts/agents-folders.sh
# (run-hidden.vbs — запуск без окна консоли, housekeeping-14)
#
# Сессия кладёт файловую заявку в D:\knowledge-graph\.git\agents-folders\ — внутри
# .git, в рабочее дерево владельца ничего не попадает:
#   agentb-<имя>.create  → git worktree add --detach D:\kg-deepseek-<имя> origin/$BASE_BRANCH;
#                            успех → agentb-<имя>.created
#   agentb-<имя>.remove  → git worktree remove <папка>, только если папка
#                            чистая и её HEAD уже в origin/$BASE_BRANCH; иначе заявка остаётся,
#                            причина — в agentb-<имя>.log; успех → agentb-<имя>.removed
#   <имя>.log              → причина отказа по любой заявке
# Заявки без префикса agentb- отклоняются: папки создаются только для DeepSeek,
# Devin заводит свои вручную.
#
# Журнал прогонов — D:\knowledge-graph\.git\agents-folders\run.log (ротация 2000 строк,
# ~33 часа прогонов раз в минуту).
# --force и `git worktree prune` запрещены; папки владельца и Devin не трогаются.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца

# Прогон из планировщика без окна: git не должен спрашивать логин — сбой сразу в журнал
export GIT_TERMINAL_PROMPT=0 GCM_INTERACTIVE=never GIT_ASK_YESNO=false

# Перемотка D:\knowledge-graph (автопуш, housekeeping-16) может заменить этот файл,
# пока bash его исполняет — сначала продолжаем из копии во временном файле.
SELF_REAL=$(cd "$(dirname "$0")" && pwd -W 2>/dev/null)/$(basename "$0")
if [ "$SELF_REAL" = "D:/knowledge-graph/scripts/agents-folders.sh" ]; then
    SELF_TMP="${TMPDIR:-/tmp}/agents-folders-$$.sh"
    cp "$0" "$SELF_TMP" && exec sh "$SELF_TMP"
fi
trap 'rm -f "${TMPDIR:-/tmp}/agents-folders-$$.sh"' EXIT

TS() { date -u +%Y-%m-%dT%H:%M:%SZ; }
REQ="D:/knowledge-graph/.git/agents-folders"
RUNLOG="$REQ/run.log"
REPO="D:/knowledge-graph"
mkdir -p "$REQ"

log() { echo "$(TS) $1" >> "$RUNLOG"; }
flog() { echo "$(TS) $1" >> "$REQ/$2.log"; log "$2: $1"; }

# Имя заявки — только безопасный идентификатор папки
valid_name() { case "$1" in ''|*[!a-zA-Z0-9_-]*) return 1 ;; *) return 0 ;; esac; }

# agentb-<имя> → папка DeepSeek Harness; остальные имена не обслуживаются
req_dir() { case "$1" in agentb-*) echo "D:/knowledge-graph-$1" ;; *) return 1 ;; esac; }

log "run: заявок — create: $(ls "$REQ"/*.create 2>/dev/null | wc -l), remove: $(ls "$REQ"/*.remove 2>/dev/null | wc -l)"

# --- создание ---
for f in "$REQ"/*.create; do
    [ -f "$f" ] || continue
    name=$(basename "$f" .create)
    valid_name "$name" || { flog "некорректное имя заявки — пропуск" "$name"; mv "$f" "$f.bad" 2>/dev/null; continue; }
    if ! dir=$(req_dir "$name"); then
        flog "имя без префикса agentb- — папки создаются только для DeepSeek" "$name"
        mv "$f" "$f.bad" 2>/dev/null
        continue
    fi
    if git -C "$REPO" worktree list --porcelain | grep -qx "worktree $dir"; then
        mv "$f" "$REQ/$name.created"
        flog "уже создана ранее" "$name"
        continue
    fi
    if out=$(git -C "$REPO" worktree add --detach "$dir" origin/$BASE_BRANCH 2>&1); then
        mv "$f" "$REQ/$name.created"
        flog "создана: $dir (detached origin/$BASE_BRANCH)" "$name"
    else
        flog "create FAILED: $(echo "$out" | tail -1)" "$name"
    fi
done

# --- уборка ---
for f in "$REQ"/*.remove; do
    [ -f "$f" ] || continue
    name=$(basename "$f" .remove)
    valid_name "$name" || { flog "некорректное имя заявки — пропуск" "$name"; mv "$f" "$f.bad" 2>/dev/null; continue; }
    if ! dir=$(req_dir "$name"); then
        flog "имя без префикса agentb- — заявка не обслуживается" "$name"
        mv "$f" "$f.bad" 2>/dev/null
        continue
    fi
    if ! git -C "$REPO" worktree list --porcelain | grep -qx "worktree $dir"; then
        mv "$f" "$REQ/$name.removed"
        flog "worktree не зарегистрирован — заявка закрыта" "$name"
        continue
    fi
    git -C "$REPO" fetch -q origin 2>/dev/null || true
    if ! ahead=$(git -C "$dir" rev-list --count origin/$BASE_BRANCH..HEAD 2>/dev/null); then
        flog "не убираю: git не прочитал папку — проверка коммитов невозможна" "$name"
        continue
    fi
    if [ "$ahead" != "0" ]; then
        flog "не убираю: есть коммиты вне origin/$BASE_BRANCH — сначала автопуш/rebase" "$name"
        continue
    fi
    if ! dirty=$(git -C "$dir" status --porcelain 2>/dev/null); then
        flog "не убираю: git не прочитал папку — проверка дерева невозможна" "$name"
        continue
    fi
    if [ -n "$dirty" ]; then
        flog "не убираю: незакоммиченные изменения в папке" "$name"
        continue
    fi
    if out=$(git -C "$REPO" worktree remove "$dir" 2>&1); then
        mv "$f" "$REQ/$name.removed"
        flog "убрана: $dir" "$name"
    else
        flog "remove FAILED: $(echo "$out" | tail -1)" "$name"
    fi
done

# ротация общего журнала
if [ -f "$RUNLOG" ] && [ "$(wc -l < "$RUNLOG")" -gt 2000 ]; then
    tail -2000 "$RUNLOG" > "$RUNLOG.tmp" && mv "$RUNLOG.tmp" "$RUNLOG"
fi
