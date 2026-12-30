#!/usr/bin/env python3
"""test_protected_control.py — базовые фикстуры reference harness Б1 без живого стенда.
Проверяют машиночитаемый контракт, который live control потом исполняет на kg-test."""

import json
import os
import shutil
import tempfile
import unittest

import sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import protected_control as pc  # noqa: E402
import protected_snapshot as ps  # noqa: E402


class TestProtectedControlContract(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="protected-control-test-")

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def test_manifest_is_loadable_and_explicitly_empty_non_note_lists(self):
        path = os.path.join(self.tmp, "ownership-manifest.json")
        digest = pc.write_manifest(path, "run-1", ["b-note", "a-note"])
        self.assertEqual(len(digest), 64)
        got = ps.load_manifest(path)
        self.assertEqual(got["notes"], {"a-note", "b-note"})
        self.assertEqual(got["links"], set())
        self.assertEqual(got["link_suppressions"], set())
        with open(path, encoding="utf-8") as f:
            raw = json.load(f)
        self.assertEqual(raw["notes"], ["a-note", "b-note"], "id сортируются для воспроизводимого diff")
        with open(path, "rb") as f:
            self.assertNotIn(bytes((13, 10)), f.read(), "evidence JSON пишется LF, как требует .gitattributes")

    def test_start_record_carries_manifest_ref_and_before_snapshot_hash(self):
        rec = pc.start_record(
            "run-1", "abc1234", "../ownership-manifest.json", "m" * 64,
            "protected-before.jsonl", "p" * 64, "green",
        )
        for key in ("type", "run", "tests", "build", "order", "registry", "changes", "ts"):
            self.assertIn(key, rec)
        self.assertEqual(rec["ownership_manifest_ref"]["path"], "../ownership-manifest.json")
        self.assertEqual(rec["ownership_manifest_ref"]["sha256"], "m" * 64)
        before = rec["protected_snapshots"]["before"]
        self.assertEqual(before["path"], "protected-before.jsonl")
        self.assertEqual(before["projection_sha256"], "p" * 64)
        self.assertFalse(rec["dry"])
        self.assertEqual(len(rec["registry"][0]["hash"]), 64, "registry.hash покрывает harness и helpers, а не строковую метку")

    def test_run_cmd_forces_utf8_child_python_output(self):
        """Live evidence хранит stdout preflight/scanner; на Windows ребёнок без
        PYTHONIOENCODING печатает cp1251 и UTF-8 decode родителя даёт replacement chars."""
        rc, stdout, stderr = pc.run_cmd([
            sys.executable, "-c", "print('стенд готов')"
        ])
        self.assertEqual(rc, 0, stderr)
        self.assertIn("стенд готов", stdout)

    def test_final_case_uses_canonical_snapshot_reqs_and_derived_actual(self):
        refs = [
            {"src": "БД", "req": "verify/protected-snapshot/before", "value": "protected-before.jsonl", "projection_sha256": "a" * 64},
            {"src": "БД", "req": "verify/protected-snapshot/after", "value": "protected-after.jsonl", "projection_sha256": "b" * 64},
        ]
        rec = pc.final_case_record(
            "run-1", "abc1234", "green",
            {"embedding_rows": 2, "gamma_pair_links": 1, "http": "owned import", "scanner_rc": 0, "unexpected": 0},
            refs, {"protected": {"status": "checked"}}, "scanner green", True, 7,
        )
        self.assertEqual(rec["id"], pc.CASE_ID)
        self.assertEqual(rec["case"], "контроль")
        self.assertEqual(rec["verdict"], "confirmed")
        self.assertEqual(rec["attempts"], 7)
        self.assertIn("embedding_rows=2", rec["actual"])
        self.assertIn("scanner rc=0", rec["actual"])
        self.assertEqual([r["req"] for r in rec["ref"]], [
            "verify/protected-snapshot/before", "verify/protected-snapshot/after"
        ])
        self.assertEqual(rec["scanner_protected_status"], "checked")


if __name__ == "__main__":
    unittest.main()
