#!/bin/sh
# Негативные и позитивные проверки сторожей контура — переносимая часть интеграционного
# набора проекта-источника: всё, что строит собственные временные репозитории или читает
# фикстуры. Проверки живого окружения проекта-источника (ветки, корень репозитория, eol
# индекса) сюда не вошли — они не переносимы.
#
# Запуск из корня выгрузки (git-репозиторий не нужен):
#   sh scripts/test-guards.sh
# Код выхода: 0 — все проверки прошли; 1 — хотя бы одна упала.

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
export KG_BASE_BRANCH=main  # тесты моделируют целевую модель — пуш в main
cd "$ROOT" || exit 1
HOOK="$ROOT/.githooks/pre-commit"
FIX="$ROOT/scripts/ai/tests/fixtures"
FAIL=0

# expect <ожидаемый-exit> <описание> — код берётся из $? последней команды,
# поэтому вызывается сразу после проверяемого действия.
expect() {
    want="$1"; desc="$2"; got="$3"
    if [ "$got" = "$want" ]; then
        echo "ok   $desc (exit $got)"
    else
        echo "FAIL $desc — ожидали exit $want, получили $got"
        FAIL=1
    fi
}

# materialize_skill_fixture <источник> — собрать временный корень с реальными
# скрытыми именами контуров (.devin/.agents/.claude). В репозитории фикстуры
# лежат в нейтральных devin/agents/claude, чтобы IDE не находила их как проектные
# скиллы.
materialize_skill_fixture() {
    src="$1"
    dst="$(mktemp -d)"
    for pair in devin:.devin agents:.agents claude:.claude docs:docs; do
        from="${pair%%:*}"
        to="${pair#*:}"
        if [ -e "$src/$from" ]; then
            cp -R "$src/$from" "$dst/$to"
        fi
    done
    [ -f "$src/AGENTS.md" ] && cp "$src/AGENTS.md" "$dst/AGENTS.md"
    printf '%s\n' "$dst"
}

echo "== pre-commit: техническая логика =="

# Устаревшие сторожа в папке агента — отказ. Временный репозиторий:
# v1 — папка агента, v2 — origin/main с новым check-board.py. Переменные GIT_* сброшены, чтобы
# не задеть настоящий репозиторий.
T="$(mktemp -d)"
G() { env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE git "$@"; }
HOOKRUN() { ( cd "$1" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
    GIT_AUTHOR_NAME="AgentA" GIT_AUTHOR_EMAIL=agenta@project.local \
    GIT_COMMITTER_NAME="AgentA" GIT_COMMITTER_EMAIL=agenta@project.local \
    sh .githooks/pre-commit >/dev/null 2>&1 ); }
G -C "$T" init -q && mkdir -p "$T/.githooks" "$T/scripts/ai" \
    && cp "$HOOK" "$T/.githooks/pre-commit" && cp scripts/ai/check-board.py "$T/scripts/ai/" \
    && G -C "$T" add -A && G -C "$T" -c user.name=t -c user.email=t@t commit -qm v1
V1="$(G -C "$T" rev-parse HEAD)"
echo "# v2" >> "$T/scripts/ai/check-board.py"
G -C "$T" -c user.name=t -c user.email=t@t commit -qam v2 && G -C "$T" update-ref refs/remotes/origin/main HEAD
G -C "$T" worktree add -q --detach "$T-wt" "$V1" 2>/dev/null
HOOKRUN "$T-wt"
expect 1 "устаревшие сторожа в папке агента — отказ" "$?"
G -C "$T-wt" checkout -q --detach refs/remotes/origin/main
HOOKRUN "$T-wt"
expect 0 "папка агента синхронизирована с origin/main — проходит" "$?"
echo "# своя правка" >> "$T-wt/.githooks/pre-commit"
G -C "$T-wt" -c user.name=t -c user.email=t@t commit -qam own --no-verify
HOOKRUN "$T-wt"
expect 0 "своя правка сторожей поверх свежего main — проходит" "$?"
G -C "$T" checkout -q --detach "$V1"
HOOKRUN "$T"
expect 0 "папка владельца со старыми сторожами — только предупреждение" "$?"
cp scripts/ai/session-claim.sh "$T/scripts/ai/"
OUT="$( cd "$T" && env -u GIT_DIR -u GIT_WORK_TREE sh "$T/scripts/ai/session-claim.sh" AgentA t0 2>&1 )"; RC=$?
[ "$RC" = 1 ] && echo "$OUT" | grep -q "папка владельца" && [ ! -e "$T/.session-AgentA" ] \
    && echo "ok   session-claim: в папке владельца (основная копия с папками агентов) — отказ" \
    || { echo "FAIL session-claim не отказал в папке владельца: $RC $OUT"; FAIL=1; }
OUT="$( cd "$T-wt" && G checkout -q --detach "$V1" && env -u GIT_DIR -u GIT_WORK_TREE sh "$T/scripts/ai/session-claim.sh" AgentB t1 2>&1 )"
echo "$OUT" | grep -q "отстаёт от origin/main" && echo "$OUT" | grep -q "scripts/ai/check-board.py" \
    && echo "ok   session-claim: папка отстала — сказано при старте, со списком изменившихся сторожей" \
    || { echo "FAIL session-claim не сообщил об отставании папки"; FAIL=1; }
printf '# Доска\n' > "$T/b.md"
OUT="$(cd "$T-wt" && env -u GIT_DIR -u GIT_WORK_TREE python scripts/ai/check-board.py --integrity-only --board-file "$T/b.md" 2>&1)"
echo "$OUT" | grep -q "check-board.py устарел" \
    && echo "ok   check-board: устаревшая версия сама об этом говорит" \
    || { echo "FAIL check-board не заметил, что устарел"; FAIL=1; }
# Перемотка папок агентов автопушем (ff-agent-folders.sh): чистая отставшая — перематывается;
# грязная, с замком прогона или со своим коммитом — нет.
cp scripts/ai/ff-agent-folders.sh "$T/scripts/ai/"
FFR() { env -u GIT_DIR -u GIT_WORK_TREE sh "$T/scripts/ai/ff-agent-folders.sh" "$T-wt" >/dev/null 2>&1; G -C "$T-wt" rev-parse HEAD; }
V2="$(G -C "$T" rev-parse refs/remotes/origin/main)"
G -C "$T-wt" checkout -q --detach "$V1"; echo x > "$T-wt/dirty.txt"
[ "$(FFR)" = "$V1" ] && echo "ok   ff: незакоммиченные правки — папка не тронута" || { echo "FAIL ff тронул грязную папку"; FAIL=1; }
rm -f "$T-wt/dirty.txt"; touch "$T-wt/.run-lock"; printf '.run-lock\n.session-*\n' >> "$T/.git/info/exclude"   # в репозитории — .gitignore
[ "$(FFR)" = "$V1" ] && echo "ok   ff: идёт прогон (.run-lock) — папка не тронута" || { echo "FAIL ff перемотал папку с замком прогона"; FAIL=1; }
rm -f "$T-wt/.run-lock"
[ "$(FFR)" = "$V2" ] && echo "ok   ff: чистая отставшая папка — перемотана на origin/main" || { echo "FAIL ff не перемотал чистую папку"; FAIL=1; }
G -C "$T-wt" checkout -q --detach "$V1"; echo own > "$T-wt/own.txt"; G -C "$T-wt" add own.txt
G -C "$T-wt" -c user.name=t -c user.email=t@t commit -qm own --no-verify; OWN="$(G -C "$T-wt" rev-parse HEAD)"
[ "$(FFR)" = "$OWN" ] && echo "ok   ff: свой непушенный коммит — папка не тронута" || { echo "FAIL ff перемотал папку со своим коммитом"; FAIL=1; }
# Застрявшие папки: причина — с отставанием и файлами; дольше суток — «застряла», раз в сутки;
# session-claim показывает список; перемотанная — выпадает из списка.
FFS() { env -u GIT_DIR -u GIT_WORK_TREE FF_STATE="$T/.git/ff-stuck" FF_NOW="$1" sh "$T/scripts/ai/ff-agent-folders.sh" "$T-wt" 2>&1; }
B=$(( $(date +%s) - 200000 ))
G -C "$T-wt" checkout -q --detach "$V1"; echo x > "$T-wt/dirty.txt"
OUT="$(FFS "$B")"
echo "$OUT" | grep -q "отстаёт на 1): dirty.txt" && ! echo "$OUT" | grep -q "застряла" \
    && echo "ok   ff: отложенная папка — причина с отставанием и файлами, в первые сутки без «застряла»" \
    || { echo "FAIL ff: нет причины с отставанием или «застряла» раньше суток: $OUT"; FAIL=1; }
