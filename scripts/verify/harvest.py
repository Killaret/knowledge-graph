#!/usr/bin/env python3
"""Harvest — сбор первичных окон доказательного прогона (VERIFY-HARNESS-1).

Вырезает срез логов контейнеров тестового стека за точные временные границы случая,
разделяет JSON-события системного журнала (конверт scripts/verify/event-schema.json) и
неструктурированные строки, читает хранилища только read-only запросами и формирует
каталог первичных данных прогона с индексом, на который журнал ссылается через `ref`.

    python harvest.py --case <invariant-id>/<case-no> --since <iso> --until <iso> --out <dir>
        [--containers kg-test-backend,kg-test-nlp] [--fixture-logs <dir>]
        [--store <имя>=<движок>:<запрос>]... [--fixture-stores <dir>]

Контейнеры хранилищ — env VERIFY_PG_CONTAINER / VERIFY_MONGO_CONTAINER / VERIFY_REDIS_CONTAINER
(или флаги --pg-container и т.п.); доступ к стенду — только env/config прогона, не код.

Правила:
- mutating-операций в harvest нет: запросы PostgreSQL — только SELECT/WITH…SELECT/EXPLAIN/SHOW
  одним оператором, без SELECT INTO и мутирующих функций; исполнение идёт в сессии
  default_transaction_read_only=on — серверный enforcement доказан живьём: SELECT INTO и
  nextval/setval падают с «cannot execute … in a read-only transaction» (kg-test-postgres,
  2026-12-28), так что пропущенная валидатором запись не пройдёт;
  Mongo — find/countDocuments/aggregate без $out/$merge;
  Redis — читающие команды из белого списка. Нарушение — отказ до обращения к стенду (код 2).
- Отказ в доступе, пустое окно, битый JSON — не «подтверждено», а находка в index.json
  (код выхода 1). Пустое окно журнала — не запись системы о решении.
- Индекс фиксирует образы/версии контейнеров и время сбора: перечитывание воспроизводимо.

Фикстурный режим (--fixture-logs/--fixture-stores) — сухая пара обвязки и тесты самого
harvest: вместо docker читаются файлы <svc>.log каталога фикстур, вместо хранилищ — <имя>.json.

Только стандартная библиотека Python 3. Тесты — test_harvest.py рядом.
"""
import argparse, datetime, json, os, re, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))

# Структурная проверка события системного журнала по конверту event-schema.json:
# обязательные поля, уровень из перечисления, имя события по шаблону. Полная JSON Schema
# не нужна: события без этих полей машинно не цитируемы, остальное — свободный data.
EVENT_REQUIRED = ("ts", "level", "service", "event", "msg", "layer", "request_id", "data")
EVENT_LEVELS = {"debug", "info", "warn", "error"}
EVENT_NAME_RE = re.compile(r"^[a-z][a-z0-9]*(\.[a-z0-9_]+){2,}$")

# Ключевые слова мутаций SQL. Проверка — после удаления строковых литералов: 'note.deleted'
# в WHERE — не мутация, а WITH x AS (DELETE …) — мутация, хоть и начинается с WITH.
SQL_MUTATION_RE = re.compile(
    r"\b(insert|update|delete|drop|alter|create|truncate|grant|revoke|copy|vacuum|analyze|call|"
    r"comment|reindex|cluster|refresh|lock|listen|notify|unlisten|set|reset|do|execute|into)\b", re.I)
# Мутирующие функции — первый слой с понятной причиной отказа до обращения к стенду.
# Живьём на kg-test-postgres доказано (2026-12-28): сервер сам блокирует nextval/setval
# в read-only транзакции («cannot execute nextval() in a read-only transaction»), поэтому
# второй слой ловит и их; статический список остаётся защитой в глубину на случай
# ослабления исполнительного слоя и даёт читаемую причину вместо серверной ошибки (ревью №87).
SQL_MUTATING_FN_RE = re.compile(
    r"\b(setval|nextval|pg_terminate_backend|pg_cancel_backend|pg_reload_conf|set_config|"
    r"lo_import|lo_export|pg_stat_reset(\w+)?)\s*\(", re.I)
SQL_HEAD_RE = re.compile(r"^\s*(select|with|explain|show)\b", re.I)

REDIS_READ_ONLY = {"get", "hget", "hgetall", "hmget", "lrange", "llen", "smembers", "scard",
                   "sismember", "zrange", "zrangebyscore", "zcard", "exists", "ttl", "pttl",
                   "type", "scan", "hscan", "sscan", "zscan", "keys", "mget", "strlen", "dbsize"}
