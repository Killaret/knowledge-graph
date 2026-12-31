#!/usr/bin/env python3
"""Линт доски AI_HANDOFF.md, постановок docs/tasks/ и связи worktree <-> доска.

Ошибки -> exit 1; предупреждения печатаются, но не роняют прогон.
Запуск: python scripts/check-board.py [--repo <путь>]

Целостность доски (housekeeping-21) — и в полном прогоне, и в pre-commit:
  --board-file F      проверять доску из файла (pre-commit: версия из индекса)
  --base-file F       прежняя версия доски (HEAD) — проверка пропавших строк
  --strict-lost       пропавшая строка — ошибка, а не предупреждение (папка агента)
  --integrity-only    только форма таблиц и пропавшие строки, без лимитов и постановок
  --log-file F        журнал (pre-commit: версия из индекса) и --log-base-file F — прежняя (HEAD):
                      новые строки журнала — только в секциях последних двух дней (журнал пишется
                      сверху), правка старой записи — тоже нарушение; перенос записи без правки — нет;
                      удалённая запись — только перенесённая или найденная в --log-archive-file F
                      (архивы журнала из индекса, склеенные в один файл)
  --board-archive-file F  архив доски (pre-commit: docs/archive/AI_HANDOFF-*.md из индекса, склеенные):
                      строка, ушедшая с доски, — найдена там со статусом «принято»/«отменено»
                      (housekeeping-27: закрытые строки живут не на доске, а в архиве по месяцам)

Реестр чатов (housekeeping-45) — в полном прогоне, а с --chats-file и при --integrity-only;
только предупреждения, код возврата не меняется:
  --chats-file F      реестр чатов (по умолчанию docs/chats.md); открытая строка (дата конца «…»)
                      старше CHAT_OPEN_MAX_DAYS по дате из названия — брошенный чат или забытая
                      передача дел; две открытые строки одного трека и агента — повод посмотреть
  --today ДД.ММ.ГГГГ  сегодня для проверки реестра (тесты)
"""

import argparse
import datetime
import difflib
import hashlib
import io
import os
import re
import subprocess
import sys

# Ветка параметризована (OVERLAY-1): до перехода — ai-agents, переход на main — акт владельца.
BASE_BRANCH = os.environ.get("KG_BASE_BRANCH", "ai-agents")

if hasattr(sys.stdout, "buffer"):
    sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")

STATUSES = {
    "в работе",
    "на ревью",
    "отклонено",
    "принято",
    "отменено",
    "бэклог",
    "решает владелец",
}
HOLDERS = ("На Devin", "На DeepSeek", "На человеке")
MAX_ACTIVE_PER_HOLDER = 6   # временно до 1.0, решение 154; постоянный 3
MAX_REVIEW_TOTAL = 10       # временно до 1.0, решение 154; постоянный 5
STALE_DAYS = 14             # строка старше — предупреждение
STATUS_MAX_CHARS = 250      # статус длиннее — пересказ вместо указателя (предупреждение)
LOG_ENTRY_MAX_LINES = 4     # запись журнала: не больше 4 строк
LOG_ENTRY_MAX_CHARS = 480   # и не больше 4 × ~120 символов — однострочный пересказ тоже длинный
SPEC_AUTHOR_ALLOWED = ("deepseek", "владелец")  # решение 142: кого можно указать Автором постановки

MARKER_RE = re.compile(r"Прочитано:\s*([^\s—]+)\s*—\s*(\d{4}-\d{2}-\d{2})\s*—\s*([0-9a-f]{7,})")
DATE_RE = re.compile(r"^(\d{4})-(\d{2})-(\d{2})")  # формат доски KG — ISO
SEP_RE = re.compile(r"^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$")
PIPE_RE = re.compile(r"(?<!\\)\|")
# Ссылка на постановку: alpha-12-mvp-publish.md, housekeeping-20-….md
TASK_REF_RE = re.compile(r"[a-z][a-z-]*-\d{2}[\w.-]*\.md")
# Без пометки «было: «…»» переименованием считается только почти то же «Что» — опечатка, номер
# итерации. 0.6 пропускал «Вторая задача» → «Другая задача» (0.77) — ревью AgentA 26.10, hk-21 п. 1.
RENAME_RATIO = 0.9
# Наблюдения переписываются и сливаются при переносе в скиллы — пропажа там только
# предупреждение (прецедент 6d9d569b: формулировка заменена, не удалена).
SOFT_LOST_SECTIONS = ("Кандидаты в скиллы",)


def split_row(line):
    """Ячейки строки таблицы; «\\|» внутри ячейки — не разделитель."""
    s = line.strip()
    if s.startswith("|"):
        s = s[1:]
    if s.endswith("|") and not s.endswith("\\|"):
        s = s[:-1]
    return [c.strip() for c in PIPE_RE.split(s)]


