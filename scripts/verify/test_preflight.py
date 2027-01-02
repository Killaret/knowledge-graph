#!/usr/bin/env python3
"""Тесты preflight.py — зелёный стенд и контрольные поломки критерия 1 постановки.

Каждая поломка из критерия 1 обязана краснеть до начала прогона: не тот контейнер,
NLP не готов, seed отсутствует, SKIP_AUTH не тот, порт указывает на dev/personal.
Фикстуры — probe.json во временных каталогах; живой docker в тестах не нужен.
"""
import copy, json, os, sys, tempfile, unittest
from types import SimpleNamespace
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import preflight  # noqa: E402


def ps_row(name, status="Up 5 minutes (healthy)", ports=""):
    return {"name": name, "status": status, "ports": ports,
            "raw": f"{name}\t{status}\t{ports}"}


def healthy_probe():
    """Полностью зелёный стенд: 10 контейнеров, порты, health, модель, seed, изоляция."""
    rows = [
        ps_row("kg-test-postgres", ports="127.0.0.1:15434->5432/tcp"),
        ps_row("kg-test-redis", ports="127.0.0.1:16381->6379/tcp"),
        ps_row("kg-test-mongo", ports="127.0.0.1:27019->27017/tcp"),
        ps_row("kg-test-nlp", ports="127.0.0.1:15002->5000/tcp"),
        ps_row("kg-test-backend", ports="127.0.0.1:18083->8080/tcp"),
        ps_row("kg-test-graph-service", ports="127.0.0.1:29090->9090/tcp, 127.0.0.1:29091->9091/tcp"),
        ps_row("kg-test-frontend", ports="127.0.0.1:3002->3000/tcp"),
        ps_row("kg-test-worker", ports=""),
        ps_row("kg-test-nginx", ports="127.0.0.1:18086->8080/tcp"),
        ps_row("kg-test-import-fixture", ports=""),
    ]
    env_backend = {
        "DATABASE_URL": "postgresql://kb_user:kb_password@postgres-test:5432/knowledge_test?sslmode=disable",
        "REDIS_URL": "redis-test:6379",
        "MONGO_URL": "mongodb://mongo-test:27017",
        "NLP_SERVICE_URL": "http://nlp-test:5000",
        "APP_ENV": "test",
        "SKIP_AUTH": "true",
    }
    embed_body = json.dumps({"embedding": [0.1] * preflight.NLP_EXPECTED_DIMS, "chunks": 1})
    return {
        "docker_ps": {"ok": True, "rows": rows},
        "container_env": {
            "kg-test-backend": dict(env_backend),
            "kg-test-worker": dict(env_backend),
        },
        "http_get": {
            preflight.HEALTH_ENDPOINTS["backend"]: {"status": 200, "body": '{"status":"ok"}'},
            preflight.HEALTH_ENDPOINTS["nlp"]: {"status": 200, "body": '{"status":"ok","model_loaded":true}'},
            preflight.HEALTH_ENDPOINTS["graph-service"]: {"status": 200, "body": '{"status":"ok"}'},
            preflight.HEALTH_ENDPOINTS["frontend"]: {"status": 200, "body": "<html></html>"},
        },
        "http_post": {
            preflight.NLP_EMBED_URL: {"status": 200, "body": embed_body},
        },
        "pg_query": {
            preflight.SEED_USER_QUERY: {"rows": ["testuser"]},
        },
    }


def run_with_probe(probe_dict, expect_skip_auth=None, include_raw=False):
    """Прогон preflight на фикстуре → (rc, doc), опционально + raw bytes результата."""
    with tempfile.TemporaryDirectory() as fx, tempfile.TemporaryDirectory() as out:
        with open(os.path.join(fx, "probe.json"), "w", encoding="utf-8") as f:
            json.dump(probe_dict, f)
        argv = ["--out", out, "--fixture", fx]
        if expect_skip_auth:
            argv += ["--expect-skip-auth", expect_skip_auth]
        rc = preflight.main(argv)
        fp = os.path.join(out, "preflight.json")
        with open(fp, encoding="utf-8") as f:
            doc = json.load(f)
        with open(fp, "rb") as f:
            raw = f.read()
    if include_raw:
        return rc, doc, raw
    return rc, doc