MONGO_READ_OPS = {"find", "findOne", "countDocuments", "aggregate", "distinct", "estimatedDocumentCount"}
MONGO_MUTATING_STAGES = {"$out", "$merge"}


def strip_sql_literals(sql):
    """Строковые литералы и quoted-идентификаторы убираются перед проверкой ключевых слов:
    значение 'note.deleted' в WHERE не должно читаться мутацией."""
    sql = re.sub(r"'(?:[^']|'')*'", "?", sql)
    sql = re.sub(r'"(?:[^"]|"")*"', "?", sql)
    sql = re.sub(r"--[^\n]*", " ", sql)  # строчные комментарии
    return sql


def validate_pg_query(sql):
    """→ None если запрос read-only одним оператором, иначе причина отказа."""
    body = strip_sql_literals(sql).strip().rstrip(";")
    if ";" in body:
        return "несколько операторов в одном запросе — harvest выполняет один SELECT за раз"
    if not SQL_HEAD_RE.match(body):
        return "запрос не начинается с SELECT/WITH/EXPLAIN/SHOW — mutating-операции в harvest запрещены"
    m = SQL_MUTATION_RE.search(body)
    if m:
        return f"ключевое слово мутации {m.group(1).upper()} — harvest только читает хранилище"
    f = SQL_MUTATING_FN_RE.search(body)
    if f:
        return f"мутирующая функция {f.group(1)} — harvest только читает хранилище"
    return None


def validate_mongo_op(spec):
    """spec — dict collection/op/filter/pipeline. → None или причина отказа."""
    op = spec.get("op")
    if op not in MONGO_READ_OPS:
        return f"операция {op!r} вне read-only списка {sorted(MONGO_READ_OPS)}"
    if op == "aggregate":
        for stage in spec.get("pipeline") or []:
            if isinstance(stage, dict) and MONGO_MUTATING_STAGES & set(stage):
                return f"стадия {sorted(MONGO_MUTATING_STAGES & set(stage))} в pipeline — aggregate умеет писать"
    return None


def validate_redis_cmd(args):
    """→ None или причина отказа."""
    if not args:
        return "пустая команда"
    cmd = args[0].lower()
    if cmd not in REDIS_READ_ONLY:
        return f"команда {cmd.upper()} вне read-only списка — mutating-операции в harvest запрещены"
    return None


def parse_iso(v):
    """ISO-8601 с поясом → datetime с tzinfo; допускаются дробные секунды и Z."""
    t = re.sub(r"([+-]\d{2})(\d{2})$", r"\1:\2", v.strip().replace("Z", "+00:00"))
    return datetime.datetime.fromisoformat(t)


def iso_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def event_shape_ok(obj):
    """Структурная проверка конверта события: обязательные поля, enum уровня, шаблон имени."""
    if not isinstance(obj, dict):
        return False
    if any(k not in obj for k in EVENT_REQUIRED):
        return False
    if obj.get("level") not in EVENT_LEVELS:
        return False
    if not isinstance(obj.get("event"), str) or not EVENT_NAME_RE.match(obj["event"]):
        return False
    if not isinstance(obj.get("data"), dict):
        return False
    return True


def in_window(ts_str, since, until):
    """ts события в окне [since, until]; битое время — вне окна (не прячем: такая строка
    попадёт в unparsed как неструктурированная)."""
    try:
        t = parse_iso(ts_str)
    except (ValueError, TypeError):
        return None
    if since and t < since:
        return False
    if until and t > until:
        return False
    return True


def split_log_lines(lines, since, until, fixture_mode):
    """Разбор строк одного контейнера. → (events, unparsed, broken, excluded).

    Строка, начинающаяся с '{', — кандидат события: битый JSON или не конверт — находка
    (broken), а не шум. В docker-режиме фильтрацию окна делает сам docker (--since/--until),
    проверка ts здесь — контрольная; в фикстурном — фильтруем по ts конверта, строки без
    читаемого времени не отфильтровать — уходят в unparsed как есть."""
    events, unparsed, broken, excluded = [], [], [], 0
    for line in lines:
        s = line.rstrip("\n")
        if not s.strip():
            continue
        if not s.lstrip().startswith("{"):
            unparsed.append(s)
            continue
        try:
            obj = json.loads(s)
        except ValueError:
            broken.append(s[:200])
            continue
        if not event_shape_ok(obj):
            broken.append(s[:200])
            continue
        w = in_window(obj.get("ts", ""), since, until)
        if fixture_mode and w is False:
            excluded += 1
            continue
        if w is None:
            unparsed.append(s)  # конверт с нечитаемым ts — не событие для окна
            continue
        events.append(obj)
    return events, unparsed, broken, excluded