def iter_table_rows(text):
    """(секция, номер строки, ячейки, заголовок ли) по всем таблицам доски.
    Строки внутри ``` не считаются; таблица кончается первой строкой без «|»."""
    section, in_table, fence = None, False, False
    for no, line in enumerate(text.splitlines(), 1):
        if line.lstrip().startswith("```"):
            fence, in_table = not fence, False
            continue
        if fence:
            continue
        m = re.match(r"^##\s+(.+)", line)
        if m:
            section, in_table = m.group(1).strip(), False
            continue
        if not line.lstrip().startswith("|"):
            in_table = False
            continue
        if SEP_RE.match(line):
            continue
        yield section, no, split_row(line), not in_table
        in_table = True


def parse_board(text):
    """Секции доски -> {имя: [строки таблицы без заголовка]}."""
    sections = {}
    for section, _, cells, header in iter_table_rows(text):
        rows = sections.setdefault(section, [])
        if not header:
            rows.append(cells)
    return sections



def tool_freshness(path):
    """Самопроверка версии (housekeeping-24, 27.10): инструмент сравнивает себя с origin/main своей
    папки. → None — актуален или проверить нечем (нет git, нет origin/main); строка — новее в origin/main.
    Устарел, если в origin/main после общей точки с HEAD файл менялся и его содержимое иное."""
    d = os.path.dirname(os.path.abspath(path))

    def g(*a, cwd=None):
        return subprocess.run(['git', '-C', cwd or d, *a], capture_output=True, check=True).stdout.decode(
            'utf-8', 'replace').strip()
    try:
        top = g('rev-parse', '--show-toplevel')
        d = top  # пути ниже — от корня репозитория, а не от папки скрипта
        rel = os.path.relpath(os.path.abspath(path), top).replace(os.sep, '/')
        base = g('merge-base', 'HEAD', 'refs/remotes/origin/' + BASE_BRANCH)
        if not g('diff', '--name-only', base, 'refs/remotes/origin/' + BASE_BRANCH, '--', rel):
            return None
        theirs = g('rev-parse', 'refs/remotes/origin/main:' + rel)
        with open(path, 'rb') as f:
            data = f.read().replace(b'\r\n', b'\n')
        mine = hashlib.sha1(b'blob %d\0' % len(data) + data).hexdigest()
        if mine == theirs:
            return None
        when = g('log', '-1', '--format=%h от %ad', '--date=format:%d.%m %H:%M', 'refs/remotes/origin/' + BASE_BRANCH, '--', rel)
        return f'в origin/main новее ({when}) — обнови папку до origin/main и повтори'
    except (OSError, subprocess.CalledProcessError, ValueError):
        return None


def check_shape(text, errors):
    """Число ячеек строки = числу колонок заголовка её таблицы, первая колонка не
    пуста. Иначе — склеенные строки (потерян перенос: «… | 23.10 || Следующая | …»)
    или лишний «|» в начале («| | Что | …»). Прецеденты: da6a460c, dffc034a, 883f7700."""
    ncols = None
    for section, no, cells, header in iter_table_rows(text):
        if header:
            ncols = len(cells)
            continue
        key = next((c for c in cells if c), "")[:50]
        if len(cells) != ncols:
            errors.append(f"{section}, стр. {no}: ячеек {len(cells)} вместо {ncols} — "
                          f"склеены строки или лишний «|» — {key}")
        elif not cells[0]:
            errors.append(f"{section}, стр. {no}: пустая первая колонка — {key}")


def board_rows(text):
    """[(секция, «Что», строка целиком)] по всем таблицам, без заголовков."""
    return [(s, c[0], " | ".join(c)) for s, _, c, h in iter_table_rows(text)
            if not h and c and c[0]]


LOG_SEC_RE = re.compile(r"^##\s+(\d{4})-(\d{2})-(\d{2})\s*$")
LOG_SLACK_DAYS = 1   # вчерашняя секция — допуск на часовые пояса (AgentC пишет по UTC, AgentA — по МСК)


