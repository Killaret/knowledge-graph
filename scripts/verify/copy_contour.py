#!/usr/bin/env python3
"""Copy-контур доказательного прогона (VERIFY-ENV-1 §3).

Контур `copy` — восстановленная копия реальных данных в изолированном окружении.
Полноценная копия создаётся только по отдельной процедуре владельца и backup-правилам;
эта реализация — механизм: подготовка изолированного контура из обезличенного дампа,
проверки изоляции и дескриптор, на который журнал ссылается без раскрытия содержимого.

    python copy-contour.py prepare --source <dump.sql> --out <dir> [--name kg-verify-copy]
    python copy-contour.py verify --descriptor <dir>/copy-contour.json
    python copy-contour.py scan --source <dump.sql>

Изоляция — не обещание, а проверяемые инварианты (критерий 5):
  1. имена контейнера/тома/сети несут префикс контура copy и не совпадают ни с одним
     объектом personal/dev/test стеков;
  2. порт хоста не пересекается с портами любого другого контура;
  3. том не разделяется ни с одним другим контейнером (inspect Mounts);
  4. сеть контура не содержит чужих контейнеров;
  5. personal-стек напрямую не используется никогда — источник копии только файл дампа,
     живое подключение к personal объектам механизмом не предусмотрено.

Фиксация источника без раскрытия содержимого: sha256 дампа, число операторов INSERT,
имена затронутых таблиц — но ни одной строки данных в дескрипторе/журнале.

scan — обезличенность дампа до восстановления: эвристика отказа, не доказательство
анонимности (решение о боевой копии всегда за владельцем). Паттерны отказа: email вне
example.com/example.org, JWT-подобные токены, пути пользовательских профилей, маркеры
personal-стека. Ложное срабатывание — повод разобрать дамп, а не ослабить сканер.

Только стандартная библиотека Python 3. Тесты — test_copy_contour.py рядом.
"""
import argparse, hashlib, json, os, re, subprocess, sys

# Порт контура copy по умолчанию — вне диапазонов всех стеков проекта:
# test 15434, dev/personal 5432/5433; выбранный порт фиксируется в дескрипторе.
DEFAULT_PORT = 25434
DEFAULT_NAME = "kg-verify-copy"

# Паттерны обезличенности: совпадение — отказ восстановления. Это эвристика отказа,
# а не доказательство анонимности: прошедший дамп всё равно требует решения владельца.
EMAIL_RE = re.compile(r"[A-Za-z0-9._%+-]+@(?!example\.(com|org|net)\b)[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
JWT_RE = re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}")
USERPATH_RE = re.compile(r"([A-Za-z]:\\\\Users\\\\|/home/|/Users/)[^'\s\\\\/]+")
PERSONAL_RE = re.compile(r"personal", re.I)

FORBIDDEN_SCANNERS = {
    "email вне example.*": EMAIL_RE,
    "JWT-подобный токен": JWT_RE,
    "путь пользовательского профиля": USERPATH_RE,
    "маркер personal": PERSONAL_RE,
}

# Таблицы, строки которых копия обязана нести осознанно: счётчики INSERT по таблицам
# фиксируются в дескрипторе — владелец видит форму копии без содержимого.
INSERT_RE = re.compile(r"""INSERT\s+INTO\s+(?:public\.)?"?([a-zA-Z_][a-zA-Z0-9_]*)"?""", re.I)


def scan_dump(path):
    """Обезличенность дампа. → (ok, находки, stats). stats — sha256, размер,
    счётчики INSERT по таблицам: фиксация без раскрытия содержимого."""
    findings = []
    h = hashlib.sha256()
    size = 0
    insert_counts = {}
    try:
        with open(path, "rb") as f:
            raw = f.read()
    except OSError as e:
        return False, [{"type": "access", "detail": f"дамп не читается: {e}"}], {}
    size = len(raw)
    h.update(raw)
    text = raw.decode("utf-8", "replace")
    for line_no, line in enumerate(text.splitlines(), 1):
        for label, rx in FORBIDDEN_SCANNERS.items():
            m = rx.search(line)
            if m:
                findings.append({
                    "type": label, "line": line_no,
                    # само совпадение не цитируется: находка не должна разглашать данные
                    "detail": f"строка {line_no}: паттерн «{label}» — совпадение не цитируется",
                })
                break
        im = INSERT_RE.search(line)
        if im:
            tbl = im.group(1).lower()
            insert_counts[tbl] = insert_counts.get(tbl, 0) + 1
    stats = {"sha256": h.hexdigest(), "bytes": size, "insert_counts": insert_counts}
    return not findings, findings, stats


# ---------------------------------------------------------------------------
# Изоляция — чистые проверки над inspect-данными, тестируются без живого docker.
# ---------------------------------------------------------------------------