def docker_text(args, timeout=60):
    """→ (код, stdout, stderr). docker недоступен/отказал — код не 0, это находка access-denied."""
    try:
        p = subprocess.run(["docker"] + args, capture_output=True, text=True, timeout=timeout)
        return p.returncode, p.stdout, p.stderr.strip()
    except (OSError, subprocess.TimeoutExpired) as e:
        return 127, "", str(e)


def container_images(containers):
    """Версии образов/контейнеров для воспроизводимости перечитывания."""
    out = {}
    for c in containers:
        code, stdout, _ = docker_text(["inspect", "--format", "{{.Config.Image}} {{.Image}}", c])
        out[c] = stdout.strip() if code == 0 and stdout.strip() else "недоступен"
    return out


def harvest_container(svc, since, until, outdir, fixture_dir, findings):
    """Окно логов одного контейнера → файлы events.jsonl/unparsed.log, сводка для индекса."""
    os.makedirs(outdir, exist_ok=True)
    if fixture_dir is not None:
        fp = os.path.join(fixture_dir, svc + ".log")
        try:
            with open(fp, encoding="utf-8", errors="replace") as f:
                lines = f.read().splitlines()
        except OSError:
            findings.append({"type": "access-denied", "window": svc,
                             "detail": f"фикстура {fp} не читается"})
            lines = []
    else:
        args = ["logs"]
        if since:
            args += ["--since", since.isoformat()]
        if until:
            args += ["--until", until.isoformat()]
        args.append(svc)
        code, stdout, stderr = docker_text(args)
        if code != 0:
            findings.append({"type": "access-denied", "window": svc,
                             "detail": f"docker logs rc={code}: {stderr[:200]}"})
            lines = []
        else:
            lines = stdout.splitlines()
    events, unparsed, broken, excluded = split_log_lines(lines, since, until, fixture_dir is not None)
    for b in broken:
        findings.append({"type": "broken-json", "window": svc, "detail": b})
    if not events and not unparsed and not broken:
        findings.append({"type": "empty-window", "window": svc,
                         "detail": "в окне случая нет строк — пустое окно не запись о решении"})
    with open(os.path.join(outdir, svc + ".events.jsonl"), "w", encoding="utf-8") as f:
        for e in events:
            f.write(json.dumps(e, ensure_ascii=False) + "\n")
    with open(os.path.join(outdir, svc + ".unparsed.log"), "w", encoding="utf-8") as f:
        for u in unparsed:
            f.write(u + "\n")
    summary = {}
    for e in events:
        key = e.get("event", "?")
        summary[key] = summary.get(key, 0) + 1
    return {"events": len(events), "unparsed": len(unparsed), "broken": len(broken),
            "out_of_window": excluded, "event_counts": summary}


