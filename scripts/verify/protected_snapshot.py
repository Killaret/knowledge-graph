#!/usr/bin/env python3
"""protected_snapshot.py — read-only снимок защищённой проекции прогона.

VERIFY-PROFILE-1, решение владельца 160: защищённая проекция — пользовательские
`notes`, ручные `links` (`source_type <> 'gamma'`, legacy NULL считается ручной
связью) и `link_suppressions`. Производные embedding/NLP/gamma/outbox/closure,
рекомендации, кэши и очереди в проекцию не входят.

Формат файла — JSON Lines: первая строка заголовок с `projection_sha256`, дальше
одна строка на объект проекции. Хеш считается только по защищённым таблицам и не
включает `captured_at`, поэтому одинаковое содержимое даёт одинаковый хеш.

    python scripts/verify/protected_snapshot.py --out protected-before.jsonl
    python scripts/verify/protected_snapshot.py --out protected-after.jsonl \
        --pg-container kg-test-postgres --pg-user kb_user --pg-db knowledge_test

Доступ к живой БД — только `docker exec psql` в сессии
`default_transaction_read_only=on`; SQL здесь фиксированный SELECT, не ввод
оператора. Только стандартная библиотека Python 3.
"""

import argparse
import datetime
import hashlib
import json
import os
import subprocess
import sys

SNAPSHOT_KIND = "verify-protected-snapshot"
SNAPSHOT_VERSION = 1
PROTECTED_TABLES = ("notes", "links", "link_suppressions")

# Фиксированные SELECT-проекции решения 160. Порядок строк стабилен (ORDER BY id),
# поэтому снимок перечитываем и хешируемо воспроизводим.
PROTECTED_QUERIES = {
    "notes": """
SELECT jsonb_build_object(
  'id', id,
  'title', title,
  'content', content,
  'type', type,
  'metadata', metadata,
  'deleted_at', deleted_at
)::text
FROM notes
ORDER BY id
""",
    # source_type IS NULL — legacy-ручная связь: gamma всегда записывает 'gamma',
    # поэтому NULL нельзя терять, иначе старые ручные связи выпадут из защиты.
    "links": """
SELECT jsonb_build_object(
  'id', id,
  'source_note_id', source_note_id,
  'target_note_id', target_note_id,
  'link_type', link_type,
  'source_type', source_type,
  'weight', weight,
  'metadata', metadata,
  'deleted_at', deleted_at
)::text
FROM links
WHERE source_type <> 'gamma' OR source_type IS NULL
ORDER BY id
""",
    "link_suppressions": """
SELECT jsonb_build_object(
  'id', id,
  'note_a_id', note_a_id,
  'note_b_id', note_b_id,
  'link_type', link_type
)::text
FROM link_suppressions
ORDER BY id
""",
}


def canonical_json(value):
    """Каноническая сериализация для хеша и сравнения: ключи отсортированы,
    insignificant whitespace убран, Unicode не экранируется."""
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def keyed_projection(projection):
    """projection в формате {table: [row, …]} → {table: {id: row}} с валидацией.
    Неизвестные таблицы игнорируются вызывающим кодом, здесь остаются только
    защищённые — сравнение физически не может принять производные за чужие."""
    out = {}
    for table in PROTECTED_TABLES:
        rows = projection.get(table, [])
        if not isinstance(rows, list):
            raise ValueError(f"проекция {table}: ожидался список строк")
        keyed = {}
        for row in rows:
            if not isinstance(row, dict):
                raise ValueError(f"проекция {table}: строка не объект")
            if "id" not in row:
                raise ValueError(f"проекция {table}: строка без id")
            oid = str(row["id"])
            if oid in keyed:
                raise ValueError(f"проекция {table}: дублирующийся id {oid}")
            keyed[oid] = row
        out[table] = keyed
    return out


def projection_sha256(projection):
    """Содержательный хеш защищённой проекции без времени снятия снимка."""
    keyed = keyed_projection(projection)
    lines = []
    for table in PROTECTED_TABLES:
        for oid in sorted(keyed[table]):
            lines.append(table + "\x00" + oid + "\x00" + canonical_json(keyed[table][oid]))
    return hashlib.sha256("\n".join(lines).encode("utf-8")).hexdigest()


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def parse_captured_at(value, origin="снимок"):
    """captured_at обязан быть осознанным ISO-8601 с поясом: парность before/after
    проверяется по нему, naive-время делало бы порядок неопределённым."""
    if not isinstance(value, str) or not value:
        raise ValueError(f"{origin}: captured_at отсутствует или не строка")
    try:
        dt = datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError as e:
        raise ValueError(f"{origin}: captured_at {value!r} не ISO-8601") from e
    if dt.tzinfo is None or dt.utcoffset() is None:
        raise ValueError(f"{origin}: captured_at {value!r} без часового пояса")
    return dt


