#!/usr/bin/env python3
"""Тесты check-board.py: каждая проверка — красный и зелёный случай."""
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "check-board.py")

TODAY = "2026-11-29"

BOARD = """# Доска

## На Devin

| Что | Где | Статус | Обновлено |
|---|---|---|---|
| **TASK-1:** задача | [`tasks/TASK-1-x.md`](tasks/TASK-1-x.md) | **на ревью** — Devin | 2026-11-29 |
"""

SPEC_OK = """# TASK-1

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
"""

SPEC_SELF = """# TASK-1

**Автор:** Devin
**Исполнитель:** Devin
**Ревьюер:** Devin — результат
"""

SPEC_NOFIELDS = "# TASK-1\n\nТекст постановки без полей.\n"

LOG_BASE = """# Журнал

| Дата | Агент | Задача | Статус | Коммит |
|---|---|---|---|---|
| 2026-11-20 | Devin | старая работа | на ревью | abc |
| 2026-10-01 | Devin | давняя работа | принято | def |
"""

NEW_ROW = "| 2026-11-29 | DeepSeek | новая работа | на ревью | этот коммит |"


class CheckBoardTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.repo = os.path.join(self.d, "repo")
        os.makedirs(os.path.join(self.repo, "docs", "tasks"))
        self._write("docs/AI_HANDOFF.md", BOARD)

    def _write(self, rel, text):
        p = os.path.join(self.repo, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        open(p, "w", encoding="utf-8", newline="\n").write(text)

    def run_cb(self, log_text=None, log_base=None):
        argv = [sys.executable, SCRIPT, "--repo", self.repo, "--today", TODAY]
        if log_text is not None:
            self._write("docs/AI_LOG.md", log_text)
        if log_base is not None:
            self._write("base-log.md", log_base)
            argv += ["--log-base-file", os.path.join(self.repo, "base-log.md")]
        return subprocess.run(argv, capture_output=True, text=True, encoding="utf-8")

    # 1. автор ≠ ревьюер
    def test_self_review_is_error(self):
        self._write("docs/tasks/TASK-1-x.md", SPEC_SELF)
        r = self.run_cb()
        self.assertEqual(r.returncode, 1)
        self.assertIn("одно лицо", r.stdout)

    def test_other_reviewer_passes(self):
        self._write("docs/tasks/TASK-1-x.md", SPEC_OK)
        r = self.run_cb()
        self.assertEqual(r.returncode, 0, r.stdout)

    def test_missing_fields_is_warning_not_error(self):
        self._write("docs/tasks/TASK-1-x.md", SPEC_NOFIELDS)
        r = self.run_cb()
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertIn("без полей", r.stdout)

    # 2. журнал сверху
    def test_new_row_at_top_passes(self):
        head = "| Дата | Агент | Задача | Статус | Коммит |\n|---|---|---|---|---|\n"
        log = LOG_BASE.replace(head, head + NEW_ROW + "\n")
        r = self.run_cb(log_text=log, log_base=LOG_BASE)
        self.assertEqual(r.returncode, 0, r.stdout)

    def test_new_row_below_old_is_error(self):
        log = LOG_BASE + NEW_ROW + "\n"
        r = self.run_cb(log_text=log, log_base=LOG_BASE)
        self.assertEqual(r.returncode, 1)
        self.assertIn("пишется сверху", r.stdout)

    # 3. записи не пропадают
    def test_young_row_deleted_is_error(self):
        log = LOG_BASE.replace("| 2026-11-20 | Devin | старая работа | на ревью | abc |\n", "")
        r = self.run_cb(log_text=log, log_base=LOG_BASE)
        self.assertEqual(r.returncode, 1)
        self.assertIn("удалена или изменена", r.stdout)

    def test_old_row_deleted_passes(self):
        log = LOG_BASE.replace("| 2026-10-01 | Devin | давняя работа | принято | def |\n", "")
        r = self.run_cb(log_text=log, log_base=LOG_BASE)
        self.assertEqual(r.returncode, 0, r.stdout)


if __name__ == "__main__":
    unittest.main()
