#!/bin/sh
# Перемотка папок агентов до origin/$BASE_BRANCH.
#
# Сторожа и скиллы в папке — той версии, на которой стоит папка; если агента
# запустили без work-entry, отставание никто не заметит до коммита. Поэтому
# автопуш раз в минуту вызывает этот скрипт для управляемых папок агентов:
#   sh scripts/ai/ff-agent-folders.sh /d/kg-deepseek*/ /d/kg-devin*/
#
# Папка перематывается только если всё сразу:
#   - HEAD отстаёт от origin/$BASE_BRANCH и является его предком — своих непушенных коммитов нет;
#   - HEAD отцеплён, либо папка стоит ровно на ветке $BASE_BRANCH
#     (каноническая папка Devin `D:\knowledge-graph-ai-agents`); чужая ветка не трогается;
#   - дерево чистое: `git status --porcelain` пуст (незакоммиченные правки — не трогаем);
#   - нет rebase/merge в процессе;
#   - нет `.run-lock` моложе 4 часов в корне папки — идёт прогон тестов: перемотка посреди
#     прогона подменила бы тесты, и прогон перестал бы быть доказательным.
# Печатает по строке на папку, где что-то сделано или отложено, с отставанием; exit всегда 0.
#
# Застрявшие папки. FF_STATE=<файл> — скрипт ведёт в нём список папок,
# которые отстают и не перематываются: `имя<TAB>с когда<TAB>последняя запись<TAB>причина`
# (unixtime). Папка, которую перемотали или которая не отстаёт, из списка выпадает. Застряла
# дольше суток — строка «застряла с …» раз в сутки: её пишет в журнал автопуш, а
# `session-claim.sh` показывает список при старте каждой сессии. Брошенная или грязная папка
# так не живёт неделями незаметно. FF_NOW — подмена текущего времени для тестов.
# Ничего не теряется: перематываются только папки без своих коммитов и правок, прежний коммит —
# в строке журнала и в reflog папки (`git reflog`); вернуть — `git checkout --detach <коммит>`.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"
LOCK_TTL=14400   # 4 ч: дольше любого прогона; зависший замок снимается сам
STUCK_AFTER=86400  # сутки: дольше — папка застряла, об этом пишется раз в сутки
ORIGIN=refs/remotes/origin/$BASE_BRANCH
now=${FF_NOW:-$(date +%s)}
STATE=${FF_STATE:-}
NEW=""
TAB=$(printf '\t')

# Папку не перемотали: строка с причиной; при FF_STATE — учёт застрявших.
skip() {  # $1 — имя папки, $2 — причина
    echo "$1: $2"
    [ -n "$STATE" ] || return 0
    since=$now; last=0
    if [ -f "$STATE" ]; then
        prev=$(awk -F"$TAB" -v n="$1" '$1 == n { print $2 " " $3; exit }' "$STATE")
        [ -n "$prev" ] && { since=${prev% *}; last=${prev#* }; }
    fi
    if [ $((now - since)) -ge "$STUCK_AFTER" ] && [ $((now - last)) -ge "$STUCK_AFTER" ]; then
        echo "$1: застряла с $(date -u -d "@$since" +%Y-%m-%dT%H:%MZ 2>/dev/null || echo "$since") — $2"
        last=$now
    fi
    NEW="$NEW$1$TAB$since$TAB$last$TAB$2
"
}

for d in "$@"; do
    d=${d%/}
    [ -d "$d" ] || continue
    name=$(basename "$d")
    git -C "$d" rev-parse -q --verify HEAD >/dev/null 2>&1 || continue
    git -C "$d" rev-parse -q --verify "$ORIGIN" >/dev/null 2>&1 || continue
    behind=$(git -C "$d" rev-list --count "HEAD..$ORIGIN" 2>/dev/null || echo 0)
    [ "${behind:-0}" -gt 0 ] || continue
    lag="отстаёт на $behind"

    branch=$(git -C "$d" symbolic-ref -q --short HEAD 2>/dev/null || echo "")
    if [ -n "$branch" ] && [ "$branch" != "$BASE_BRANCH" ]; then
        skip "$name" "на ветке $branch — перемотки нет ($lag)"; continue
    fi
    if ! git -C "$d" merge-base --is-ancestor HEAD "$ORIGIN" 2>/dev/null; then
        skip "$name" "свои коммиты не в origin/$BASE_BRANCH — перемотки нет ($lag)"; continue
    fi
    if [ -f "$d/.run-lock" ]; then
        mt=$(stat -c %Y "$d/.run-lock" 2>/dev/null || echo 0)
        if [ $((now - mt)) -lt "$LOCK_TTL" ]; then
            skip "$name" "идёт прогон (.run-lock) — перемотка отложена ($lag)"; continue
        fi
    fi
    st=$(git -C "$d" status --porcelain 2>/dev/null)
    if [ -n "$st" ]; then
        files=$(echo "$st" | head -3 | cut -c4- | tr '\n' ' ')
        [ "$(echo "$st" | wc -l)" -gt 3 ] && files="$files…"
        skip "$name" "незакоммиченные правки — перемотка отложена ($lag): $files"; continue
    fi
    gd=$(git -C "$d" rev-parse --absolute-git-dir 2>/dev/null || echo "")
    if [ -z "$gd" ] || [ -d "$gd/rebase-merge" ] || [ -d "$gd/rebase-apply" ] || [ -f "$gd/MERGE_HEAD" ]; then
        skip "$name" "rebase или merge в процессе — перемотки нет ($lag)"; continue
    fi

    old=$(git -C "$d" rev-parse --short HEAD)
    if [ -n "$branch" ]; then
        # Каноническая папка Devin стоит на BASE_BRANCH. Здесь безопасен только ff-only merge:
        # checkout --detach менял бы форму каталога, а rebase/reset — запрещены.
        if git -C "$d" merge --ff-only -q "$ORIGIN" 2>/dev/null; then
            echo "$name: перемотана $old → $(git -C "$d" rev-parse --short HEAD) (+$behind)"
        else
            skip "$name" "перемотка ветки не прошла ($lag)"
        fi
    elif git -C "$d" checkout -q --detach "$ORIGIN" 2>/dev/null; then
        # Прежний коммит — в строке журнала: вернуть папку — git checkout --detach <прежний>.
        echo "$name: перемотана $old → $(git -C "$d" rev-parse --short HEAD) (+$behind)"
    else
        skip "$name" "перемотка не прошла ($lag)"
    fi
done
[ -n "$STATE" ] && printf '%s' "$NEW" > "$STATE"
exit 0