OUT="$(FFS $((B + 90000)))"; OUT2="$(FFS $((B + 90060)))"
echo "$OUT" | grep -q "застряла с" && ! echo "$OUT2" | grep -q "застряла" \
    && echo "ok   ff: дольше суток — «застряла», не чаще раза в сутки" \
    || { echo "FAIL ff: «застряла» не сказано или повторяется"; FAIL=1; }
OUT="$(cd "$T-wt" && env -u GIT_DIR -u GIT_WORK_TREE sh "$T/scripts/ai/session-claim.sh" AgentB t1 2>&1)"
echo "$OUT" | grep -q "не перематываются дольше суток" && echo "$OUT" | grep -q "dirty.txt" \
    && echo "ok   session-claim: папка, застрявшая дольше суток, показана при старте" \
    || { echo "FAIL session-claim не показал застрявшую папку"; FAIL=1; }
rm -f "$T-wt/dirty.txt"; FFS $((B + 90120)) >/dev/null
[ ! -s "$T/.git/ff-stuck" ] && echo "ok   ff: перемотанная папка выпала из списка застрявших" \
    || { echo "FAIL ff: перемотанная папка осталась в списке застрявших"; FAIL=1; }

# Автопush end-to-end во временном remote: коммит папки агента уходит в origin/main,
# чистая отставшая detached-папка перематывается, каноническая папка на локальной ветке
# main перематывается ff-only, runner сам обновляет runtime из origin/main.
T5="$(mktemp -d)"
mkdir -p "$T5/state" "$T5/runtime" "$T5/bin"
G init -q --bare "$T5/origin.git"
G init -q "$T5/main"
mkdir -p "$T5/main/scripts/ai"
cp scripts/ai/autopush.sh scripts/ai/ff-agent-folders.sh scripts/ai/heal-analyst-folder.sh \
    scripts/ai/agent-folders.sh scripts/ai/run-hidden.vbs scripts/ai/autopush-runner.sh "$T5/main/scripts/ai/"
cp scripts/ai/autopush.sh scripts/ai/ff-agent-folders.sh scripts/ai/heal-analyst-folder.sh "$T5/bin/"
echo v1 > "$T5/main/f.txt"
G -C "$T5/main" checkout -qb main
G -C "$T5/main" add -A
G -C "$T5/main" -c user.name=t -c user.email=t@t commit -qm v1 --no-verify
G -C "$T5/main" remote add origin "$T5/origin.git"
G -C "$T5/main" push -q origin main
G -C "$T5/origin.git" symbolic-ref HEAD refs/heads/main
V51="$(G -C "$T5/main" rev-parse HEAD)"
G -C "$T5/main" worktree add -q --detach "$T5/kg-deepseek-test" origin/main 2>/dev/null
echo v2 > "$T5/kg-deepseek-test/f.txt"
G -C "$T5/kg-deepseek-test" -c user.name=t -c user.email=t@t commit -qam agent --no-verify
V52="$(G -C "$T5/kg-deepseek-test" rev-parse HEAD)"
G -C "$T5/main" worktree add -q --detach "$T5/kg-devin-stale" "$V51" 2>/dev/null
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AUTOPUSH_STATE_DIR="$T5/state" KG_AGENT_DIRS="$T5/kg-deepseek-test $T5/kg-devin-stale" \
    sh "$T5/bin/autopush.sh" >/dev/null 2>&1
ORG5="$(G -C "$T5/main" rev-parse origin/main)"
STALE5="$(G -C "$T5/kg-devin-stale" rev-parse HEAD)"
[ "$ORG5" = "$V52" ] && [ "$STALE5" = "$V52" ] \
    && echo "ok   autopush: коммит агента запушен, отставшая detached-папка перемотана" \
    || { echo "FAIL autopush end-to-end: origin=$ORG5 stale=$STALE5 want=$V52"; FAIL=1; }
G clone -q "$T5/origin.git" "$T5/kg-devin-branch" 2>/dev/null
G -C "$T5/kg-devin-branch" checkout -q -B main "$V51"
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main sh scripts/ai/ff-agent-folders.sh "$T5/kg-devin-branch" >/dev/null 2>&1
[ "$(G -C "$T5/kg-devin-branch" rev-parse HEAD)" = "$V52" ] \
    && echo "ok   ff: чистая папка на ветке main перемотана ff-only" \
    || { echo "FAIL ff не перемотал чистую папку на ветке main"; FAIL=1; }
printf '# stale\n' > "$T5/runtime/autopush.sh"
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AUTOPUSH_STATE_DIR="$T5/state" KG_AUTOPUSH_RUNTIME="$T5/runtime" KG_AGENT_DIRS="$T5/no-such-dir" \
    sh scripts/ai/autopush-runner.sh autopush >/dev/null 2>&1
cmp -s "$T5/runtime/autopush.sh" scripts/ai/autopush.sh && [ ! -e "$T5/state/autopush-runner-autopush.lock" ]  && [ -f "$T5/runtime/.runner-exec-autopush.sh" ] \
    && echo "ok   autopush-runner: runtime обновлён из origin, замок снят" \
    || { echo "FAIL autopush-runner не обновил runtime или оставил замок"; FAIL=1; }
# Короткий предохранитель mv: зависшая замена runtime-файла не держит runner.
mkdir -p "$T5/mvbin"
printf '#!/bin/sh\ncase "$3" in *autopush.sh) sleep 10;; *) /usr/bin/mv "$@";; esac\n' > "$T5/mvbin/mv"
chmod +x "$T5/mvbin/mv"
printf '# stale-after-update\n' > "$T5/runtime/autopush.sh"
START5=$(date +%s)
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AUTOPUSH_STATE_DIR="$T5/state" KG_AUTOPUSH_RUNTIME="$T5/runtime" KG_AGENT_DIRS="$T5/no-such-dir" \
    KG_AUTOPUSH_MV_TIMEOUT=1 PATH="$T5/mvbin:$PATH" sh scripts/ai/autopush-runner.sh autopush >/dev/null 2>&1
RCMV5=$?; ELMV5=$(( $(date +%s) - START5 ))
grep -q "не смог заменить autopush.sh" "$T5/state/autopush.log" && [ "$ELMV5" -lt 8 ] \
    && echo "ok   autopush-runner: зависший mv остановлен timeout, причина записана" \
    || { echo "FAIL autopush-runner mv timeout rc=$RCMV5 elapsed=$ELMV5"; FAIL=1; }

