#!/bin/sh
# Брошенная операция git в папке аналитика (housekeeping-28, решение аналитика 27.10).
#
# 27.10 в D:\knowledge-graph в 11:22 начали `cherry-pick` чужого коммита и бросили на конфликте: индекс с
# метками `<<<<<<<`, автопуш 11 часов не мог перемотать папку (38 коммитов), доска и журнал у
# аналитика — с метками конфликта. Аналитик сам git-операций в своей папке не ведёт (синхронизацию
# делает автопуш), агенты в ней не работают — значит, незавершённая операция там всегда брошенная.
#
# Автопуш раз в минуту вызывает: sh scripts/heal-analyst-folder.sh D:/knowledge-graph
#   - нет cherry-pick / merge / revert / rebase в процессе — молчит;
#   - операция моложе HEAL_AFTER (30 мин) — живая сессия, не трогаем: «ждём»;
#   - старше — копия всех правок (индекс + рабочее дерево) в .git/aborted-<операция>-<время>.patch,
#     затем `git <операция> --abort`. Ничего не теряется: копия лежит рядом, применить —
#     `git apply .git/aborted-….patch`. Печатает строку для журнала автопуша.
# HEAL_NOW — подмена текущего времени для тестов.
set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца
d=${1:?папка}
gd=$(git -C "$d" rev-parse --absolute-git-dir 2>/dev/null) || exit 0
HEAL_AFTER=${HEAL_AFTER:-1800}
now=${HEAL_NOW:-$(date +%s)}
op=""; mark=""
for f in CHERRY_PICK_HEAD:cherry-pick REVERT_HEAD:revert MERGE_HEAD:merge rebase-merge:rebase rebase-apply:rebase; do
    if [ -e "$gd/${f%%:*}" ]; then mark="$gd/${f%%:*}"; op=${f##*:}; break; fi
done
[ -n "$op" ] || exit 0
age=$((now - $(stat -c %Y "$mark" 2>/dev/null || echo "$now")))
if [ "$age" -lt "$HEAL_AFTER" ]; then
    echo "в процессе $op ($((age / 60)) мин) — ждём"
    exit 0
fi
save="$gd/aborted-$op-$(date -u +%Y%m%dT%H%M%SZ).patch"
{ git -C "$d" diff --cached; git -C "$d" diff; } > "$save" 2>/dev/null
if git -C "$d" "$op" --abort >/dev/null 2>&1; then
    echo "снят брошенный $op (висел $((age / 60)) мин), копия правок — $save"
else
    echo "брошенный $op ($((age / 60)) мин) снять не удалось — разбор за аналитиком; копия правок — $save"
fi
exit 0
