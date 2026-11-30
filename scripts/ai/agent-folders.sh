#!/bin/sh
# Заявки сессий агентов на создание/уборку рабочих папок.
#
# Запускается планировщиком Windows — задача «project-agents-folders», раз в
# минуту, через autopush-runner.sh и run-hidden.vbs. Установка/проверка задач:
#   powershell -File scripts/ai/install-autopush-tasks.ps1
#
# Сессия кладёт файловую заявку в D:\knowledge-graph\.git\agents-folders\ — внутри
# .git, в рабочее дерево владельца ничего не попадает:
#   deepseek-<имя>.create → git worktree add --detach D:\kg-deepseek-<имя> origin/$BASE_BRANCH;
#   devin-<имя>.create    → git worktree add --detach D:\kg-devin-<имя> origin/$BASE_BRANCH;
#   <тот же префикс>.remove → git worktree remove <папка>, только если папка
#                            чистая и её HEAD уже в origin/$BASE_BRANCH; иначе заявка остаётся,
#                            причина — в <имя>.log; успех → <имя>.removed
#   <имя>.log             → причина отказа по любой заявке
# Префикс agentb-<имя> принимается как исторический псевдоним deepseek-<имя>.
#
# Журнал прогонов — D:\knowledge-graph\.git\agents-folders\run.log (ротация 2000 строк,
# ~33 часа прогонов раз в минуту).
# --force и `git worktree prune` запрещены; папка владельца не трогается.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"
REPO="${KG_AUTOPUSH_REPO:-D:/knowledge-graph}"
REQ="${KG_AGENT_FOLDERS_DIR:-$REPO/.git/agents-folders}"
# Корень, в котором создаются kg-<agent>-<track>. В боевом режиме — D:.
# Тесты подменяют его временным каталогом через KG_AGENT_WORKTREE_ROOT.
WORKTREE_ROOT="${KG_AGENT_WORKTREE_ROOT:-D:}"

# Прогон из планировщика без окна: git не должен спрашивать логин — сбой сразу в журнал.
export GIT_TERMINAL_PROMPT=0 GCM_INTERACTIVE=never GIT_ASK_YESNO=false

TS() { date -u +%Y-%m-%dT%H:%M:%SZ; }
RUNLOG="$REQ/run.log"
mkdir -p "$REQ"

log() { echo "$(TS) $1" >> "$RUNLOG"; }
flog() { echo "$(TS) $1" >> "$REQ/$2.log"; log "$2: $1"; }

# Имя заявки — только безопасный идентификатор папки.
valid_name() { case "$1" in ''|*[!a-zA-Z0-9_-]*) return 1 ;; *) return 0 ;; esac; }

# deepseek-<имя> → <root>/kg-deepseek-<имя>, devin-<имя> → <root>/kg-devin-<имя>;
# agentb-<имя> — исторический псевдоним deepseek-<имя> из первой версии протокола.
req_dir() {
    case "$1" in
        deepseek-*|devin-*) echo "$WORKTREE_ROOT/kg-$1" ;;
        agentb-*) echo "$WORKTREE_ROOT/kg-deepseek-${1#agentb-}" ;;
        *) return 1 ;;
    esac
}

log "run: заявок — create: $(ls "$REQ"/*.create 2>/dev/null | wc -l), remove: $(ls "$REQ"/*.remove 2>/dev/null | wc -l)"

# --- создание ---
for f in "$REQ"/*.create; do
    [ -f "$f" ] || continue
    name=$(basename "$f" .create)
    valid_name "$name" || { flog "некорректное имя заявки — пропуск" "$name"; mv "$f" "$f.bad" 2>/dev/null; continue; }
    if ! dir=$(req_dir "$name"); then
        flog "имя без префикса deepseek-/devin- — заявка не обслуживается" "$name"
        mv "$f" "$f.bad" 2>/dev/null
        continue
    fi
    if git -C "$REPO" worktree list --porcelain | grep -qx "worktree $dir"; then
        mv "$f" "$REQ/$name.created"
        flog "уже создана ранее" "$name"
        continue
    fi
    if out=$(git -C "$REPO" worktree add --detach "$dir" "origin/$BASE_BRANCH" 2>&1); then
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
        flog "имя без префикса deepseek-/devin- — заявка не обслуживается" "$name"
        mv "$f" "$f.bad" 2>/dev/null
        continue
    fi
    if ! git -C "$REPO" worktree list --porcelain | grep -qx "worktree $dir"; then
        mv "$f" "$REQ/$name.removed"
        flog "worktree не зарегистрирован — заявка закрыта" "$name"
        continue
    fi
    git -C "$REPO" fetch -q origin 2>/dev/null || true
    if ! ahead=$(git -C "$dir" rev-list --count "origin/$BASE_BRANCH..HEAD" 2>/dev/null); then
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

# Ротация общего журнала.
if [ -f "$RUNLOG" ] && [ "$(wc -l < "$RUNLOG")" -gt 2000 ]; then
    tail -2000 "$RUNLOG" > "$RUNLOG.tmp" && mv "$RUNLOG.tmp" "$RUNLOG"
fi