def run_store_query(name, spec, containers_env, fixture_dir, findings):
    """Read-only запрос к хранилищу или чтение фикстуры. → (результат для index, данные)."""
    engine = spec["engine"]
    if fixture_dir is not None:
        fp = os.path.join(fixture_dir, name + ".json")
        try:
            with open(fp, encoding="utf-8") as f:
                data = json.load(f)
            return {"engine": engine, "fixture": True, "rows": len(data) if isinstance(data, list) else 1}, data
        except (OSError, ValueError) as e:
            findings.append({"type": "store-error", "window": name, "detail": f"фикстура хранилища: {e}"})
            return {"engine": engine, "fixture": True, "error": str(e)}, None
    if engine == "pg":
        bad = validate_pg_query(spec["query"])
        if bad:
            raise ValueError(f"PostgreSQL: {bad}")
        container = containers_env.get("pg")
        if not container:
            raise ValueError("PostgreSQL: не задан VERIFY_PG_CONTAINER/--pg-container")
        # Гарантия второго слоя (ревью №87): вся сессия read-only — даже конструкция,
        # пропущенная статическим валидатором, упадёт на сервере с ошибкой, а ошибка —
        # находка в index.json, не «подтверждено». Read-only роль хранилища — следующее
        # усиление за пределами этой задачи.
        code, stdout, stderr = docker_text(
            ["exec", "-e", "PGOPTIONS=-c default_transaction_read_only=on",
             container, "psql", "-U", os.environ.get("VERIFY_PG_USER", "postgres"),
             "-d", os.environ.get("VERIFY_PG_DB", "knowledge_test"),
             "-At", "-c", spec["query"]])
        if code != 0:
            findings.append({"type": "store-error", "window": name, "detail": f"psql rc={code}: {stderr[:200]}"})
            return {"engine": engine, "error": stderr[:200]}, None
        rows = [r for r in stdout.splitlines() if r.strip()]
        return {"engine": engine, "rows": len(rows)}, rows
    if engine == "mongo":
        bad = validate_mongo_op(spec)
        if bad:
            raise ValueError(f"MongoDB: {bad}")
        container = containers_env.get("mongo")
        if not container:
            raise ValueError("MongoDB: не задан VERIFY_MONGO_CONTAINER/--mongo-container")
        coll, op = spec["collection"], spec["op"]
        if op == "aggregate":
            expr = f"db.getCollection({json.dumps(coll)}).aggregate({json.dumps(spec.get('pipeline') or [])}).toArray()"
        elif op in ("find",):
            expr = f"db.getCollection({json.dumps(coll)}).find({json.dumps(spec.get('filter') or {})}).limit(500).toArray()"
        else:
            expr = f"db.getCollection({json.dumps(coll)})[{json.dumps(op)}]({json.dumps(spec.get('filter') or {})})"
        eval_js = f"print(JSON.stringify({expr}))"
        code, stdout, stderr = docker_text(
            ["exec", container, "mongosh", os.environ.get("VERIFY_MONGO_DB", "knowledge_test"),
             "--quiet", "--eval", eval_js])
        if code != 0:
            findings.append({"type": "store-error", "window": name, "detail": f"mongosh rc={code}: {stderr[:200]}"})
            return {"engine": engine, "error": stderr[:200]}, None
        try:
            data = json.loads(stdout.strip().splitlines()[-1]) if stdout.strip() else None
        except (ValueError, IndexError):
            data = stdout.strip()
        rows = len(data) if isinstance(data, list) else (1 if data is not None else 0)
        return {"engine": engine, "rows": rows}, data
    if engine == "redis":
        bad = validate_redis_cmd(spec.get("args") or [])
        if bad:
            raise ValueError(f"Redis: {bad}")
        container = containers_env.get("redis")
        if not container:
            raise ValueError("Redis: не задан VERIFY_REDIS_CONTAINER/--redis-container")
        code, stdout, stderr = docker_text(["exec", container, "redis-cli"] + spec["args"])
        if code != 0:
            findings.append({"type": "store-error", "window": name, "detail": f"redis-cli rc={code}: {stderr[:200]}"})
            return {"engine": engine, "error": stderr[:200]}, None
        rows = [r for r in stdout.splitlines() if r.strip()]
        return {"engine": engine, "rows": len(rows)}, rows
    raise ValueError(f"неизвестный движок хранилища: {engine!r} — ожидалось pg/mongo/redis")


def parse_store_spec(text):
    """'БД=pg:SELECT …' / 'MG=mongo:{"collection":…}' / 'RD=redis:GET key' → (имя, spec)."""
    if "=" not in text:
        raise ValueError(f"--store без '=' : {text!r}")
    name, rest = text.split("=", 1)
    name = name.strip()
    if not name:
        raise ValueError("--store с пустым именем окна")
    if rest.startswith("pg:"):
        return name, {"engine": "pg", "query": rest[3:]}
    if rest.startswith("mongo:"):
        spec = json.loads(rest[len("mongo:"):])
        if not isinstance(spec, dict):
            raise ValueError("mongo-запрос — JSON-объект с collection/op")
        spec["engine"] = "mongo"
        return name, spec
    if rest.startswith("redis:"):
        return name, {"engine": "redis", "args": rest[len("redis:"):].split()}
    raise ValueError(f"движок хранилища не распознан в {text!r} — ожидалось pg:/mongo:/redis:")