def check_log_placement(base_text, text, strict, errors, warnings, archive_text=""):
    """Журнал пишется сверху: секция `## ГГГГ-ММ-ДД`, новые — первыми (AI_LOG.md, шапка). Добавленная
    строка в секции старше двух последних дней — запись дописана в конец файла или правится старая
    (прецеденты: 47 коммитов 16–26.10, «## 20.10 — …» и пункты в конце файла). Перенос записи без правки —
    тот же текст удалён в одном месте и добавлен в другом — не нарушение.
    Удалённая строка допустима, только если она перенесена (есть среди добавленных) или лежит в архиве
    (`archive_text` — архивы журнала из индекса): иначе запись потеряна, вплоть до пустого журнала
    (ревью AgentA 26.10, hk-21 п. 2)."""
    a, b = base_text.splitlines(), text.splitlines()
    ops = difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes()
    added = {b[j].strip() for op, _, _, j1, j2 in ops if op in ("insert", "replace") for j in range(j1, j2)}
    archived = {x.strip() for x in archive_text.splitlines()}
    lost = [(i + 1, a[i].strip()) for op, i1, i2, _, _ in ops if op in ("delete", "replace")
            for i in range(i1, i2) if a[i].strip() and a[i].strip() not in added and a[i].strip() not in archived]
    if lost:
        no, line = lost[0]
        (errors if strict else warnings).append(
            f"AI_LOG.md: удалено строк журнала — {len(lost)}, их нет ни в новой версии, ни в архиве "
            f"(первая — стр. {no} прежней версии: «{line[:50]}») — записи журнала не удаляются, "
            "старые секции переносятся в docs/archive/ в том же коммите")
    secs, cur = [], None
    for line in b:
        m = LOG_SEC_RE.match(line)
        if m:
            cur = datetime.date(*map(int, m.groups()))
        secs.append(cur)
    dates = [d for d in secs if d]
    if not dates:
        return
    floor = max(dates) - datetime.timedelta(days=LOG_SLACK_DAYS)
    removed = {a[i].strip() for op, i1, i2, _, _ in ops if op in ("delete", "replace") for i in range(i1, i2)}
    bad = {}
    for op, _, _, j1, j2 in ops:
        if op not in ("insert", "replace"):
            continue
        for j in range(j1, j2):
            line = b[j].strip()
            if line and secs[j] and secs[j] < floor and line not in removed and not LOG_SEC_RE.match(b[j]):
                bad.setdefault(secs[j], (j + 1, line))
    for d, (no, line) in sorted(bad.items()):
        (errors if strict else warnings).append(
            f"AI_LOG.md, стр. {no}: добавлено в секцию {d} — журнал пишется сверху, в секцию "
            f"последних дней; правка старой записи запрещена — «{line[:50]}»")


def check_status_changed(base_text, text, strict, errors, warnings):
    """Статус новой или изменённой строки — из словаря BOARD-FORMAT, в любой секции с колонкой «Статус»
    (держатели, «Бэклог»). Проверяются только строки, которые меняет коммит: старая чужая
    ошибка не блокирует чужой коммит, а полный прогон check-board её и так покажет. Прецедент: d8c5f623
    (26.10) — «на повторном ревью»; pre-commit смотрел форму и пропажу, не словарь."""
    before = {" | ".join(c) for s, _, c, h in iter_table_rows(base_text) if not h}
    cols = None
    for section, no, cells, header in iter_table_rows(text):
        if header:
            cols = cells
            continue
        if not cols or len(cols) < 3 or cols[2] != "Статус" or len(cells) < 3:
            continue
        if " | ".join(cells) in before:
            continue
        word = cells[2].split(" —")[0].strip().strip("*").strip()  # статусы доски в **полужирном**, как в полном прогоне ниже
        if word not in STATUSES:
            (errors if strict else warnings).append(
                f"{section}, стр. {no}: статус «{word[:40]}» вне словаря ({', '.join(sorted(STATUSES))}) — "
                f"уточнение пишется после тире: «на ревью — AgentC, круг 2» — {cells[0][:50]}")
        if len(cells[2]) > STATUS_MAX_CHARS:
            warnings.append(
                f"{section}, стр. {no}: статус {len(cells[2])} символов > {STATUS_MAX_CHARS} — статус — "
                f"указатель: слово, действие, ссылка; разбор — в findings или постановку — {cells[0][:50]}")


def log_entries(text):
    """[(номер строки, [строки записи])]: запись — пункт «- » в начале строки и его продолжение
    (строки с отступом) до пустой строки, заголовка или следующего пункта."""
    out, cur = [], None
    for no, line in enumerate(text.splitlines(), 1):
        if line.startswith("- "):
            cur = (no, [line.strip()])
            out.append(cur)
        elif cur and line.strip() and line[:1].isspace():
            cur[1].append(line.strip())
        else:
            cur = None
    return out


