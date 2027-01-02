#!/usr/bin/env python3
"""Preflight тестового стенда доказательного прогона (VERIFY-ENV-1).

Первый наблюдаемый объект прогона — сам стенд. Preflight отвечает на вопрос «тот ли
это стенд, о котором будет доказательство», до того как прогон начнётся: не тот
контейнер, не готовый NLP, отсутствующий seed, чужой SKIP_AUTH или порт dev/personal
делают зелень случаев недействительной молча. Если стенд не готов — прогон не начинается.

    python preflight.py --out <dir> [--contour synthetic|copy]
        [--expect-skip-auth true|false] [--fixture <dir>]

Результат — машиночитаемый <out>/preflight.json: каждая проверка с ok/detail/evidence,
версии seed/compose, режим стенда. Журнал прогона ссылается на этот файл через ref;
код выхода 0 — стенд готов, 1 — находки, 2 — ошибка самого preflight.

Проверки (постановка §1):
  containers       — ожидаемые kg-test-* (включая import fixture) запущены и healthy, без лишних kg-test-*;
  no-foreign-stack — personal/dev контейнеры не работают (норма: стоп перед прогоном);
  ports            — тестовые порты привязаны именно тестовыми контейнерами;
  health           — /health backend/nlp/graph-service и / frontend отвечают 200 по 127.0.0.1;
  nlp-model        — контрольный embedding реальной размерности: контейнер «up» ≠ модель готова;
  seed             — seed-пользователь testuser (UUID 00000000-…) есть в БД;
  seed-version     — sha256 seed-скрипта, compose-файла и init-db зафиксированы;
  skip-auth        — SKIP_AUTH backend/worker прочитан и совпадает с ожиданием контура;
  isolation        — env backend/worker указывает на *-test объекты, а не dev/personal.

Фикстурный режим (--fixture) — тесты и контрольные поломки без живого стека: probe читает
<fixture>/probe.json вместо docker/http. Только стандартная библиотека Python 3.
Тесты — test_preflight.py рядом.
"""
import argparse, hashlib, json, os, re, subprocess, sys, urllib.request, urllib.error

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))

# Канонический состав тестового стека (docker-compose.test.yml). Имя контейнера →
# порт(ы) хоста, которые обязан занимать именно он; проверка порта без имени — ловушка:
# dev-стек на тех же портах не отличить по ответу health.
EXPECTED_CONTAINERS = {
    "kg-test-postgres": [15434],
    "kg-test-redis": [16381],
    "kg-test-mongo": [27019],
    "kg-test-nlp": [15002],
    "kg-test-backend": [18083],
    "kg-test-graph-service": [29090, 29091],
    "kg-test-frontend": [3002],
    "kg-test-worker": [],
    "kg-test-nginx": [18086],
    # Deterministic HTTP fixture of live import tests. Container-only: the
    # public-looking Docker bridge is part of the SSRF-safe fixture design.
    "kg-test-import-fixture": [],
}

HEALTH_ENDPOINTS = {
    "backend": "http://127.0.0.1:18083/health",
    "nlp": "http://127.0.0.1:15002/health",
    "graph-service": "http://127.0.0.1:29091/health",
    "frontend": "http://127.0.0.1:3002/",
}

NLP_EMBED_URL = "http://127.0.0.1:15002/embed"
NLP_TEST_INTERNAL_TOKEN = "test-nlp-internal-token"
# paraphrase-multilingual-MiniLM-L12-v2 — 384 измерения; контрольный embedding
# фиксирует готовность именно модели, а не факт ответа HTTP 200 пустой оболочки.
NLP_EXPECTED_DIMS = 384

# Фиксированный UUID seed-пользователя тестового контура (middleware/skip_auth.go,
# миграция 019): его присутствие — минимальный seed-набор для SKIP_AUTH прогона.
SEED_USER_ID = "00000000-0000-0000-0000-000000000000"
SEED_USER_QUERY = (
    "SELECT login FROM users WHERE id = '%s'" % SEED_USER_ID
)

