#!/usr/bin/env python3
"""OWNER-NOTES-1 operational evidence helper.

Creates the seven thematic notes through the Personal backend API and reads
PostgreSQL/MongoDB state for verification. It never writes to the databases
directly and never prints tokens or secrets.
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
ARTIFACT_DIR = Path(__file__).resolve().parent
SOURCE = ROOT / "docs" / "architecture" / "OWNER_LEARNING_NOTES.md"
OWNER_ENV = Path(os.environ.get("OWNER_ENV", r"D:\knowledge-graph\.env"))
API_BASE = os.environ.get("OWNER_NOTES_API", "http://127.0.0.1:18085")
PG_CONTAINER = "kg-postgres-personal"
MONGO_CONTAINER = "kg-mongo-personal"
PG_USER = os.environ.get("PERSONAL_PG_USER", "personal")
PG_DB = os.environ.get("PERSONAL_PG_DB", "knowledge_personal")
MONGO_DB = os.environ.get("PERSONAL_MONGO_DB", "knowledge_personal")
PIPELINE_VERSION = "norm-v1"

NOTE_PLAN = [
    (1, 82, "Учебная архитектура: Clean Architecture — слои, правило зависимостей, порты и адаптеры", "clean-architecture"),
    (83, 128, "Учебная архитектура: DDD — стратегический и тактический уровни", "ddd"),
    (129, 178, "Учебная архитектура: как DDD и Clean Architecture связаны + куда что класть", "ddd-clean-architecture-map"),
    (179, 231, "Учебная архитектура: GRASP — девять принципов назначения ответственности", "grasp"),
    (232, 262, "Учебная архитектура: SOLID и родственные архитектурные стили", "solid-styles"),
    (263, 306, "Учебная архитектура: паттерны проектирования и их место в проекте", "patterns"),
    (307, 374, "Учебная архитектура: частые ошибки, самопроверка и применение к проекту", "errors-project-checklist"),
]


def now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


def run(cmd: list[str], *, check: bool = True) -> subprocess.CompletedProcess[str]:
    proc = subprocess.run(cmd, text=True, encoding="utf-8", errors="replace", capture_output=True)
    if check and proc.returncode != 0:
        raise RuntimeError(
            "command failed: " + " ".join(cmd) + "\nstdout:\n" + proc.stdout + "\nstderr:\n" + proc.stderr
        )
    return proc


def read_env_file(path: Path) -> dict[str, str]:
    values: dict[str, str] = {}
    if not path.exists():
        return values
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#") or "=" not in stripped:
            continue
        key, value = stripped.split("=", 1)
        values[key.strip()] = value.strip().strip('"').strip("'")
    return values


def psql_scalar(sql: str) -> str:
    proc = run([
        "docker", "exec", PG_CONTAINER,
        "psql", "-U", PG_USER, "-d", PG_DB,
        "-Atqc", sql,
    ])
    return proc.stdout.strip()


def psql_json(sql: str):
    out = psql_scalar(sql)
    if not out:
        return None
    return json.loads(out.splitlines()[-1])


def mongo_eval(js: str) -> str:
    proc = run([
        "docker", "exec", MONGO_CONTAINER,
        "mongosh", "--quiet", MONGO_DB, "--eval", js,
    ])
    return proc.stdout.strip()


def mongo_json(js: str):
    out = mongo_eval(js)
    if not out:
        return None
    return json.loads(out.splitlines()[-1])


def uuid_b64(uuid_text: str) -> str:
    return base64.b64encode(uuid.UUID(uuid_text).bytes).decode("ascii")


def sql_uuid_list(ids: list[str]) -> str:
    return ", ".join("'" + str(uuid.UUID(item)) + "'" for item in ids)


def build_notes() -> list[dict]:
    lines = SOURCE.read_text(encoding="utf-8").splitlines()
    notes = []
    for idx, (start, end, title, topic) in enumerate(NOTE_PLAN, 1):
        content = "\n".join(lines[start - 1:end]) + "\n"
        notes.append({
            "part": idx,
            "title": title,
            "content": content,
            "type": "star",
            "metadata": {
                "source": "docs/architecture/OWNER_LEARNING_NOTES.md",
                "series": "owner-learning-architecture",
                "part": idx,
                "of": len(NOTE_PLAN),
                "topic": topic,
            },
        })
    return notes


def b64url(raw: bytes) -> str:
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")


def make_access_token(secret: str, user_id: str) -> str:
    now = int(time.time())
    header = {"alg": "HS256", "typ": "JWT"}
    claims = {
        "user_id": user_id,
        "login": "owner",
        "role": "user",
        "token_type": "access",
        "exp": now + 3600,
        "iat": now,
        "nbf": now - 2,
        "iss": "knowledge-graph",
        "sub": user_id,
        "jti": str(uuid.uuid4()),
    }
    first = b64url(json.dumps(header, separators=(",", ":")).encode("utf-8"))
    second = b64url(json.dumps(claims, separators=(",", ":")).encode("utf-8"))
    signing_input = (first + "." + second).encode("ascii")
    import hmac
    signature = hmac.new(secret.encode("utf-8"), signing_input, hashlib.sha256).digest()
    return first + "." + second + "." + b64url(signature)


def api_request(method: str, path: str, token: str | None = None, payload: dict | None = None) -> tuple[int, dict]:
    data = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(API_BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            body = resp.read().decode("utf-8")
            return resp.status, json.loads(body) if body else {}
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")
        try:
            parsed = json.loads(body) if body else {}
        except json.JSONDecodeError:
            parsed = {"raw_body": body[:1000]}
        return exc.code, parsed


def select_owner_user_id() -> str:
    sql = r"""
