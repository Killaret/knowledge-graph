#!/usr/bin/env python3
"""test_protected_snapshot.py — фикстуры формата и чистой логики парных снимков
VERIFY-PROFILE-1 (решение 160). Живой docker здесь не нужен: захват psql отделён
от канонизации, сравнения и контроля хеша."""

import json
import os
import shutil
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

sys_path = os.path.dirname(os.path.abspath(__file__))
import sys
sys.path.insert(0, sys_path)

import protected_snapshot as ps  # noqa: E402


def note(oid, title="title", content="content", deleted_at=None, metadata=None):
    return {
        "id": oid,
        "title": title,
        "content": content,
        "type": "star",
        "metadata": {} if metadata is None else metadata,
        "deleted_at": deleted_at,
    }


def link(oid, source="n1", target="n2", weight=1.0, deleted_at=None):
    return {
        "id": oid,
        "source_note_id": source,
        "target_note_id": target,
        "link_type": "reference",
        "source_type": "user",
        "weight": weight,
        "metadata": {},
        "deleted_at": deleted_at,
    }


def suppression(oid):
    return {"id": oid, "note_a_id": "n1", "note_b_id": "n2", "link_type": None}


def projection(notes=None, links=None, suppressions=None):
    return {
        "notes": notes or [],
        "links": links or [],
        "link_suppressions": suppressions or [],
    }


def manifest(notes=None, links=None, suppressions=None):
    return {
        "notes": set(notes or []),
        "links": set(links or []),
        "link_suppressions": set(suppressions or []),
    }


class TempSnapshots(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="protected-snapshot-test-")

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def path(self, name):
        return os.path.join(self.tmp, name)

    def write(self, name, proj):
        path = self.path(name)
        ps.write_snapshot(path, proj)
        return ps.read_snapshot(path)


