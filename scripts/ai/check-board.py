#!/usr/bin/env python3
"""Линт доски и журнала Knowledge Graph (OVERLAY-1, этап 8 — перенос из выгрузки).

Три проверки, которых не было в check-board-limits.mjs:

1. «Автор ≠ ревьюер» — для задач на доске, чья постановка несёт поля
   **Автор:**/**Исполнитель:**/**Ревьюер:**: ревьюер не совпадает с автором
   постановки (для сегмента «X — постановку») или с исполнителем (для «X — результат»
   и голого имени). Постановки без полей — предупреждение счётчиком, не ошибка:
   поля появляются в новых постановках по протоколу.
2. «Журнал пишется сверху» — новые строки docs/AI_LOG.md идут сразу после шапки
   таблицы, выше всех строк прежней версии. Правка старой записи запрещена.
3. «Записи не пропадают» — строка журнала моложе JOURNAL_PROTECT_DAYS по дате
   в первой колонке не исчезает. Старые строки удалять можно: у нас ротация —
   сокращение в историю git (шапка AI_LOG.md), архивного файла нет — это
   отличие от выгрузки зафиксировано в OVERLAY-1.

Запуск: python scripts/ai/check-board.py [--repo PATH] [--base-file F] [--log-base F]
Код 1 — ошибки; предупреждения печатаются, но не роняют прогон.
"""
import argparse
import datetime
import difflib
import os
import re
import subprocess
import sys
import io

if hasattr(sys.stdout, "buffer"):
    sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")

JOURNAL_PROTECT_DAYS = 14
AGENTS = ("Devin", "DeepSeek")

ap = argparse.ArgumentParser()
ap.add_argument("repo_pos", nargs="?", default=None)
ap.add_argument("--repo", default=None)
ap.add_argument("--board-file", default=None)
ap.add_argument("--log-file", default=None)
ap.add_argument("--log-base-file", default=None, help="прежняя версия журнала (HEAD); без неё проверки 2-3 пропускаются")
ap.add_argument("--today", default=None, help="YYYY-MM-DD для тестов")
args = ap.parse_args()

repo = os.path.abspath(args.repo or args.repo_pos or ".")
board_path = args.board_file or os.path.join(repo, "docs", "AI_HANDOFF.md")
log_path = args.log_file or os.path.join(repo, "docs", "AI_LOG.md")
today = (datetime.date.fromisoformat(args.today) if args.today else datetime.date.today())

errors, warnings = [], []

board_text = open(board_path, encoding="utf-8").read() if os.path.isfile(board_path) else ""

# --- 1. Автор ≠ ревьюер -------------------------------------------------------
tasks_dir = os.path.join(repo, "docs", "tasks")
no_fields = []
if os.path.isdir(tasks_dir):
    for name in sorted(os.listdir(tasks_dir)):
        if not name.endswith(".md") or name in ("README.md",):
            continue
        path = os.path.join(tasks_dir, name)
        if not os.path.isfile(path):
            continue
        # задача на доске — её файл или findings того же идентификатора упомянут
        m_id = re.match(r"([A-Za-z][A-Za-z0-9-]*?-\d+)(?![\d])", name)
        on_board = name in board_text or (
            m_id and re.search(re.escape(m_id.group(1)) + r"(?!\d)", board_text))
        if not on_board:
            continue
        body = open(path, encoding="utf-8").read()
        ma = re.search(r"\*\*Автор:\*\*\s*([A-Za-zА-Яа-я]+)", body)
        mi = re.search(r"\*\*Исполнитель:\*\*\s*([A-Za-zА-Яа-я]+)", body)
        rev = re.search(r"\*\*Ревьюер:\*\*\s*([^\n]+)", body)
        if not ma and not mi:
            no_fields.append(name)
            continue
        for seg in rev.group(1).split(";") if rev else []:
            rm = re.match(r"\s*([A-Za-zА-Яа-я]+)", seg)
            if not rm or rm.group(1).lower() in ("владелец",):
                continue
            role = rm.group(1)
            if role not in AGENTS:
                continue
            if "постановк" in seg:
                ref, what = ma, "постановку"
            else:
                ref, what = mi, "результат"
            if ref and ref.group(1).strip() == role:
                errors.append(
                    f"tasks/{name}: {role} и ревьюер ({what}) — одно лицо; "
                    "кто пишет — тот не проверяет")
if no_fields:
    warnings.append(f"постановки на доске без полей Автор/Исполнитель ({len(no_fields)}): "
                    + ", ".join(no_fields[:6]) + ("…" if len(no_fields) > 6 else ""))

# --- 2-3. Журнал: сверху, правки и пропавшие записи ----------------------------
def git_show_head(path_rel):
    try:
        return subprocess.run(
            ["git", "-C", repo, "show", f"HEAD:{path_rel}"],
            capture_output=True, text=True, encoding="utf-8").stdout
    except Exception:
        return ""

if args.log_base_file:
    base_text = open(args.log_base_file, encoding="utf-8").read()
else:
    base_text = git_show_head("docs/AI_LOG.md")

if base_text and os.path.isfile(log_path):
    text = open(log_path, encoding="utf-8").read()
    a, b = base_text.splitlines(), text.splitlines()
    ops = difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes()

    row_re = re.compile(r"^\|\s*(\d{4}-\d{2}-\d{2})\s*\|")
    removed_rows = set()
    added_rows = set()
    for op, i1, i2, j1, j2 in ops:
        if op in ("delete", "replace"):
            for i in range(i1, i2):
                if row_re.match(a[i]):
                    removed_rows.add(a[i].strip())
        if op in ("insert", "replace"):
            for j in range(j1, j2):
                if row_re.match(b[j]):
                    added_rows.add(b[j].strip())

    # правка старой записи: строка удалена и очень похожая добавлена — не перенос
    # (упрощённо: удалённая строка моложе порога, которой нет среди добавленных, — пропажа)
    floor = today - datetime.timedelta(days=JOURNAL_PROTECT_DAYS)
    for line in sorted(removed_rows - added_rows):
        m = row_re.match(line)
        if m and datetime.date.fromisoformat(m.group(1)) >= floor:
            errors.append(
                f"AI_LOG.md: запись моложе {JOURNAL_PROTECT_DAYS} дней удалена или изменена: "
                f"«{line[:70]}» — записи журнала не правятся задним числом")

    # журнал сверху: добавленные строки-записи не должны стоять ниже первой
    # унаследованной записи прежней версии
    first_kept_idx = None
    for j, line in enumerate(b):
        if row_re.match(line) and line.strip() not in added_rows:
            first_kept_idx = j
            break
    if first_kept_idx is not None:
        for j in range(first_kept_idx + 1, len(b)):
            if row_re.match(b[j]) and b[j].strip() in added_rows:
                errors.append(
                    f"AI_LOG.md, стр. {j + 1}: новая запись ниже старых — журнал пишется сверху, "
                    f"сразу после шапки таблицы: «{b[j].strip()[:70]}»")
                break

print(f"check-board: {'OK' if not errors else 'FAIL'}"
      f" (ошибок {len(errors)}, предупреждений {len(warnings)})")
for e in errors:
    print("check-board ERROR:", e)
for w in warnings:
    print("check-board warning:", w)
sys.exit(1 if errors else 0)
