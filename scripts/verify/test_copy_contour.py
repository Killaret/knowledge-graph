#!/usr/bin/env python3
"""Тесты copy-contour.py — скан обезличенности, изоляция имён/портов/mounts.

Контрольная логика — чистая и проверяется без живого docker; живое восстановление
фикстуры — отдельное доказательство прогона, не unit-тест.
"""
import json, os, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import copy_contour as cc  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))
FIXTURE_SQL = os.path.join(REPO, "docs", "verify", "env", "copy-fixture.sql")


def write_tmp(text):
    fd, path = tempfile.mkstemp(suffix=".sql")
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write(text)
    return path


class TestScanDump(unittest.TestCase):
    def test_fixture_dump_is_clean(self):
        ok, findings, stats = cc.scan_dump(FIXTURE_SQL)
        self.assertTrue(ok, f"штатная фикстура обязана проходить: {findings}")
        # счёт по операторам INSERT, не по строкам values — семантика дескриптора
        self.assertEqual(stats["insert_counts"].get("notes"), 1)
        self.assertEqual(stats["insert_counts"].get("users"), 1)
        self.assertEqual(stats["insert_counts"].get("links"), 1)
        self.assertEqual(len(stats["sha256"]), 64)

    def test_real_email_is_red(self):
        path = write_tmp("INSERT INTO users VALUES ('x', 'petrov@yandex.ru');")
        try:
            ok, findings, _ = cc.scan_dump(path)
            self.assertFalse(ok)
            self.assertTrue(any(f["type"].startswith("email") for f in findings))
        finally:
            os.unlink(path)

    def test_example_email_is_not_red(self):
        """example.com — технический домен seed-данных, не персональная информация."""
        path = write_tmp("INSERT INTO users VALUES ('x', 'testuser@example.com');")
        try:
            ok, findings, _ = cc.scan_dump(path)
            self.assertTrue(ok, f"example.com не персональные данные: {findings}")
        finally:
            os.unlink(path)

    def test_jwt_is_red(self):
        path = write_tmp("INSERT INTO sessions VALUES ('eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlfUPjzTHs');")
        try:
            ok, findings, _ = cc.scan_dump(path)
            self.assertFalse(ok)
            self.assertTrue(any("JWT" in f["type"] for f in findings))
        finally:
            os.unlink(path)

    def test_user_profile_path_is_red(self):
        path = write_tmp("INSERT INTO files VALUES ('C:\\\\Users\\\\owner\\\\Documents\\\\secret.txt');")
        try:
            ok, findings, _ = cc.scan_dump(path)
            self.assertFalse(ok)
        finally:
            os.unlink(path)

    def test_personal_marker_is_red(self):
        path = write_tmp("INSERT INTO meta VALUES ('restored from kg-personal-postgres');")
        try:
            ok, findings, _ = cc.scan_dump(path)
            self.assertFalse(ok)
            self.assertTrue(any("personal" in f["type"] for f in findings))
        finally:
            os.unlink(path)

    def test_missing_file_is_refusal_not_pass(self):
        ok, findings, _ = cc.scan_dump(os.path.join(tempfile.gettempdir(), "no-such-dump.sql"))
        self.assertFalse(ok)
        self.assertTrue(any(f["type"] == "access" for f in findings))

    def test_finding_does_not_quote_matched_data(self):
        """Находка называет строку и паттерн, но не цитирует само совпадение —
        отчёт об утечке не должен быть вторым каналом утечки."""
        secret = "petrov@yandex.ru"
        path = write_tmp(f"INSERT INTO users VALUES ('x', '{secret}');")
        try:
            _ok, findings, _ = cc.scan_dump(path)
            for f in findings:
                self.assertNotIn(secret, json.dumps(f, ensure_ascii=False))
        finally:
            os.unlink(path)


class TestNamePortIsolation(unittest.TestCase):
    def test_default_name_is_isolated(self):
        self.assertEqual(cc.check_name_isolation(cc.DEFAULT_NAME), [])

    def test_test_prefix_is_red(self):
        problems = cc.check_name_isolation("kg-test-copy")
        self.assertTrue(any("kg-test-" in p for p in problems))

    def test_personal_prefix_is_red(self):
        problems = cc.check_name_isolation("kg-personal-copy")
        self.assertTrue(problems)

    def test_missing_own_prefix_is_red(self):
        problems = cc.check_name_isolation("random-postgres")
        self.assertTrue(any("без префикса" in p for p in problems))

    def test_default_port_is_free(self):
        self.assertEqual(cc.check_port_isolation(cc.DEFAULT_PORT), [])

    def test_project_ports_are_red(self):
        for port in (15434, 5432, 18083, 3002):
            problems = cc.check_port_isolation(port)
            self.assertTrue(problems, f"порт {port} другого контура обязан краснеть")


class TestInspectIsolation(unittest.TestCase):
    def good_inspect(self):
        return {
            "Mounts": [{"Name": "kg-verify-copy-pgdata", "Destination": "/var/lib/postgresql/data"}],
            "NetworkSettings": {"Networks": {"kg-verify-copy-net": {}}},
        }

    def test_clean_inspect_passes(self):
        self.assertEqual(cc.check_inspect_isolation(self.good_inspect(), []), [])

    def test_personal_mount_is_red(self):
        ins = self.good_inspect()
        ins["Mounts"].append({"Name": "pgdata_personal", "Destination": "/x"})
        problems = cc.check_inspect_isolation(ins, [])
        self.assertTrue(any("personal" in p for p in problems))

    def test_shared_test_volume_is_red(self):
        ins = self.good_inspect()
        ins["Mounts"] = [{"Name": "test_postgres_data", "Destination": "/var/lib/postgresql/data"}]
        problems = cc.check_inspect_isolation(ins, [])
        self.assertTrue(problems)

    def test_bridge_network_is_red(self):
        ins = self.good_inspect()
        ins["NetworkSettings"] = {"Networks": {"bridge": {}}}
        problems = cc.check_inspect_isolation(ins, [])
        self.assertTrue(any("bridge" in p for p in problems))

    def test_shared_volume_with_other_container_is_red(self):
        others = [{"name": "kg-test-postgres", "volumes": ["kg-verify-copy-pgdata"]}]
        problems = cc.check_inspect_isolation(self.good_inspect(), others)
        self.assertTrue(any("разделяется" in p for p in problems))

    def test_foreign_network_is_red(self):
        ins = self.good_inspect()
        ins["NetworkSettings"] = {"Networks": {"knowledge-graph-test-net": {}}}
        problems = cc.check_inspect_isolation(ins, [])
        self.assertTrue(problems)


if __name__ == "__main__":
    unittest.main(verbosity=1)