# Предохранитель runner: зависший целевой скрипт завершается timeout, прогон не живёт часами.
printf '#!/bin/sh\nsleep 10\n' > "$T5/main/scripts/ai/autopush.sh"
G -C "$T5/main" add scripts/ai/autopush.sh
G -C "$T5/main" -c user.name=t -c user.email=t@t commit -qm hanging-autopush --no-verify
G -C "$T5/main" push -q origin main
START5=$(date +%s)
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AUTOPUSH_STATE_DIR="$T5/state" KG_AUTOPUSH_RUNTIME="$T5/runtime" KG_AGENT_DIRS="$T5/no-such-dir" \
    KG_AUTOPUSH_TIMEOUT=1 sh scripts/ai/autopush-runner.sh autopush >/dev/null 2>&1
RC5=$?; EL5=$(( $(date +%s) - START5 ))
[ "$RC5" = 124 ] && [ "$EL5" -lt 8 ] \
    && echo "ok   autopush-runner: зависший прогон остановлен timeout (rc 124)" \
    || { echo "FAIL autopush-runner timeout rc=$RC5 elapsed=$EL5"; FAIL=1; }
WROOT5=$(cd "$T5" && pwd -W 2>/dev/null || echo "$T5")
mkdir -p "$T5/root" "$T5/requests"
touch "$T5/requests/deepseek-demo.create"
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AGENT_FOLDERS_DIR="$T5/requests" KG_AGENT_WORKTREE_ROOT="$WROOT5/root" \
    sh scripts/ai/agent-folders.sh >/dev/null 2>&1
CREATED5=0; [ -d "$T5/root/kg-deepseek-demo" ] && CREATED5=1
touch "$T5/requests/deepseek-demo.remove"
env -u GIT_DIR -u GIT_WORK_TREE KG_BASE_BRANCH=main KG_AUTOPUSH_REPO="$T5/main" \
    KG_AGENT_FOLDERS_DIR="$T5/requests" KG_AGENT_WORKTREE_ROOT="$WROOT5/root" \
    sh scripts/ai/agent-folders.sh >/dev/null 2>&1
[ "$CREATED5" = 1 ] && [ ! -d "$T5/root/kg-deepseek-demo" ] \
    && echo "ok   agent-folders: deepseek-worktree создан и чисто убран по заявке" \
    || { echo "FAIL agent-folders create/remove"; FAIL=1; }
rm -rf "$T5"

# Новый хук + старый check-board без --board-archive-file: коммит доски
# в папке владельца не отказывает. Временный репозиторий — основной worktree, не папка агента.
T3="$(mktemp -d)"
G -C "$T3" init -q && mkdir -p "$T3/.githooks" "$T3/scripts/ai" "$T3/docs" \
    && cp "$HOOK" "$T3/.githooks/pre-commit" \
    && python -c "import sys; t=open(sys.argv[1],encoding='utf-8').read(); t=t.replace('    p.add_argument(\"--board-archive-file\")\n','').replace('args.board_archive_file','None'); open(sys.argv[2],'w',encoding='utf-8').write(t)" scripts/ai/check-board.py "$T3/scripts/ai/check-board.py" \
    && cp scripts/ai/tests/fixtures/board/base.md "$T3/docs/AI_HANDOFF.md" \
    && G -C "$T3" add -A && G -C "$T3" -c user.name=t -c user.email=t@t commit -qm v1 --no-verify
sed -i 's/20\.10/21.10/' "$T3/docs/AI_HANDOFF.md"; G -C "$T3" add docs/AI_HANDOFF.md
( cd "$T3" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE GIT_AUTHOR_NAME="AgentA" GIT_AUTHOR_EMAIL=agenta@project.local \
    GIT_COMMITTER_NAME="AgentA" GIT_COMMITTER_EMAIL=agenta@project.local sh .githooks/pre-commit >/dev/null 2>&1 )
expect 0 "pre-commit: новый хук со старым check-board (без архива доски) — коммит доски не отказан" "$?"
rm -rf "$T3"
# Брошенный cherry-pick в папке владельца (heal-analyst-folder.sh): моложе 30 мин —
# не трогаем; старше — снят, правки сохранены в .git/aborted-*.patch.
T4="$(mktemp -d)"
G -C "$T4" init -q && printf 'a\n' > "$T4/f.txt" && G -C "$T4" add f.txt \
    && G -C "$T4" -c user.name=t -c user.email=t@t commit -qm base --no-verify
B4=$(G -C "$T4" rev-parse --abbrev-ref HEAD)
G -C "$T4" checkout -qb side && printf 'b\n' > "$T4/f.txt" && G -C "$T4" -c user.name=t -c user.email=t@t commit -qam side --no-verify
SIDE=$(G -C "$T4" rev-parse HEAD); G -C "$T4" checkout -q "$B4"
printf 'c\n' > "$T4/f.txt" && G -C "$T4" -c user.name=t -c user.email=t@t commit -qam main --no-verify
G -C "$T4" -c user.name=t -c user.email=t@t cherry-pick "$SIDE" >/dev/null 2>&1; G -C "$T4" add f.txt
HEALR() { env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE HEAL_NOW="$1" sh scripts/ai/heal-analyst-folder.sh "$T4"; }
OUT="$(HEALR "$(date +%s)")"
[ -e "$T4/.git/CHERRY_PICK_HEAD" ] && echo "$OUT" | grep -q "ждём" \
    && echo "ok   heal: свежий cherry-pick в папке владельца не тронут" \
    || { echo "FAIL heal тронул свежую операцию: $OUT"; FAIL=1; }
OUT="$(HEALR $(( $(date +%s) + 3600 )))"
[ ! -e "$T4/.git/CHERRY_PICK_HEAD" ] && echo "$OUT" | grep -q "снят брошенный cherry-pick" \
    && ls "$T4"/.git/aborted-cherry-pick-*.patch >/dev/null 2>&1 && [ -z "$(G -C "$T4" status --porcelain)" ] \
    && echo "ok   heal: брошенный cherry-pick снят, копия правок сохранена" \
    || { echo "FAIL heal: брошенный cherry-pick не снят: $OUT"; FAIL=1; }
rm -rf "$T4"
rm -rf "$T" "$T-wt"

echo "== pre-commit: идентичность (временный репозиторий) =="

# AGENT-IDENTITY: агентская идентичность на ветке main — отказ (это папка владельца);
# идентичность владельца — только в основном worktree; generic — отказ везде.
T9="$(mktemp -d)"
G -C "$T9" init -q && mkdir -p "$T9/.githooks" "$T9/scripts/ai" "$T9/docs/tasks" \
    && cp "$HOOK" "$T9/.githooks/pre-commit" && cp scripts/ai/check-board.py scripts/ai/check-skills.py "$T9/scripts/ai/" \
    && cp scripts/ai/tests/fixtures/board/base.md "$T9/docs/AI_HANDOFF.md" \
    && printf '# Журнал\n' > "$T9/docs/AI_LOG.md" \
    && G -C "$T9" add -A && G -C "$T9" -c user.name=t -c user.email=t@t commit -qm v1 --no-verify \
    && G -C "$T9" branch -m main 2>/dev/null
IDR() { ( cd "$1" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
    GIT_AUTHOR_NAME="$2" GIT_AUTHOR_EMAIL="$3" GIT_COMMITTER_NAME="$2" GIT_COMMITTER_EMAIL="$3" \
    sh .githooks/pre-commit >/dev/null 2>&1 ); }
