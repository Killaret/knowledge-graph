#!/bin/sh
# Блокировка доски docs/AI_HANDOFF.md через аннотированный git-tag `board-lock` на origin.
# Сообщение тега: "<агент>|<UTC-время>|<HEAD>|<nonce>". TTL по умолчанию 60 минут —
# старше этого lock считается зависшим и его снимает следующий претендент.
#
#   scripts/ai/board-lock.sh acquire <имя>   занять блокировку (0 — занято мной)
#   scripts/ai/board-lock.sh release         освободить (только свой nonce)
#   scripts/ai/board-lock.sh status          показать держателя (1 — занято)
#
# Fencing (WORKTREES-3): acquire генерирует уникальный nonce, пишет его в
# payload тега и в локальный токен git-dir. release удаляет remote-тег только
# условным compare-and-delete (--force-with-lease) при совпадении nonce —
# протухший lock, перехваченный другим претендентом, даёт позднему владельцу
# ненулевой exit «lock lost», а не слепое снятие чужой блокировки.
#
# Занято не получилось — свою правку доски отложи в docs/board-queue-<имя>.md
# (не коммитится, в .gitignore) и займи блокировку позже; правку применяй на
# актуальной доске, потом удали свой файл очереди.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца
LOCK_REF=refs/tags/board-lock
TTL_MIN=${BOARD_LOCK_TTL_MIN:-60}
cmd=${1:-status}

# Зеркалирование remote-тега в локальный: обычный fetch тега не двигает
# существующий локальный тег на новый объект и не убирает его, когда remote-тег
# уже снят, — без обоих шагов читается протухшая локальная копия и acquire
# видит давно освобождённый lock живым. Источник истины — ls-remote; тега нет
# на remote — локальная копия удаляется. Сетевой отказ ls-remote — это не
# «тега нет»: возвращаем ошибку и не трогаем локальный тег/токен.
fetch_lock() {
    remote_refs=$(git ls-remote origin "$LOCK_REF" 2>/dev/null) || return 1
    if [ -n "$remote_refs" ]; then
        git fetch -q origin "+$LOCK_REF:$LOCK_REF" 2>/dev/null || return 1
    else
        git tag -d board-lock >/dev/null 2>&1 || true
    fi
    return 0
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

# Локальный токен nonce — в git-dir этого worktree (у каждого каталога свой),
# не в дереве: файл не коммитится и не попадает в git status.
token_path() {
    gd=$(git rev-parse --path-format=absolute --git-dir 2>/dev/null || echo "")
    [ -n "$gd" ] && echo "$gd/board-lock-token"
}

nonce_of() {
    echo "$1" | cut -d'|' -f4
}

case "$cmd" in
status)
    if ! fetch_lock; then
        echo "board-lock: remote недоступен — состояние lock неизвестно" >&2
        exit 2
    fi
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
    if ! fetch_lock; then
        echo "board-lock: remote недоступен — acquire отменён, lock не проверен" >&2
        exit 1
    fi
    info=$(lock_info)
    if [ -n "$info" ]; then
        age=$(lock_age_min "$info")
        if [ "$age" != "-1" ] && [ "$age" -lt "$TTL_MIN" ]; then
            echo "board-lock: занято — $info (возраст ${age} мин, TTL $TTL_MIN)"
            exit 1
        fi
        echo "board-lock: зависший lock (${age} мин или нечитаемое время > $TTL_MIN) — снимаю"
        old_obj=$(git rev-parse -q --verify "$LOCK_REF" 2>/dev/null || echo "")
        if [ -z "$old_obj" ]; then
            echo "board-lock: не удалось получить объект протухшего lock — перехват отменён" >&2
            exit 1
        fi
        if ! git push -q --force-with-lease="$LOCK_REF:$old_obj" origin ":$LOCK_REF" 2>/dev/null; then
            fetch_lock || true
            echo "board-lock: перехват не удался — lock уже сменился; повтори acquire" >&2
            exit 1
        fi
        git tag -d board-lock >/dev/null 2>&1 || true
    fi
    now_iso=$(date -u +%Y-%m-%dT%H:%M:%SZ)
    head_sha=$(git rev-parse --short HEAD 2>/dev/null || echo "nohead")
    # Уникальный nonce захвата: время-пид-эндропия — совпадение двух
    # одновременных acquire исключено, иначе fencing не различит своё/чужое.
    nonce="$(date -u +%s)-$$-$(od -An -tx1 -N6 /dev/urandom 2>/dev/null | tr -d ' \n' || echo "$RANDOM$RANDOM")"
    git tag -f board-lock -a -m "$who|$now_iso|$head_sha|$nonce" >/dev/null || exit 1
    if git push -q origin "$LOCK_REF:$LOCK_REF" 2>/dev/null; then
        tp=$(token_path)
        [ -n "$tp" ] && printf '%s\n' "$nonce" > "$tp"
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
    tp=$(token_path)
    if [ -z "$tp" ] || [ ! -f "$tp" ]; then
        echo "board-lock: release отклонён — локального токена nonce нет; lock захвачен не этим каталогом или уже снят" >&2
        exit 1
    fi
    my_nonce=$(cat "$tp")
    if ! fetch_lock; then
        echo "board-lock: remote недоступен — release не выполнен, токен сохранён" >&2
        exit 1
    fi
    info=$(lock_info)
    if [ -z "$info" ]; then
        rm -f "$tp"
        echo "board-lock: remote-тега нет — lock уже снят; локальный токен убран"
        exit 0
    fi
    remote_nonce=$(nonce_of "$info")
    if [ -z "$remote_nonce" ] || [ "$remote_nonce" != "$my_nonce" ]; then
        echo "board-lock: lock lost — remote держит другой захват ($info); чужой lock не снимаю" >&2
        exit 1
    fi
    # Compare-and-delete: force-with-lease удаляет тег, только если remote всё
    # ещё указывает на тот же объект, который мы прочитали. Гонка «проверил —
    # удалили — захватили» разрешается lease-отказом, а не слепым удалением.
    lock_obj=$(git rev-parse -q --verify "$LOCK_REF" 2>/dev/null || echo "")
    if [ -z "$lock_obj" ]; then
        echo "board-lock: локального тега для lease нет — повтори release" >&2
        exit 1
    fi
    if git push -q --force-with-lease="$LOCK_REF:$lock_obj" origin ":$LOCK_REF" 2>/dev/null; then
        git tag -d board-lock >/dev/null 2>&1 || true
        rm -f "$tp"
        echo "board-lock: освобождено"
        exit 0
    fi
    echo "board-lock: compare-and-delete отклонён remote — тег сменился между проверкой и удалением; чужой lock не тронут" >&2
    exit 1
    ;;
*)
    echo "usage: $0 acquire <имя>|release|status" >&2
    exit 2
    ;;
esac