WITH creator_counts AS (
  SELECT creator_id, count(*) AS note_count
  FROM notes
  WHERE creator_id IS NOT NULL AND deleted_at IS NULL
  GROUP BY creator_id
)
SELECT json_build_object(
  'users', (SELECT count(*) FROM users),
  'single_user_id', CASE WHEN (SELECT count(*) FROM users) = 1
                         THEN (SELECT id::text FROM users LIMIT 1) END,
  'top_creator_id', (SELECT creator_id::text FROM creator_counts ORDER BY note_count DESC, creator_id LIMIT 1)
)::text
"""
    row = psql_json(sql)
    user_id = row.get("single_user_id") or row.get("top_creator_id")
    if not user_id:
        raise RuntimeError(f"cannot determine owner user id without printing logins: {row}")
    return str(uuid.UUID(user_id))


def existing_titles(titles: list[str]) -> set[str]:
    if not titles:
        return set()
    values = ", ".join("('" + t.replace("'", "''") + "')" for t in titles)
    sql = f"""
SELECT COALESCE(string_agg(title, chr(30)), '')
FROM notes
WHERE deleted_at IS NULL AND title IN (SELECT * FROM (VALUES {values}) AS v(title))
"""
    out = psql_scalar(sql)
    return set(x for x in out.split(chr(30)) if x)


def write_json(name: str, data) -> None:
    path = ARTIFACT_DIR / name
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def snapshot(name: str) -> dict:
    db_time = psql_scalar("SELECT now()::text")
    notes_sql = """
SELECT json_build_object(
  'total', count(*),
  'live', count(*) FILTER (WHERE deleted_at IS NULL),
  'deleted', count(*) FILTER (WHERE deleted_at IS NOT NULL)
)::text FROM notes
"""
    links_sql = """
SELECT json_build_object(
  'total', count(*),
  'live', count(*) FILTER (WHERE deleted_at IS NULL),
  'deleted', count(*) FILTER (WHERE deleted_at IS NOT NULL),
  'live_gamma', count(*) FILTER (WHERE deleted_at IS NULL AND source_type = 'gamma'),
  'live_user', count(*) FILTER (WHERE deleted_at IS NULL AND source_type = 'user')
)::text FROM links
"""
    derivative_sql = """