IDR "$T9" Devin devin@project.local
expect 1 "агентская идентичность на ветке main — отказ" "$?"
G -C "$T9" checkout -q --detach HEAD
IDR "$T9" Devin devin@project.local
expect 0 "агентская идентичность на detached HEAD — проходит" "$?"
IDR "$T9" Developer developer@example.com
expect 1 "generic Developer@example.com — отказ" "$?"
IDR "$T9" "Ivan Petrov" ivan@example.com
expect 1 "любой *@example.com — отказ" "$?"
IDR "$T9" Владелец noreply@project.local
expect 0 "«Владелец» в основной папке — проходит" "$?"
G -C "$T9" worktree add -q --detach "$T9-wt" HEAD 2>/dev/null
( cd "$T9-wt" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
    GIT_AUTHOR_NAME="Владелец" GIT_AUTHOR_EMAIL=noreply@project.local \
    GIT_COMMITTER_NAME="Владелец" GIT_COMMITTER_EMAIL=noreply@project.local \
    sh "$T9-wt/.githooks/pre-commit" >/dev/null 2>&1 )
expect 1 "«Владелец» в папке агента (linked worktree) — отказ" "$?"
rm -rf "$T9" "$T9-wt"

echo "== pre-push: смоук =="

T8="$(mktemp -d)"
G -C "$T8" init -q && mkdir -p "$T8/.githooks" && cp "$ROOT/.githooks/pre-push" "$T8/.githooks/" \
    && printf 'x\n' > "$T8/f" && G -C "$T8" add f && G -C "$T8" -c user.name=t -c user.email=t@t commit -qm v1 --no-verify
HEAD_SHA="$(G -C "$T8" rev-parse HEAD)"
( cd "$T8" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE sh -c \
    "printf 'refs/heads/main $HEAD_SHA refs/heads/main $HEAD_SHA\n' | sh .githooks/pre-push origin >/dev/null 2>&1" )
expect 0 "pre-push с пустым диапазоном выходит чисто" "$?"
rm -rf "$T8"

echo "== verify-by-spec: тесты скриптов скилла =="

# Правка check-run.py или reread.py не проходит без их тестов.
VBS="$ROOT/scripts/verify"
python "$VBS/test_check_run.py" >/dev/null 2>&1
expect 0 "verify-by-spec: test_check_run.py" "$?"
python "$VBS/test_reread.py" >/dev/null 2>&1
expect 0 "verify-by-spec: test_reread.py (локальный сервер журнала)" "$?"

# Секция board-status.py проекта-источника не перенесена: в KG сводка доски —
# scripts/testing/board-status.mjs (KG-BOARD-1), свой набор тестов board-status.test.mjs.

echo "== session-claim: базовые заявки =="

# session-claim: одна сессия = одна папка; тот же session-id проходит
CLAIM_DIR="$(mktemp -d)"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 >/dev/null 2>&1 )
expect 0 "session-claim: первая заявка ставится (exit 0)" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 >/dev/null 2>&1 )
expect 0 "session-claim: та же сессия обновляет заявку (exit 0)" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s2 >/dev/null 2>&1 )
expect 1 "session-claim: другая сессия отклоняется — папка занята (exit 1)" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 release >/dev/null 2>&1 \
    && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s2 >/dev/null 2>&1 )
expect 0 "session-claim: после release своим session-id заявка снова ставится (exit 0)" "$?"
grep -q 'session' "$ROOT/.gitignore" 2>/dev/null
expect 0 ".session-* в .gitignore — маркер не коммитится" "$?"
rm -rf "$CLAIM_DIR"

echo "== WORKTREES-3: session-claim check и ownership-safe release =="

# check — неизменяющее чтение: коды по занятости, ничего не пишет
CLAIM_DIR="$(mktemp -d)"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 >/dev/null 2>&1 )
BEFORE="$(cd "$CLAIM_DIR" && ls -a | sort | tr '\n' ' ') $(cat "$CLAIM_DIR/.session-AgentA" 2>/dev/null)"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 check >/dev/null 2>&1 )
expect 0 "session-claim check: свой маркер — exit 0 (каталог своей сессии)" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s2 check >/dev/null 2>&1 )
expect 1 "session-claim check: живой чужой маркер — exit 1" "$?"
AFTER="$(cd "$CLAIM_DIR" && ls -a | sort | tr '\n' ' ') $(cat "$CLAIM_DIR/.session-AgentA" 2>/dev/null)"
[ "$BEFORE" = "$AFTER" ]
expect 0 "session-claim check: ничего не пишет — маркер и набор файлов не изменились" "$?"
EMPTY_DIR="$(mktemp -d)"
( cd "$EMPTY_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s9 check >/dev/null 2>&1 )
expect 0 "session-claim check: свободный каталог без маркера — exit 0" "$?"
[ ! -e "$EMPTY_DIR/.session-AgentA" ]
expect 0 "session-claim check: в свободном каталоге маркер не появился" "$?"
rm -rf "$EMPTY_DIR"

# release — только своим session-id
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s2 release >/dev/null 2>&1 )
expect 1 "session-claim release: чужой session-id — отказ (exit 1)" "$?"
[ -f "$CLAIM_DIR/.session-AgentA" ]
expect 0 "session-claim release: чужой release не снял маркер" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 release >/dev/null 2>&1 )
expect 0 "session-claim release: свой session-id снимает заявку (exit 0)" "$?"
[ ! -f "$CLAIM_DIR/.session-AgentA" ]
expect 0 "session-claim release: маркер удалён после своего release" "$?"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA s1 release >/dev/null 2>&1 )
expect 0 "session-claim release: без маркера — exit 0, снимать нечего" "$?"
rm -rf "$CLAIM_DIR"

echo "== WORKTREES-3: board-parse — грамматика маркера держателя =="

OUT="$(node "$ROOT/scripts/ai/tests/board-parse-holder.test.mjs" 2>&1)"
echo "$OUT" | grep -q '^board-parse-holder: проверено 20 случаев, упало 0$' \
    && echo "ok   board-parse holder: маркер <agent> (<leaf>) — валидные и невалидные формы" \
    || { echo "FAIL board-parse holder: $OUT"; FAIL=1; }

# право удаления — session-claim предупреждает, когда пробный файл не удаляется
CLAIM_DIR="$(mktemp -d)"
OUT="$(cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA p1 2>&1)"
echo "$OUT" | grep -q "нет права удалять" \
    && { echo "FAIL session-claim: ложное предупреждение о праве удаления"; FAIL=1; } \
    || echo "ok   session-claim: удаление работает — предупреждения нет"
OUT="$(cd "$CLAIM_DIR" && CLAIM_PROBE_RM=false env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA p1 2>&1)"
echo "$OUT" | grep -q "нет права удалять" \
    && echo "ok   session-claim: удаление не работает — предупреждение на старте" \
    || { echo "FAIL session-claim: нет предупреждения о праве удаления: $OUT"; FAIL=1; }