class TestSnapshotFormat(TempSnapshots):
    def test_roundtrip_hash_ignores_capture_time_and_key_order(self):
        """Хеш содержательный: время захвата и порядок ключей JSON не меняют его."""
        proj = projection(notes=[note("n1", metadata=None)], links=[link("l1")], suppressions=[suppression("s1")])
        first_path = self.path("first.jsonl")
        second_path = self.path("second.jsonl")
        h1 = ps.write_snapshot(first_path, proj)
        h2 = ps.write_snapshot(second_path, proj)
        self.assertEqual(h1, h2)
        first = ps.read_snapshot(first_path)
        self.assertEqual(first["projection_sha256"], h1)
        self.assertEqual(first["keyed"]["notes"]["n1"]["title"], "title")
        self.assertEqual(first["lines"]["notes"]["n1"], 2, "первая строка данных — line 2 после заголовка")
        with open(first_path, "rb") as f:
            self.assertNotIn(bytes((13, 10)), f.read(), "snapshot JSONL пишется LF, как требует .gitattributes")

    def test_hash_mismatch_is_broken_snapshot(self):
        path = self.path("broken.jsonl")
        ps.write_snapshot(path, projection(notes=[note("n1")]))
        with open(path, encoding="utf-8") as f:
            lines = f.readlines()
        lines[1] = lines[1].replace("title", "changed", 1)
        with open(path, "w", encoding="utf-8") as f:
            f.writelines(lines)
        with self.assertRaisesRegex(ValueError, "projection_sha256"):
            ps.read_snapshot(path)

    def test_unknown_derived_table_is_ignored_not_compared(self):
        """Адверсариальная фикстура решения 160: строка note_embeddings в файле не входит
        ни в хеш, ни в сравнение — производные не становятся чужими объектами."""
        path = self.path("with-derived.jsonl")
        digest = ps.write_snapshot(path, projection(notes=[note("n1")]))
        with open(path, "a", encoding="utf-8") as f:
            f.write(json.dumps({"table": "note_embeddings", "row": {"id": "emb1", "note_id": "n1"}}, ensure_ascii=False) + "\n")
        snap = ps.read_snapshot(path)
        self.assertEqual(snap["projection_sha256"], digest, "производная строка не должна менять содержательный хеш")
        self.assertEqual(snap["ignored_tables"], {"note_embeddings": 1})
        diffs = ps.compare_snapshots(snap, snap, manifest())
        self.assertEqual(diffs, [])

    def test_duplicate_id_is_rejected(self):
        with self.assertRaisesRegex(ValueError, "дублирующийся id"):
            ps.write_snapshot(self.path("dup.jsonl"), projection(notes=[note("n1"), note("n1")]))

    def test_naive_captured_at_is_rejected(self):
        """Порядок before/after проверяется по времени с поясом; naive timestamp — битый provenance."""
        path = self.path("naive-time.jsonl")
        ps.write_snapshot(path, projection(notes=[note("n1")]))
        with open(path, encoding="utf-8") as f:
            lines = f.readlines()
        header = json.loads(lines[0])
        header["captured_at"] = "2026-12-30T10:00:00"
        lines[0] = ps.canonical_json(header) + "\n"
        with open(path, "w", encoding="utf-8") as f:
            f.writelines(lines)
        with self.assertRaisesRegex(ValueError, "часового пояса"):
            ps.read_snapshot(path)

    def test_non_object_jsonl_rows_are_rejected(self):
        """Валидный JSON не-объект — тоже битый снимок: scanner не имеет права
        упасть на `.get` или трактовать форму как строку данных."""
        cases = ((0, "null"), (0, "[]"), (1, "null"), (1, "[]"), (1, "123"))
        for case_no, (line_index, payload) in enumerate(cases, 1):
            with self.subTest(line_index=line_index, payload=payload):
                path = self.path(f"non-object-{case_no}.jsonl")
                ps.write_snapshot(path, projection(notes=[note("n1")]))
                with open(path, encoding="utf-8") as f:
                    lines = f.readlines()
                lines[line_index] = payload + "\n"
                with open(path, "w", encoding="utf-8") as f:
                    f.writelines(lines)
                with self.assertRaisesRegex(ValueError, "не объект"):
                    ps.read_snapshot(path)

    def test_non_string_table_is_rejected_not_used_as_dict_key(self):
        """Adversarial случай той же формы: объектная JSONL-строка с table=list
        не должна падать TypeError при учёте неизвестных таблиц."""
        path = self.path("bad-table-shape.jsonl")
        ps.write_snapshot(path, projection(notes=[note("n1")]))
        with open(path, "a", encoding="utf-8") as f:
            f.write(json.dumps({"table": ["notes"], "row": {"id": "bad"}}, ensure_ascii=False) + "\n")
        with self.assertRaisesRegex(ValueError, "table"):
            ps.read_snapshot(path)


class TestCompare(TempSnapshots):
    def test_modified_deleted_added_outside_manifest_are_diffs(self):
        before = self.write("before.jsonl", projection(
            notes=[note("keep"), note("modified"), note("deleted")],
            links=[link("link-deleted")],
            suppressions=[suppression("supp")],
        ))
        after_rows = projection(
            notes=[note("keep"), note("modified", content="changed"), note("added")],
            links=[],
            suppressions=[suppression("supp")],
        )
        after = self.write("after.jsonl", after_rows)
        diffs = ps.compare_snapshots(before, after, manifest())
        got = {(d["table"], d["id"], d["action"]) for d in diffs}
        self.assertIn(("notes", "modified", "modified"), got)
        self.assertIn(("notes", "deleted", "deleted"), got)
        self.assertIn(("notes", "added", "added"), got)
        self.assertIn(("links", "link-deleted", "deleted"), got)
        modified = next(d for d in diffs if d["id"] == "modified")
        self.assertEqual(modified["fields"], ["content"])
        self.assertGreater(modified["ref_line"], 1)
        self.assertNotIn(("notes", "keep", "modified"), got)
        self.assertNotIn(("link_suppressions", "supp", "modified"), got)

    def test_manifest_owns_changes_regardless_of_name_prefix(self):
        """Префикс не владение: e2e-объект вне манифеста краснеет, а объект без e2e
        в манифесте — нет. Мутация «манифест заменён префиксом» краснит этот тест."""
        before = self.write("before.jsonl", projection(notes=[
            note("ordinary-id", title="ordinary"),
            note("e2e-looking-id", title="e2e"),
        ]))
        after = self.write("after.jsonl", projection(notes=[
            note("ordinary-id", title="ordinary changed"),
            note("e2e-looking-id", title="e2e changed"),
        ]))
        diffs = ps.compare_snapshots(before, after, manifest(notes=["ordinary-id"]))
        self.assertEqual([(d["id"], d["action"]) for d in diffs], [("e2e-looking-id", "modified")])

    def test_soft_delete_is_modified_protected_content(self):
        before = self.write("before.jsonl", projection(links=[link("l1")]))
        after = self.write("after.jsonl", projection(links=[link("l1", deleted_at="2026-12-30T00:00:00Z")]))
        diffs = ps.compare_snapshots(before, after, manifest())
        self.assertEqual(len(diffs), 1)
        self.assertEqual(diffs[0]["action"], "modified")
        self.assertEqual(diffs[0]["fields"], ["deleted_at"])


