#!/usr/bin/env python3
"""Regression tests for the control-byte scan in lint-scripts.py (FB-54).

Run: python scripts/devops/test_lint_scripts.py
"""

import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

LINT = Path(__file__).with_name("lint-scripts.py")
spec = importlib.util.spec_from_file_location("lint_scripts", LINT)
lint = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lint)

BACKSPACE = bytes([8])
BACKSLASH = bytes([92])
CRLF = bytes([13, 10])
LF = bytes([10])
TAB = bytes([9])


class TestControlByteScan(unittest.TestCase):
    def test_clean_file_has_no_hits(self):
        with tempfile.TemporaryDirectory() as td:
            f = Path(td) / "ok.ps1"
            f.write_bytes(
                b"# clean" + CRLF + b"$path = 'a" + BACKSLASH + b"b'" + CRLF
            )
            self.assertEqual(lint.find_control_bytes(f), [])

    def test_backspace_in_path_is_caught(self):
        """The FB-54 fixture: a backspace byte where backslash+b belongs."""
        with tempfile.TemporaryDirectory() as td:
            f = Path(td) / "infected.ps1"
            f.write_bytes(
                b'& "$PSScriptRoot'
                + BACKSLASH + b"scripts"
                + BACKSLASH + b"devops"
                + BACKSPACE + b'ackup-x.ps1"' + CRLF
            )
            hits = lint.find_control_bytes(f)
            self.assertEqual(len(hits), 1)
            self.assertEqual(hits[0][1], 8)

    def test_tab_lf_cr_are_legitimate(self):
        with tempfile.TemporaryDirectory() as td:
            f = Path(td) / "ws.ps1"
            f.write_bytes(
                b"if ($x) {" + CRLF + TAB + b"Write-Host 'fine'" + LF + b"}" + LF
            )
            self.assertEqual(lint.find_control_bytes(f), [])

    def test_scan_reports_real_repo_scripts_clean(self):
        """The repository itself must be clean post-fix — this is the standing
        regression for FB-54: if a control byte ever lands in any repo script
        again, this test reddens."""
        rc = lint.run_control_byte_scan(lint.project_root() / "scripts")
        self.assertEqual(rc, 0)


if __name__ == "__main__":
    unittest.main(verbosity=2)