# Признаки чужих контуров в env/именах: personal/dev объекты не должны фигурировать
# в конфигурации тестового стенда ни по хосту, ни по имени контейнера, ни по порту.
FOREIGN_MARKERS = ("personal", "kg-dev", "-dev:", ":5432", "5432/", "6379/", "27017/")
DEV_PORTS = {5432, 6379, 27017, 8080, 5000, 9090, 9091, 3000}

COMPOSE_FILE = os.path.join(REPO, "docker-compose.test.yml")
SEED_SCRIPT_PS1 = os.path.join(REPO, "scripts", "testing", "seed-test-data.ps1")
SEED_SCRIPT_SH = os.path.join(REPO, "scripts", "testing", "seed-test-data.sh")
INIT_DB_DIR = os.path.join(REPO, "init-db")


def iso_now():
    import datetime
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def sha256_file(path):
    try:
        h = hashlib.sha256()
        with open(path, "rb") as f:
            for chunk in iter(lambda: f.read(65536), b""):
                h.update(chunk)
        return h.hexdigest()
    except OSError:
        return None


def sha256_dir(path):
    """Совокупный хеш файлов каталога (имя+содержимое), устойчивый к порядку."""
    if not os.path.isdir(path):
        return None
    h = hashlib.sha256()
    for root, _dirs, files in sorted(os.walk(path)):
        for name in sorted(files):
            fp = os.path.join(root, name)
            h.update(os.path.relpath(fp, path).encode())
            fh = sha256_file(fp)
            if fh:
                h.update(fh.encode())
    return h.hexdigest()


# ---------------------------------------------------------------------------
# Probe: реальный стенд или фикстура. Все проверки идут через probe — тесты
# контрольных поломок не требуют живого docker.
# ---------------------------------------------------------------------------

class RealProbe:
    """docker subprocess + urllib по 127.0.0.1 (ловушка localhost→::1 на Windows)."""

    def run_utf8(self, cmd):
        """subprocess без text=True: на Windows locale codec молча ломает кириллицу
        docker/psql в evidence. stdout/stderr читаются bytes и декодируются UTF-8 явно."""
        p = subprocess.run(cmd, capture_output=True, timeout=30)
        return p, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")

    def docker_ps(self):
        """→ (ok, rows) — rows: name/status/health/ports всех контейнеров одной командой."""
        try:
            p, out, err = self.run_utf8(
                ["docker", "ps", "-a", "--format",
                 "{{.Names}}\t{{.Status}}\t{{.Ports}}"])
        except (OSError, subprocess.TimeoutExpired) as e:
            return False, {"error": str(e)}
        if p.returncode != 0:
            return False, {"error": err.strip()[:300]}
        rows = []
        for line in out.splitlines():
            if not line.strip():
                continue
            parts = line.split("\t")
            rows.append({
                "name": parts[0],
                "status": parts[1] if len(parts) > 1 else "",
                "ports": parts[2] if len(parts) > 2 else "",
                "raw": line,
            })
        return True, rows

    def container_env(self, container):
        """env контейнера как dict; отказ доступа — (False, причина)."""
        try:
            p, out, err = self.run_utf8(["docker", "exec", container, "printenv"])
        except (OSError, subprocess.TimeoutExpired) as e:
            return False, {"error": str(e)}
        if p.returncode != 0:
            return False, {"error": err.strip()[:300]}
        env = {}
        for line in out.splitlines():
            if "=" in line:
                k, v = line.split("=", 1)
                env[k] = v
        return True, env

    def http_get(self, url, timeout=10):
        """→ (status, body-start). Сетевая ошибка — status 0 и текст ошибки."""
        try:
            req = urllib.request.Request(url, headers={"User-Agent": "verify-preflight/1"})
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return r.status, r.read(2048).decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            return e.code, ""
        except Exception as e:
            return 0, str(e)

    def http_post_json(self, url, payload, timeout=30, headers=None):
        try:
            data = json.dumps(payload).encode()
            request_headers = {"Content-Type": "application/json", "User-Agent": "verify-preflight/1"}
            request_headers.update(headers or {})
            req = urllib.request.Request(
                url, data=data, method="POST",
                headers=request_headers)
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return r.status, r.read(8192).decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            try:
                return e.code, e.read(2048).decode("utf-8", "replace")
            except Exception:
                return e.code, ""
        except Exception as e:
            return 0, str(e)

    def pg_query(self, sql):
        """Read-only SELECT через docker exec psql тестового postgres. → (ok, rows|error)."""
        try:
            p, out, err = self.run_utf8(
                ["docker", "exec", "kg-test-postgres", "psql",
                 "-U", os.environ.get("VERIFY_PG_USER", "kb_user"),
                 "-d", os.environ.get("VERIFY_PG_DB", "knowledge_test"),
                 "-At", "-c", sql])
        except (OSError, subprocess.TimeoutExpired) as e:
            return False, {"error": str(e)}
        if p.returncode != 0:
            return False, {"error": err.strip()[:300]}
        return True, [r for r in out.splitlines() if r.strip()]