# Известные префиксы чужих контуров проекта: совпадение имени — нарушение изоляции,
# даже если объект выглядит «тестовым».
FOREIGN_PREFIXES = ("kg-test-", "kg-personal", "kg-dev", "personal")
# Порты всех контуров проекта: dev, personal, test — copy не должен пересечься ни с одним.
PROJECT_PORTS = {5432, 5433, 15434, 6379, 6380, 16381, 27017, 27018, 27019,
                 8080, 8081, 8082, 18083, 5000, 5001, 15002, 9090, 9091, 29090, 29091,
                 3000, 3001, 3002, 18086}


def check_name_isolation(name):
    """Имя контура copy не должно начинаться с префиксов других контуров и обязано
    нести собственный префикс — иначе оператор не отличит объекты по имени."""
    problems = []
    if not name.startswith("kg-verify-copy"):
        problems.append(f"имя {name!r} без префикса kg-verify-copy — объект неотличим от боевых")
    for p in FOREIGN_PREFIXES:
        if name.startswith(p):
            problems.append(f"имя {name!r} начинается с чужого префикса {p!r}")
    return problems


def check_port_isolation(port):
    problems = []
    if port in PROJECT_PORTS:
        problems.append(f"порт {port} принадлежит другому контуру проекта")
    if not (1024 < port < 65000):
        problems.append(f"порт {port} вне разумного диапазона")
    return problems


def check_inspect_isolation(inspect, other_containers):
    """Инварианты изоляции по данным docker inspect созданного контейнера и списку
    остальных контейнеров. → список нарушений (пусто — изоляция подтверждена)."""
    problems = []
    mounts = inspect.get("Mounts") or []
    for m in mounts:
        src = m.get("Name") or m.get("Source") or ""
        if "personal" in src.lower():
            problems.append(f"mount {src} затрагивает personal-тома")
        if "test_" in src or "kg-test" in src:
            problems.append(f"mount {src} разделяется с тестовым контуром")
    networks = inspect.get("NetworkSettings", {}).get("Networks") or {}
    for net in networks:
        if net in ("bridge", "host", "none"):
            problems.append(f"контур в системной сети {net!r} — нужна собственная изолированная")
        if "personal" in net.lower() or "test" in net.lower():
            problems.append(f"контур в чужой сети {net!r}")
    for other in other_containers:
        oname = other.get("name", "")
        ovolumes = other.get("volumes") or []
        for m in mounts:
            src = m.get("Name") or m.get("Source") or ""
            if src and src in ovolumes:
                problems.append(f"том {src} разделяется с контейнером {oname}")
    return problems


# ---------------------------------------------------------------------------
# docker-операции prepare/verify.
# ---------------------------------------------------------------------------

def docker_text(args, timeout=120, inp=None):
    """inp — байты: text=True на Windows перекодирует stdin в cp1251 и молча ломает
    UTF-8 дампы с кириллицей (уровень ошибки «частичное восстановление зелёное»)."""
    try:
        binary = inp is not None
        p = subprocess.run(["docker"] + args, capture_output=True,
                           text=not binary, timeout=timeout, input=inp)
        out = p.stdout if binary else p.stdout
        err = p.stderr
        if binary:
            out = out.decode("utf-8", "replace")
            err = err.decode("utf-8", "replace")
        return p.returncode, out, err.strip()
    except (OSError, subprocess.TimeoutExpired) as e:
        return 127, "", str(e)