def check_log_length(base_text, text, warnings):
    """Запись журнала — что сделано, итог и ссылка, не разбор. Длиннее LOG_ENTRY_MAX_LINES строк или
    LOG_ENTRY_MAX_CHARS символов — предупреждение. Только новые и изменённые записи: старые длинные
    не мешают чужому коммиту, перенесённая без правки запись не новая."""
    before = {"\n".join(lines) for _, lines in log_entries(base_text)}
    for no, lines in log_entries(text):
        if "\n".join(lines) in before:
            continue
        chars = sum(len(x) for x in lines)
        if len(lines) > LOG_ENTRY_MAX_LINES or chars > LOG_ENTRY_MAX_CHARS:
            warnings.append(
                f"AI_LOG.md, стр. {no}: запись {len(lines)} стр., {chars} символов > {LOG_ENTRY_MAX_LINES} стр. "
                f"или {LOG_ENTRY_MAX_CHARS} символов — в журнале что сделано, итог и ссылка; разбор — в "
                f"постановку или findings — «{lines[0][:50]}»")


TERMINAL = ("принято", "отменено")
BOARD_ARCHIVE_GLOB = "docs/archive/AI_HANDOFF-*.md"


def read_board_archive(repo):
    """Архив доски по месяцам — одним текстом (полный прогон; в pre-commit — из индекса)."""
    import glob
    return "".join(open(f, encoding="utf-8").read() + "\n"
                   for f in sorted(glob.glob(os.path.join(repo, BOARD_ARCHIVE_GLOB))))


def check_lost(base_text, text, tracks_text, strict, errors, warnings, archive_text=""):
    """Строки не удаляются (BOARD-FORMAT). Строка прежней версии, которой нет ни в одной секции новой
    и ни в реестре треков, — пропала, если её не переименовали явно. Переименование — один к
    одному: новая строка называет прежнее «Что» («было: «…»») или её «Что» почти то же
    (ratio ≥ 0.9: опечатка, номер итерации); одна новая строка объясняет не больше одной пропавшей. Общая ссылка на
    постановку переименованием не считается — под ней можно потерять строку (ревью AgentA 26.10,
    hk-21 п. 1). Прецеденты пропажи: da6a460c (удалена строка владельца), baf3888c, 5152b0bc.
    Закрытая строка уходит с доски в архив `docs/archive/AI_HANDOFF-ГГГГ-ММ.md` (housekeeping-27):
    найдена там с «принято»/«отменено» — перенесена; с другим статусом — открытая работа ушла в архив."""
    base = board_rows(base_text)
    cur = board_rows(text)
    cur_keys = {k for _, k, _ in cur}
    base_keys = {k for _, k, _ in base}
    new_rows = [(k, t) for _, k, t in cur if k not in base_keys]
    gone = [(s, k, r) for s, k, r in base if k not in cur_keys and k not in tracks_text]
    archived = {}
    for _, _, c, h in iter_table_rows(archive_text):
        if not h and len(c) >= 3 and c[0]:
            archived[c[0]] = c[2].split(" —")[0].strip()
    for g in list(gone):
        st = archived.get(g[1])
        if st is None:
            continue
        gone.remove(g)
        if not st or st.split()[0] not in TERMINAL:   # «принято с замечанием» — старое, но закрытое
            (errors if strict else warnings).append(
                f"строка ушла в архив не закрытой ({g[0]}, статус «{st}»): «{g[1][:60]}» — в архив только "
                "«принято» или «отменено»")
    used = set()
    # явное «было: «…»» — сначала, затем похожие пары по убыванию сходства
    for g in list(gone):
        for n, (nk, nt) in enumerate(new_rows):
            if n not in used and re.search(r"было", nt) and g[1][:40] in nt:
                used.add(n)
                gone.remove(g)
                break
    pairs = sorted(((difflib.SequenceMatcher(None, g[1], nk).ratio(), gi, n)
                    for gi, g in enumerate(gone) for n, (nk, _) in enumerate(new_rows) if n not in used),
                   reverse=True)
    matched = set()
    for ratio, gi, n in pairs:
        if ratio < RENAME_RATIO:
            break
        if gi in matched or n in used:
            continue
        matched.add(gi)
        used.add(n)
    for gi, (section, key, row) in enumerate(gone):
        if gi in matched:
            continue
        hard = strict and section not in SOFT_LOST_SECTIONS
        (errors if hard else warnings).append(
            f"строка пропала ({section}): «{key[:60]}» — строки не удаляются: закрытую — в "
            "docs/archive/AI_HANDOFF-ГГГГ-ММ.md тем же коммитом; "
            "переименовал — впиши в новую строку «было: «<прежнее Что>»»")


def row_date(s):
    m = DATE_RE.match((s or "").strip())
    if not m:
        return None
    try:
        return datetime.date(int(m.group(1)), int(m.group(2)), int(m.group(3)))
    except ValueError:
        return None