class FixtureProbe:
    """Читает <fixture>/probe.json — тесты preflight и контрольные поломки без стека."""

    def __init__(self, fixture_dir):
        fp = os.path.join(fixture_dir, "probe.json")
        with open(fp, encoding="utf-8") as f:
            self.data = json.load(f)

    def docker_ps(self):
        d = self.data.get("docker_ps", {})
        return d.get("ok", True), d.get("rows", d.get("error", []))

    def container_env(self, container):
        envs = self.data.get("container_env", {})
        if container not in envs:
            return False, {"error": f"контейнер {container} не в фикстуре"}
        return True, envs[container]

    def http_get(self, url, timeout=10):
        health = self.data.get("http_get", {})
        if url in health:
            v = health[url]
            return v.get("status", 0), v.get("body", "")
        return 0, "url вне фикстуры"

    def http_post_json(self, url, payload, timeout=30, headers=None):
        posts = self.data.get("http_post", {})
        if url in posts:
            v = posts[url]
            return v.get("status", 0), v.get("body", "")
        return 0, "url вне фикстуры"

    def pg_query(self, sql):
        queries = self.data.get("pg_query", {})
        if sql in queries:
            v = queries[sql]
            if "error" in v:
                return False, {"error": v["error"]}
            return True, v.get("rows", [])
        return False, {"error": "запрос вне фикстуры"}


def env_file_value(path, key):
    """Read one KEY=value line the same way start-test.ps1/start-test.sh do.

    The test-stack loaders trim whitespace but do not implement dotenv quote
    removal before exporting the variable to compose. Preflight must preserve
    the same byte value or a quoted custom token would falsely read as a 401.
    """
    try:
        with open(path, encoding="utf-8") as f:
            for raw in f:
                line = raw.strip()
                if not line or line.startswith("#") or "=" not in line:
                    continue
                name, value = line.split("=", 1)
                if name.strip() == key:
                    return value.strip()
    except OSError:
        return None
    return None


def test_nlp_internal_token():
    token = os.environ.get("TEST_NLP_INTERNAL_TOKEN")
    if token:
        return token
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    token = env_file_value(os.path.join(root, ".env.test"), "TEST_NLP_INTERNAL_TOKEN")
    return token or NLP_TEST_INTERNAL_TOKEN


# ---------------------------------------------------------------------------
# Проверки. Каждая → dict(id, ok, detail, evidence). evidence — то, что владелец
# может перепроверить руками: сырая строка docker ps, тело health, значения env.
# ---------------------------------------------------------------------------

def parse_health(status_str):
    """'Up 5 minutes (healthy)' → healthy/unhealthy/none."""
    m = re.search(r"\((healthy|unhealthy|health: starting)\)", status_str)
    if m:
        return m.group(1)
    return "none"