def main(argv=None):
    ap = argparse.ArgumentParser(description="Сбор первичных окон доказательного прогона")
    ap.add_argument("--case", required=True, help="идентификатор случая: <invariant-id>/<case-no>")
    ap.add_argument("--since", help="начало окна, ISO-8601 с поясом")
    ap.add_argument("--until", help="конец окна, ISO-8601 с поясом")
    ap.add_argument("--out", required=True, help="каталог первичных данных прогона")
    ap.add_argument("--containers", default="", help="контейнеры стека через запятую")
    ap.add_argument("--fixture-logs", help="каталог фикстурных логов <svc>.log вместо docker")
    ap.add_argument("--fixture-stores", help="каталог фикстурных ответов хранилищ <имя>.json")
    ap.add_argument("--store", action="append", default=[],
                    help="окно хранилища: 'ИМЯ=pg:SELECT …' | 'ИМЯ=mongo:{\"collection\":…,\"op\":…}' | 'ИМЯ=redis:GET k'")
    ap.add_argument("--pg-container", default=os.environ.get("VERIFY_PG_CONTAINER", ""))
    ap.add_argument("--mongo-container", default=os.environ.get("VERIFY_MONGO_CONTAINER", ""))
    ap.add_argument("--redis-container", default=os.environ.get("VERIFY_REDIS_CONTAINER", ""))
    a = ap.parse_args(argv)
    utf8_stdio()

    try:
        since = parse_iso(a.since) if a.since else None
        until = parse_iso(a.until) if a.until else None
    except ValueError as e:
        print(f"harvest: битое время окна: {e}", file=sys.stderr)
        return 2
    if since and until and since > until:
        print("harvest: since позже until — окно пустое по построению", file=sys.stderr)
        return 2

    case_dir = os.path.join(a.out, re.sub(r"[^\w.-]+", "_", a.case))
    logs_dir = os.path.join(case_dir, "logs")
    stores_dir = os.path.join(case_dir, "stores")
    findings = []

    containers = [c.strip() for c in a.containers.split(",") if c.strip()]
    if a.fixture_logs is not None:
        wanted = set(containers)
        try:
            available = {fn[:-4] for fn in os.listdir(a.fixture_logs) if fn.endswith(".log")}
        except OSError as e:
            print(f"harvest: каталог фикстур не читается: {e}", file=sys.stderr)
            return 2
        containers = sorted(available if not wanted else wanted & available)
        missing = wanted - available
        for m in sorted(missing):
            findings.append({"type": "access-denied", "window": m, "detail": "нет фикстурного файла логов"})
    if not containers and not a.store:
        print("harvest: ни контейнеров, ни окон хранилищ — собирать нечего", file=sys.stderr)
        return 2

    windows = {}
    for svc in containers:
        windows[svc] = harvest_container(svc, since, until, logs_dir, a.fixture_logs, findings)

    stores = {}
    if a.store:
        os.makedirs(stores_dir, exist_ok=True)
        containers_env = {"pg": a.pg_container, "mongo": a.mongo_container, "redis": a.redis_container}
        for text in a.store:
            try:
                name, spec = parse_store_spec(text)
            except (ValueError, json.JSONDecodeError) as e:
                print(f"harvest: --store не разобран: {e}", file=sys.stderr)
                return 2
            try:
                meta, data = run_store_query(name, spec, containers_env, a.fixture_stores, findings)
            except ValueError as e:
                print(f"harvest: отказ до обращения к стенду: {e}", file=sys.stderr)
                return 2
            meta["query"] = text.split("=", 1)[1] if "=" in text else ""
            stores[name] = meta
            with open(os.path.join(stores_dir, name + ".json"), "w", encoding="utf-8") as f:
                json.dump(data, f, ensure_ascii=False, indent=1)

    images = {c: "fixture" for c in containers} if a.fixture_logs is not None else container_images(containers)
    index = {
        "case": a.case,
        "since": a.since,
        "until": a.until,
        "collected_at": iso_now(),
        "fixture": a.fixture_logs is not None,
        "containers": containers,
        "images": images,
        "windows": windows,
        "stores": stores,
        "findings": findings,
    }
    os.makedirs(case_dir, exist_ok=True)
    with open(os.path.join(case_dir, "index.json"), "w", encoding="utf-8") as f:
        json.dump(index, f, ensure_ascii=False, indent=1)

    total_events = sum(w["events"] for w in windows.values())
    print(f"harvest[{a.case}]: событий {total_events}, окон {len(windows)}, "
          f"хранилищ {len(stores)}, находок {len(findings)} → {case_dir}")
    for f_ in findings:
        print(f"  находка[{f_['type']}] {f_['window']}: {f_['detail'][:120]}", file=sys.stderr)
    return 1 if findings else 0


def utf8_stdio():
    """Вывод — всегда UTF-8, как в check-run.py: на Windows вывод в канал идёт в кодировке
    локали (cp1251), и «→» в сводке ронял print с UnicodeEncodeError."""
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