def check_board(text, errors, warnings):
    sections = parse_board(text)
    markers = {m.group(1): m.group(2) for m in MARKER_RE.finditer(text)}

    review_total = 0
    for holder in HOLDERS:
        rows = sections.get(holder, [])
        active = sum(1 for r in rows if len(r) > 2 and r[2].split(" —")[0].strip().strip("*").strip() in ("в работе", "отклонено"))
        if active > MAX_ACTIVE_PER_HOLDER:
            errors.append(f"{holder}: активных строк {active} > {MAX_ACTIVE_PER_HOLDER}")
        agent = holder.split()[-1]
        if agent != "человеке" and rows and agent not in markers:
            warnings.append(f"{holder}: есть строки, но нет маркера «Прочитано: {agent}»")
        for r in rows:
            if len(r) < 4:
                errors.append(f"{holder}: строка без всех колонок — {r[0][:50]}")
                continue
            status_word = r[2].split(" —")[0].strip().strip("*").strip()  # на доске KG статусы в **полужирном**
            if status_word not in STATUSES:
                errors.append(f"{holder}: статус «{status_word}» вне словаря — {r[0][:50]}")
            if status_word == "на ревью":
                review_total += 1
            d = row_date(r[3])
            if d is None:
                errors.append(f"{holder}: дата «{r[3]}» не в формате ISO ГГГГ-ММ-ДД — {r[0][:50]}")
            elif (datetime.date.today() - d).days > STALE_DAYS:
                warnings.append(f"{holder}: строка не обновлялась {STALE_DAYS}+ дней — {r[0][:50]}")
    if review_total > MAX_REVIEW_TOTAL:
        errors.append(f"на ревью по доске {review_total} > {MAX_REVIEW_TOTAL}")
    # М7 (hk-50): «на ревью» — рабочая строка, в «Бэклоге» ей не место (бэклог-строки
    # приходят со статусом «бэклог», правило секции — AI_HANDOFF.md).
    for r in sections.get("Бэклог", []):
        if len(r) > 2 and r[2].strip().strip("*").strip().startswith("на ревью"):
            warnings.append(
                f"Бэклог: строка со статусом «на ревью» — перенести в секцию держателя "
                f"или сменить статус — {r[0][:50]}")
    # housekeeping-32: строка со статусом «принято»/«отменено» в рабочих секциях —
    # она не архивирована, а скопилась (26.10: 6 принятых строк жили в «На AgentA»).
    for section in (*HOLDERS, "Бэклог"):
        rows = sections.get(section, [])
        for r in rows:
            word = r[2].split(" —")[0].strip().split(" ")[0] if len(r) > 2 else ""
            if word in TERMINAL:
                warnings.append(
                    f"{section}: строка со статусом «{word}» на доске — закрытая переносится в "
                    f"docs/archive/AI_HANDOFF-ГГГГ-ММ.md тем же коммитом — {r[0][:50]}")
    return text


def check_tasks(tasks_dir, board_text, errors, warnings, archive_text=""):
    """Проверки постановок. «Автор ≠ ревьюер» — только для задач, висящих на доске
    (закрытые исторические постановки не трогаем). Остальные замечания — warnings."""
    if not os.path.isdir(tasks_dir):
        return
    no_fields, off_board = [], []
    for name in sorted(os.listdir(tasks_dir)):
        if not name.endswith(".md") or name == "README.md":
            continue
        path = os.path.join(tasks_dir, name)
        if not os.path.isfile(path):
            continue
        body = open(path, encoding="utf-8").read()
        # задача — на доске или в архиве, если упомянут любой её файл: постановка и findings
        # одной задачи (housekeeping-25-…, housekeeping-25-review-findings.md) — одна строка
        tid = re.match(r"([a-z][a-z-]*-\d{2})(?!\d)", name)
        on_board = name in board_text
        known = on_board or name in archive_text or (
            tid and re.search(re.escape(tid.group(1)) + r"(?!\d)", board_text + archive_text))
        for field in ("Автор", "Исполнитель"):
            if not re.search(rf"\*\*{field}:\*\*\s*\S", body):
                no_fields.append(f"{name} ({field})")
        if on_board:
            ma = re.search(r"\*\*Автор:\*\*\s*([A-Za-zА-Яа-я]+)", body)
            mi = re.search(r"\*\*Исполнитель:\*\*\s*([A-Za-zА-Яа-я]+)", body)
            rev = re.search(r"\*\*Ревьюер:\*\*\s*([^\n]+)", body)
            # «X — постановку; Y — результат»: постановку сверяем с автором, прочее —
            # с исполнителем; голое имя без уточнения — с автором.
            for seg in rev.group(1).split(";") if rev else []:
                rm = re.match(r"\s*([A-Za-zА-Яа-я]+)", seg)
                if not rm or rm.group(1).lower() == "владелец":
                    continue
                role = rm.group(1).lower()
                if "постановк" in seg or ("—" not in seg and "(" not in seg):
                    ref, what = ma, "постановку"
                else:
                    ref, what = mi, "результат"
                if ref and ref.group(1).strip().lower() == role:
                    errors.append(
                        f"tasks/{name}: {ref.group(1).strip()} и ревьюер «{what}» — одно лицо")
        elif not known:
            off_board.append(name)
    if no_fields:
        warnings.append(f"постановки без полей Автор/Исполнитель ({len(no_fields)}): "
                        + ", ".join(no_fields[:8]) + ("…" if len(no_fields) > 8 else ""))
    if off_board:
        warnings.append(f"постановок не на доске и не в архиве: {len(off_board)} — "
                        + ", ".join(off_board[:8]) + ("…" if len(off_board) > 8 else ""))