def check_by_id(doc, cid):
    for c in doc["checks"]:
        if c["id"] == cid:
            return c
    raise AssertionError(f"проверка {cid} отсутствует в результате")


class TestHealthyStand(unittest.TestCase):
    def test_healthy_stand_is_green(self):
        rc, doc = run_with_probe(healthy_probe(), expect_skip_auth="true")
        self.assertEqual(rc, 0, f"зелёный стенд обязан проходить: {doc['failed']}")
        self.assertTrue(doc["ok"])
        self.assertEqual(len(doc["checks"]), len(preflight.CHECKS))
        self.assertEqual(doc["contour"], "synthetic")

    def test_healthy_without_skip_expectation(self):
        rc, doc = run_with_probe(healthy_probe())
        self.assertEqual(rc, 0)
        # режим зафиксирован в evidence, даже когда ожидание не заявлено
        self.assertEqual(check_by_id(doc, "skip-auth")["evidence"]["kg-test-backend"], "true")

    def test_output_machine_readable(self):
        rc, doc, raw = run_with_probe(healthy_probe(), include_raw=True)
        self.assertEqual(doc["type"], "verify-preflight")
        self.assertNotIn(bytes((13, 10)), raw, "preflight JSON пишется LF, как требует .gitattributes")
        self.assertIn("ts", doc)
        for c in doc["checks"]:
            self.assertIn("ok", c)
            self.assertIn("detail", c)
            self.assertIn("evidence", c)
        # версии seed/compose реально посчитаны по файлам репозитория
        ev = check_by_id(doc, "seed-version")["evidence"]
        self.assertIsNotNone(ev["compose_test_sha256"])
        self.assertEqual(len(ev["compose_test_sha256"]), 64)


