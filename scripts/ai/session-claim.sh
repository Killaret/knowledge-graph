#!/bin/sh
# Сторож «одна сессия агента = одна папка» (housekeeping-11, прогон 12.10;
# идентификатор сессии — по ревью DeepSeek 12.10; check/release-ownership —
# WORKTREES-3).
#
# Сессия при старте и на каждом work-entry вызывает:
#   sh scripts/ai/session-claim.sh <agent> <session-id>
# Идентификатор устойчив в пределах сессии и уникален на сеанс у обоих агентов
# (WORKTREES-3: никакой конвенции «DeepSeek = имя папки»): любая метка,
# сгенерированная один раз в начале сеанса и переиспользуемая при каждом
# вызове; сжатие контекста её не меняет, /kg-new-chat — новая метка.
# Маркер — файл .session-<agent> в корне worktree (в .gitignore):
#   <unixtime> <ISO-8601> <session-id>
#
# Действия:
#   claim   — поставить/обновить заявку (по умолчанию).
#             exit 0 — маркера нет, он старше TTL или тот же session-id.
#             exit 1 — маркер моложе TTL и session-id другой: папку держит
#             другая живая сессия. Агент не работает здесь: заказывает
#             D:\kg-devin-<трек> / D:\kg-deepseek-<трек> файлом-заявкой
#             <agent>-<имя>.create в .git/agents-folders/ — папку создаёт
#             планировщик project-agents-folders из origin/$BASE_BRANCH.
#   check   — неизменяющее чтение для дерева решений /kg-work (WORKTREES-3):
#             ничего не пишет — ни маркер, ни замок, ни пробные файлы.
#             exit 0 — каталог свободен (нет маркера / TTL истёк) или маркер
#             этой же сессии; exit 1 — живой чужой маркер.
#   release — снять заявку по окончании сессии, ТОЛЬКО при совпадении
#             session-id (WORKTREES-3): чужой release не снимает маркер и
#             возвращает ненулевой exit. Маркера нет — exit 0, снимать нечего.
#             Форма: session-claim.sh <agent> <session-id> release.
#
# TTL 90 минут: покрывает паузу между вызовами work-entry; мёртвый маркер сам
# снимается без ручной чистки. Длинной сессии стоит обновлять заявку на work-entry.

set -u
BASE_BRANCH="${KG_BASE_BRANCH:-ai-agents}"  # до перехода на main — ai-agents (OVERLAY-1); переход — акт владельца
AGENT="${1:-}"
SID="${2:-nosid}"
ACTION="${3:-claim}"
# совместимость: session-claim.sh <agent> release — двухаргументная форма
# разрешается владельцем маркера «nosid»; осмысленный release всегда несёт
# явный session-id третьим действием.
[ "$SID" = "release" ] && { ACTION="release"; SID="nosid"; }
TTL=5400  # 90 минут

[ -n "$AGENT" ] || { echo "usage: session-claim.sh <agent> [session-id] [claim|check|release]" >&2; exit 2; }
# Маркер — в корне worktree (cwd может быть где угодно)
ROOT_DIR=$(git rev-parse --show-toplevel 2>/dev/null || pwd)
MARK="$ROOT_DIR/.session-$AGENT"
case "$AGENT" in
    DeepSeek) OWN="kg-deepseek-<трек>" ;;
    *)        OWN="kg-devin-<трек>" ;;
esac

# Папка владельца — не место агента (housekeeping-28, 28.10): основная рабочая копия репозитория,
# у которого есть папки агентов (linked worktree), — это D:\knowledge-graph. 27.10 команды сессии Devin без
# явной папки ушли туда (cwd по умолчанию) и бросили cherry-pick. Другая основная
# копия без папок агентов под этот признак не попадает — её не трогаем.
GD=$(git rev-parse --path-format=absolute --git-dir 2>/dev/null || echo "")
GC=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || echo "")
if [ "$ACTION" = "claim" ] && [ -n "$GD" ] && [ "$GD" = "$GC" ] \
    && [ -n "$(ls -A "$GC/worktrees" 2>/dev/null)" ]; then
    echo "session-claim: это папка владельца ($ROOT_DIR) — агент здесь не работает и git-команд не выполняет"
    echo "  → перейти в свою папку $OWN и задавать её явно в каждой команде (AGENTS.md, «Начало работы»)"
    exit 1
fi

if [ "$ACTION" = "check" ]; then
    # WORKTREES-3: неизменяющее чтение для дерева решений /kg-work — ничего
    # не пишет: ни маркер, ни замок, ни пробные файлы. 0 — каталог свободен
    # (нет маркера / TTL истёк) или маркер этой же сессии; 1 — живой чужой.
    if [ -f "$MARK" ]; then
        ts=$(awk '{print $1; exit}' "$MARK")
        mid=$(awk '{print $3; exit}' "$MARK")
        case "$ts" in
            ''|*[!0-9]*) age=999999 ;;
            *) age=$(( $(date -u +%s) - ts )) ;;
        esac
        if [ "$age" -lt "$TTL" ] && [ "$mid" != "$SID" ]; then
            iso=$(awk '{print $2; exit}' "$MARK")
            echo "session-claim: занято — $AGENT ($mid) держит каталог с ${iso:-?} (TTL 90 мин)"
            exit 1
        fi
    fi
    exit 0