class TestProtectedQueries(unittest.TestCase):
    def test_links_query_excludes_gamma_but_keeps_legacy_null_manual_links(self):
        """SQL-контракт решения 160: gamma — производный фон вне проекции,
        а legacy NULL остаётся ручной защищённой связью. Это не текстовая
        тавтология: ослабление WHERE на живом снимке сделало бы gamma чужими."""
        normalized = " ".join(ps.PROTECTED_QUERIES["links"].split()).lower()
        self.assertIn("where source_type <> 'gamma' or source_type is null", normalized)

    def test_capture_queries_are_fixed_read_only_selects(self):
        for table, sql in ps.PROTECTED_QUERIES.items():
            normalized = " ".join(sql.split()).lower()
            self.assertTrue(normalized.startswith("select "), table)
            self.assertNotIn(";", normalized[:-1], table)


class TestDockerCapture(unittest.TestCase):
    def test_docker_stdout_is_utf8_bytes_not_windows_locale(self):
        """Регрессия живой проверки 2026-12-30: text=True на Windows читает вывод docker
        в cp1251 и молча ломает кириллицу; первичный снимок обязан декодировать UTF-8 явно."""
        row = note("n1", title="Канарейка", content="граф знаний")
        payload = (json.dumps(row, ensure_ascii=False) + "\n").encode("utf-8")
        with mock.patch.object(ps.subprocess, "run") as run:
            run.return_value = SimpleNamespace(returncode=0, stdout=payload, stderr=b"")
            rows = ps.docker_pg_jsonlines("kg-test-postgres", "kb_user", "knowledge_test", "SELECT")
        self.assertEqual(rows[0]["title"], "Канарейка")
        self.assertEqual(rows[0]["content"], "граф знаний")
        kwargs = run.call_args.kwargs
        self.assertNotIn("text", kwargs, "locale-dependent decoding запрещён уроком copy-contour")
        command = run.call_args.args[0]
        self.assertTrue(any("default_transaction_read_only=on" in part for part in command),
                        command)


class TestManifest(TempSnapshots):
    def test_manifest_requires_three_id_lists(self):
        bad_path = self.path("bad-manifest.json")
        with open(bad_path, "w", encoding="utf-8") as f:
            json.dump({"kind": "verify-run-manifest", "notes": []}, f)
        with self.assertRaisesRegex(ValueError, "links"):
            ps.load_manifest(bad_path)

    def test_manifest_loads_sets(self):
        path = self.path("manifest.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({
                "kind": "verify-run-manifest",
                "version": 1,
                "run": "fixture",
                "notes": ["n1"],
                "links": ["l1"],
                "link_suppressions": [],
            }, f)
        got = ps.load_manifest(path)
        self.assertEqual(got["notes"], {"n1"})
        self.assertEqual(got["links"], {"l1"})
        self.assertEqual(got["link_suppressions"], set())


if __name__ == "__main__":
    unittest.main()