class TestInternalAuthWiring(unittest.TestCase):
    def test_nlp_model_probe_sends_internal_auth_header(self):
        probe = mock.Mock()
        probe.http_post_json.return_value = (
            200, json.dumps({"embedding": [0.1] * preflight.NLP_EXPECTED_DIMS})
        )
        result = preflight.check_nlp_model(probe)
        self.assertTrue(result["ok"])
        headers = probe.http_post_json.call_args.kwargs["headers"]
        self.assertEqual(headers["X-Internal-Auth"], preflight.NLP_TEST_INTERNAL_TOKEN)

    def test_env_file_value_reads_custom_test_token(self):
        with tempfile.TemporaryDirectory() as tmp:
            env_file = os.path.join(tmp, ".env.test")
            with open(env_file, "w", encoding="utf-8") as f:
                f.write("TEST_NLP_INTERNAL_TOKEN=custom-test-token\n")
            self.assertEqual(
                preflight.env_file_value(env_file, "TEST_NLP_INTERNAL_TOKEN"),
                "custom-test-token",
            )

    def test_env_file_value_preserves_quotes_like_test_stack_loader(self):
        with tempfile.TemporaryDirectory() as tmp:
            env_file = os.path.join(tmp, ".env.test")
            with open(env_file, "w", encoding="utf-8") as f:
                f.write('TEST_NLP_INTERNAL_TOKEN="quoted-test-token"\n')
            self.assertEqual(
                preflight.env_file_value(env_file, "TEST_NLP_INTERNAL_TOKEN"),
                '"quoted-test-token"',
            )

    def test_owner_nlp_token_in_process_env_does_not_leak_into_test_probe(self):
        with mock.patch.dict(os.environ, {"NLP_INTERNAL_TOKEN": "owner-secret-sentinel"}, clear=True):
            with mock.patch.object(preflight, "env_file_value", return_value=None):
                self.assertEqual(
                    preflight.test_nlp_internal_token(),
                    preflight.NLP_TEST_INTERNAL_TOKEN,
                )

    def test_test_nlp_token_process_value_wins_for_custom_test_stack(self):
        with mock.patch.dict(
            os.environ,
            {
                "NLP_INTERNAL_TOKEN": "owner-secret-sentinel",
                "TEST_NLP_INTERNAL_TOKEN": "custom-test-token",
            },
            clear=True,
        ):
            self.assertEqual(preflight.test_nlp_internal_token(), "custom-test-token")

    def test_compose_test_stack_does_not_interpolate_owner_nlp_token(self):
        with open(preflight.COMPOSE_FILE, encoding="utf-8") as f:
            compose = f.read()
        self.assertNotIn("${NLP_INTERNAL_TOKEN", compose)
        self.assertGreaterEqual(
            compose.count("${TEST_NLP_INTERNAL_TOKEN:-test-nlp-internal-token}"),
            3,
            "nlp/backend/worker test services must share the explicit test-token variable",
        )

    def test_docker_compose_config_ignores_root_env_owner_token(self):
        """SEC-ACCESS-1 review №121 regression: root `.env` is for dev/personal.
        Even when it contains the owner's NLP token, test compose must render the
        deterministic test token without requiring `.env.test`."""
        import shutil
        import subprocess

        if shutil.which("docker") is None:
            self.skipTest("docker CLI is required for compose interpolation regression")
        with tempfile.TemporaryDirectory() as tmp:
            compose_copy = os.path.join(tmp, "docker-compose.test.yml")
            shutil.copyfile(preflight.COMPOSE_FILE, compose_copy)
            with open(os.path.join(tmp, ".env"), "w", encoding="utf-8") as f:
                f.write("NLP_INTERNAL_TOKEN=owner-secret-sentinel\n")
            env = dict(os.environ)
            env.pop("NLP_INTERNAL_TOKEN", None)
            env.pop("TEST_NLP_INTERNAL_TOKEN", None)
            result = subprocess.run(
                ["docker", "compose", "-f", compose_copy, "config"],
                cwd=tmp,
                env=env,
                text=True,
                capture_output=True,
                timeout=30,
            )
        self.assertEqual(result.returncode, 0, result.stderr[-1000:])
        token_lines = [
            line.strip() for line in result.stdout.splitlines()
            if "NLP_INTERNAL_TOKEN" in line
        ]
        self.assertGreaterEqual(len(token_lines), 3, result.stdout[-1000:])
        self.assertNotIn("owner-secret-sentinel", result.stdout)
        self.assertTrue(
            all(line.endswith("test-nlp-internal-token") for line in token_lines),
            "\n".join(token_lines),
        )


def broken(mutate, expect_skip_auth="true"):
    probe = copy.deepcopy(healthy_probe())
    mutate(probe)
    return run_with_probe(probe, expect_skip_auth=expect_skip_auth)


class TestRealProbeEncoding(unittest.TestCase):
    def test_docker_stdout_is_utf8_bytes_not_windows_locale(self):
        """Та же Windows-ловушка, что в protected_snapshot: text=True читает docker
        через cp1251 и превращает кириллицу в replacement chars в preflight evidence."""
        line = "kg-test-backend\tКонтур готов (healthy)\t127.0.0.1:18083->8080/tcp\n"
        with mock.patch.object(preflight.subprocess, "run") as run:
            run.return_value = SimpleNamespace(returncode=0, stdout=line.encode("utf-8"), stderr=b"")
            ok, rows = preflight.RealProbe().docker_ps()
        self.assertTrue(ok)
        self.assertEqual(rows[0]["status"], "Контур готов (healthy)")
        self.assertNotIn("text", run.call_args.kwargs)


