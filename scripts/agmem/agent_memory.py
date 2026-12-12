#!/usr/bin/env python3
"""Agent-memory transcript store: SQLite + FTS5.

Stores chat transcripts from the agents used in the Knowledge Graph contour and
provides a small CLI for incremental ingestion, search, inspection and backup.
Only the Python standard library is used so the tool also works on a bare host.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import os
import re
import shutil
import sqlite3
import sys
import tarfile
import tempfile
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, BinaryIO, Iterable, Iterator, Optional

SCHEMA_VERSION = "1"
DEFAULT_DB_TAIL = ".knowledge-graph/agent-memory.db"
DEFAULT_BACKUP_TAIL = "Desktop/my items/backups"
CLAUDE_ARCHIVE_TAIL = "Desktop/my items/backups/claude-code/raw.tar.gz"
FTS_TOKEN_RE = re.compile(r"\w+", re.UNICODE)


# ---------------------------------------------------------------------------
# Paths and policy


def repo_root() -> Path:
    return Path(__file__).resolve().parents[2]


def utc_now() -> str:
    return datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def _policy_value(name: str) -> Optional[str]:
    """Read a backup-policy value; the environment wins for one-off runs."""
    value = os.environ.get(name)
    if value:
        return value.strip()
    policy = repo_root() / "scripts" / "devops" / "backup-policy.env"
    try:
        for line in policy.read_text(encoding="utf-8").splitlines():
            stripped = line.strip()
            if stripped.startswith("#") or "=" not in stripped:
                continue
            key, val = stripped.split("=", 1)
            if key.strip() == name:
                return val.strip()
    except OSError:
        pass
    return None


def resolve_home_path(value: str) -> Path:
    """Expand env vars/~ and resolve a relative tail from the user's home."""
    expanded = os.path.expandvars(os.path.expanduser(value.strip()))
    path = Path(expanded)
    if path.is_absolute():
        return path
    return Path.home() / path


def default_db_path() -> Path:
    return resolve_home_path(_policy_value("KG_AGMEM_DB") or DEFAULT_DB_TAIL)


def default_backup_dir() -> Path:
    return resolve_home_path(_policy_value("KG_BACKUP_DIR") or DEFAULT_BACKUP_TAIL)


def default_devin_source() -> Path:
    if os.environ.get("KG_DEVIN_SESSIONS_DB"):
        return resolve_home_path(os.environ["KG_DEVIN_SESSIONS_DB"])
    candidates: list[Path] = []
    appdata = os.environ.get("APPDATA")
    if appdata:
        candidates.append(Path(appdata) / "devin" / "cli" / "sessions.db")
    xdg = os.environ.get("XDG_CONFIG_HOME")
    if xdg:
        candidates.append(Path(xdg) / "devin" / "cli" / "sessions.db")
    candidates.extend(
        [
            Path.home() / ".config" / "devin" / "cli" / "sessions.db",
            Path.home() / ".devin" / "cli" / "sessions.db",
        ]
    )
    for candidate in candidates:
        if candidate.exists():
            return candidate
    return candidates[0]


def default_claude_source() -> Path:
    if os.environ.get("KG_CLAUDE_TRANSCRIPTS"):
        return resolve_home_path(os.environ["KG_CLAUDE_TRANSCRIPTS"])
    return resolve_home_path(CLAUDE_ARCHIVE_TAIL)


def default_deepseek_source() -> Path:
    if os.environ.get("KG_DEEPSEEK_SESSIONS_DB"):
        return resolve_home_path(os.environ["KG_DEEPSEEK_SESSIONS_DB"])
    return Path.home() / ".dsh" / "sessions" / "sessions.sqlite"


# ---------------------------------------------------------------------------
# SQLite store


def dump_json(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"), default=str)


def iso_from_epoch(value: Any) -> Optional[str]:
    if value is None:
        return None
    try:
        number = float(value)
    except (TypeError, ValueError):
        return None
    if number > 10_000_000_000:  # millisecond epochs, if a source uses them
        number /= 1000.0
    return datetime.fromtimestamp(number, timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def normalize_iso(value: Any) -> Optional[str]:
    if not isinstance(value, str) or not value.strip():
        return None
    text = value.strip()
    try:
        parsed = datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError:
        return text
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=timezone.utc)
    return parsed.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


SCHEMA = """
CREATE TABLE IF NOT EXISTS schema_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agents (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  tool TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(name, tool)
);

CREATE TABLE IF NOT EXISTS sessions (
  id INTEGER PRIMARY KEY,
  agent_id INTEGER NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,
  title TEXT,
  started_at TEXT,
  ended_at TEXT,
  source TEXT NOT NULL,
  working_directory TEXT,
  metadata TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(agent_id, external_id)
);

CREATE TABLE IF NOT EXISTS messages (
  id INTEGER PRIMARY KEY,
  session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,
  parent_external_id TEXT,
  ordinal INTEGER NOT NULL,
  ts TEXT,
  role TEXT NOT NULL,
  content TEXT NOT NULL,
  metadata TEXT NOT NULL DEFAULT '{}',
  content_hash TEXT NOT NULL,
  UNIQUE(session_id, external_id)
);

CREATE INDEX IF NOT EXISTS idx_messages_session_ordinal
  ON messages(session_id, ordinal);
CREATE INDEX IF NOT EXISTS idx_messages_session_ts
  ON messages(session_id, ts);
CREATE INDEX IF NOT EXISTS idx_sessions_agent_external
  ON sessions(agent_id, external_id);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
  content,
  content='messages',
  content_rowid='id',
  tokenize='unicode61'
);

CREATE TRIGGER IF NOT EXISTS messages_fts_after_insert
AFTER INSERT ON messages
BEGIN
  INSERT INTO messages_fts(rowid, content) VALUES (new.id, new.content);
END;

CREATE TRIGGER IF NOT EXISTS messages_fts_after_delete
AFTER DELETE ON messages
BEGIN
  INSERT INTO messages_fts(messages_fts, rowid, content)
  VALUES('delete', old.id, old.content);
END;

CREATE TRIGGER IF NOT EXISTS messages_fts_after_update
AFTER UPDATE OF content ON messages
BEGIN
  INSERT INTO messages_fts(messages_fts, rowid, content)
  VALUES('delete', old.id, old.content);
  INSERT INTO messages_fts(rowid, content) VALUES (new.id, new.content);
END;

CREATE TABLE IF NOT EXISTS ingestion_cursors (
  session_id INTEGER PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
  source_key TEXT NOT NULL,
  cursor TEXT NOT NULL,
  fingerprint TEXT,
  updated_at TEXT NOT NULL
);
"""


def init_schema(conn: sqlite3.Connection) -> None:
    conn.executescript(SCHEMA)
    conn.execute(
        "INSERT INTO schema_meta(key, value) VALUES('schema_version', ?) "
        "ON CONFLICT(key) DO UPDATE SET value=excluded.value",
        (SCHEMA_VERSION,),
    )
    conn.commit()


def connect_store(path: Path, create: bool) -> sqlite3.Connection:
    if not create and not path.exists():
        raise FileNotFoundError(f"agent-memory database does not exist: {path}")
    if create:
        path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(path))
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys=ON")
    conn.execute("PRAGMA busy_timeout=5000")
    if create:
        conn.execute("PRAGMA journal_mode=WAL")
        init_schema(conn)
    return conn


