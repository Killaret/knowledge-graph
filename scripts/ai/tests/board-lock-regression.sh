#!/bin/sh
# WORKTREES-3 follow-up: две регрессии, которых не было в test-guards.sh.
# 1. release при недоступном origin обязан вернуть ошибку, сохранить токен и
#    не трогать remote-lock; успешный release после восстановления origin работает.
# 2. Перехват протухшего lock обязан быть compare-and-delete: если между
#    чтением старого lock и перехватом конкурент успел взять свежий lock,
#    перехват Bob получает отказ; Bob и Charlie не могут оба считать себя holder.
#
# Скрипт работает только во временном каталоге (bare remote + три клона),
# настоящие origin/доска не затрагиваются.

set -u
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)
LOCK="$ROOT/scripts/ai/board-lock.sh"
T=$(mktemp -d) || exit 2
real_git=$(command -v git)
FAIL=0

cleanup() {
    rm -rf "$T"
}
trap cleanup EXIT HUP INT TERM

ok() { echo "ok   board-lock regression: $1"; }
fail() { echo "FAIL board-lock regression: $1"; FAIL=1; }

git init -q --bare "$T/remote.git" || exit 2
( cd "$T" && git clone -q remote.git seed 2>/dev/null ) || exit 2
[ -d "$T/seed" ] || { echo "FAIL board-lock regression: не создан seed-клон"; exit 2; }
(
    cd "$T/seed" || exit 2
    git config user.name seed
    git config user.email seed@t
    git commit -q --allow-empty -m init || exit 2
    git push -q origin HEAD:refs/heads/master >/dev/null 2>&1 || exit 2
) || exit 2
for c in alice bob charlie; do
    ( cd "$T" && git clone -q remote.git "$c" 2>/dev/null ) || exit 2
    git -C "$T/$c" config user.name "$c"
    git -C "$T/$c" config user.email "$c@t"
done

bl() {
    dir="$T/$1"
    shift
    ( cd "$dir" || exit 2
      env -u GIT_DIR -u GIT_WORK_TREE sh "$LOCK" "$@" )
}

# --- 1. Сетевой отказ при release -------------------------------------------
bl alice acquire Alice >/dev/null 2>&1
rc=$?
[ "$rc" -eq 0 ] || fail "подготовка: Alice не взяла lock (exit $rc)"

( cd "$T/alice" || exit 2
  git remote set-url origin "$T/does-not-exist.git" ) || exit 2
bl alice release >"$T/release.out" 2>"$T/release.err"
rc=$?
if [ "$rc" -ne 0 ] \
    && [ -f "$T/alice/.git/board-lock-token" ] \
    && [ -n "$(git --git-dir="$T/remote.git" tag -l board-lock)" ]; then
    ok "release при недоступном origin даёт ошибку, сохраняет токен и remote-lock"
else
    fail "release при недоступном origin: rc=$rc, token=$( [ -f "$T/alice/.git/board-lock-token" ] && echo yes || echo no ), remote_tag=$(git --git-dir="$T/remote.git" tag -l board-lock)"
fi

( cd "$T/alice" || exit 2
  git remote set-url origin "$T/remote.git" ) || exit 2
bl alice release >/dev/null 2>&1
rc=$?
if [ "$rc" -eq 0 ] && [ ! -f "$T/alice/.git/board-lock-token" ] \
    && [ -z "$(git --git-dir="$T/remote.git" tag -l board-lock)" ]; then
    ok "после восстановления origin release снимает свой lock"
else
    fail "release после восстановления origin: rc=$rc, token=$( [ -f "$T/alice/.git/board-lock-token" ] && echo yes || echo no ), remote_tag=$(git --git-dir="$T/remote.git" tag -l board-lock)"
fi

# --- 2. Гонка перехвата протухшего lock -------------------------------------
bl alice acquire Alice >/dev/null 2>&1
rc=$?
[ "$rc" -eq 0 ] || fail "подготовка гонки: Alice не взяла lock (exit $rc)"

mkdir -p "$T/bin"
cat > "$T/bin/git" <<'WRAPPER'
#!/bin/sh
if [ "${SLOW_DELETE:-}" = "1" ]; then
    for a in "$@"; do
        if [ "$a" = ":refs/tags/board-lock" ]; then
            [ -n "${READY:-}" ] && : > "$READY"
            sleep 5
            break
        fi
    done
fi
exec "$REAL_GIT" "$@"
WRAPPER
chmod +x "$T/bin/git"

(
    cd "$T/bob" || exit 2
    PATH="$T/bin:$PATH" READY="$T/slow.ready" SLOW_DELETE=1 REAL_GIT="$real_git" \
        BOARD_LOCK_TTL_MIN=0 sh "$LOCK" acquire Bob >"$T/bob.out" 2>&1
    echo $? > "$T/bob.rc"
) &
bob_pid=$!

i=0
while [ ! -f "$T/slow.ready" ] && [ "$i" -lt 100 ]; do
    sleep 0.1
    i=$((i+1))
done
if [ ! -f "$T/slow.ready" ]; then
    fail "гонка: Bob не дошёл до условного удаления (slow.ready нет)"
fi
(
    cd "$T/charlie" || exit 2
    env -u GIT_DIR -u GIT_WORK_TREE BOARD_LOCK_TTL_MIN=0 \
        sh "$LOCK" acquire Charlie >"$T/charlie.out" 2>&1
    echo $? > "$T/charlie.rc"
)
wait "$bob_pid"

bob_rc=$(cat "$T/bob.rc" 2>/dev/null || echo missing)
charlie_rc=$(cat "$T/charlie.rc" 2>/dev/null || echo missing)
remote_msg=$(git --git-dir="$T/remote.git" tag -l board-lock --format='%(contents)' 2>/dev/null | head -1)
case "$remote_msg" in
    Charlie\|*) remote_owner=charlie ;;
    Bob\|*) remote_owner=bob ;;
    *) remote_owner=other ;;
esac
if [ "$bob_rc" = "1" ] && [ "$charlie_rc" = "0" ] \
    && [ "$remote_owner" = "charlie" ] \
    && [ ! -f "$T/bob/.git/board-lock-token" ] \
    && [ -f "$T/charlie/.git/board-lock-token" ]; then
    ok "stale-перехват после свежего lock Charlie отклонён Bob-ом; remote-lock Charlie цел"
else
    fail "stale-перехват: bob_rc=$bob_rc charlie_rc=$charlie_rc remote_owner=$remote_owner owner_msg=$remote_msg"
fi

bl charlie release >/dev/null 2>&1

if [ "$FAIL" -eq 0 ]; then
    echo "board-lock-regression: все проверки прошли."
else
    echo "board-lock-regression: есть упавшие проверки."
fi
exit "$FAIL"