SELECT json_build_object(
  'embedding_rows', (SELECT count(*) FROM note_embeddings),
  'keyword_rows', (SELECT count(*) FROM note_keywords),
  'notes_with_keywords', (SELECT count(DISTINCT note_id) FROM note_keywords),
  'users', (SELECT count(*) FROM users)
)::text
"""
    mongo_counts = mongo_json(
        "print(JSON.stringify({"
        "current: db.nlp_artifacts.countDocuments({status:'current'}),"
        "total: db.nlp_artifacts.countDocuments({})"
        "}))"
    )
    data = {
        "captured_at": now_iso(),
        "db_time": db_time,
        "postgres": {
            "notes": psql_json(notes_sql),
            "links": psql_json(links_sql),
            "derivatives": psql_json(derivative_sql),
        },
        "mongo": {"nlp_artifacts": mongo_counts},
        "preexisting_integrity": {
            "notes_before": psql_json(immutable_hash_sql("notes", db_time)),
            "links_before": psql_json(immutable_hash_sql("links", db_time)),
        },
    }
    write_json(name, data)
    return data


def command_snapshot(args) -> None:
    snapshot(args.name)


def command_create(_args) -> None:
    health_code, health = api_request("GET", "/health")
    if health_code != 200:
        raise RuntimeError(f"backend /health returned {health_code}: {health}")

    env = read_env_file(OWNER_ENV)
    jwt_secret = env.get("JWT_SECRET", "")
    if not jwt_secret:
        raise RuntimeError(f"JWT_SECRET is missing or empty in {OWNER_ENV}; value is required but never printed")
    user_id = select_owner_user_id()
    token = make_access_token(jwt_secret, user_id)

    notes = build_notes()
    existing = existing_titles([note["title"] for note in notes])
    result_path = ARTIFACT_DIR / "creation-result.json"
    if result_path.exists():
        results = json.loads(result_path.read_text(encoding="utf-8"))
    else:
        results = {
            "api_base": API_BASE,
            "created_by_user_id_sha256_12": hashlib.sha256(user_id.encode("utf-8")).hexdigest()[:12],
            "started_at": now_iso(),
            "requests": [],
        }

    for note in notes:
        already_recorded = any(item.get("title") == note["title"] and item.get("note_id") for item in results["requests"])
        if already_recorded:
            continue
        if note["title"] in existing:
            results["requests"].append({
                "part": note["part"],
                "title": note["title"],
                "skipped": "title already existed before this run",
            })
            write_json("creation-result.json", results)
            continue
        payload = {
            "title": note["title"],
            "content": note["content"],
            "type": note["type"],
            "metadata": note["metadata"],
        }
        status, body = api_request("POST", "/api/v1/notes", token=token, payload=payload)
        item = {
            "part": note["part"],
            "title": note["title"],
            "http_status": status,
            "content_chars": len(note["content"]),
        }
        data = body.get("data") if isinstance(body, dict) else None
        if status == 201 and isinstance(data, dict) and data.get("id"):
            item["note_id"] = str(data["id"])
            item["created_at"] = data.get("created_at")
        else:
            item["error"] = body
        results["requests"].append(item)
        write_json("creation-result.json", results)
        if status != 201:
            raise RuntimeError(f"note creation failed for part {note['part']} with HTTP {status}; see creation-result.json")

    created = [item for item in results["requests"] if item.get("note_id")]
    results["finished_at"] = now_iso()
    results["created_count"] = len(created)
    results["created_ids"] = [item["note_id"] for item in created]
    write_json("creation-result.json", results)
    print(f"created_or_confirmed={len(created)} preexisting_titles={len(existing)} ids_written=creation-result.json")


def immutable_hash_sql(table: str, cutoff: str) -> str:
    cutoff_sql = cutoff.replace("'", "''")
    if table == "notes":
        row_expr = "concat_ws('|', id::text, title, content, metadata::text, type, is_public::text, coalesce(creator_id::text, ''), created_at::text, updated_at::text, coalesce(deleted_at::text, ''))"
    elif table == "links":
        row_expr = "concat_ws('|', id::text, source_note_id::text, target_note_id::text, link_type, weight::text, metadata::text, coalesce(source_type, ''), coalesce(creator_id::text, ''), coalesce(last_weight_update::text, ''), coalesce(updated_at::text, ''), coalesce(deleted_at::text, ''), coalesce(deleted_via_note_id::text, ''))"
    else:
        raise ValueError(table)
    return f"""
SELECT json_build_object(
  'count', count(*),
  'hash', coalesce(md5(string_agg(md5({row_expr}), '' ORDER BY id)), 'empty')
)::text
FROM {table}
WHERE created_at < '{cutoff_sql}'::timestamptz
"""


def compare_preexisting(before: dict) -> dict:
    cutoff = before["db_time"]
    baseline = before.get("preexisting_integrity", {})
    notes_before = baseline.get("notes_before")
    links_before = baseline.get("links_before")
    notes_after = psql_json(immutable_hash_sql("notes", cutoff))
    links_after = psql_json(immutable_hash_sql("links", cutoff))
    return {
        "cutoff_db_time": cutoff,
        "notes_before": notes_before,
        "notes_after": notes_after,
        "notes_unchanged": notes_before == notes_after,
        "links_before": links_before,
        "links_after": links_after,
        "links_unchanged": links_before == links_after,
    }


def command_verify(_args) -> None:
    creation_path = ARTIFACT_DIR / "creation-result.json"
    before_path = ARTIFACT_DIR / "snapshot-before.json"
    if not creation_path.exists():
        raise RuntimeError("creation-result.json is missing")
    if not before_path.exists():
        raise RuntimeError("snapshot-before.json is missing")
    creation = json.loads(creation_path.read_text(encoding="utf-8"))
    before = json.loads(before_path.read_text(encoding="utf-8"))
    ids = [str(uuid.UUID(x)) for x in creation.get("created_ids", [])]
    if not ids:
        raise RuntimeError("creation-result.json contains no created_ids")

    per_note = []
    for note_req in creation["requests"]:
        note_id = note_req.get("note_id")
        if not note_id:
            continue
        note_id = str(uuid.UUID(note_id))
        row = psql_json(f"""