def board_task_statuses(board_text):
    """{имя файла постановки: слово статуса} по ссылкам из колонки «Где» доски."""
    out = {}
    for _, _, cells, header in iter_table_rows(board_text):
        if header or len(cells) < 3:
            continue
        status = cells[2].split(" —")[0].strip().strip("*").strip()
        for m in re.finditer(r"\]\(([^)]*\.md)\)", cells[1]):
            out[os.path.basename(m.group(1))] = status
    return out


def check_spec_authorship(tasks_dir, board_text, errors):
    """Решение 142 («постановка-first»): активную задачу с «Исполнитель: Devin» ставит
    DeepSeek или владелец. Автор вне белого списка либо отсутствие автора — ошибка.
    Постановки без полей и неактивные/закрытые задачи не трогаем (они — предупреждения
    из check_tasks, как требует AC3 постановки)."""
    if not os.path.isdir(tasks_dir):
        return
    statuses = board_task_statuses(board_text)
    for name in sorted(os.listdir(tasks_dir)):
        if not name.endswith(".md") or name == "README.md":
            continue
        if statuses.get(name) not in ("в работе", "на ревью"):
            continue
        body = open(os.path.join(tasks_dir, name), encoding="utf-8").read()
        mi = re.search(r"\*\*Исполнитель:\*\*\s*([A-Za-zА-Яа-я]+)", body)
        if not mi or mi.group(1).lower() != "devin":
            continue
        ma = re.search(r"\*\*Автор:\*\*\s*([A-Za-zА-Яа-я]+)", body)
        if not ma:
            errors.append(
                f"tasks/{name}: «Исполнитель: Devin» без «Автора» постановки — постановку пишет "
                "DeepSeek или владелец (решение 142); Devin даёт материал")
        elif ma.group(1).lower() not in SPEC_AUTHOR_ALLOWED:
            errors.append(
                f"tasks/{name}: «Автор» постановки {ma.group(1)} — не из белого списка "
                "DeepSeek/владелец (решение 142); Devin даёт материал")


CHAT_OPEN_MAX_DAYS = 2   # чат дольше рабочего дня заменяется новым (протокол, «Чаты»)
CHAT_TITLE_DATE_RE = re.compile(r"^(\d{4})-(\d{2})-(\d{2})\s*·")


def check_chats(path, today, warnings):
    """Открытые строки реестра чатов: старые и по две на трек и агента (housekeeping-45).
    Только предупреждения — брошенный чат check-board называет, закрывает владелец."""
    if not path or not os.path.isfile(path):
        return
    text = open(path, encoding="utf-8").read()
    open_rows = []
    for _, _, cells, header in iter_table_rows(text):
        if header or len(cells) < 4:
            continue
        dates, track, agent, title = cells[0], cells[1], cells[2], cells[3]
        if not dates.rstrip().endswith("…"):
            continue
        open_rows.append((track, agent, title))
        m = CHAT_TITLE_DATE_RE.match(title)
        if not m:
            warnings.append(f"chats.md: открытая строка без даты в названии — «{title}»")
            continue
        try:
            start = datetime.date(*map(int, m.groups()))
        except ValueError:
            warnings.append(f"chats.md: открытая строка с неверной датой в названии — «{title}»")
            continue
        age = (today - start).days
        if age > CHAT_OPEN_MAX_DAYS:
            warnings.append(
                f"chats.md: открытая строка {age} дн. (> {CHAT_OPEN_MAX_DAYS}) — брошенный чат или "
                f"забытая передача дел; закрывает владелец или чат по его слову (протокол, «Чаты») — «{title}»")
    groups = {}
    for track, agent, title in open_rows:
        groups.setdefault((track, agent), []).append(title)
    for (track, agent), titles in groups.items():
        if len(titles) > 1:
            names = "; ".join(f"«{t}»" for t in titles)
            warnings.append(
                f"chats.md: открытых строк трека {track} у {agent}: {len(titles)} — повод посмотреть, "
                f"не ошибка: параллельный чат законен, но новый чат мог начаться без передачи дел "
                f"старого — {names}")