class TestControlBreakages(unittest.TestCase):
    """Критерий 1: preflight падает до начала прогона на контрольных поломках."""

    def broken(self, mutate, expect_skip_auth="true"):
        return broken(mutate, expect_skip_auth)

    def test_missing_container_is_red(self):
        def m(p):
            p["docker_ps"]["rows"] = [r for r in p["docker_ps"]["rows"]
                                      if r["name"] != "kg-test-nlp"]
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("containers", doc["failed"])
        self.assertIn("kg-test-nlp", check_by_id(doc, "containers")["detail"])

    def test_unhealthy_container_is_red(self):
        def m(p):
            for r in p["docker_ps"]["rows"]:
                if r["name"] == "kg-test-backend":
                    r["status"] = "Up 2 minutes (unhealthy)"
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("containers", doc["failed"])

    def test_extra_test_container_is_red(self):
        def m(p):
            p["docker_ps"]["rows"].append(ps_row("kg-test-intruder"))
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("kg-test-intruder", check_by_id(doc, "containers")["detail"])

    def test_foreign_stack_running_is_red(self):
        def m(p):
            p["docker_ps"]["rows"].append(
                ps_row("kg-personal-postgres", ports="127.0.0.1:5433->5432/tcp"))
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("no-foreign-stack", doc["failed"])
        self.assertIn("kg-personal-postgres", check_by_id(doc, "no-foreign-stack")["detail"])

    def test_test_port_held_by_foreign_container_is_red(self):
        """Порт backend отвечает — но его держит не тестовый контейнер: зелень health
        без этой проверки доказывала бы чужой стенд."""
        def m(p):
            rows = p["docker_ps"]["rows"]
            for r in rows:
                if r["name"] == "kg-test-backend":
                    r["ports"] = ""
            rows.append(ps_row("kg-dev-backend", ports="127.0.0.1:18083->8080/tcp"))
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("ports", doc["failed"])
        self.assertIn("kg-dev-backend", check_by_id(doc, "ports")["detail"])

    def test_backend_health_down_is_red(self):
        def m(p):
            p["http_get"][preflight.HEALTH_ENDPOINTS["backend"]] = {"status": 500, "body": ""}
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("health", doc["failed"])

    def test_nlp_up_but_model_not_ready_is_red(self):
        """Ловушка профиля: контейнер up и /health 200 — но /embed пуст/503.
        Именно поэтому проверка идёт контрольным embedding, а не статусом контейнера."""
        def m(p):
            p["http_post"][preflight.NLP_EMBED_URL] = {"status": 503, "body": "model loading"}
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("nlp-model", doc["failed"])

    def test_nlp_wrong_dimensions_is_red(self):
        """Заглушка, отвечающая вектором не той размерности, — не боевая модель."""
        def m(p):
            p["http_post"][preflight.NLP_EMBED_URL] = {
                "status": 200, "body": json.dumps({"embedding": [0.1] * 10})}
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("nlp-model", doc["failed"])
        self.assertIn("384", check_by_id(doc, "nlp-model")["detail"])

    def test_seed_user_missing_is_red(self):
        def m(p):
            p["pg_query"][preflight.SEED_USER_QUERY] = {"rows": []}
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("seed", doc["failed"])

    def test_skip_auth_mismatch_is_red(self):
        def m(p):
            p["container_env"]["kg-test-backend"]["SKIP_AUTH"] = "false"
        rc, doc = self.broken(m, expect_skip_auth="true")
        self.assertEqual(rc, 1)
        self.assertIn("skip-auth", doc["failed"])

    def test_skip_auth_false_green_when_expected(self):
        """Релизный контур с SKIP_AUTH=false — тоже честный режим, если заявлен."""
        def m(p):
            p["container_env"]["kg-test-backend"]["SKIP_AUTH"] = "false"
            p["container_env"]["kg-test-worker"]["SKIP_AUTH"] = "false"
        rc, doc = self.broken(m, expect_skip_auth="false")
        self.assertEqual(rc, 0, f"заявленный false обязан проходить: {doc['failed']}")

    def test_database_url_points_to_dev_is_red(self):
        """Порт указывает на dev: DATABASE_URL мимо тестового postgres."""
        def m(p):
            p["container_env"]["kg-test-backend"]["DATABASE_URL"] = \
                "postgresql://kb_user:x@localhost:5432/knowledge_dev?sslmode=disable"
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("isolation", doc["failed"])

    def test_database_url_personal_is_red(self):
        def m(p):
            p["container_env"]["kg-test-worker"]["DATABASE_URL"] = \
                "postgresql://kb_user:x@postgres-personal:5432/knowledge_personal"
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("isolation", doc["failed"])
        self.assertIn("personal", check_by_id(doc, "isolation")["detail"])

    def test_app_env_not_test_is_red(self):
        def m(p):
            p["container_env"]["kg-test-backend"]["APP_ENV"] = "development"
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("isolation", doc["failed"])

    def test_red_report_names_every_failure(self):
        """Несколько поломок — все названы в failed, а не только первая."""
        def m(p):
            p["docker_ps"]["rows"] = [r for r in p["docker_ps"]["rows"]
                                      if r["name"] != "kg-test-nlp"]
            p["pg_query"][preflight.SEED_USER_QUERY] = {"rows": []}
        rc, doc = self.broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("containers", doc["failed"])
        self.assertIn("seed", doc["failed"])