fi

if [ "$ACTION" = "release" ]; then
    # WORKTREES-3: ownership-safe release — маркер снимается только при
    # совпадении session-id; чужой release возвращает ненулевой exit и маркер
    # не трогает. Маркера нет — снимать нечего, это не ошибка.
    if [ ! -f "$MARK" ]; then
        echo "session-claim: маркера нет — снимать нечего"
        exit 0
    fi
    mid=$(awk '{print $3; exit}' "$MARK")
    if [ "$mid" != "$SID" ]; then
        echo "session-claim: release отклонён — маркер держит другая сессия ($mid), не $SID" >&2
        exit 1
    fi
    rm -f "$MARK"
    echo "session-claim: заявка $AGENT снята"
    exit 0
fi
[ "$ACTION" = "claim" ] || { echo "usage: session-claim.sh <agent> [session-id] [claim|check|release]" >&2; exit 2; }

# М12 (hk-50, К2): git-dir вне доступа (песочница DSH) — git пишет туда index.lock и
# FETCH_HEAD: коммит и синхронизация недоступны. Проверка — пробный файл в git-dir;
# заявку это не отменяет.
if [ -n "$GD" ] && [ -d "$GD" ]; then
    GPROBE=$(mktemp "$GD/.claim-gitprobe.XXXXXX" 2>/dev/null) || GPROBE=""
    if [ -z "$GPROBE" ]; then
        echo "session-claim: git-запись невозможна (git-dir вне доступа) — коммит и синхронизация недоступны"
    else
        rm -f "$GPROBE" 2>/dev/null
    fi
fi

# М12 (hk-50): атомарный захват заявки — mkdir создаёт замок, только если его нет:
# двое одновременных претендентов при протухшем маркере не проходят оба. Второй
# дожидается записи первого (до ~2 с) и перечитывает маркер; зависший замок не
# блокирует — по таймауту чтение идёт без замка.
now=$(date -u +%s)
LOCK="$MARK.lock"
TRIES=0
while ! mkdir "$LOCK" 2>/dev/null; do
    TRIES=$((TRIES + 1))
    if [ "$TRIES" -ge 40 ]; then
        echo "session-claim: замок $LOCK занят дольше 2 с — читаю маркер без замка"
        break
    fi
    sleep 0.05
done
unlock() { rmdir "$LOCK" 2>/dev/null || true; }

if [ -f "$MARK" ]; then
    ts=$(awk '{print $1; exit}' "$MARK")
    mid=$(awk '{print $3; exit}' "$MARK")
    case "$ts" in
        ''|*[!0-9]*) age=999999 ;;
        *) age=$((now - ts)) ;;
    esac
    if [ "$age" -lt "$TTL" ] && [ "$mid" != "$SID" ]; then
        iso=$(awk '{print $2; exit}' "$MARK")
        unlock
        echo "session-claim: занято — $AGENT ($mid) держит папку с ${iso:-?} (TTL 90 мин)"
        echo "  → новая сессия: отдельная папка $OWN (AGENTS.md)"
        echo "  → если старой сессии нет и владелец подтверждает: rm $MARK"
        exit 1
    fi
fi

printf '%s %s %s\n' "$now" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$SID" > "$MARK"
unlock
echo "session-claim: заявлено ($AGENT, $SID)"

# Право удаления (housekeeping-41, housekeeping-46): сессия в контейнере/мосте может
# получать его временно — git тогда оставляет lock- и временные файлы, а
# следующие команды падают с «File exists». Пробный файл — в папке сессии, в общей служебной
# папке git (туда git пишет временные объекты) и в служебной папке worktree, если она другая
# (там index.lock); создать удалось, удалить нет — предупредить сразу, а не после первого коммита.
# Имя пробы — mktemp: номер процесса в мосту повторяется, и 06.11 проба с занятым именем молча
# пропустила папку. Не удалось создать или определить папку — тоже предупреждение, не тишина.
# Сообщение — на каждую папку без права, подсказка — одна. Оставшиеся от прошлых проб
# .claim-probe* скрипт не трогает, но называет: удаление когда-то не работало.
# CLAIM_PROBE_RM — команда удаления (тесты подменяют её отказом).
PROBE_DIRS="$ROOT_DIR"
if [ -n "$GD" ] && [ -n "$GC" ]; then
    PROBE_DIRS="$PROBE_DIRS
$GC"
    [ "$GD" != "$GC" ] && PROBE_DIRS="$PROBE_DIRS