def parse_today(s):
    if not s:
        return datetime.date.today()
    return datetime.datetime.strptime(s, "%d.%m.%Y").date()


LOG_MAX_LINES = 400    # см. docs/archive/README.md — «~400 строк»
LOG_MAX_AGE_DAYS = 1   # в журнале — сегодня и вчера; старше — в архив (housekeeping-27)
LOG_SECTION_RE = re.compile(r"^##\s+(\d{4})-(\d{2})-(\d{2})")


def check_log(repo, warnings):
    """Размер/возраст журнала — данные из docs/archive/README.md. Warning,
    а не error: архивация требует работы, прогон ронять не нужно."""
    path = os.path.join(repo, "docs/AI_LOG.md")
    if not os.path.isfile(path):
        return
    lines = open(path, encoding="utf-8").read().splitlines()
    if len(lines) > LOG_MAX_LINES:
        warnings.append(
            f"AI_LOG.md: {len(lines)} строк > {LOG_MAX_LINES} — пора в архив: "
            "старые секции удаляются — они в git-истории (модель владельца)")
    dates = [datetime.date(*map(int, m.groups()))
             for m in map(LOG_SECTION_RE.match, lines) if m]
    if dates:
        oldest = min(dates)
        age = (datetime.date.today() - oldest).days
        if age > LOG_MAX_AGE_DAYS:
            warnings.append(
                f"AI_LOG.md: старейшая секция {oldest} — {age} дн. > "
                f"{LOG_MAX_AGE_DAYS} — пора в архив: "
                "старые секции удаляются — они в git-истории (модель владельца)")


# WORKTREES-3: грамматика маркера владения «<агент> (<leaf>)» — зеркало
# scripts/testing/lib/board-parse.mjs. Держать синхронно: две реализации
# проверяют одну доску.
TRACK_LEAF_RE = re.compile(r"^kg-(devin|deepseek)-[a-z0-9][a-z0-9-]{0,39}$")
CANONICAL_LEAF = {
    "Devin": "knowledge-graph-ai-agents",
    "DeepSeek": "knowledge-graph-review",
}
HOLDER_NAME_RE = re.compile(r"^(Devin|DeepSeek|владелец)(?=[\s:·—(]|$)")
HOLDER_PREFIX_RE = re.compile(r"^(после\s+)?1\.0\s*·\s*")


def holder_leaf_of(cells):
    """Leaf маркера держателя строки или None (нет маркера / невалиден).
    Невалидный маркер — чужой канонический leaf, чужой track-префикс,
    произвольный текст в скобках — владением не считается вовсе."""
    if len(cells) < 3:
        return None
    cell = cells[2].replace("**", "")
    dash = cell.find("—")
    if dash == -1:
        return None
    rest = HOLDER_PREFIX_RE.sub("", cell[dash + 1:].strip())
    m = HOLDER_NAME_RE.match(rest)
    if not m:
        return None
    agent = m.group(1)
    tail = rest[m.end():].lstrip()
    if not tail.startswith("("):
        return None
    pm = re.match(r"^\(([^()]*)\)", tail)
    if not pm:
        return None
    leaf = pm.group(1).strip()
    if CANONICAL_LEAF.get(agent) == leaf:
        return leaf
    tm = TRACK_LEAF_RE.match(leaf)
    if not tm:
        return None
    prefix_agent = "Devin" if tm.group(1) == "devin" else "DeepSeek"
    return leaf if prefix_agent == agent else None


# Нетерминальные статусы рабочих секций — строка держит работу, её worktree жив.
ACTIVE_STATUSES = ("в работе", "на ревью", "отклонено")


def active_holder_leaves(board_text):
    """Множество leaf-ов маркеров держателей активных строк доски."""
    leaves = set()
    for _, _, cells, header in iter_table_rows(board_text):
        if header or len(cells) < 4:
            continue
        status_word = cells[2].split(" —")[0].strip().strip("*").strip()
        if status_word not in ACTIVE_STATUSES:
            continue
        leaf = holder_leaf_of(cells)
        if leaf:
            leaves.add(leaf)
    return leaves