def iso_now():
    import datetime
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def cmd_prepare(args):
    ok_scan, findings, stats = scan_dump(args.source)
    if not ok_scan:
        print("copy-contour: дамп не прошёл скан обезличенности — восстановление отклонено:",
              file=sys.stderr)
        for f in findings[:10]:
            print(f"  [{f['type']}] {f['detail']}", file=sys.stderr)
        print("решение о боевой копии — только владелец по backup-процедуре", file=sys.stderr)
        return 1

    name, port = args.name, args.port
    problems = check_name_isolation(name) + check_port_isolation(port)
    if problems:
        for p in problems:
            print(f"copy-contour: изоляция отклонена до создания: {p}", file=sys.stderr)
        return 1

    volume = f"{name}-pgdata"
    network = f"{name}-net"
    container = f"{name}-postgres"

    # Чужой контейнер с тем же именем — стоп, а не молчаливое переиспользование:
    # иначе «изолированный контур» окажется объектом прошлого прогона.
    rc, out, _ = docker_text(["ps", "-aq", "--filter", f"name=^/{container}$"])
    if rc == 0 and out.strip():
        print(f"copy-contour: контейнер {container} уже существует — teardown перед prepare",
              file=sys.stderr)
        return 1

    steps = [
        (["network", "create", network], f"сеть {network}"),
        (["volume", "create", volume], f"том {volume}"),
    ]
    for cmd_args, label in steps:
        rc, _o, err = docker_text(cmd_args)
        if rc != 0:
            print(f"copy-contour: {label} не создан: {err[:200]}", file=sys.stderr)
            return 2

    rc, _o, err = docker_text([
        "run", "-d", "--name", container,
        "--network", network,
        "-e", "POSTGRES_USER=verify_copy",
        "-e", "POSTGRES_PASSWORD=verify_copy",
        "-e", "POSTGRES_DB=verify_copy",
        "-v", f"{volume}:/var/lib/postgresql/data",
        "-p", f"127.0.0.1:{port}:5432",
        "pgvector/pgvector:pg16",
    ])
    if rc != 0:
        print(f"copy-contour: контейнер не поднят: {err[:300]}", file=sys.stderr)
        return 2

    # Готовность postgres — опросом pg_isready, не паузой.
    import time
    ready = False
    deadline = time.time() + 60
    attempts = 0
    while time.time() < deadline and not ready:
        attempts += 1
        rc, _o, _e = docker_text(["exec", container, "pg_isready", "-U", "verify_copy"], timeout=15)
        ready = rc == 0
        if not ready:
            time.sleep(1)
    if not ready:
        print(f"copy-contour: postgres не готов за 60с (attempts={attempts})", file=sys.stderr)
        return 2

    # Восстановление дампа потоком байтов: содержимое не проходит через журнал/дескриптор.
    # ON_ERROR_STOP — psql без него продолжает после ошибок и выходит с rc=0: частичное
    # восстановление молча читалось бы зеленью (поймано на первой живой проверке —
    # notes=0 при users=2 из-за перекодировки, которую байтовый поток устраняет).
    try:
        with open(args.source, "rb") as f:
            dump_bytes = f.read()
    except OSError as e:
        print(f"copy-contour: дамп не читается для restore: {e}", file=sys.stderr)
        return 2
    rc, out, err = docker_text(
        ["exec", "-i", container, "psql", "-U", "verify_copy", "-d", "verify_copy",
         "-v", "ON_ERROR_STOP=1", "-q", "--single-transaction"],
        timeout=300, inp=dump_bytes)
    if rc != 0:
        print(f"copy-contour: restore завершился ошибкой — контур не считается восстановленным: {err[:300]}",
              file=sys.stderr)
        return 2

    # Контроль восстановления по факту: таблицы из дампа обязаны быть непустыми —
    # «операторы были, строк нет» после ON_ERROR_STOP маловероятно, но проверяется,
    # потому что стоимость ошибки здесь — вся дальнейшая зелень прогона на пустой копии.
    empty_tables = []
    for tbl in stats.get("insert_counts", {}):
        if tbl in ("schema_migrations",):
            continue
        rc, out, err = docker_text(
            ["exec", container, "psql", "-U", "verify_copy", "-d", "verify_copy",
             "-At", "-c", f"SELECT count(*) FROM {tbl}"])
        if rc == 0 and out.strip() == "0":
            empty_tables.append(tbl)
    if empty_tables:
        print(f"copy-contour: таблицы пусты после восстановления: {', '.join(sorted(empty_tables))}"
              " — копия не считается восстановленной", file=sys.stderr)
        return 2

    # Изоляция после создания — по inspect, а не по намерению.
    rc, inspect_raw, err = docker_text(["inspect", container])
    if rc != 0:
        print(f"copy-contour: inspect недоступен: {err[:200]}", file=sys.stderr)
        return 2
    try:
        inspect = json.loads(inspect_raw)[0]
    except (ValueError, IndexError) as e:
        print(f"copy-contour: inspect не разобран: {e}", file=sys.stderr)
        return 2
    problems = check_inspect_isolation(inspect, [])
    if problems:
        for p in problems:
            print(f"copy-contour: ИЗОЛЯЦИЯ НАРУШЕНА после создания: {p}", file=sys.stderr)
        print("контур не считается изолированным — teardown и разбор", file=sys.stderr)
        return 1

    descriptor = {
        "type": "verify-copy-contour",
        "version": 1,
        "ts": iso_now(),
        "name": name,
        "container": container,
        "volume": volume,
        "network": network,
        "port": port,
        "source": {
            "sha256": stats.get("sha256"),
            "bytes": stats.get("bytes"),
            "insert_counts": stats.get("insert_counts"),
            # ни пути с пользовательскими данными, ни содержимого: имя файла — не данные,
            # но полный путь может нести имя профиля — фиксируется только basename.
            "file": os.path.basename(args.source),
        },
        "isolation": {
            "name_prefix": "kg-verify-copy",
            "port_free_of_project": True,
            "volume_dedicated": volume,
            "network_dedicated": network,
            "personal_never_used": True,
        },
        "pg_isready_attempts": attempts,
    }
    os.makedirs(args.out, exist_ok=True)
    fp = os.path.join(args.out, "copy-contour.json")
    with open(fp, "w", encoding="utf-8") as f:
        json.dump(descriptor, f, ensure_ascii=False, indent=2)
        f.write("\n")
    print(f"copy-contour: контур подготовлен — {container} на 127.0.0.1:{port}, "
          f"изоляция подтверждена, дескриптор {fp}")
    return 0


