#!/bin/sh
# Проба права удаления в session-claim (housekeeping-46): случаи 1–5 из AC в изолированных
# git-репозиториях. Запрет удаления — подменой CLAIM_PROBE_RM (как в housekeeping-41).
# Печатает «ok   claim-probe N: …» или «FAIL claim-probe N: …» на случай и итог
# «claim-probe: проверено 5 случаев»; вызывается из test-guards.sh и neg-control.sh
# (session-claim берётся из того дерева, откуда запущен скрипт).
set -u
SRC="$(cd "$(dirname "$0")/../../.." && pwd)"
CLAIM="$SRC/scripts/ai/session-claim.sh"
R="$(mktemp -d)"
trap 'rm -rf "$R"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
FAILS=0
ok()   { echo "ok   claim-probe $1"; }
bad()  { echo "FAIL claim-probe $1"; FAILS=$((FAILS + 1)); }
mkrepo() { git init -q "$1" && git -C "$1" -c user.name=t -c user.email=t@t.t commit -q --allow-empty -m base; }
# Ожидаемые пути — в той форме, в какой их печатает session-claim, то есть от самого git
# (ревью AgentA 06.11): на Git Bash mktemp даёт MSYS-путь /tmp/…, а rev-parse — C:/Users/…/Temp/…;
# на Linux так же расходятся путь через симлинк и реальный.
top() { git -C "$1" rev-parse --show-toplevel; }
gdir() { git -C "$1" rev-parse --path-format=absolute --git-dir; }
gcommon() { git -C "$1" rev-parse --path-format=absolute --git-common-dir; }
# Отказ удаления только в одной папке (не во вложенных): CLAIM_PROBE_RM="sh $R/deny.sh", папка — в DENY_DIR.
cat > "$R/deny.sh" <<'SH'
[ "$(dirname "$1")" = "$DENY_DIR" ] && exit 1
rm -f "$1"
SH

# 1. Остался .claim-probe.<N> от прошлой сессии, удаления нет — предупреждение и путь файла.
mkrepo "$R/c1"
: > "$R/c1/.claim-probe.6"
T1="$(top "$R/c1")"
O="$(cd "$R/c1" && CLAIM_PROBE_RM=false sh "$CLAIM" AgentB a1 2>&1)"
if echo "$O" | grep -qF "нет права удалять файлы в $T1 " && echo "$O" | grep -qxF "    $T1/.claim-probe.6"; then
    ok "1: оставшийся .claim-probe.6 не глушит пробу — предупреждение и путь файла"
else
    bad "1: нет предупреждения или пути оставшегося файла: $O"
fi

# 2. GIT_DIR на служебную папку linked worktree, в .git — недостижимый путь (как в мосту):
#    проверяется общая служебная папка, запрет только в ней — предупреждение.
mkrepo "$R/m2"
git -C "$R/m2" worktree add -q --detach "$R/w2" 2>/dev/null
WGD="$(gdir "$R/w2")"
C2="$(gcommon "$R/m2")"
echo "gitdir: C:/nowhere/.git/worktrees/w2" > "$R/w2/.git"
O="$(cd "$R/w2" && DENY_DIR="$C2" CLAIM_PROBE_RM="sh $R/deny.sh" GIT_DIR="$WGD" GIT_WORK_TREE=. sh "$CLAIM" AgentB a2 2>&1)"
N="$(echo "$O" | grep -c "нет права удалять")"
if echo "$O" | grep -qF "нет права удалять файлы в $C2 " && [ "$N" = 1 ]; then
    ok "2: с GIT_DIR worktree проверена общая служебная папка — запрет только в ней пойман"
else
    bad "2: запрет в общей служебной папке не пойман: $O"
fi

# 3. Служебная папка не определяется (.git указывает в никуда, GIT_DIR не задан) — предупреждение.
mkdir -p "$R/c3"
echo "gitdir: C:/nowhere/.git/worktrees/c3" > "$R/c3/.git"
O="$(cd "$R/c3" && sh "$CLAIM" AgentB a3 2>&1)"
if echo "$O" | grep -q "не удалось определить служебную папку git"; then
    ok "3: служебная папка не определилась — предупреждение, не тишина"
else
    bad "3: неопределённая служебная папка пропущена молча: $O"
fi

# 4. Запрет удаления в двух папках — два сообщения, подсказка одна.
mkrepo "$R/c4"
T4="$(top "$R/c4")"; G4="$(gdir "$R/c4")"
O="$(cd "$R/c4" && CLAIM_PROBE_RM=false sh "$CLAIM" AgentB a4 2>&1)"
N="$(echo "$O" | grep -c "нет права удалять")"; H="$(echo "$O" | grep -c "запросить право удаления")"
if [ "$N" = 2 ] && [ "$H" = 1 ] && echo "$O" | grep -qF "в $T4 " && echo "$O" | grep -qF "в $G4 "; then
    ok "4: две папки без права — два сообщения, одна подсказка"
else
    bad "4: ожидали 2 сообщения и 1 подсказку, получили $N и $H: $O"
fi

# 5. Удаление работает — предупреждений нет, пробных файлов не осталось.
mkrepo "$R/c5"
O="$(cd "$R/c5" && sh "$CLAIM" AgentB a5 2>&1)"
LEFT="$(ls -a "$R/c5" "$R/c5/.git" | grep -c '^\.claim-probe')"
if echo "$O" | grep -q "нет права\|не удалось\|остались пробные"; then
    bad "5: ложное предупреждение при работающем удалении: $O"
elif [ "$LEFT" != 0 ]; then
    bad "5: после прогона остались пробные файлы: $LEFT"
else
    ok "5: удаление работает — предупреждений нет, проба за собой убрана"
fi

echo "claim-probe: проверено 5 случаев, упало $FAILS"
[ "$FAILS" = 0 ]