def new_stats() -> dict[str, int]:
    return {
        "sessions": 0,
        "messages": 0,
        "inserted": 0,
        "updated": 0,
        "unchanged": 0,
        "skipped": 0,
        "errors": 0,
        "skipped_sessions": 0,
    }


def merge_stats(total: dict[str, int], part: dict[str, int]) -> dict[str, int]:
    for key, value in part.items():
        total[key] = total.get(key, 0) + value
    return total


def get_or_create_agent(conn: sqlite3.Connection, name: str, tool: str) -> int:
    row = conn.execute("SELECT id FROM agents WHERE name=? AND tool=?", (name, tool)).fetchone()
    if row:
        return int(row["id"])
    cur = conn.execute(
        "INSERT INTO agents(name, tool, created_at) VALUES(?, ?, ?)",
        (name, tool, utc_now()),
    )
    return int(cur.lastrowid)


def upsert_session(
    conn: sqlite3.Connection,
    *,
    agent_id: int,
    external_id: str,
    title: Optional[str],
    started_at: Optional[str],
    ended_at: Optional[str],
    source: str,
    working_directory: Optional[str],
    metadata: dict[str, Any],
) -> int:
    now = utc_now()
    conn.execute(
        """
        INSERT INTO sessions(
          agent_id, external_id, title, started_at, ended_at, source,
          working_directory, metadata, created_at, updated_at
        ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(agent_id, external_id) DO UPDATE SET
          title=COALESCE(excluded.title, sessions.title),
          started_at=CASE
            WHEN excluded.started_at IS NULL THEN sessions.started_at
            WHEN sessions.started_at IS NULL OR excluded.started_at < sessions.started_at THEN excluded.started_at
            ELSE sessions.started_at
          END,
          ended_at=CASE
            WHEN excluded.ended_at IS NULL THEN sessions.ended_at
            WHEN sessions.ended_at IS NULL OR excluded.ended_at > sessions.ended_at THEN excluded.ended_at
            ELSE sessions.ended_at
          END,
          source=excluded.source,
          working_directory=COALESCE(excluded.working_directory, sessions.working_directory),
          metadata=excluded.metadata,
          updated_at=excluded.updated_at
        """,
        (
            agent_id,
            external_id,
            title,
            started_at,
            ended_at,
            source,
            working_directory,
            dump_json(metadata),
            now,
            now,
        ),
    )
    row = conn.execute(
        "SELECT id FROM sessions WHERE agent_id=? AND external_id=?",
        (agent_id, external_id),
    ).fetchone()
    if not row:
        raise RuntimeError(f"failed to upsert session {external_id!r}")
    return int(row["id"])