def check_containers(probe):
    ok, rows = probe.docker_ps()
    if not ok:
        return {"id": "containers", "ok": False,
                "detail": f"docker ps недоступен: {rows.get('error', '?')[:200]}",
                "evidence": rows}
    by_name = {r["name"]: r for r in rows}
    missing, bad_health, extra = [], [], []
    for name in EXPECTED_CONTAINERS:
        if name not in by_name:
            missing.append(name)
            continue
        r = by_name[name]
        if not r["status"].startswith("Up"):
            bad_health.append(f"{name} не запущен ({r['status']})")
            continue
        h = parse_health(r["status"])
        if h in ("unhealthy", "health: starting"):
            bad_health.append(f"{name} {h}")
    for name in by_name:
        if name.startswith("kg-test-") and name not in EXPECTED_CONTAINERS:
            extra.append(name)
    problems = []
    if missing:
        problems.append("нет контейнеров: " + ", ".join(sorted(missing)))
    if bad_health:
        problems.append("нездоровы: " + "; ".join(sorted(bad_health)))
    if extra:
        problems.append("лишние kg-test-*: " + ", ".join(sorted(extra)))
    return {"id": "containers", "ok": not problems,
            "detail": "; ".join(problems) if problems
                      else f"{len(EXPECTED_CONTAINERS)} ожидаемых контейнеров запущены и healthy",
            "evidence": [r["raw"] for r in rows]}


def check_no_foreign_stack(probe):
    ok, rows = probe.docker_ps()
    if not ok:
        return {"id": "no-foreign-stack", "ok": False,
                "detail": "docker ps недоступен — присутствие personal/dev не проверить",
                "evidence": rows}
    foreign = []
    for r in rows:
        n = r["name"]
        if not r["status"].startswith("Up"):
            continue
        if "personal" in n or n.startswith("kg-dev"):
            foreign.append(n)
    return {"id": "no-foreign-stack", "ok": not foreign,
            "detail": ("работают чужие стеки: " + ", ".join(sorted(foreign)) +
                       " — норма: dev/personal останавливаются перед прогоном")
                      if foreign else "personal/dev контейнеры не работают",
            "evidence": sorted(foreign)}


def check_ports(probe):
    ok, rows = probe.docker_ps()
    if not ok:
        return {"id": "ports", "ok": False, "detail": "docker ps недоступен", "evidence": rows}
    by_name = {r["name"]: r for r in rows}
    problems, evidence = [], []
    for name, ports in EXPECTED_CONTAINERS.items():
        r = by_name.get(name)
        if not r:
            continue  # отсутствие — находка проверки containers
        for port in ports:
            needle = f":{port}->"
            if needle in r["ports"] or f"127.0.0.1:{port}:" in r["ports"]:
                evidence.append(f"{name}: {port} привязан")
            else:
                problems.append(f"{name} не держит порт {port} (ports: {r['ports'][:120] or 'нет'})")
    # обратная сторона: тестовый порт не должен занимать чужой контейнер
    test_ports = {p for ports in EXPECTED_CONTAINERS.values() for p in ports}
    for r in rows:
        if r["name"] in EXPECTED_CONTAINERS or not r["status"].startswith("Up"):
            continue
        for port in test_ports:
            if f":{port}->" in r["ports"] or f"127.0.0.1:{port}:" in r["ports"]:
                problems.append(f"порт {port} занят чужим контейнером {r['name']}")
    return {"id": "ports", "ok": not problems,
            "detail": "; ".join(problems) if problems else "порты привязаны тестовыми контейнерами",
            "evidence": evidence + problems}


def check_health(probe):
    problems, evidence = [], []
    for svc, url in HEALTH_ENDPOINTS.items():
        status, body = probe.http_get(url)
        evidence.append(f"{svc} {url} → {status} {body[:120].strip()}")
        if status != 200:
            problems.append(f"{svc}: HTTP {status} ({url})")
    return {"id": "health", "ok": not problems,
            "detail": "; ".join(problems) if problems
                      else f"{len(HEALTH_ENDPOINTS)} health-endpoint'ов отвечают 200",
            "evidence": evidence}