SELECT json_build_object(
  'note_id', n.id::text,
  'title', n.title,
  'content', n.content,
  'type', n.type,
  'metadata', n.metadata,
  'is_public', n.is_public,
  'embedding_rows', (SELECT count(*) FROM note_embeddings e WHERE e.note_id = n.id),
  'embedding_updated_epoch', (SELECT max(extract(epoch from e.updated_at)) FROM note_embeddings e WHERE e.note_id = n.id),
  'embedding_model_names', (SELECT COALESCE(json_agg(DISTINCT e.model_name), '[]'::json) FROM note_embeddings e WHERE e.note_id = n.id),
  'keyword_rows', (SELECT count(*) FROM note_keywords k WHERE k.note_id = n.id),
  'keyword_sample', (SELECT COALESCE(json_agg(x.keyword ORDER BY x.weight DESC), '[]'::json) FROM (SELECT keyword, weight FROM note_keywords k WHERE k.note_id = n.id ORDER BY weight DESC LIMIT 8) x)
)::text
FROM notes n WHERE n.id = '{note_id}'
""")
        if row is None:
            row = {"note_id": note_id, "missing": True}
            expected_hash = None
        else:
            expected_hash = hashlib.sha256((row["title"] + "\x00" + (row.get("content") or "")).encode("utf-8")).hexdigest()
        bin64 = uuid_b64(note_id)
        hash_filter = ""
        if expected_hash:
            hash_filter = f"matching_source_hash: db.nlp_artifacts.countDocuments({{note_id: Binary.createFromBase64('{bin64}', 0), pipeline_version: '{PIPELINE_VERSION}', status: 'current', source_hash: '{expected_hash}'}})"
        else:
            hash_filter = "matching_source_hash: 0"
        artifact_filter = f"{{note_id: Binary.createFromBase64('{bin64}', 0), pipeline_version: '{PIPELINE_VERSION}', status: 'current'}}"
        artifact = mongo_json(
            f"var d = db.nlp_artifacts.findOne({artifact_filter}, {{created_at: 1, normalized_text: 1, chunks: 1}});"
            "print(JSON.stringify({"
            f"current: db.nlp_artifacts.countDocuments({artifact_filter}),"
            + hash_filter
            + ", artifact_created_epoch: (d && d.created_at) ? d.created_at.getTime() / 1000 : null"
            + ", normalized_chars: (d && d.normalized_text) ? d.normalized_text.length : 0"
            + ", chunk_count: (d && d.chunks) ? d.chunks.length : 0"
            + "}))"
        )
        row.pop("content", None)
        row["expected_source_hash"] = expected_hash
        if artifact and artifact.get("artifact_created_epoch") and row.get("embedding_updated_epoch"):
            artifact["embedding_after_artifact"] = float(row["embedding_updated_epoch"]) >= float(artifact["artifact_created_epoch"])
        else:
            artifact["embedding_after_artifact"] = False
        row["mongo_nlp_artifact"] = artifact
        per_note.append(row)

    id_list = sql_uuid_list(ids)
    gamma_rows = psql_json(f"""
SELECT COALESCE(json_agg(row_to_json(t)), '[]'::json)::text FROM (
  SELECT source_note_id::text, target_note_id::text, link_type, weight, source_type, created_at
  FROM links
  WHERE deleted_at IS NULL
    AND source_type = 'gamma'
    AND source_note_id IN ({id_list})
    AND target_note_id IN ({id_list})
  ORDER BY weight DESC, source_note_id, target_note_id
) t
""")
    cosine_rows = psql_json(f"""
SELECT COALESCE(json_agg(row_to_json(t)), '[]'::json)::text FROM (
  SELECT a.note_id::text AS a, b.note_id::text AS b,
         (1 - (a.embedding <=> b.embedding))::float8 AS cosine
  FROM note_embeddings a
  JOIN note_embeddings b ON a.note_id::text < b.note_id::text
  WHERE a.note_id IN ({id_list}) AND b.note_id IN ({id_list})
  ORDER BY cosine DESC
) t
""")
    incident_rows = psql_json(f"""