class TestFixtureMechanics(unittest.TestCase):
    def test_broken_fixture_file_is_usage_error(self):
        with tempfile.TemporaryDirectory() as fx, tempfile.TemporaryDirectory() as out:
            rc = preflight.main(["--out", out, "--fixture", fx])
            self.assertEqual(rc, 2)  # probe.json отсутствует — ошибка использования

    def test_docker_unavailable_is_red_not_crash(self):
        def m(p):
            p["docker_ps"] = {"ok": False, "rows": {"error": "cannot connect to daemon"}}
        rc, doc = broken(m)
        self.assertEqual(rc, 1)
        self.assertIn("containers", doc["failed"])


class TestCanaryEvidenceArchive(unittest.TestCase):
    """Архив ENV-1 обязан хранить первичный preflight по пути из журнала.

    Ревью №94 поймало битый ref: журнал ссылался на preflight/preflight.json,
    а в git был только производный preflight-confirmed.json. Контрольный прогон
    не может ссылаться на preflight подтверждённого прогона — время должно
    совпадать с его собственным start.
    """

    def test_final_canary_preflight_refs_resolve_to_their_own_artifacts(self):
        import datetime

        repo = os.path.dirname(os.path.dirname(HERE))
        archive = os.path.join(repo, "docs", "verify", "env-canary")
        expected = {
            "run-confirmed.jsonl": "preflight/preflight.json",
            "run-control-worker-paused.jsonl": "preflight/control-worker-paused.json",
        }
        for journal_name, relpath in expected.items():
            with self.subTest(journal=journal_name):
                journal_path = os.path.join(archive, journal_name)
                with open(journal_path, encoding="utf-8") as f:
                    records = [json.loads(line) for line in f if line.strip()]
                start = next(r for r in records if r.get("type") == "start")
                self.assertEqual(start.get("preflight"), relpath)
                case = next(r for r in records if r.get("type") == "case")
                stand_refs = [r for r in case.get("ref", [])
                              if r.get("src") == "СТЕНД" and r.get("value") == relpath]
                self.assertTrue(stand_refs, f"{journal_name}: case не ссылается на {relpath}")

                artifact = os.path.join(archive, relpath)
                self.assertTrue(os.path.isfile(artifact), f"отсутствует архивный ref: {relpath}")
                with open(artifact, encoding="utf-8") as f:
                    pf = json.load(f)
                pf_ts = datetime.datetime.fromisoformat(pf["ts"].replace("Z", "+00:00"))
                start_ts = datetime.datetime.fromisoformat(start["ts"].replace("Z", "+00:00"))
                delta = (start_ts - pf_ts).total_seconds()
                self.assertGreaterEqual(delta, 0)
                self.assertLess(delta, 5, f"{journal_name}: preflight не от этого прогона")


if __name__ == "__main__":
    unittest.main(verbosity=1)