rm -rf "$CLAIM_DIR"
CLAIM_DIR="$(mktemp -d)"
( cd "$CLAIM_DIR" && env -u GIT_DIR -u GIT_WORK_TREE git init -q . \
    && printf 'keep\n' > .claim-probe && printf 'keep\n' > .git/.claim-probe \
    && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/session-claim.sh" AgentA p2 >/dev/null 2>&1 \
    && [ "$(cat .claim-probe)" = "keep" ] && [ "$(cat .git/.claim-probe)" = "keep" ] \
    && [ -z "$(ls -a . .git | grep '^\.claim-probe\.')" ] )
expect 0 "session-claim: существующий .claim-probe в папке и в .git не затёрт, проба за собой убрана" "$?"
rm -rf "$CLAIM_DIR"
# проба права удаления — граничные случаи: оставшийся .claim-probe.<N>, GIT_DIR linked worktree,
# неопределённая служебная папка, сообщение на каждую папку, чистота после прогона
OUT="$(sh scripts/ai/tests/claim-probe-check.sh 2>&1)"
echo "$OUT" | grep '^ok   \|^FAIL '
echo "$OUT" | grep -q '^claim-probe: проверено 5 случаев, упало 0$' \
    || { echo "FAIL claim-probe-check: не все случаи прошли"; FAIL=1; }

# Секция rotate-log не перенесена: ротация журнала в KG — удаление в git-историю
# (модель владельца), инструмент не принят.

echo "== merge=union =="

# журнал сливается без конфликта (merge=union), доска — нет
UN="$(mktemp -d)"
( cd "$UN" && env -u GIT_DIR -u GIT_WORK_TREE sh -c '
    git init -q && git config user.name t && git config user.email t@t.t
    mkdir -p docs && cp "'"$ROOT"'/.gitattributes" .
    printf "# Журнал\n\n## 2026-11-05\n- база\n" > docs/AI_LOG.md
    printf "| Что |\n|---|\n| строка |\n" > docs/AI_HANDOFF.md
    git add -A && git commit -qm base && BASE=$(git rev-parse --abbrev-ref HEAD) && git branch other
    sed -i "s/^## 2026-11-05$/## 2026-11-05\n- запись A/" docs/AI_LOG.md
    sed -i "s/^| строка |$/| строка A |/" docs/AI_HANDOFF.md
    git commit -qam A && git checkout -q other
    sed -i "s/^## 2026-11-05$/## 2026-11-05\n- запись B/" docs/AI_LOG.md
    git commit -qam B && git rebase -q "$BASE" >/dev/null 2>&1
    grep -q "запись A" docs/AI_LOG.md && grep -q "запись B" docs/AI_LOG.md && ! grep -q "<<<<<<<" docs/AI_LOG.md
' ) >/dev/null 2>&1
expect 0 "merge=union: две записи журнала в один день сливаются при rebase без конфликта" "$?"
grep -q "AI_HANDOFF.md *merge=union\|skill-candidates.md *merge=union\|chats.md *merge=union" "$ROOT/.gitattributes"
expect 1 "merge=union: доска, кандидаты и реестр чатов не сливаются union" "$?"
rm -rf "$UN"

echo "== check-board: целостность доски и журнала (фикстуры) =="

BF="$FIX/board"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/glued.md" >/dev/null 2>&1
expect 1 "check-board: склеенные строки (потерян перенос) отклоняются" "$?"
python scripts/ai/check-board.py "$ROOT" --integrity-only --board-file "$BF/glued.md" >/dev/null 2>&1
expect 1 "check-board: позиционный путь репозитория принимается (форма вызова)" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/leading-pipe.md" >/dev/null 2>&1
expect 1 "check-board: лишний «|» в начале строки отклоняется" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/lost.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 1 "check-board: пропавшая строка в папке агента отклоняется" "$?"
OUT="$(python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/lost.md" --base-file "$BF/base.md" 2>&1)"
expect 0 "check-board: пропавшая строка в папке владельца — не блокирует" "$?"
echo "$OUT" | grep -q "строка пропала" \
    && echo "ok   ...но предупреждение выведено" \
    || { echo "FAIL пропавшая строка без предупреждения в папке владельца"; FAIL=1; }
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/moved.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 0 "check-board: перенос в «Архив», переименование «было:» и правка кандидата проходят" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/lost.md" --base-file "$BF/base.md" --board-archive-file "$BF/archive-ok.md" --strict-lost >/dev/null 2>&1
expect 0 "check-board: закрытая строка ушла в архив-файл доски — проходит" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/lost.md" --base-file "$BF/base.md" --board-archive-file "$BF/archive-open.md" --strict-lost >/dev/null 2>&1
expect 1 "check-board: в архив-файл ушла незакрытая строка — отклоняется" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/ref-reuse.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 1 "check-board: строка удалена под общей ссылкой на постановку — отклоняется" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/bad-status.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 1 "check-board: статус вне словаря в изменённой строке — отклоняется" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/other-change.md" --base-file "$BF/base-bad-status.md" --strict-lost >/dev/null 2>&1
expect 0 "check-board: чужая старая ошибка статуса не блокирует правку другой строки" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/bold-status.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 0 "check-board: статус в полужирном (формат доски KG) в изменённой строке — проходит" "$?"
python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/bad-bold-status.md" --base-file "$BF/base.md" --strict-lost >/dev/null 2>&1
expect 1 "check-board: полужирный не отбеливает статус вне словаря — отклоняется" "$?"

# «принято»/«отменено» в рабочих секциях доски — предупреждение (строке место в архиве);
# секция «Архив» — её законное место, не флагается.
OUT="$(python scripts/ai/check-board.py --board-file "$BF/closed-status.md" 2>&1)"
echo "$OUT" | grep -q "статусом «принято» на доске" \
    && echo "ok   check-board: закрытая строка в рабочей секции — предупреждение" \
    || { echo "FAIL check-board: закрытая строка на доске не замечена — $OUT"; FAIL=1; }
OUT="$(python scripts/ai/check-board.py --board-file "$BF/base.md" 2>&1)"
echo "$OUT" | grep -q "статусом «принято» на доске" \
    && { echo "FAIL check-board: «принято» в секции «Архив» — лишнее предупреждение: $OUT"; FAIL=1; } \
    || echo "ok   check-board: «принято» в секции «Архив» — без предупреждения"
# «на ревью» в секции «Бэклог» — ровно одно предупреждение
OUT="$(python scripts/ai/check-board.py --board-file "$BF/backlog-review.md" 2>&1)"
[ "$(echo "$OUT" | grep -c 'Бэклог: строка со статусом «на ревью»')" = 1 ] \
    && echo "$OUT" | grep -q 'Бэклог: строка со статусом «на ревью».*Задача Б' \
    && echo "ok   check-board: «на ревью» в «Бэклоге» — ровно одно предупреждение" \
    || { echo "FAIL check-board: «на ревью» в «Бэклоге» — $OUT"; FAIL=1; }
# корневые папки агентов (без суффикса «-<трек>») в сверке worktree не участвуют; трековые — проверяются
T7="$(mktemp -d)"; mkdir -p "$T7/repo"
G -C "$T7/repo" init -q
G -C "$T7/repo" config user.name t; G -C "$T7/repo" config user.email t@t
printf '# Доска\n\n## На Devin\n\n| Что | Трек | Статус | Обновлено |\n|-----|------|--------|-----------|\n| Задача А | alpha | в работе — Devin | 27.10 |\n' > "$T7/repo/board.md"
G -C "$T7/repo" add board.md && G -C "$T7/repo" commit -qm base
for d in kg-deepseek kg-devin kg-deepseek-beta kg-devin-gamma project-legacy-alpha; do
    G -C "$T7/repo" worktree add -q --detach "$T7/$d" HEAD
done
OUT="$(python scripts/ai/check-board.py --repo "$T7/repo" --board-file "$T7/repo/board.md" 2>&1)"
# WORKTREES-3: строка доски без маркера «(<leaf>)» worktree не покрывает — обе
# трековые папки предупреждают как кандидаты на уборку; корневые и чужие — нет.
[ "$(echo "$OUT" | grep -c 'кандидат на уборку')" = 2 ] \
    && echo "$OUT" | grep -q 'worktree kg-deepseek-beta: нет активной строки с маркером' \
    && echo "$OUT" | grep -q 'worktree kg-devin-gamma: нет активной строки с маркером' \
    && ! echo "$OUT" | grep -q 'worktree kg-deepseek:' \
    && ! echo "$OUT" | grep -q 'project-legacy-alpha' \
    && ! echo "$OUT" | grep -q 'worktree kg-devin:' \
    && echo "ok   check-board: worktree — корневые папки агентов пропускаются, трековые проверяются по маркеру" \
    || { echo "FAIL check-board: сверка worktree неверна — $OUT"; FAIL=1; }
rm -rf "$T7"
# Журнал пишется сверху: запись в конец файла или правка старой — отказ в папке агента.
LOGF() { python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/base.md" \
    --log-file "$BF/$1" --log-base-file "$BF/log-base.md" $2 >/dev/null 2>&1; }
LOGF log-top.md --strict-lost
expect 0 "check-board: журнал — запись в секцию сегодня или вчера проходит" "$?"
LOGF log-tail.md --strict-lost
expect 1 "check-board: журнал — запись в конец файла отклоняется в папке агента" "$?"
LOGF log-tail.md ""
expect 0 "check-board: журнал — запись в конец файла у владельца — только предупреждение" "$?"
LOGF log-edit.md --strict-lost
expect 1 "check-board: журнал — правка старой записи отклоняется" "$?"
LOGF log-moved.md --strict-lost
expect 0 "check-board: журнал — перенос записи без правки проходит" "$?"
LOGF log-empty.md --strict-lost
expect 1 "check-board: журнал — пустой журнал отклоняется" "$?"
LOGF log-archived.md --strict-lost
expect 1 "check-board: журнал — секция убрана без архива — отклоняется" "$?"
LOGF log-archived.md "--strict-lost --log-archive-file $BF/log-archive.md"
expect 0 "check-board: журнал — секция перенесена в архив — проходит" "$?"
# сторож длины: статус > 250 символов, запись журнала > 4 строк или 480 символов —
# предупреждение, не отказ; только новые и изменённые строки.
OUT="$(python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/long-status.md" --base-file "$BF/base.md" --strict-lost 2>&1)"; RC=$?
[ "$RC" = 0 ] && echo "$OUT" | grep -q "Первая задача" && echo "$OUT" | grep -q "символов > 250" \
    && echo "ok   check-board: длинный статус изменённой строки — предупреждение, не отказ" \
    || { echo "FAIL check-board: длинный статус — $OUT"; FAIL=1; }
OUT="$(python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/long-status.md" --base-file "$BF/long-status.md" --strict-lost 2>&1)"
echo "$OUT" | grep -q "символов > 250" \
    && { echo "FAIL check-board: длинный статус неизменённой строки — лишнее предупреждение"; FAIL=1; } \
    || echo "ok   check-board: старый длинный статус не мешает чужому коммиту"