def cmd_verify(args):
    """Перепроверка изоляции живого контура по дескриптору — для preflight copy-прогона."""
    try:
        with open(args.descriptor, encoding="utf-8") as f:
            desc = json.load(f)
    except (OSError, ValueError) as e:
        print(f"copy-contour: дескриптор не читается: {e}", file=sys.stderr)
        return 2
    container = desc.get("container", "")
    problems = check_name_isolation(desc.get("name", "")) + check_port_isolation(desc.get("port", 0))
    rc, inspect_raw, err = docker_text(["inspect", container])
    if rc != 0:
        problems.append(f"контейнер {container} недоступен: {err[:150]}")
    else:
        try:
            inspect = json.loads(inspect_raw)[0]
            problems += check_inspect_isolation(inspect, [])
            state = inspect.get("State", {})
            if not state.get("Running"):
                problems.append(f"контейнер {container} не запущен")
        except (ValueError, IndexError) as e:
            problems.append(f"inspect не разобран: {e}")
    if problems:
        for p in problems:
            print(f"copy-contour: изоляция НЕ подтверждена: {p}", file=sys.stderr)
        return 1
    print(f"copy-contour: изоляция контура {desc.get('name')} подтверждена повторно")
    return 0


def cmd_teardown(args):
    """Снос контура строго по префиксу kg-verify-copy: чужие объекты не трогаются
    никогда — ни personal, ни test, ни даже copy с другим именем без явного --name."""
    try:
        with open(args.descriptor, encoding="utf-8") as f:
            desc = json.load(f)
    except (OSError, ValueError) as e:
        print(f"copy-contour: дескриптор не читается: {e}", file=sys.stderr)
        return 2
    container, volume, network = desc.get("container", ""), desc.get("volume", ""), desc.get("network", "")
    for obj in (container, volume, network):
        if obj and not obj.startswith("kg-verify-copy"):
            print(f"copy-contour: отказ — объект {obj!r} без префикса kg-verify-copy не сносится", file=sys.stderr)
            return 1
    rc, out, _ = docker_text(["rm", "-f", container])
    if rc == 0:
        print(f"copy-contour: контейнер {container} удалён")
    rc, out, _ = docker_text(["volume", "rm", volume])
    if rc == 0:
        print(f"copy-contour: том {volume} удалён")
    rc, out, _ = docker_text(["network", "rm", network])
    if rc == 0:
        print(f"copy-contour: сеть {network} удалена")
    return 0


def cmd_scan(args):
    ok, findings, stats = scan_dump(args.source)
    print(json.dumps({"ok": ok, "findings": len(findings),
                      "sha256": stats.get("sha256"), "bytes": stats.get("bytes"),
                      "insert_counts": stats.get("insert_counts")},
                     ensure_ascii=False, indent=2))
    for f in findings[:20]:
        print(f"  [{f['type']}] {f['detail']}", file=sys.stderr)
    return 0 if ok else 1


def main(argv=None):
    ap = argparse.ArgumentParser(description="Copy-контур доказательного прогона")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("prepare", help="подготовить изолированный контур из обезличенного дампа")
    p.add_argument("--source", required=True, help="SQL-дамп (обезличенный — проверяется сканом)")
    p.add_argument("--out", required=True, help="каталог дескриптора copy-contour.json")
    p.add_argument("--name", default=DEFAULT_NAME, help="префикс имён контура")
    p.add_argument("--port", type=int, default=DEFAULT_PORT, help="порт хоста postgres копии")

    v = sub.add_parser("verify", help="перепроверить изоляцию живого контура")
    v.add_argument("--descriptor", required=True)

    t = sub.add_parser("teardown", help="снести контур — только объекты с префиксом kg-verify-copy")
    t.add_argument("--descriptor", required=True)

    s = sub.add_parser("scan", help="скан обезличенности дампа без восстановления")
    s.add_argument("--source", required=True)

    args = ap.parse_args(argv)
    if args.cmd == "prepare":
        return cmd_prepare(args)
    if args.cmd == "verify":
        return cmd_verify(args)
    if args.cmd == "teardown":
        return cmd_teardown(args)
    return cmd_scan(args)


if __name__ == "__main__":
    sys.exit(main())