def write_snapshot(path, projection, database="knowledge_test", provenance=None):
    """Пишет JSONL-снимок и возвращает содержательный projection_sha256."""
    keyed = keyed_projection(projection)
    digest = projection_sha256(projection)
    header = {
        "kind": SNAPSHOT_KIND,
        "version": SNAPSHOT_VERSION,
        "captured_at": utc_now(),
        "database": database,
        "projection_sha256": digest,
        "tables": list(PROTECTED_TABLES),
    }
    if provenance:
        header.update({k: v for k, v in provenance.items() if v is not None})
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="") as f:
        f.write(canonical_json(header) + "\n")
        for table in PROTECTED_TABLES:
            for oid in sorted(keyed[table]):
                f.write(canonical_json({"table": table, "row": keyed[table][oid]}) + "\n")
    return digest


def read_snapshot(path):
    """Читает JSONL-снимок. → dict с keyed rows, номерами строк и контрольным хешем.
    Строки неизвестных таблиц не участвуют ни в хеше, ни в сравнении: производные
    не становятся чужими даже при ошибочно расширенном файле снимка."""
    header = None
    projection = {table: [] for table in PROTECTED_TABLES}
    line_numbers = {table: {} for table in PROTECTED_TABLES}
    ignored_tables = {}
    try:
        with open(path, encoding="utf-8") as f:
            for ln, line in enumerate(f, 1):
                line = line.strip()
                if not line:
                    continue
                try:
                    obj = json.loads(line)
                except ValueError as e:
                    raise ValueError(f"{path}:{ln}: битая JSONL-строка: {e}") from e
                if not isinstance(obj, dict):
                    raise ValueError(f"{path}:{ln}: JSONL-строка не объект")
                if obj.get("kind") == SNAPSHOT_KIND:
                    if header is not None:
                        raise ValueError(f"{path}:{ln}: второй заголовок снимка")
                    header = obj
                    continue
                table = obj.get("table")
                if table is not None and not isinstance(table, str):
                    raise ValueError(f"{path}:{ln}: table не строка")
                if table not in PROTECTED_TABLES:
                    if table:
                        ignored_tables[table] = ignored_tables.get(table, 0) + 1
                        continue
                    raise ValueError(f"{path}:{ln}: строка ни заголовок, ни объект защищённой таблицы")
                row = obj.get("row")
                if not isinstance(row, dict) or "id" not in row:
                    raise ValueError(f"{path}:{ln}: строка {table} без объекта row.id")
                oid = str(row["id"])
                if oid in line_numbers[table]:
                    raise ValueError(f"{path}:{ln}: дублирующийся id {table}/{oid}")
                projection[table].append(row)
                line_numbers[table][oid] = ln
    except OSError as e:
        raise ValueError(f"снимок {path} не читается: {e}") from e
    if header is None:
        raise ValueError(f"снимок {path}: нет заголовка {SNAPSHOT_KIND}")
    if header.get("version") != SNAPSHOT_VERSION:
        raise ValueError(f"снимок {path}: version {header.get('version')!r}, ожидалась {SNAPSHOT_VERSION}")
    parse_captured_at(header.get("captured_at"), f"снимок {path}")
    keyed = keyed_projection(projection)
    digest = projection_sha256(projection)
    if header.get("projection_sha256") != digest:
        raise ValueError(
            f"снимок {path}: projection_sha256 заголовка {header.get('projection_sha256')} "
            f"не совпадает с пересчитанным {digest}"
        )
    return {
        "path": path,
        "header": header,
        "projection": projection,
        "keyed": keyed,
        "lines": line_numbers,
        "projection_sha256": digest,
        "ignored_tables": ignored_tables,
    }


def compare_snapshots(before, after, manifest):
    """Сравнение парных снимков. before/after — результат read_snapshot или
    эквивалент с keyed/lines/path. manifest — {table: set(ids)}.

    Возвращает список различий по объектам вне манифеста. Производных таблиц в
    keyed нет по построению, поэтому «производные стали чужими» здесь не выразимы.
    """
    diffs = []
    for table in PROTECTED_TABLES:
        b = before["keyed"][table]
        a = after["keyed"][table]
        owned = manifest.get(table, set())
        for oid in sorted(b):
            if oid in owned:
                continue
            if oid not in a:
                diffs.append({
                    "table": table,
                    "id": oid,
                    "action": "deleted",
                    "before": b[oid],
                    "after": None,
                    "fields": [],
                    "ref_file": before["path"],
                    "ref_line": before["lines"][table].get(oid, 0),
                })
                continue
            if canonical_json(b[oid]) != canonical_json(a[oid]):
                keys = set(b[oid]) | set(a[oid])
                fields = sorted(
                    k for k in keys
                    if canonical_json(b[oid].get(k)) != canonical_json(a[oid].get(k))
                )
                diffs.append({
                    "table": table,
                    "id": oid,
                    "action": "modified",
                    "before": b[oid],
                    "after": a[oid],
                    "fields": fields,
                    "ref_file": after["path"],
                    "ref_line": after["lines"][table].get(oid, 0),
                })
        for oid in sorted(a):
            if oid in b or oid in owned:
                continue
            diffs.append({
                "table": table,
                "id": oid,
                "action": "added",
                "before": None,
                "after": a[oid],
                "fields": [],
                "ref_file": after["path"],
                "ref_line": after["lines"][table].get(oid, 0),
            })
    return diffs