LOGW() { python scripts/ai/check-board.py --repo "$ROOT" --integrity-only --board-file "$BF/base.md" \
    --log-file "$BF/$1" --log-base-file "$BF/log-base.md" --strict-lost 2>&1; }
OUT="$(LOGW log-long.md)"; RC=$?
[ "$RC" = 0 ] && echo "$OUT" | grep -q "запись 5 стр\." \
    && echo "ok   check-board: журнал — новая запись длиннее 4 строк — предупреждение" \
    || { echo "FAIL check-board: длинная запись журнала — $OUT"; FAIL=1; }
OUT="$(LOGW log-long-line.md)"
echo "$OUT" | grep -q "запись 1 стр\., [0-9]* символов" \
    && echo "ok   check-board: журнал — однострочный пересказ длиннее 480 символов — предупреждение" \
    || { echo "FAIL check-board: однострочный пересказ не замечен — $OUT"; FAIL=1; }
OUT="$(LOGW log-top.md)"
echo "$OUT" | grep -q "запись [0-9]* стр\." \
    && { echo "FAIL check-board: короткие записи и старая двухстрочная — лишнее предупреждение: $OUT"; FAIL=1; } \
    || echo "ok   check-board: журнал — короткие и старые записи без предупреждения"

echo "== check-board: реестр чатов =="

# открытые строки реестра: старая открытая (5 дн.), две открытые одного трека и агента;
# свежая и закрытые — без предупреждений. Код возврата не меняется.
CH="$FIX/board/chats.md"
OUT="$(python scripts/ai/check-board.py --integrity-only --board-file "$FIX/board/status.md" --chats-file "$CH" --today 06.11.2026 2>&1)"; RC=$?
expect 0 "check-board: реестр чатов — предупреждения не меняют код возврата" "$RC"
echo "$OUT" | grep -q "открытая строка 5 дн\..*«2026-11-01 · beta · старый открытый»" \
    && echo "ok   check-board: реестр чатов — открытая строка старше 2 дней — предупреждение с названием" \
    || { echo "FAIL check-board: старая открытая строка не замечена — $OUT"; FAIL=1; }
echo "$OUT" | grep "открытых строк трека инфраструктура у DeepSeek: 2" | grep "повод посмотреть, не ошибка" \
    | grep "«2026-11-06 · инфраструктура · первый»" | grep -q "«2026-11-05 · инфраструктура · второй»" \
    && echo "ok   check-board: реестр чатов — две открытые строки трека и агента — оба названия, «не ошибка»" \
    || { echo "FAIL check-board: две открытые строки трека не замечены — $OUT"; FAIL=1; }
echo "$OUT" | grep -q "ровно два дня\|закрытый\|трека gamma\|трека beta\|5 дн\..*инфраструктура" \
    && { echo "FAIL check-board: реестр чатов — лишнее предупреждение (свежая, закрытая или одиночная строка): $OUT"; FAIL=1; } \
    || echo "ok   check-board: реестр чатов — свежая открытая (2 дня) и закрытые без предупреждения"
[ "$(echo "$OUT" | grep -c "chats.md:")" = 2 ] \
    && echo "ok   check-board: реестр чатов — ровно два предупреждения" \
    || { echo "FAIL check-board: реестр чатов — число предупреждений не 2: $OUT"; FAIL=1; }

echo "== check-skills: карта скиллов =="

SKB="$(materialize_skill_fixture "$FIX/skills-bad")"
python scripts/ai/check-skills.py --root "$SKB" >/dev/null 2>&1
expect 1 "check-skills: битая фикстура даёт код 1" "$?"
OUT="$(python scripts/ai/check-skills.py --root "$SKB" 2>&1)"
echo "$OUT" | grep -q "bad/SKILL.md.*name" && echo "$OUT" | grep -q "ghost без оригинала" \
    && echo "ok   check-skills: неверный name, пропуски README/AGENTS, призрак — адресные ошибки" \
    || { echo "FAIL check-skills: нет адресных ошибок: $OUT"; FAIL=1; }
echo "$OUT" | grep -q "ghost/SKILL.md.*цель указателя.*не существует" \
    && echo "ok   check-skills: цель указателя проверяется на существование" \
    || { echo "FAIL check-skills: указатель на несуществующий оригинал прошёл"; FAIL=1; }
