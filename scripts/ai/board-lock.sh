#!/bin/sh
# Блокировка доски docs/AI_HANDOFF.md через аннотированный git-tag `board-lock` на origin.
# Сообщение тега: "<агент>|<UTC-время>|<HEAD>". TTL по умолчанию 60 минут —
# старше этого lock считается зависшим и его снимает следующий претендент.
#
#   scripts/board-lock.sh acquire <имя>   занять блокировку (0 — занято мной)
#   scripts/board-lock.sh release         освободить
#   scripts/board-lock.sh status          показать держателя (1 — занято)
#
# Занято не получилось — свою правку доски отложи в docs/ai/board-queue-<имя>.md
# (не коммитится, в .gitignore) и займи блокировку позже; правку применяй на
# актуальной доске, потом удали свой файл очереди.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца
LOCK_REF=refs/tags/board-lock
TTL_MIN=${BOARD_LOCK_TTL_MIN:-60}
cmd=${1:-status}

fetch_lock() {
    git fetch -q origin "$LOCK_REF:$LOCK_REF" 2>/dev/null || true
}

lock_info() {
    git tag -l board-lock --format='%(contents)' 2>/dev/null | head -1
}

lock_age_min() {
    ts=$(echo "$1" | cut -d'|' -f2)
    lock_epoch=$(date -u -d "$ts" +%s 2>/dev/null || echo 0)
    [ "$lock_epoch" = "0" ] && { echo -1; return; }
    echo $(( ($(date -u +%s) - lock_epoch) / 60 ))
}

case "$cmd" in
status)
    fetch_lock
    info=$(lock_info)
    if [ -z "$info" ]; then
        echo "board-lock: свободно"
        exit 0
    fi
    echo "board-lock: занято — $info"
    exit 1
    ;;
acquire)
    who=${2:-${GIT_AUTHOR_NAME:-unknown}}
    fetch_lock
    info=$(lock_info)
    if [ -n "$info" ]; then
        age=$(lock_age_min "$info")
        if [ "$age" != "-1" ] && [ "$age" -lt "$TTL_MIN" ]; then
            echo "board-lock: занято — $info (возраст ${age} мин, TTL $TTL_MIN)"
            exit 1
        fi
        echo "board-lock: зависший lock (${age} мин или нечитаемое время > $TTL_MIN) — снимаю"
        git push -q origin ":$LOCK_REF" 2>/dev/null || true
        git tag -d board-lock >/dev/null 2>&1 || true
    fi
    now_iso=$(date -u +%Y-%m-%dT%H:%M:%SZ)
    head_sha=$(git rev-parse --short HEAD)
    git tag -f board-lock -a -m "$who|$now_iso|$head_sha" >/dev/null || exit 1
    if git push -q origin "$LOCK_REF:$LOCK_REF" 2>/dev/null; then
        echo "board-lock: acquired ($who, $now_iso) — release после правки доски"
        exit 0
    fi
    git tag -d board-lock >/dev/null 2>&1 || true
    # Push не прошёл: различить «тег появился у другого» (гонка) и «тега нет» (сеть/доступ)
    remote=$(git ls-remote origin "$LOCK_REF" 2>/dev/null || true)
    if [ -n "$remote" ]; then
        fetch_lock
        echo "board-lock: опередили — держит $(lock_info)"
    else
        echo "board-lock: push не прошёл и тега на origin нет — сеть или доступ к remote; повтори acquire" >&2
    fi
    exit 1
    ;;
release)
    git push -q origin ":$LOCK_REF" 2>/dev/null || true
    git tag -d board-lock >/dev/null 2>&1 || true
    echo "board-lock: освобождено"
    exit 0
    ;;
*)
    echo "usage: $0 acquire <имя>|release|status" >&2
    exit 2
    ;;
esac