def check_nlp_model(probe):
    """Контрольный embedding: «контейнер up» не равен «модель готова» — проверяется
    реальная размерность вектора на контрольном тексте."""
    token = test_nlp_internal_token()
    status, body = probe.http_post_json(
        NLP_EMBED_URL, {"text": "проверка готовности модели доказательного стенда"},
        headers={"X-Internal-Auth": token})
    evidence = [f"POST {NLP_EMBED_URL} → {status} {body[:200].strip()}"]
    if status != 200:
        return {"id": "nlp-model", "ok": False,
                "detail": f"/embed ответил HTTP {status} — модель не готова или сервис пуст",
                "evidence": evidence}
    try:
        obj = json.loads(body)
    except ValueError:
        return {"id": "nlp-model", "ok": False,
                "detail": "/embed вернул не-JSON — ответ не от боевой модели", "evidence": evidence}
    vec = obj.get("embedding") or obj.get("vector") or []
    dims = obj.get("dimensions") or len(vec)
    evidence.append(f"dimensions={dims}")
    if dims != NLP_EXPECTED_DIMS:
        return {"id": "nlp-model", "ok": False,
                "detail": f"размерность {dims} ≠ {NLP_EXPECTED_DIMS} — не та модель или заглушка",
                "evidence": evidence}
    return {"id": "nlp-model", "ok": True,
            "detail": f"контрольный embedding размерности {dims} — модель готова",
            "evidence": evidence}


def check_seed(probe):
    ok, rows = probe.pg_query(SEED_USER_QUERY)
    if not ok:
        return {"id": "seed", "ok": False,
                "detail": f"запрос seed-пользователя не выполнен: {rows.get('error', '?')[:200]}",
                "evidence": rows}
    if rows and "testuser" in rows[0]:
        return {"id": "seed", "ok": True,
                "detail": f"seed-пользователь {rows[0]} ({SEED_USER_ID}) в БД",
                "evidence": {"query": SEED_USER_QUERY, "rows": rows}}
    return {"id": "seed", "ok": False,
            "detail": "seed-пользователь отсутствует — seed-скрипт не прогонялся на этом стенде",
            "evidence": {"query": SEED_USER_QUERY, "rows": rows}}


def check_seed_version(probe):
    """Версия seed/compose фиксируется хешами: воспроизводимость — свойство файлов,
    а не памяти исполнителя. Проверка всегда зелёная при читаемых файлах — её смысл
    в фиксации, а не в отказе."""
    versions = {
        "compose_test_sha256": sha256_file(COMPOSE_FILE),
        "seed_ps1_sha256": sha256_file(SEED_SCRIPT_PS1),
        "seed_sh_sha256": sha256_file(SEED_SCRIPT_SH),
        "init_db_sha256": sha256_dir(INIT_DB_DIR),
    }
    missing = [k for k, v in versions.items() if v is None]
    return {"id": "seed-version", "ok": not missing,
            "detail": ("не читаются: " + ", ".join(missing)) if missing
                      else "версии seed/compose/init-db зафиксированы sha256",
            "evidence": versions}


def check_skip_auth(probe, expect):
    problems, evidence = [], {}
    for container in ("kg-test-backend", "kg-test-worker"):
        ok, env = probe.container_env(container)
        if not ok:
            problems.append(f"{container}: printenv недоступен ({env.get('error', '?')[:120]})")
            continue
        v = env.get("SKIP_AUTH", "<не задан>")
        evidence[container] = v
        if expect is not None and v.lower() != expect.lower():
            problems.append(f"{container}: SKIP_AUTH={v}, ожидался {expect}")
    return {"id": "skip-auth", "ok": not problems,
            "detail": "; ".join(problems) if problems
                      else "SKIP_AUTH=" + "/".join(sorted(set(evidence.values()))) + " во всех контурах backend/worker",
            "evidence": evidence}