echo "$OUT" | grep -q ".agents/skills/bad/SKILL.md.*нет ссылки на оригинал .devin/skills/bad/SKILL.md" \
    && echo "ok   check-skills: указатель .agents/* — на свой оригинал" \
    || { echo "FAIL check-skills: указатель .agents/* не сверяется со своим оригиналом"; FAIL=1; }
echo "$OUT" | grep -q ".agents/skills/bad/SKILL.md.*разделы" \
    && echo "ok   check-skills: «## …» в указателе — ошибка" \
    || { echo "FAIL check-skills: «## …» в указателе пропущен"; FAIL=1; }
echo "$OUT" | grep -q "битый путь \`scripts/nope.py\`" \
    && echo "ok   check-skills: бэктик-путь scripts/ проверяется от корня" \
    || { echo "FAIL check-skills: бэктик-путь scripts/ пропущен"; FAIL=1; }
echo "$OUT" | grep -q "неоднозначная ссылка docs/AI_HANDOFF.md" \
    && echo "ok   check-skills: «битая от файла, живая от корня» — неоднозначная" \
    || { echo "FAIL check-skills: базу ссылки угадывает (от файла или от корня)"; FAIL=1; }
rm -rf "$SKB"

SKF="$(materialize_skill_fixture "$FIX/skills-fm")"
OUT="$(python scripts/ai/check-skills.py --root "$SKF" 2>&1)"; python scripts/ai/check-skills.py --root "$SKF" >/dev/null 2>&1
expect 1 "check-skills: рассинхрон фронтматтера указателя — код 1" "$?"
echo "$OUT" | grep -q "description не совпадает с оригиналом .devin/skills/good/SKILL.md" \
    && echo "ok   check-skills: description указателя != оригиналу — ошибка" \
    || { echo "FAIL check-skills: рассинхрон description пропущен: $OUT"; FAIL=1; }
echo "$OUT" | grep -q "блок triggers не совпадает с оригиналом" \
    && echo "ok   check-skills: потерянный блок triggers — ошибка" \
    || { echo "FAIL check-skills: потерянный triggers пропущен: $OUT"; FAIL=1; }
echo "$OUT" | grep -q "нет указателя" \
    && { echo "FAIL check-skills: лишняя ошибка «нет указателя» (все указатели .agents на месте): $OUT"; FAIL=1; } \
    || echo "ok   check-skills: все указатели .agents на месте"
echo "$OUT" | grep -q "name «" \
    && { echo "FAIL check-skills: лишняя ошибка name (совпадает с оригиналом): $OUT"; FAIL=1; } \
    || echo "ok   check-skills: name указателя совпадает — ошибки нет"
rm -rf "$SKF"

echo "== pre-commit: untracked-постановки =="

# untracked-постановка — отказ; добавленная этим же коммитом — проходит.
T6="$(mktemp -d)"
G -C "$T6" init -q && mkdir -p "$T6/docs/tasks"
echo "# probe" > "$T6/docs/tasks/probe-01.md"
( cd "$T6" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE GIT_AUTHOR_NAME="AgentA" GIT_AUTHOR_EMAIL=agenta@project.local \
  GIT_COMMITTER_NAME="AgentA" GIT_COMMITTER_EMAIL=agenta@project.local \
  sh "$HOOK" >/dev/null 2>&1 )
expect 1 "pre-commit: untracked-постановка — отказ" "$?"
( cd "$T6" && git add docs/tasks/probe-01.md \
  && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE GIT_AUTHOR_NAME="AgentA" GIT_AUTHOR_EMAIL=agenta@project.local \
  GIT_COMMITTER_NAME="AgentA" GIT_COMMITTER_EMAIL=agenta@project.local \
  sh "$HOOK" >/dev/null 2>&1 )
expect 0 "pre-commit: постановка застейджена этим коммитом — проходит" "$?"
rm -rf "$T6"

echo "== SKILLS-TEXT-1: текстовые инварианты =="

# Ревью №35: падеж и жёсткий путь чужого проекта в session-claim не должны вернуться.
if grep -qE 'владелецу|C:.*project' "$ROOT/scripts/ai/session-claim.sh"; then
    echo "FAIL session-claim: вернулись «владелецу» или жёсткий путь C:\project"; FAIL=1
else
    echo "ok   session-claim: нет «владелецу» и жёсткого пути C:\project"
fi

# Ревью №35: kg-backup не должен снова привязывать сторожа к Claude Code/PreToolUse.
if grep -qE 'Claude Code|PreToolUse' "$ROOT/.devin/skills/kg-backup/SKILL.md"; then
    echo "FAIL kg-backup: вернулась привязка сторожа к Claude Code/PreToolUse"; FAIL=1
else
    echo "ok   kg-backup: сторожа назван без Claude Code/PreToolUse"
fi

echo "== SPEC-AUTHOR-1: сторож авторства постановки (решение 142) =="
TS="$(mktemp -d)"
mkdir -p "$TS/docs/tasks"
sa_board() { printf '## На Devin\n\n| Что | Где | Статус | Обновлено |\n|---|---|---|---|\n| **T** | [t.md](t.md) | **в работе** — Devin | 2026-12-13 |\n'; }

printf '**Автор:** Devin\n**Исполнитель:** Devin\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 1 "spec-author: Автор=Devin — отказ" "$?"

printf '**Автор:** Claude\n**Исполнитель:** Devin\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 1 "spec-author: Автор=Claude (не из белого списка) — отказ" "$?"

printf '**Автор:** DeepSeek\n**Исполнитель:** Devin\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 0 "spec-author: Автор=DeepSeek — проходит" "$?"

printf '**Автор:** владелец\n**Исполнитель:** Devin\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 0 "spec-author: Автор=владелец — проходит" "$?"

printf '**Исполнитель:** Devin\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 1 "spec-author: Исполнитель=Devin без Автора — отказ" "$?"

printf 'текст без полей\n' > "$TS/docs/tasks/t.md"
sa_board > "$TS/board.md"
python scripts/ai/check-board.py --repo "$TS" --board-file "$TS/board.md" >/dev/null 2>&1
expect 0 "spec-author: без полей — предупреждение, не отказ" "$?"

rm -rf "$TS"

echo "== WORKTREES-3: board-lock — гонка претендентов и fencing nonce =="

# Временный контур: bare remote + клоны Alice/Bob/Charlie. Настоящая доска
# и настоящий origin не трогаются.
BL="$(mktemp -d)"
# Клоны создаются ПОСЛЕ первого коммита в remote: у клона пустого репозитория
# HEAD нерождённый, и rev-parse HEAD внутри board-lock падает ещё до логики.
( cd "$BL" && env -u GIT_DIR -u GIT_WORK_TREE git init -q --bare remote.git \
    && env -u GIT_DIR -u GIT_WORK_TREE git clone -q remote.git seed 2>/dev/null )
( cd "$BL/seed" && git config user.name s && git config user.email s@t \
    && env -u GIT_DIR -u GIT_WORK_TREE git commit -q --allow-empty -m init \
    && env -u GIT_DIR -u GIT_WORK_TREE git push -q origin HEAD:refs/heads/master 2>/dev/null )
( cd "$BL" && env -u GIT_DIR -u GIT_WORK_TREE git clone -q remote.git alice 2>/dev/null \
    && env -u GIT_DIR -u GIT_WORK_TREE git clone -q remote.git bob 2>/dev/null \
    && env -u GIT_DIR -u GIT_WORK_TREE git clone -q remote.git charlie 2>/dev/null )
rm -rf "$BL/seed"
for c in alice bob charlie; do
    git -C "$BL/$c" config user.name "${c}" && git -C "$BL/$c" config user.email "${c}@t"