def docker_pg_jsonlines(container, user, database, query):
    """Выполняет фиксированный SELECT и возвращает JSON-объекты строк psql -At."""
    try:
        # stdout/stderr — bytes с явным UTF-8. text=True на Windows декодирует вывод
        # docker в cp1251 и молча ломает кириллицу (урок copy-contour); снимок тогда
        # перестаёт быть первичным доказательством.
        p = subprocess.run(
            [
                "docker", "exec",
                "-e", "PGOPTIONS=-c default_transaction_read_only=on",
                container, "psql",
                "-U", user,
                "-d", database,
                "-At", "-c", query,
            ],
            capture_output=True,
            timeout=120,
        )
    except (OSError, subprocess.TimeoutExpired) as e:
        raise RuntimeError(f"docker exec psql недоступен: {e}") from e
    if p.returncode != 0:
        err = p.stderr.decode("utf-8", "replace") if isinstance(p.stderr, bytes) else str(p.stderr)
        raise RuntimeError(f"psql rc={p.returncode}: {err.strip()[:500]}")
    stdout = p.stdout.decode("utf-8") if isinstance(p.stdout, bytes) else str(p.stdout)
    rows = []
    for ln, line in enumerate(stdout.splitlines(), 1):
        if not line.strip():
            continue
        try:
            rows.append(json.loads(line))
        except ValueError as e:
            raise RuntimeError(f"psql вернул не-JSON строку {ln}: {line[:200]} ({e})") from e
    return rows


def capture_projection(container, user, database):
    """Снимок защищённой проекции из живой БД read-only запросами."""
    return {
        table: docker_pg_jsonlines(container, user, database, query)
        for table, query in PROTECTED_QUERIES.items()
    }


def load_manifest(path):
    """Манифест прогона → {table: set(ids)}. Файл маленький и машиночитаемый;
    префиксы имён здесь осознанно не интерпретируются."""
    try:
        with open(path, encoding="utf-8") as f:
            obj = json.load(f)
    except (OSError, ValueError) as e:
        raise ValueError(f"манифест {path} не читается: {e}") from e
    return validate_manifest(obj, f"манифест {path}")


def validate_manifest(obj, origin="манифест"):
    """Проверка формы манифеста. Неизвестные поля допустимы, но три списка id
    обязательны — пустой список тоже явное решение владения."""
    if not isinstance(obj, dict):
        raise ValueError(f"{origin}: ожидался JSON-объект")
    if obj.get("kind") not in (None, "verify-run-manifest"):
        raise ValueError(f"{origin}: kind {obj.get('kind')!r} не verify-run-manifest")
    out = {}
    for table in PROTECTED_TABLES:
        values = obj.get(table)
        if not isinstance(values, list) or any(not isinstance(v, str) or not v for v in values):
            raise ValueError(f"{origin}: поле {table} обязано быть списком строк id")
        out[table] = set(values)
    return out


def main(argv=None):
    ap = argparse.ArgumentParser(description="read-only снимок защищённой проекции VERIFY-PROFILE-1")
    ap.add_argument("--out", required=True, help="куда писать protected snapshot JSONL")
    ap.add_argument("--pg-container", default=os.environ.get("VERIFY_PG_CONTAINER", "kg-test-postgres"))
    ap.add_argument("--pg-user", default=os.environ.get("VERIFY_PG_USER", "kb_user"))
    ap.add_argument("--pg-db", default=os.environ.get("VERIFY_PG_DB", "knowledge_test"))
    args = ap.parse_args(argv)

    try:
        projection = capture_projection(args.pg_container, args.pg_user, args.pg_db)
        digest = write_snapshot(
            args.out, projection, args.pg_db,
            {"container": args.pg_container, "user": args.pg_user},
        )
    except (RuntimeError, ValueError) as e:
        print(f"protected snapshot: ошибка: {e}", file=sys.stderr)
        return 2
    counts = {table: len(rows) for table, rows in projection.items()}
    print(
        "protected snapshot: "
        + " ".join(f"{table}={count}" for table, count in counts.items())
        + f" projection_sha256={digest} out={args.out}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