$GD"
else
    echo "session-claim: не удалось определить служебную папку git — право удаления в ней не проверено"
    echo "  → в контейнере/мосте — задавать GIT_DIR и GIT_WORK_TREE явно"
    echo "    (AI_AGENT_PROTOCOL.md, «Рабочие папки и ветки»)"
fi
NOPERM=0
OLDPROBES=""
while IFS= read -r PD; do
    [ -n "$PD" ] || continue
    if [ ! -d "$PD" ]; then
        echo "session-claim: не удалось проверить право удаления в $PD — папки нет"
        continue
    fi
    for f in "$PD"/.claim-probe*; do
        [ -e "$f" ] && OLDPROBES="$OLDPROBES    $f
"
    done
    PROBE=$(mktemp "$PD/.claim-probe.XXXXXX" 2>/dev/null) || PROBE=""
    if [ -z "$PROBE" ]; then
        echo "session-claim: не удалось проверить право удаления в $PD — пробный файл не создался"
        continue
    fi
    ${CLAIM_PROBE_RM:-rm -f} "$PROBE" 2>/dev/null
    if [ -e "$PROBE" ]; then
        echo "session-claim: нет права удалять файлы в $PD — git оставит lock- и временные файлы"
        NOPERM=1
    fi
done <<EOF
$PROBE_DIRS
EOF
if [ "$NOPERM" = 1 ]; then
    echo "  → в контейнере/мосте: запросить право удаления в этих папках до первой команды git"
    echo "    (AI_AGENT_PROTOCOL.md, «Рабочие папки и ветки»)"
fi
if [ -n "$OLDPROBES" ]; then
    echo "session-claim: остались пробные файлы прошлых проверок — удаление тогда не работало:"
    printf '%s' "$OLDPROBES"
    echo "  → скрипт их не трогает; убрать, когда право удаления есть"
fi

# Свежесть папки (27.10, housekeeping-24): версия папки — её коммит, актуальная —
# origin/$BASE_BRANCH (refs общие для всех папок, их обновляет автопуш). Отстала — сказать сразу,
# при старте и на каждом work-entry, а не на коммите: какие правила, сторожа и скиллы
# изменились. Заявку это не отменяет — синхронизация по «Начало работы» в AGENTS.md.
if git rev-parse -q --verify refs/remotes/origin/$BASE_BRANCH >/dev/null 2>&1; then
    BEHIND=$(git rev-list --count HEAD..refs/remotes/origin/$BASE_BRANCH 2>/dev/null || echo 0)
    if [ "${BEHIND:-0}" -gt 0 ]; then
        echo "session-claim: папка отстаёт от origin/$BASE_BRANCH на $BEHIND коммит(ов) — синхронизируй до работы (AGENTS.md, «Начало работы»)"
        CH=$(git diff --name-only HEAD...refs/remotes/origin/$BASE_BRANCH -- \
            .githooks scripts .devin/skills AGENTS.md docs/AI_AGENT_PROTOCOL.md 2>/dev/null)
        if [ -n "$CH" ]; then
            echo "  изменились правила, сторожа или скиллы — в этой папке они старые:"
            echo "$CH" | head -10 | sed 's/^/    /'
            [ "$(echo "$CH" | wc -l)" -gt 10 ] && echo "    …"
        fi
    fi
fi

# Застрявшие папки агентов (housekeeping-25): автопуш ведёт список папок, которые отстают и
# не перематываются (`.git/ff-stuck`, пишет ff-agents-folders.sh). Дольше суток — сказать при
# старте любой сессии: своя — разобрать (закоммитить, убрать лишнее или папку целиком);
# чужая — сказать владельцу. Иначе брошенная папка живёт неделями незаметно.
STUCK="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null)/ff-stuck"
if [ -s "$STUCK" ]; then
    TAB=$(printf '\t')
    LIST=$(while IFS="$TAB" read -r n since last why; do
        case "$since" in ''|*[!0-9]*) continue ;; esac
        [ $((now - since)) -ge 86400 ] || continue
        echo "    $n — с $(date -u -d "@$since" +%Y-%m-%d 2>/dev/null || echo "$since"): $why"
    done < "$STUCK")
    if [ -n "$LIST" ]; then
        echo "session-claim: папки агентов не перематываются дольше суток (список автопуша):"
        echo "$LIST"
        echo "  своя — разобрать: закоммитить нужное, убрать лишнее или папку (AGENTS.md); чужая — сказать владельцу"
    fi
fi
# Папка владельца D:\knowledge-graph (27.10): автопуш пишет отказ перемотки в журнал один раз и дальше
# молчит — сказать при старте каждой сессии, пока состояние не «ok».
AST="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null)/autopush-analyst.state"
if [ -s "$AST" ]; then
    AMSG=$(cat "$AST" 2>/dev/null)
    case "$AMSG" in
        ok*) ;;
        *) printf '%s\n' "session-claim: папка владельца $(dirname "$GC") не обновляется: $AMSG — сказать владельцу" ;;
    esac
fi
exit 0