def check_isolation(probe):
    """Конфигурация тестового стенда не должна ссылаться на dev/personal объекты:
    хосты сервисов внутри compose — *-test, порты — тестовые, никаких 'personal'."""
    problems, evidence = [], {}
    for container in ("kg-test-backend", "kg-test-worker"):
        ok, env = probe.container_env(container)
        if not ok:
            problems.append(f"{container}: printenv недоступен ({env.get('error', '?')[:120]})")
            continue
        interesting = {k: v for k, v in env.items()
                       if k in ("DATABASE_URL", "REDIS_URL", "MONGO_URL", "NLP_SERVICE_URL", "APP_ENV")}
        evidence[container] = interesting
        for key, val in interesting.items():
            low = val.lower()
            if "personal" in low:
                problems.append(f"{container} {key} ссылается на personal: {val[:80]}")
            for marker in ("kg-dev", "-dev"):
                if marker in low:
                    problems.append(f"{container} {key} ссылается на dev: {val[:80]}")
        db = env.get("DATABASE_URL", "")
        if db and "postgres-test" not in db:
            problems.append(f"{container} DATABASE_URL не указывает на postgres-test: {db[:80]}")
        rd = env.get("REDIS_URL", "")
        if rd and "redis-test" not in rd:
            problems.append(f"{container} REDIS_URL не указывает на redis-test: {rd[:80]}")
        mg = env.get("MONGO_URL", "")
        if mg and "mongo-test" not in mg:
            problems.append(f"{container} MONGO_URL не указывает на mongo-test: {mg[:80]}")
        if env.get("APP_ENV") != "test":
            problems.append(f"{container} APP_ENV={env.get('APP_ENV', '<нет>')!r} — стенд не в режиме test")
    return {"id": "isolation", "ok": not problems,
            "detail": "; ".join(problems) if problems
                      else "backend/worker смотрят только на *-test объекты, APP_ENV=test",
            "evidence": evidence}


CHECKS = ("containers", "no-foreign-stack", "ports", "health", "nlp-model",
          "seed", "seed-version", "skip-auth", "isolation")


def run_preflight(probe, contour, expect_skip_auth):
    """Все проверки подряд; итоговый ok — конъюнкция. Порядок важен для читателя:
    сначала «тот ли стенд», потом «готов ли», потом «в каком режиме»."""
    results = [
        check_containers(probe),
        check_no_foreign_stack(probe),
        check_ports(probe),
        check_health(probe),
        check_nlp_model(probe),
        check_seed(probe),
        check_seed_version(probe),
        check_skip_auth(probe, expect_skip_auth),
        check_isolation(probe),
    ]
    return results


def main(argv=None):
    ap = argparse.ArgumentParser(description="Preflight тестового стенда доказательного прогона")
    ap.add_argument("--out", required=True, help="каталог результата (preflight.json)")
    ap.add_argument("--contour", default="synthetic", choices=("synthetic", "copy"),
                    help="контур данных прогона; фиксируется в результате")
    ap.add_argument("--expect-skip-auth", default=None, choices=("true", "false"),
                    help="ожидаемый SKIP_AUTH; без флага режим фиксируется без навязывания")
    ap.add_argument("--fixture", default=None,
                    help="каталог фикстуры probe.json — тесты и контрольные поломки без стека")
    args = ap.parse_args(argv)

    try:
        probe = FixtureProbe(args.fixture) if args.fixture else RealProbe()
    except (OSError, ValueError) as e:
        print(f"preflight: фикстура не читается: {e}", file=sys.stderr)
        return 2

    results = run_preflight(probe, args.contour, args.expect_skip_auth)
    ok_all = all(r["ok"] for r in results)
    failed = [r["id"] for r in results if not r["ok"]]

    doc = {
        "type": "verify-preflight",
        "version": 1,
        "ts": iso_now(),
        "contour": args.contour,
        "expect_skip_auth": args.expect_skip_auth,
        "ok": ok_all,
        "failed": failed,
        "checks": results,
    }
    os.makedirs(args.out, exist_ok=True)
    fp = os.path.join(args.out, "preflight.json")
    with open(fp, "w", encoding="utf-8", newline="") as f:
        json.dump(doc, f, ensure_ascii=False, indent=2)
        f.write("\n")

    if ok_all:
        print(f"preflight: стенд готов — {len(results)}/{len(results)} проверок зелёные; результат {fp}")
        return 0
    print(f"preflight: стенд НЕ готов — красные проверки: {', '.join(failed)}; результат {fp}",
          file=sys.stderr)
    for r in results:
        if not r["ok"]:
            print(f"  [{r['id']}] {r['detail']}", file=sys.stderr)
    print("прогон не начинается: сначала починить стенд, потом доказывать систему", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