done
BLock() { ( cd "$BL/$1" && shift && env -u GIT_DIR -u GIT_WORK_TREE sh "$ROOT/scripts/ai/board-lock.sh" "$@" >/dev/null 2>&1 ); }

BLock alice acquire Alice
expect 0 "board-lock: первый претендент занимает lock (exit 0)" "$?"
BLock bob acquire Bob
expect 1 "board-lock: второй претендент на живой lock — отказ, уходит в очередь (exit 1)" "$?"
BLock alice release
expect 0 "board-lock: держатель освобождает своим nonce (exit 0)" "$?"
BLock bob acquire Bob
expect 0 "board-lock: после release следующий претендент проходит (exit 0)" "$?"
BLock bob release
expect 0 "board-lock: второй держатель тоже освобождает (exit 0)" "$?"

# Fencing: Alice захватывает → TTL истекает → Bob перехватывает → поздний
# release Alice обязан вернуть ошибку и не снять lock Bob; Charlie при живом
# lock Bob получает отказ.
BLock alice acquire Alice
expect 0 "board-lock fencing: Alice занимает lock" "$?"
( cd "$BL/bob" && env -u GIT_DIR -u GIT_WORK_TREE BOARD_LOCK_TTL_MIN=0 sh "$ROOT/scripts/ai/board-lock.sh" acquire Bob >/dev/null 2>&1 )
expect 0 "board-lock fencing: после TTL lock перехватывает Bob (exit 0)" "$?"
BLock alice release
expect 1 "board-lock fencing: поздний release Alice — ошибка lock lost (exit 1)" "$?"
TAGMSG="$( cd "$BL/bob" && env -u GIT_DIR -u GIT_WORK_TREE git fetch -q origin refs/tags/board-lock:refs/tags/board-lock 2>/dev/null; env -u GIT_DIR -u GIT_WORK_TREE git tag -l board-lock --format='%(contents)' | head -1 )"
case "$TAGMSG" in Bob\|*) true ;; *) false ;; esac
expect 0 "board-lock fencing: lock Bob пережил поздний release Alice — на remote всё ещё захват Bob" "$?"
BLock charlie acquire Charlie
expect 1 "board-lock fencing: Charlie при живом lock Bob — отказ (exit 1)" "$?"
BLock bob release
expect 0 "board-lock fencing: Bob освобождает — контур чист" "$?"
rm -rf "$BL"

echo "== WORKTREES-3: check-board — track-worktree по holder-маркеру =="

WT="$(mktemp -d)"
WTBASE="$(mktemp -d)"
( cd "$WT" && env -u GIT_DIR -u GIT_WORK_TREE git init -q . \
    && git config user.name t && git config user.email t@t.t \
    && git commit -q --allow-empty -m init \
    && env -u GIT_DIR -u GIT_WORK_TREE git worktree add -q --detach "$WTBASE/kg-devin-wt1" >/dev/null 2>&1 )

wt_board() { printf '## На Devin\n\n| Что | Где | Статус | Обновлено |\n|---|---|---|---|\n| **T** | [t.md](t.md) | %s | 2026-12-13 |\n' "$1"; }
mkdir -p "$WT/docs/tasks" && printf '**Автор:** DeepSeek\n**Исполнитель:** Devin\n' > "$WT/docs/tasks/t.md"

wt_board '**в работе** — Devin (kg-devin-wt1): x' > "$WT/board.md"
OUT="$(python scripts/ai/check-board.py --repo "$WT" --board-file "$WT/board.md" 2>&1)"
echo "$OUT" | grep -q "worktree kg-devin-wt1" \
    && { echo "FAIL check-worktrees: активная строка с маркером, а предупреждение есть"; FAIL=1; } \
    || echo "ok   check-worktrees: track-worktree с holder-маркером в активной строке — без предупреждения"

wt_board '**в работе** — Devin: x' > "$WT/board.md"
OUT="$(python scripts/ai/check-board.py --repo "$WT" --board-file "$WT/board.md" 2>&1)"
echo "$OUT" | grep -q "worktree kg-devin-wt1" \
    && echo "ok   check-worktrees: track-worktree без маркера в строке — предупреждение кандидата на уборку" \
    || { echo "FAIL check-worktrees: строка без маркера, а предупреждения нет: $OUT"; FAIL=1; }

wt_board '**бэклог** — Devin (kg-devin-wt1): x' > "$WT/board.md"
OUT="$(python scripts/ai/check-board.py --repo "$WT" --board-file "$WT/board.md" 2>&1)"
echo "$OUT" | grep -q "worktree kg-devin-wt1" \
    && echo "ok   check-worktrees: маркер в неактивной (бэклог) строке worktree не покрывает" \
    || { echo "FAIL check-worktrees: бэклог-маркер не должен покрывать worktree"; FAIL=1; }

( cd "$WT" && env -u GIT_DIR -u GIT_WORK_TREE git worktree remove --force "$WTBASE/kg-devin-wt1" >/dev/null 2>&1 )
rm -rf "$WT" "$WTBASE"

echo "== WORKTREES-3: husky — активация hooks в свежем контуре =="

# Контур минимальной фикстуры (только husky — та же версия, что в корневом
# lock): свежий «worktree» красный до активации, зелёный после npm ci + prepare.
HK="$(mktemp -d)"
cp "$ROOT/scripts/ai/tests/fixtures/husky-fresh/package.json" "$ROOT/scripts/ai/tests/fixtures/husky-fresh/package-lock.json" "$HK/"
cp -R "$ROOT/.husky" "$HK/.husky" && rm -rf "$HK/.husky/_"
mkdir -p "$HK/scripts/testing" && cp "$ROOT/scripts/testing/check-hooks-active.mjs" "$HK/scripts/testing/"
( cd "$HK" && env -u GIT_DIR -u GIT_WORK_TREE git init -q . )
( cd "$HK" && env -u CI -u GIT_DIR -u GIT_WORK_TREE node scripts/testing/check-hooks-active.mjs . >/dev/null 2>&1 )
expect 1 "husky: свежий контур до активации — check-hooks-active красный (exit 1)" "$?"
( cd "$HK" && env -u GIT_DIR -u GIT_WORK_TREE npm ci --ignore-scripts --no-audit --no-fund >/dev/null 2>&1 \
    && env -u GIT_DIR -u GIT_WORK_TREE npm run prepare >/dev/null 2>&1 )
expect 0 "husky: npm ci --ignore-scripts + npm run prepare в контуре отрабатывают" "$?"
( cd "$HK" && env -u CI -u GIT_DIR -u GIT_WORK_TREE node scripts/testing/check-hooks-active.mjs . >/dev/null 2>&1 )
expect 0 "husky: после активации — check-hooks-active зелёный (exit 0)" "$?"
grep -q "\.githooks" "$ROOT/.husky/pre-commit" 2>/dev/null
expect 1 "husky: .husky/pre-commit не вызывает .githooks" "$?"
grep -q "\.githooks" "$ROOT/.husky/pre-push" 2>/dev/null
expect 1 "husky: .husky/pre-push не вызывает .githooks" "$?"
rm -rf "$HK"

echo "== WORKTREES-3 FIX-1: board-lock — сетевой отказ и гонка stale-перехвата =="
if sh "$ROOT/scripts/ai/tests/board-lock-regression.sh"; then
    :
else
    FAIL=1
fi

echo
[ "$FAIL" = 0 ] && echo "Все проверки прошли." || echo "Есть упавшие проверки."
exit "$FAIL"