def check_worktrees(repo, board_text, warnings):
    try:
        out = subprocess.run(
            ["git", "-C", repo, "worktree", "list", "--porcelain"],
            capture_output=True, text=True, check=True,
        ).stdout
    except Exception:
        return
    # М11 (hk-50): сверка всех папок агентов. Корневые папки
    # без суффикса «-<трек>» трека не имеют — пропускаются.
    # WORKTREES-3: соответствие — по holder-маркеру активной строки
    # (точный leaf), а не по случайной подстроке текста доски; worktree без
    # такой строки — кандидат на уборку. Канонические каталоги
    # knowledge-graph-ai-agents/-review — постоянные дома агентов, строки
    # на доске не требуют.
    AGENT_WT = ("kg-devin-", "kg-deepseek-")
    leaves = active_holder_leaves(board_text)
    for line in out.splitlines():
        if not line.startswith("worktree "):
            continue
        name = os.path.basename(line[9:])
        prefix = next((p for p in AGENT_WT if name.startswith(p)), None)
        if not prefix:
            continue
        if name not in leaves:
            warnings.append(
                f"worktree {name}: нет активной строки с маркером «({name})» на доске — "
                "кандидат на уборку (AGENT-WORKTREE-CLEANUP-1)")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--repo", default=".")
    p.add_argument("repo_pos", nargs="?", default=None, help="позиционная форма --repo")
    p.add_argument("--board-file")
    p.add_argument("--base-file")
    p.add_argument("--strict-lost", action="store_true")
    p.add_argument("--integrity-only", action="store_true")
    p.add_argument("--log-file")
    p.add_argument("--log-base-file")
    p.add_argument("--log-archive-file")
    p.add_argument("--board-archive-file")
    p.add_argument("--chats-file")
    p.add_argument("--today", help="сегодня, ДД.ММ.ГГГГ (тесты)")
    args = p.parse_args()
    if args.repo_pos and args.repo == ".":
        args.repo = args.repo_pos
    repo = os.path.abspath(args.repo)
    board = args.board_file or os.path.join(repo, "docs/AI_HANDOFF.md")
    errors, warnings = [], []

    if not os.path.isfile(board):
        print(f"check-board: нет файла {board}")
        return 1
    board_text = open(board, encoding="utf-8").read()
    stale = tool_freshness(__file__)
    if stale:
        warnings.append("check-board.py устарел: " + stale)
    check_shape(board_text, errors)
    if args.base_file:
        base_text = open(args.base_file, encoding="utf-8").read()
        tracks = os.path.join(repo, "docs/AI_TRACKS.md")
        tracks_text = open(tracks, encoding="utf-8").read() if os.path.isfile(tracks) else ""
        barch = (open(args.board_archive_file, encoding="utf-8").read()
                 if args.board_archive_file and os.path.isfile(args.board_archive_file)
                 else ("" if args.board_file else read_board_archive(repo)))
        check_lost(base_text, board_text, tracks_text, args.strict_lost, errors, warnings, barch)
        check_status_changed(base_text, board_text, args.strict_lost, errors, warnings)
    if args.log_file and args.log_base_file:
        archive = (open(args.log_archive_file, encoding="utf-8").read()
                   if args.log_archive_file and os.path.isfile(args.log_archive_file) else "")
        log_base = open(args.log_base_file, encoding="utf-8").read()
        log_text = open(args.log_file, encoding="utf-8").read()
        check_log_placement(log_base, log_text, args.strict_lost, errors, warnings, archive)
        check_log_length(log_base, log_text, warnings)
    if not args.integrity_only:
        check_board(board_text, errors, warnings)
        check_tasks(os.path.join(repo, "docs/tasks"), board_text, errors, warnings, read_board_archive(repo))
        check_spec_authorship(os.path.join(repo, "docs/tasks"), board_text, errors)
        check_log(repo, warnings)
        check_worktrees(repo, board_text, warnings)
        check_chats(args.chats_file or os.path.join(repo, "docs/chats.md"),
                    parse_today(args.today), warnings)
    elif args.chats_file:
        check_chats(args.chats_file, parse_today(args.today), warnings)
    if args.integrity_only and not errors and not warnings:
        return 0   # pre-commit: молчит, когда всё чисто

    for w in warnings:
        print(f"check-board: warning — {w}")
    for e in errors:
        print(f"check-board: ERROR — {e}")
    if errors:
        print(f"check-board: {len(errors)} errors, {len(warnings)} warnings")
        return 1
    print(f"check-board: OK ({len(warnings)} warnings)")
    return 0


def utf8_stdio():
    """Вывод — всегда UTF-8. На Windows вывод в канал идёт в кодировке локали (cp1251), а в
    отчётах «→», «≥», «⚠» — print падал с UnicodeEncodeError (ревью AgentA, housekeeping-25, 27.10)."""
    for s in (sys.stdout, sys.stderr):
        enc = (getattr(s, 'encoding', '') or '').lower().replace('-', '')
        if enc != 'utf8' and hasattr(s, 'reconfigure'):
            try:
                s.reconfigure(encoding='utf-8')
            except (ValueError, OSError):
                pass


if __name__ == "__main__":
    utf8_stdio()
    sys.exit(main())