def upsert_message(
    conn: sqlite3.Connection,
    *,
    session_id: int,
    external_id: str,
    parent_external_id: Optional[str],
    ordinal: int,
    ts: Optional[str],
    role: str,
    content: str,
    metadata: dict[str, Any],
) -> str:
    metadata_json = dump_json(metadata)
    content_hash = hashlib.sha256(content.encode("utf-8", "surrogatepass")).hexdigest()
    row = conn.execute(
        """
        SELECT parent_external_id, ordinal, ts, role, content_hash, metadata
        FROM messages WHERE session_id=? AND external_id=?
        """,
        (session_id, external_id),
    ).fetchone()
    if row is None:
        conn.execute(
            """
            INSERT INTO messages(
              session_id, external_id, parent_external_id, ordinal, ts, role,
              content, metadata, content_hash
            ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                session_id,
                external_id,
                parent_external_id,
                ordinal,
                ts,
                role,
                content,
                metadata_json,
                content_hash,
            ),
        )
        return "inserted"

    unchanged = (
        row["parent_external_id"] == parent_external_id
        and int(row["ordinal"]) == ordinal
        and row["ts"] == ts
        and row["role"] == role
        and row["content_hash"] == content_hash
        and row["metadata"] == metadata_json
    )
    if unchanged:
        return "unchanged"
    conn.execute(
        """
        UPDATE messages SET
          parent_external_id=?, ordinal=?, ts=?, role=?, content=?, metadata=?, content_hash=?
        WHERE session_id=? AND external_id=?
        """,
        (
            parent_external_id,
            ordinal,
            ts,
            role,
            content,
            metadata_json,
            content_hash,
            session_id,
            external_id,
        ),
    )
    return "updated"


def get_cursor(conn: sqlite3.Connection, session_id: int) -> Optional[sqlite3.Row]:
    return conn.execute(
        "SELECT session_id, source_key, cursor, fingerprint, updated_at FROM ingestion_cursors WHERE session_id=?",
        (session_id,),
    ).fetchone()


def set_cursor(
    conn: sqlite3.Connection,
    session_id: int,
    source_key: str,
    cursor: str,
    fingerprint: Optional[str],
) -> None:
    conn.execute(
        """
        INSERT INTO ingestion_cursors(session_id, source_key, cursor, fingerprint, updated_at)
        VALUES(?, ?, ?, ?, ?)
        ON CONFLICT(session_id) DO UPDATE SET
          source_key=excluded.source_key,
          cursor=excluded.cursor,
          fingerprint=excluded.fingerprint,
          updated_at=excluded.updated_at
        """,
        (session_id, source_key, cursor, fingerprint, utc_now()),
    )


# ---------------------------------------------------------------------------
# Devin sessions.db adapter


def normalize_devin_message(row: sqlite3.Row) -> dict[str, Any]:
    raw = row["chat_message"]
    try:
        obj = json.loads(raw)
    except (TypeError, ValueError):
        return {
            "role": "unknown",
            "content": raw or "",
            "metadata": {"parse_error": True},
        }

    if not isinstance(obj, dict):
        return {
            "role": "unknown",
            "content": dump_json(obj),
            "metadata": {"parse_error": True, "decoded_type": type(obj).__name__},
        }

    role_value = obj.get("role")
    role = str(role_value) if role_value else "unknown"
    content_value = obj.get("content")
    if isinstance(content_value, str):
        content = content_value
    elif content_value is None:
        content = ""
    else:
        content = dump_json(content_value)
    metadata = {key: value for key, value in obj.items() if key not in {"role", "content"}}
    return {"role": role, "content": content, "metadata": metadata}


def connect_readonly_sqlite(path: Path) -> sqlite3.Connection:
    uri = "file:" + path.resolve().as_posix() + "?mode=ro"
    conn = sqlite3.connect(uri, uri=True)
    conn.row_factory = sqlite3.Row
    return conn


def ingest_devin(
    conn: sqlite3.Connection,
    source: Path,
    *,
    full: bool = False,
    session_filter: Optional[str] = None,
    max_messages: Optional[int] = None,
) -> dict[str, int]:
    if not source.exists():
        raise FileNotFoundError(f"Devin sessions database not found: {source}")
    stats = new_stats()
    src = connect_readonly_sqlite(source)
    try:
        agent_id = get_or_create_agent(conn, "Devin", "devin-cli")
        sessions = src.execute(
            """
            SELECT id, working_directory, backend_type, model, agent_mode,
                   created_at, last_activity_at, title, hidden, metadata
            FROM sessions ORDER BY created_at, id
            """
        ).fetchall()
        for session in sessions:
            external_id = str(session["id"])
            if session_filter and external_id != session_filter:
                continue
            source_metadata: dict[str, Any] = {
                "backend_type": session["backend_type"],
                "model": session["model"],
                "agent_mode": session["agent_mode"],
                "hidden": bool(session["hidden"]),
            }
            raw_session_metadata = session["metadata"]
            if raw_session_metadata:
                try:
                    source_metadata["source_metadata"] = json.loads(raw_session_metadata)
                except (TypeError, ValueError):
                    source_metadata["source_metadata"] = raw_session_metadata
            session_id = upsert_session(
                conn,
                agent_id=agent_id,
                external_id=external_id,
                title=session["title"],
                started_at=iso_from_epoch(session["created_at"]),
                ended_at=iso_from_epoch(session["last_activity_at"]),
                source=f"devin-sqlite:{source}",
                working_directory=session["working_directory"],
                metadata=source_metadata,
            )
            stats["sessions"] += 1
            cursor_row = get_cursor(conn, session_id)
            cursor = 0 if full or cursor_row is None else int(cursor_row["cursor"] or "0")
            rows = src.execute(
                """
                SELECT row_id, node_id, parent_node_id, chat_message, created_at, metadata
                FROM message_nodes
                WHERE session_id=? AND row_id>?
                ORDER BY row_id
                """,
                (external_id, cursor),
            )
            max_row_id = cursor
            for row in rows:
                if max_messages is not None and stats["messages"] >= max_messages:
                    break
                stats["messages"] += 1
                max_row_id = max(max_row_id, int(row["row_id"]))
                normalized = normalize_devin_message(row)
                node_id = int(row["node_id"])
                parent = row["parent_node_id"]
                outcome = upsert_message(
                    conn,
                    session_id=session_id,
                    external_id=str(node_id),
                    parent_external_id=str(parent) if parent is not None else None,
                    ordinal=node_id,
                    ts=iso_from_epoch(row["created_at"]),
                    role=normalized["role"],
                    content=normalized["content"],
                    metadata=normalized["metadata"],
                )
                stats[outcome] += 1
            set_cursor(conn, session_id, "devin", str(max_row_id), None)
            conn.commit()
            if max_messages is not None and stats["messages"] >= max_messages:
                break
    finally:
        src.close()
    return stats


# ---------------------------------------------------------------------------
# Claude Code JSONL adapter


def scalar_record_metadata(record: dict[str, Any]) -> dict[str, Any]:
    skipped = {"message", "params", "query", "toolUseResult"}
    out: dict[str, Any] = {}
    for key, value in record.items():
        if key in skipped:
            continue
        if value is None or isinstance(value, (str, int, float, bool)):
            out[key] = value
    return out


def flatten_claude_text(value: Any) -> str:
    if isinstance(value, str):
        return value
    if isinstance(value, list):
        return "\n".join(part for part in (flatten_claude_text(item) for item in value) if part)
    if isinstance(value, dict):
        if isinstance(value.get("text"), str):
            return value["text"]
        if isinstance(value.get("content"), (str, list, dict)):
            return flatten_claude_text(value["content"])
    return ""


def normalize_claude_content(content: Any) -> tuple[str, dict[str, Any]]:
    if isinstance(content, str):
        return content, {"content_blocks": ["text"]}
    if not isinstance(content, list):
        return "", {"content_blocks": [type(content).__name__]}

    parts: list[str] = []
    thinking: list[str] = []
    tool_names: list[str] = []
    block_types: list[str] = []
    for block in content:
        if not isinstance(block, dict):
            if isinstance(block, str) and block.strip():
                parts.append(block)
            block_types.append(type(block).__name__)
            continue
        block_type = str(block.get("type") or "unknown")
        block_types.append(block_type)
        if block_type == "text":
            text = block.get("text")
            if isinstance(text, str) and text:
                parts.append(text)
        elif block_type == "thinking":
            text = block.get("thinking")
            if isinstance(text, str) and text:
                thinking.append(text)
        elif block_type == "tool_use":
            name = str(block.get("name") or "unknown")
            tool_names.append(name)
            try:
                rendered_input = dump_json(block.get("input") or {})
            except (TypeError, ValueError):
                rendered_input = str(block.get("input"))
            parts.append(f"[tool_use:{name}] {rendered_input}")
        elif block_type == "tool_result":
            rendered = flatten_claude_text(block.get("content"))
            if rendered:
                parts.append(rendered)
            elif block.get("is_error"):
                parts.append("[tool_result error]")
        else:
            rendered = flatten_claude_text(block)
            if rendered:
                parts.append(rendered)
            else:
                parts.append(f"[{block_type}]")

    metadata: dict[str, Any] = {"content_blocks": block_types}
    if thinking:
        metadata["thinking"] = thinking
    if tool_names:
        metadata["tool_names"] = tool_names
    return "\n\n".join(part for part in parts if part), metadata


def claude_file_fingerprint(path: Path) -> dict[str, Any]:
    size = path.stat().st_size
    prefix_len = min(size, 4096)
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        digest.update(handle.read(prefix_len))
    return {
        "size": size,
        "mtime_ns": path.stat().st_mtime_ns,
        "prefix_len": prefix_len,
        "prefix_hash": digest.hexdigest(),
    }


def claude_prefix_same(path: Path, fingerprint: dict[str, Any]) -> bool:
    try:
        prefix_len = int(fingerprint.get("prefix_len", 0))
        expected = str(fingerprint.get("prefix_hash", ""))
    except (TypeError, ValueError):
        return False
    try:
        if path.stat().st_size < prefix_len:
            return False
        digest = hashlib.sha256()
        with path.open("rb") as handle:
            digest.update(handle.read(prefix_len))
        return digest.hexdigest() == expected
    except OSError:
        return False


def iter_jsonl_members(source: Path) -> Iterator[tuple[str, str, BinaryIO, Optional[Path]]]:
    """Yield (project, session external id, binary stream, real file path)."""
    if source.is_dir():
        files = sorted(source.rglob("*.jsonl"))
        for path in files:
            project = path.parent.name
            yield project, path.stem, path.open("rb"), path
        return
    if source.suffix == ".jsonl":
        yield source.parent.name, source.stem, source.open("rb"), source
        return
    if not source.exists():
        raise FileNotFoundError(f"Claude transcript source not found: {source}")
    with tarfile.open(source, "r:*") as archive:
        members = [m for m in archive.getmembers() if m.isfile() and m.name.endswith(".jsonl")]
        for member in sorted(members, key=lambda item: item.name):
            extracted = archive.extractfile(member)
            if extracted is None:
                continue
            parts = Path(member.name).parts
            project = parts[-2] if len(parts) >= 2 else "unknown"
            yield project, Path(member.name).stem, extracted, None


def process_claude_stream(
    conn: sqlite3.Connection,
    *,
    agent_id: int,
    project: str,
    external_id: str,
    stream: BinaryIO,
    source_label: str,
    real_path: Optional[Path],
    full: bool,
    stats: dict[str, int],
) -> None:
    initial_title: Optional[str] = None
    summary: Optional[str] = None
    start_offset = 0
    fingerprint: Optional[dict[str, Any]] = None
    session_id: Optional[int] = None

    if real_path is not None:
        fingerprint = claude_file_fingerprint(real_path)

    # Create the session before reading the cursor; title/times are updated again
    # after the scan because JSONL metadata records can appear late in the file.
    session_id = upsert_session(
        conn,
        agent_id=agent_id,
        external_id=external_id,
        title=None,
        started_at=None,
        ended_at=None,
        source=source_label,
        working_directory=None,
        metadata={"project": project, "format": "claude-code-jsonl"},
    )
    stats["sessions"] += 1
    cursor_row = get_cursor(conn, session_id)
    if real_path is not None and not full and cursor_row is not None:
        try:
            stored_offset = int(cursor_row["cursor"] or "0")
        except ValueError:
            stored_offset = 0
        stored_fingerprint: dict[str, Any] = {}
        if cursor_row["fingerprint"]:
            try:
                stored_fingerprint = json.loads(cursor_row["fingerprint"])
            except ValueError:
                stored_fingerprint = {}
        if fingerprint is not None and stored_offset <= fingerprint["size"] and claude_prefix_same(real_path, stored_fingerprint):
            start_offset = stored_offset

    if start_offset and real_path is not None:
        stream.seek(start_offset)

    line_index = start_offset
    ordinal = 0
    first_ts: Optional[str] = None
    last_ts: Optional[str] = None
    working_directory: Optional[str] = None
    complete_cursor = start_offset
    saw_partial_line = False

    while True:
        line_start = stream.tell()
        raw = stream.readline()
        if not raw:
            break
        line_index += 1
        ordinal += 1
        try:
            record = json.loads(raw.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            stats["skipped"] += 1
            if not raw.endswith(b"\n"):
                saw_partial_line = True
                complete_cursor = line_start
                break
            complete_cursor = stream.tell()
            continue

        if not isinstance(record, dict):
            stats["skipped"] += 1
            complete_cursor = stream.tell() if raw.endswith(b"\n") else line_start
            if not raw.endswith(b"\n"):
                saw_partial_line = True
                break
            continue

        if working_directory is None and isinstance(record.get("cwd"), str):
            working_directory = record["cwd"]

        record_type = record.get("type")
        if record_type == "custom-title" and isinstance(record.get("customTitle"), str):
            initial_title = record["customTitle"]
        elif record_type == "summary" and isinstance(record.get("summary"), str):
            summary = record["summary"]

        ts = normalize_iso(record.get("timestamp"))
        if ts:
            first_ts = first_ts or ts
            last_ts = ts

        if record_type not in {"user", "assistant", "system"}:
            stats["skipped"] += 1
        else:
            message = record.get("message")
            if not isinstance(message, dict):
                stats["skipped"] += 1
            else:
                stats["messages"] += 1
                content, content_meta = normalize_claude_content(message.get("content"))
                metadata = scalar_record_metadata(record)
                metadata.update(content_meta)
                if project:
                    metadata["project"] = project
                role_value = message.get("role") or record_type
                message_external_id = str(record.get("uuid") or f"line:{line_index}")
                parent_uuid = record.get("parentUuid")
                outcome = upsert_message(
                    conn,
                    session_id=session_id,
                    external_id=message_external_id,
                    parent_external_id=str(parent_uuid) if parent_uuid else None,
                    ordinal=line_index,
                    ts=ts,
                    role=str(role_value),
                    content=content,
                    metadata=metadata,
                )
                stats[outcome] += 1

        if raw.endswith(b"\n"):
            complete_cursor = stream.tell()
        else:
            saw_partial_line = True
            complete_cursor = line_start
            break

    session_metadata = {"project": project, "format": "claude-code-jsonl"}
    if summary:
        session_metadata["summary"] = summary
    if saw_partial_line:
        session_metadata["partial_tail"] = True
    upsert_session(
        conn,
        agent_id=agent_id,
        external_id=external_id,
        title=initial_title or summary,
        started_at=first_ts,
        ended_at=last_ts,
        source=source_label,
        working_directory=working_directory,
        metadata=session_metadata,
    )

    if real_path is not None:
        # The cursor is the first byte of an unterminated tail, not past it. If a
        # writer completes that line later, it is read again and upserted.
        cursor_value = str(complete_cursor)
        fingerprint_json = dump_json(fingerprint or {})
    else:
        cursor_value = "complete"
        fingerprint_json = None
    set_cursor(conn, session_id, "claude", cursor_value, fingerprint_json)


def ingest_claude(conn: sqlite3.Connection, source: Path, *, full: bool = False) -> dict[str, int]:
    if not source.exists():
        raise FileNotFoundError(f"Claude transcript source not found: {source}")
    stats = new_stats()
    agent_id = get_or_create_agent(conn, "Claude Code", "claude-code")

    if source.is_file() and source.suffix in {".gz", ".tgz", ".tar"}:
        archive_fingerprint = f"{source.stat().st_size}:{source.stat().st_mtime_ns}"
        # Tar members cannot be incrementally resumed cheaply through gzip. An
        # unchanged archive is skipped per session; a changed one is upserted in full.
        for project, external_id, stream, _real_path in iter_jsonl_members(source):
            label = f"claude-jsonl-tar:{source}#{external_id}"
            existing = conn.execute(
                "SELECT s.id, c.cursor, c.fingerprint FROM sessions s "
                "JOIN ingestion_cursors c ON c.session_id=s.id "
                "WHERE s.agent_id=? AND s.external_id=?",
                (agent_id, external_id),
            ).fetchone()
            if (
                not full
                and existing is not None
                and existing["cursor"] == "complete"
                and existing["fingerprint"] == archive_fingerprint
            ):
                stats["skipped_sessions"] += 1
                continue
            process_claude_stream(
                conn,
                agent_id=agent_id,
                project=project,
                external_id=external_id,
                stream=stream,
                source_label=label,
                real_path=None,
                full=True,
                stats=stats,
            )
            session_row = conn.execute(
                "SELECT id FROM sessions WHERE agent_id=? AND external_id=?",
                (agent_id, external_id),
            ).fetchone()
            if session_row:
                set_cursor(conn, int(session_row["id"]), "claude", "complete", archive_fingerprint)
            conn.commit()
        return stats

    for project, external_id, stream, real_path in iter_jsonl_members(source):
        label = f"claude-jsonl:{real_path or source}"
        try:
            process_claude_stream(
                conn,
                agent_id=agent_id,
                project=project,
                external_id=external_id,
                stream=stream,
                source_label=label,
                real_path=real_path,
                full=full,
                stats=stats,
            )
            conn.commit()
        finally:
            stream.close()
    return stats


# ---------------------------------------------------------------------------
# DeepSeek Harness sessions.sqlite adapter


DEEPSEEK_MESSAGE_TYPES = {
    "user/message",
    "assistant/message",
    "tool/result",
    "system/message",
    "developer/message",
    "compaction/summary",
}


def scalar_tree(value: Any, depth: int = 0) -> Any:
    """Keep small provenance values without copying nested snapshots/streams."""
    if value is None or isinstance(value, (str, int, float, bool)):
        return value
    if isinstance(value, list):
        return {"_type": "list", "length": len(value)}
    if isinstance(value, dict):
        if depth >= 2:
            return {"_type": "dict", "keys": sorted(str(key) for key in value.keys())}
        return {str(key): scalar_tree(val, depth + 1) for key, val in value.items()}
    return str(value)


def normalize_deepseek_content(content: Any) -> tuple[str, dict[str, Any]]:
    if isinstance(content, str):
        return content, {"content_blocks": ["text"]}
    if not isinstance(content, list):
        return "", {"content_blocks": [type(content).__name__]}

    parts: list[str] = []
    reasoning: list[str] = []
    tool_calls: list[dict[str, Any]] = []
    block_types: list[str] = []
    for block in content:
        if not isinstance(block, dict):
            if isinstance(block, str) and block.strip():
                parts.append(block)
            block_types.append(type(block).__name__)
            continue
        block_type = str(block.get("type") or "unknown")
        block_types.append(block_type)
        if block_type == "text":
            text = block.get("text")
            if isinstance(text, str) and text:
                parts.append(text)
        elif block_type == "reasoning":
            text = block.get("text")
            if isinstance(text, str) and text:
                reasoning.append(text)
        elif block_type == "tool-call":
            name = str(block.get("name") or "unknown")
            arguments = block.get("arguments")
            rendered = arguments if isinstance(arguments, str) else dump_json(arguments or {})
            tool_calls.append({"id": block.get("id"), "name": name, "arguments": arguments})
            parts.append(f"[tool_call:{name}] {rendered}")
        else:
            rendered = flatten_claude_text(block)
            parts.append(rendered if rendered else f"[{block_type}]")

    metadata: dict[str, Any] = {"content_blocks": block_types}
    if reasoning:
        metadata["reasoning"] = reasoning
    if tool_calls:
        metadata["tool_calls"] = tool_calls
    return "\n\n".join(part for part in parts if part), metadata


def normalize_deepseek_event(row: sqlite3.Row) -> dict[str, Any]:
    event_type = row["f_type"]
    raw = row["f_data"]
    try:
        obj = json.loads(raw)
    except (TypeError, ValueError):
        return {"role": "unknown", "content": raw or "", "metadata": {"parse_error": True, "event_type": event_type}, "ts": None}
    if not isinstance(obj, dict):
        return {"role": "unknown", "content": dump_json(obj), "metadata": {"parse_error": True, "event_type": event_type}, "ts": None}

    data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
    ts = iso_from_epoch(obj.get("time") or row["f_created_at"])
    metadata: dict[str, Any] = {
        "event_type": event_type,
        "event_kind": row["f_kind"],
        "event_name": row["f_name"],
        "event_seq": obj.get("seq"),
    }
    for key in ("turn", "step", "usage"):
        if key in data:
            metadata[key] = scalar_tree(data[key])

    if event_type == "compaction/summary":
        content = flatten_claude_text(data.get("summary"))
        metadata.update(
            {
                "provider": data.get("provider"),
                "model": data.get("model"),
                "shadowed_range": scalar_tree(data.get("shadowedRange")),
                "shadowed_token_count": data.get("shadowedTokenCount"),
            }
        )
        return {"role": "system", "content": content, "metadata": metadata, "ts": ts}

    message = data.get("message") if isinstance(data.get("message"), dict) else data
    if not isinstance(message, dict):
        return {"role": "unknown", "content": raw or "", "metadata": {**metadata, "parse_error": True}, "ts": ts}
    content, content_meta = normalize_deepseek_content(message.get("content"))
    metadata.update(content_meta)
    if isinstance(message.get("source"), dict):
        metadata["source"] = scalar_tree(message["source"])
    if isinstance(data.get("source"), dict):
        metadata["event_source"] = scalar_tree(data["source"])
    if isinstance(data.get("meta"), dict):
        metadata["tool_meta"] = scalar_tree(data["meta"])
    for key in ("toolCallId", "isError", "id"):
        if key in message:
            metadata[key] = message[key]
    if isinstance(data.get("stream"), list):
        metadata["stream_chunks"] = len(data["stream"])
    role = message.get("role") or row["f_role"] or event_type.split("/", 1)[0]
    return {"role": str(role), "content": content, "metadata": metadata, "ts": ts}


def ingest_deepseek(
    conn: sqlite3.Connection,
    source: Path,
    *,
    full: bool = False,
    session_filter: Optional[str] = None,
    max_messages: Optional[int] = None,
) -> dict[str, int]:
    if not source.exists():
        raise FileNotFoundError(f"DeepSeek sessions database not found: {source}")
    stats = new_stats()
    src = connect_readonly_sqlite(source)
    try:
        agent_id = get_or_create_agent(conn, "DeepSeek", "deepseek-harness")
        sessions = src.execute(
            """
            SELECT f_session_id, f_title, f_created_at, f_last_event_at, f_archived_at,
                   f_cwd, f_parent_session, f_origin, f_delegation_depth, f_agent_preset,
                   f_incarnation, f_revision, f_version, f_head_sequence
            FROM t_sessions ORDER BY f_created_at, f_session_id
            """
        ).fetchall()
        for session in sessions:
            external_id = str(session["f_session_id"])
            if session_filter and external_id != session_filter:
                continue
            session_id = upsert_session(
                conn,
                agent_id=agent_id,
                external_id=external_id,
                title=session["f_title"],
                started_at=iso_from_epoch(session["f_created_at"]),
                ended_at=iso_from_epoch(session["f_last_event_at"] or session["f_archived_at"]),
                source=f"deepseek-sqlite:{source}",
                working_directory=session["f_cwd"],
                metadata={
                    "parent_session": session["f_parent_session"],
                    "origin": session["f_origin"],
                    "delegation_depth": session["f_delegation_depth"],
                    "agent_preset": session["f_agent_preset"],
                    "incarnation": session["f_incarnation"],
                    "revision": session["f_revision"],
                    "version": session["f_version"],
                    "head_sequence": session["f_head_sequence"],
                    "archived_at": iso_from_epoch(session["f_archived_at"]),
                },
            )
            stats["sessions"] += 1
            cursor_row = get_cursor(conn, session_id)
            cursor = 0 if full or cursor_row is None else int(cursor_row["cursor"] or "0")
            rows = src.execute(
                """
                SELECT se.f_id AS link_id, se.f_sequence, e.f_event_id, e.f_parent_id,
                       e.f_type, e.f_kind, e.f_role, e.f_name, e.f_data, e.f_created_at
                FROM t_session_events se
                JOIN t_events e ON e.f_event_id = se.f_event_id
                WHERE se.f_session_id=? AND se.f_id>?
                ORDER BY se.f_id
                """,
                (external_id, cursor),
            )
            max_link_id = cursor
            for row in rows:
                event_type = row["f_type"]
                if event_type not in DEEPSEEK_MESSAGE_TYPES:
                    max_link_id = max(max_link_id, int(row["link_id"]))
                    stats["skipped"] += 1
                    continue
                if max_messages is not None and stats["messages"] >= max_messages:
                    break
                max_link_id = max(max_link_id, int(row["link_id"]))
                stats["messages"] += 1
                normalized = normalize_deepseek_event(row)
                parent = row["f_parent_id"]
                outcome = upsert_message(
                    conn,
                    session_id=session_id,
                    external_id=str(row["f_event_id"]),
                    parent_external_id=str(parent) if parent else None,
                    ordinal=int(row["f_sequence"]),
                    ts=normalized["ts"] or iso_from_epoch(row["f_created_at"]),
                    role=normalized["role"],
                    content=normalized["content"],
                    metadata=normalized["metadata"],
                )
                stats[outcome] += 1
            set_cursor(conn, session_id, "deepseek", str(max_link_id), None)
            conn.commit()
            if max_messages is not None and stats["messages"] >= max_messages:
                break
    finally:
        src.close()
    return stats


# ---------------------------------------------------------------------------
# Query and backup operations


def plain_fts_query(text: str) -> Optional[str]:
    tokens = FTS_TOKEN_RE.findall(text)
    if not tokens:
        return None
    return " AND ".join('"' + token.replace('"', '""') + '"' for token in tokens)


def search_messages(
    conn: sqlite3.Connection,
    query: str,
    *,
    agent: Optional[str] = None,
    role: Optional[str] = None,
    limit: int = 20,
    raw_fts: bool = False,
) -> list[sqlite3.Row]:
    match = query if raw_fts else plain_fts_query(query)
    if not match:
        return []
    where = ["messages_fts MATCH ?"]
    params: list[Any] = [match]
    if agent:
        where.append("lower(a.name)=lower(?)")
        params.append(agent)
    if role:
        where.append("lower(m.role)=lower(?)")
        params.append(role)
    params.append(limit)
    sql = f"""
        SELECT m.id, m.session_id, m.external_id, m.ts, m.role, m.content,
               s.external_id AS session_external_id, s.title AS session_title,
               a.name AS agent_name,
               snippet(messages_fts, 0, '[', ']', '…', 18) AS snippet,
               bm25(messages_fts) AS rank
        FROM messages_fts
        JOIN messages m ON m.id = messages_fts.rowid
        JOIN sessions s ON s.id = m.session_id
        JOIN agents a ON a.id = s.agent_id
        WHERE {' AND '.join(where)}
        ORDER BY rank, m.ts DESC
        LIMIT ?
    """
    return conn.execute(sql, params).fetchall()


def resolve_session(conn: sqlite3.Connection, key: str) -> sqlite3.Row:
    rows: list[sqlite3.Row] = []
    if key.isdigit():
        rows = conn.execute(
            """
            SELECT s.*, a.name AS agent_name, a.tool AS agent_tool
            FROM sessions s JOIN agents a ON a.id=s.agent_id WHERE s.id=?
            """,
            (int(key),),
        ).fetchall()
        if rows:
            return rows[0]
    rows = conn.execute(
        """
        SELECT s.*, a.name AS agent_name, a.tool AS agent_tool
        FROM sessions s JOIN agents a ON a.id=s.agent_id WHERE s.external_id=?
        """,
        (key,),
    ).fetchall()
    if len(rows) == 1:
        return rows[0]
    if len(rows) > 1:
        raise ValueError(f"session id {key!r} is ambiguous across agents")
    rows = conn.execute(
        """
        SELECT s.*, a.name AS agent_name, a.tool AS agent_tool
        FROM sessions s JOIN agents a ON a.id=s.agent_id
        WHERE s.external_id LIKE ? ESCAPE '\\' OR s.title LIKE ? ESCAPE '\\'
        """,
        (key.replace("%", "\\%").replace("_", "\\_") + "%", "%" + key.replace("%", "\\%").replace("_", "\\_") + "%"),
    ).fetchall()
    if len(rows) == 1:
        return rows[0]
    if not rows:
        raise KeyError(f"session not found: {key}")
    raise ValueError(f"session id {key!r} is ambiguous ({len(rows)} matches)")


def session_messages(conn: sqlite3.Connection, session_id: int) -> list[sqlite3.Row]:
    return conn.execute(
        """
        SELECT id, external_id, parent_external_id, ordinal, ts, role, content, metadata
        FROM messages WHERE session_id=? ORDER BY ordinal, id
        """,
        (session_id,),
    ).fetchall()


def recent_sessions(conn: sqlite3.Connection, limit: int) -> list[sqlite3.Row]:
    return conn.execute(
        """
        SELECT s.id, s.external_id, s.title, s.started_at, s.ended_at, s.working_directory,
               a.name AS agent_name, a.tool AS agent_tool, count(m.id) AS message_count
        FROM sessions s
        JOIN agents a ON a.id=s.agent_id
        LEFT JOIN messages m ON m.session_id=s.id
        GROUP BY s.id
        ORDER BY COALESCE(s.ended_at, s.started_at, s.updated_at) DESC
        LIMIT ?
        """,
        (limit,),
    ).fetchall()


def store_stats(conn: sqlite3.Connection) -> dict[str, Any]:
    agents = conn.execute(
        """
        SELECT a.name, a.tool, count(DISTINCT s.id) AS sessions, count(m.id) AS messages
        FROM agents a
        LEFT JOIN sessions s ON s.agent_id=a.id
        LEFT JOIN messages m ON m.session_id=s.id
        GROUP BY a.id ORDER BY a.name
        """
    ).fetchall()
    totals = conn.execute(
        "SELECT count(DISTINCT s.id) AS sessions, count(m.id) AS messages FROM sessions s LEFT JOIN messages m ON m.session_id=s.id"
    ).fetchone()
    fts_count = conn.execute("SELECT count(*) AS n FROM messages_fts").fetchone()["n"]
    return {
        "agents": [dict(row) for row in agents],
        "sessions": int(totals["sessions"]),
        "messages": int(totals["messages"]),
        "fts_rows": int(fts_count),
    }


def sqlite_header(path: Path) -> bytes:
    with path.open("rb") as handle:
        return handle.read(16)


def backup_database(
    db_path: Path,
    *,
    dest: Optional[Path] = None,
    output: Optional[Path] = None,
    missing_ok: bool = False,
) -> Optional[Path]:
    if not db_path.exists():
        if missing_ok:
            return None
        raise FileNotFoundError(f"agent-memory database does not exist: {db_path}")
    destination = dest or default_backup_dir()
    destination.mkdir(parents=True, exist_ok=True)
    if output is None:
        stamp = datetime.now().strftime("%Y-%m-%d-%H%M%S")
        output = destination / f"agent-memory-{stamp}.sqlite.gz"
    elif not output.is_absolute():
        output = destination / output

    output.parent.mkdir(parents=True, exist_ok=True)
    fd, temp_name = tempfile.mkstemp(prefix=output.name + ".", suffix=".tmp", dir=str(output.parent))
    os.close(fd)
    temp_path = Path(temp_name)
    try:
        source_conn = sqlite3.connect(str(db_path))
        try:
            target_conn = sqlite3.connect(str(temp_path))
            try:
                source_conn.backup(target_conn)
            finally:
                target_conn.close()
        finally:
            source_conn.close()

        if output.suffix == ".gz":
            with temp_path.open("rb") as src, gzip.open(output, "wb", compresslevel=6) as dst:
                shutil.copyfileobj(src, dst, length=1024 * 1024)
            temp_path.unlink()
        else:
            os.replace(temp_path, output)
    except Exception:
        temp_path.unlink(missing_ok=True)
        raise
    return output


# ---------------------------------------------------------------------------
# CLI


def add_db_argument(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--db", type=Path, default=None, help="agent-memory SQLite path (default: policy KG_AGMEM_DB)")


def db_from_args(args: argparse.Namespace) -> Path:
    return args.db or default_db_path()


def print_stats(prefix: str, stats: dict[str, int]) -> None:
    parts = " ".join(f"{key}={value}" for key, value in stats.items() if value)
    print(f"{prefix}: {parts or 'nothing read'}")


def cmd_init(args: argparse.Namespace) -> int:
    path = db_from_args(args)
    conn = connect_store(path, create=True)
    conn.close()
    print(f"initialized: {path}")
    return 0


def cmd_ingest_devin(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=True)
    try:
        stats = ingest_devin(
            conn,
            args.source or default_devin_source(),
            full=args.full,
            session_filter=args.session,
            max_messages=args.max_messages,
        )
    finally:
        conn.close()
    print_stats("devin ingest", stats)
    return 0


def cmd_ingest_claude(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=True)
    try:
        stats = ingest_claude(conn, args.source or default_claude_source(), full=args.full)
    finally:
        conn.close()
    print_stats("claude ingest", stats)
    return 0


def cmd_ingest_deepseek(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=True)
    try:
        stats = ingest_deepseek(
            conn,
            args.source or default_deepseek_source(),
            full=args.full,
            session_filter=args.session,
            max_messages=args.max_messages,
        )
    finally:
        conn.close()
    print_stats("deepseek ingest", stats)
    return 0


def cmd_ingest_all(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=True)
    total = new_stats()
    found = 0
    errors: list[str] = []
    try:
        devin_source = args.devin_source or default_devin_source()
        claude_source = args.claude_source or default_claude_source()
        deepseek_source = args.deepseek_source or default_deepseek_source()
        if devin_source.exists():
            found += 1
            merge_stats(total, ingest_devin(conn, devin_source, full=args.full))
        else:
            errors.append(f"devin source missing: {devin_source}")
        if claude_source.exists():
            found += 1
            merge_stats(total, ingest_claude(conn, claude_source, full=args.full))
        else:
            errors.append(f"claude source missing: {claude_source}")
        if deepseek_source.exists():
            found += 1
            merge_stats(total, ingest_deepseek(conn, deepseek_source, full=args.full))
        else:
            errors.append(f"deepseek source missing: {deepseek_source}")
    finally:
        conn.close()
    for error in errors:
        print(f"warning: {error}", file=sys.stderr)
    print_stats("combined ingest", total)
    return 0 if found else 1


def cmd_search(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=False)
    try:
        rows = search_messages(
            conn,
            args.query,
            agent=args.agent,
            role=args.role,
            limit=args.limit,
            raw_fts=args.fts,
        )
    finally:
        conn.close()
    if args.json:
        for row in rows:
            print(dump_json({key: row[key] for key in row.keys() if key != "content"}))
        return 0
    for row in rows:
        title = row["session_title"] or row["session_external_id"]
        print(f"[{row['id']}] {row['agent_name']} / {title} / {row['ts'] or '-'} / {row['role']}")
        print(f"  {row['snippet']}")
    print(f"matches: {len(rows)}")
    return 0


def cmd_show(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=False)
    try:
        session = resolve_session(conn, args.session)
        rows = session_messages(conn, int(session["id"]))
    finally:
        conn.close()
    if args.json:
        print(dump_json({"session": dict(session), "messages": [dict(row) for row in rows]}))
        return 0
    print(f"{session['agent_name']} / {session['external_id']} / {session['title'] or '-'}")
    print(f"span: {session['started_at'] or '-'} → {session['ended_at'] or '-'}; messages: {len(rows)}")
    for row in rows:
        content = row["content"]
        if args.max_chars and len(content) > args.max_chars:
            content = content[: args.max_chars] + f"\n… [truncated, {len(row['content'])} chars total]"
        print(f"\n--- #{row['ordinal']} {row['ts'] or '-'} {row['role']} ({row['external_id']}) ---")
        print(content)
    return 0


def cmd_recent(args: argparse.Namespace) -> int:
    conn = connect_store(db_from_args(args), create=False)
    try:
        rows = recent_sessions(conn, args.limit)
    finally:
        conn.close()
    if args.json:
        for row in rows:
            print(dump_json(dict(row)))
        return 0
    for row in rows:
        print(
            f"{row['id']:>5} {row['agent_name']:<12} {row['ended_at'] or row['started_at'] or '-'} "
            f"{row['message_count']:>5}  {row['title'] or row['external_id']}"
        )
    return 0


def cmd_stats(args: argparse.Namespace) -> int:
    path = db_from_args(args)
    conn = connect_store(path, create=False)
    try:
        stats = store_stats(conn)
    finally:
        conn.close()
    stats["db_path"] = str(path)
    stats["db_bytes"] = path.stat().st_size if path.exists() else 0
    if args.json:
        print(dump_json(stats))
    else:
        print(f"db: {stats['db_path']} ({stats['db_bytes']} bytes)")
        print(f"sessions: {stats['sessions']}; messages: {stats['messages']}; fts rows: {stats['fts_rows']}")
        for row in stats["agents"]:
            print(f"  {row['name']} ({row['tool']}): sessions={row['sessions']} messages={row['messages']}")
    return 0


def cmd_backup(args: argparse.Namespace) -> int:
    output = backup_database(
        db_from_args(args),
        dest=args.dest,
        output=args.output,
        missing_ok=args.missing_ok,
    )
    if output is None:
        print("agent-memory database missing; backup skipped")
    else:
        print(f"backup written: {output} ({output.stat().st_size} bytes)")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Agent-memory transcript store (SQLite + FTS5)")
    sub = parser.add_subparsers(dest="command")

    init = sub.add_parser("init", help="create or migrate the memory database")
    add_db_argument(init)
    init.set_defaults(func=cmd_init)

    ingest = sub.add_parser("ingest", help="incrementally ingest transcripts")
    ingest_sub = ingest.add_subparsers(dest="source_kind", required=True)

    devin = ingest_sub.add_parser("devin", help="ingest Devin cli sessions.db")
    add_db_argument(devin)
    devin.add_argument("--source", type=Path, default=None, help="Devin sessions.db path")
    devin.add_argument("--full", action="store_true", help="rescan existing rows and update changed content")
    devin.add_argument("--session", default=None, help="ingest only this Devin session id")
    devin.add_argument("--max-messages", type=int, default=None, help="smoke-test cap across ingested sessions")
    devin.set_defaults(func=cmd_ingest_devin)

    claude = ingest_sub.add_parser("claude", help="ingest Claude Code JSONL file/directory/tar archive")
    add_db_argument(claude)
    claude.add_argument("--source", type=Path, default=None, help="JSONL file, directory, or raw.tar.gz")
    claude.add_argument("--full", action="store_true", help="ignore cursors and upsert the complete source")
    claude.set_defaults(func=cmd_ingest_claude)

    deepseek = ingest_sub.add_parser("deepseek", help="ingest DeepSeek Harness sessions.sqlite")
    add_db_argument(deepseek)
    deepseek.add_argument("--source", type=Path, default=None, help="DeepSeek sessions.sqlite path")
    deepseek.add_argument("--full", action="store_true", help="rescan existing events and update changed content")
    deepseek.add_argument("--session", default=None, help="ingest only this DeepSeek session id")
    deepseek.add_argument("--max-messages", type=int, default=None, help="smoke-test cap across ingested sessions")
    deepseek.set_defaults(func=cmd_ingest_deepseek)

    all_cmd = ingest_sub.add_parser("all", help="ingest every source whose default/override path exists")
    add_db_argument(all_cmd)
    all_cmd.add_argument("--devin-source", type=Path, default=None)
    all_cmd.add_argument("--claude-source", type=Path, default=None)
    all_cmd.add_argument("--deepseek-source", type=Path, default=None)
    all_cmd.add_argument("--full", action="store_true")
    all_cmd.set_defaults(func=cmd_ingest_all)

    search = sub.add_parser("search", help="full-text search")
    add_db_argument(search)
    search.add_argument("query")
    search.add_argument("--agent")
    search.add_argument("--role")
    search.add_argument("--limit", type=int, default=20)
    search.add_argument("--fts", action="store_true", help="treat query as raw FTS5 syntax")
    search.add_argument("--json", action="store_true")
    search.set_defaults(func=cmd_search)

    show = sub.add_parser("show", help="show one session by id, external id, unique prefix, or title fragment")
    add_db_argument(show)
    show.add_argument("session")
    show.add_argument("--max-chars", type=int, default=4000, help="per message; 0 means full content")
    show.add_argument("--json", action="store_true")
    show.set_defaults(func=cmd_show)

    recent = sub.add_parser("recent", help="recent sessions")
    add_db_argument(recent)
    recent.add_argument("--limit", type=int, default=20)
    recent.add_argument("--json", action="store_true")
    recent.set_defaults(func=cmd_recent)

    stats_cmd = sub.add_parser("stats", help="database statistics")
    add_db_argument(stats_cmd)
    stats_cmd.add_argument("--json", action="store_true")
    stats_cmd.set_defaults(func=cmd_stats)

    backup = sub.add_parser("backup", help="write a consistent SQLite backup copy")
    add_db_argument(backup)
    backup.add_argument("--dest", type=Path, default=None, help="backup directory (default: policy KG_BACKUP_DIR)")
    backup.add_argument("--output", type=Path, default=None, help="output file, absolute or relative to dest")
    backup.add_argument("--missing-ok", action="store_true", help="successfully skip when the database does not exist yet")
    backup.set_defaults(func=cmd_backup)

    return parser


def main(argv: Optional[list[str]] = None) -> int:
    # Windows console streams default to a legacy code page under subprocesses.
    # Transcripts are Unicode, so make CLI output encoding explicit.
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    if hasattr(sys.stderr, "reconfigure"):
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")
    parser = build_parser()
    args = parser.parse_args(argv)
    if not hasattr(args, "func"):
        parser.print_help()
        return 2
    try:
        return int(args.func(args))
    except (OSError, sqlite3.Error, ValueError, KeyError, tarfile.TarError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