SELECT COALESCE(json_agg(row_to_json(t)), '[]'::json)::text FROM (
  SELECT source_note_id::text, target_note_id::text, weight, source_type, created_at
  FROM links
  WHERE deleted_at IS NULL
    AND source_type = 'gamma'
    AND ((source_note_id IN ({id_list}) AND target_note_id NOT IN ({id_list}))
      OR (target_note_id IN ({id_list}) AND source_note_id NOT IN ({id_list})))
  ORDER BY created_at
) t
""")
    new_id_set = set(ids)
    sanitized_incident_rows = []
    for row in incident_rows:
        sanitized = dict(row)
        source = sanitized.get("source_note_id")
        target = sanitized.get("target_note_id")
        if source in new_id_set:
            sanitized["new_note_endpoint"] = "source"
        elif target in new_id_set:
            sanitized["new_note_endpoint"] = "target"
        sanitized["source_note_id"] = source if source in new_id_set else "<preexisting-note>"
        sanitized["target_note_id"] = target if target in new_id_set else "<preexisting-note>"
        sanitized_incident_rows.append(sanitized)
    incident_rows = sanitized_incident_rows

    all_gamma_pairs = psql_json("""
SELECT COALESCE(json_agg(row_to_json(t)), '[]'::json)::text FROM (
  SELECT source_note_id::text AS source, target_note_id::text AS target
  FROM links
  WHERE deleted_at IS NULL AND source_type = 'gamma'
) t
""")
    adjacency: dict[str, set[str]] = {}
    for pair in all_gamma_pairs:
        a = pair["source"]
        b = pair["target"]
        adjacency.setdefault(a, set()).add(b)
        adjacency.setdefault(b, set()).add(a)
    unseen = set(ids)
    components = []
    while unseen:
        seed = sorted(unseen)[0]
        stack = [seed]
        component_nodes = set()
        component_new = set()
        while stack:
            node = stack.pop()
            if node in component_nodes:
                continue
            component_nodes.add(node)
            if node in unseen:
                unseen.remove(node)
                component_new.add(node)
            for neighbour in adjacency.get(node, set()):
                if neighbour not in component_nodes:
                    stack.append(neighbour)
        components.append({
            "new_note_ids": sorted(component_new),
            "new_note_count": len(component_new),
            "total_node_count": len(component_nodes),
        })
    components.sort(key=lambda item: (-item["new_note_count"], item["new_note_ids"]))
    max_connected_new = components[0]["new_note_count"] if components else 0
    gamma_connectivity = {
        "components_containing_new_notes": components,
        "largest_component_new_note_count": max_connected_new,
        "all_new_notes_in_one_gamma_component": max_connected_new == len(ids),
    }
    immutable = compare_preexisting(before)
    snapshot("snapshot-after.json")
    after = json.loads((ARTIFACT_DIR / "snapshot-after.json").read_text(encoding="utf-8"))

    derivatives_complete = all(
        item.get("embedding_rows", 0) >= 1
        and item.get("keyword_rows", 0) >= 1
        and item.get("mongo_nlp_artifact", {}).get("current", 0) == 1
        and item.get("mongo_nlp_artifact", {}).get("matching_source_hash", 0) == 1
        and item.get("mongo_nlp_artifact", {}).get("embedding_after_artifact") is True
        for item in per_note
    )
    verification = {
        "verified_at": now_iso(),
        "new_note_count": len(ids),
        "per_note": per_note,
        "gamma_links_between_new_notes": gamma_rows,
        "gamma_link_count_between_new_notes": len(gamma_rows),
        "gamma_links_from_new_notes_to_preexisting_notes": incident_rows,
        "gamma_connectivity": gamma_connectivity,
        "pairwise_cosines_between_new_notes": cosine_rows,
        "derivatives_complete": derivatives_complete,
        "preexisting_integrity": immutable,
        "before_counts": before,
        "after_counts": after,
    }
    write_json("verification.json", verification)
    print(
        "derivatives_complete={0} gamma_between_new={1} per_note={2}".format(
            derivatives_complete, len(gamma_rows), len(per_note)
        )
    )


def main() -> int:
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="command", required=True)
    p_snapshot = sub.add_parser("snapshot")
    p_snapshot.add_argument("name")
    p_snapshot.set_defaults(func=command_snapshot)
    p_create = sub.add_parser("create")
    p_create.set_defaults(func=command_create)
    p_verify = sub.add_parser("verify")
    p_verify.set_defaults(func=command_verify)
    args = parser.parse_args()
    args.func(args)
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)
