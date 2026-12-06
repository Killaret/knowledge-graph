#!/usr/bin/env python3
"""Unit and adversarial tests for scripts/agmem/agent_memory.py.

Run from the repository root:
    python scripts/agmem/test_agent_memory.py
"""

from __future__ import annotations

import gzip
import io
import json
import os
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import agent_memory as am  # noqa: E402


def rec_user(uuid, text, parent=None, ts="2026-01-01T10:00:00Z"):
    return {
        "type": "user",
        "uuid": uuid,
        "parentUuid": parent,
        "timestamp": ts,
        "sessionId": "s-claude",
        "cwd": "D:\\knowledge-graph",
        "message": {"role": "user", "content": text},
    }


def jsonl(*records):
    return "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in records).encode("utf-8")


class AgentMemoryTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.db = self.root / "memory.db"
        self.conn = am.connect_store(self.db, create=True)

    def tearDown(self):
        self.conn.close()
        self.tmp.cleanup()

    def create_devin_source(self, path: Path):
        src = sqlite3.connect(path)
        src.executescript(
            """
            CREATE TABLE sessions(
              id TEXT PRIMARY KEY, working_directory TEXT NOT NULL,
              backend_type TEXT NOT NULL, model TEXT NOT NULL, agent_mode TEXT NOT NULL,
              created_at INTEGER NOT NULL, last_activity_at INTEGER NOT NULL,
              title TEXT, hidden INTEGER NOT NULL DEFAULT 0, metadata TEXT
            );
            CREATE TABLE message_nodes(
              row_id INTEGER PRIMARY KEY AUTOINCREMENT,
              session_id TEXT NOT NULL, node_id INTEGER NOT NULL,
              parent_node_id INTEGER, chat_message TEXT NOT NULL,
              created_at INTEGER NOT NULL, metadata TEXT,
              UNIQUE(session_id, node_id)
            );
            """
        )
        return src

    def add_devin_session(self, src, session_id="s1", title="Devin session"):
        src.execute(
            "INSERT INTO sessions VALUES(?, 'D:\\knowledge-graph', 'windsurf', 'swe', 'bypass', 100, 200, ?, 0, '{}')",
            (session_id, title),
        )

    def add_devin_message(self, src, session_id, node_id, parent, obj, ts=100):
        src.execute(
            "INSERT INTO message_nodes(session_id,node_id,parent_node_id,chat_message,created_at,metadata) VALUES(?,?,?,?,?,NULL)",
            (session_id, node_id, parent, json.dumps(obj, ensure_ascii=False), ts),
        )

    def test_devin_ingest_all_roles_parent_tree_and_fts(self):
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src)
        self.add_devin_message(src, "s1", 1, None, {"role": "user", "content": "hello sqlite memory", "metadata": {"is_user_input": 1}})
        self.add_devin_message(src, "s1", 2, 1, {"role": "assistant", "content": "answer about sqlite", "tool_calls": [{"name": "exec"}], "thinking": {"x": 1}}, 101)
        self.add_devin_message(src, "s1", 3, 2, {"role": "tool", "content": "tool output needle"}, 102)
        src.commit()
        src.close()

        stats = am.ingest_devin(self.conn, src_path)
        self.assertEqual((stats["sessions"], stats["messages"], stats["inserted"]), (1, 3, 3))
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 3)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages_fts").fetchone()[0], 3)
        parent = self.conn.execute("SELECT parent_external_id FROM messages WHERE external_id='2'").fetchone()[0]
        self.assertEqual(parent, "1")
        meta = json.loads(self.conn.execute("SELECT metadata FROM messages WHERE external_id='2'").fetchone()[0])
        self.assertEqual(meta["tool_calls"][0]["name"], "exec")

        rows = am.search_messages(self.conn, "sqlite memory")
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["role"], "user")
        rows = am.search_messages(self.conn, "tool needle")
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["role"], "tool")

    def test_devin_incremental_cursor_and_full_update(self):
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src)
        self.add_devin_message(src, "s1", 1, None, {"role": "user", "content": "before"})
        src.commit()

        first = am.ingest_devin(self.conn, src_path)
        self.assertEqual(first["messages"], 1)
        self.add_devin_message(src, "s1", 2, 1, {"role": "assistant", "content": "after"}, 101)
        src.commit()
        second = am.ingest_devin(self.conn, src_path)
        self.assertEqual(second["messages"], 1, "cursor must read only the appended row")
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 2)

        src.execute("UPDATE message_nodes SET chat_message=? WHERE session_id='s1' AND node_id=1", (json.dumps({"role": "user", "content": "changed"}),))
        src.commit()
        incremental = am.ingest_devin(self.conn, src_path)
        self.assertEqual(incremental["messages"], 0)
        self.assertEqual(len(am.search_messages(self.conn, "before")), 1)
        full = am.ingest_devin(self.conn, src_path, full=True)
        self.assertEqual(full["messages"], 2)
        self.assertEqual(full["updated"], 1)
        self.assertEqual(len(am.search_messages(self.conn, "changed")), 1)
        self.assertEqual(len(am.search_messages(self.conn, "before")), 0)
        src.close()

    def test_devin_malformed_json_and_non_string_content_are_not_dropped(self):
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src)
        src.execute(
            "INSERT INTO message_nodes(session_id,node_id,parent_node_id,chat_message,created_at,metadata) VALUES('s1',1,NULL,'not-json',100,NULL)"
        )
        self.add_devin_message(src, "s1", 2, 1, {"role": "assistant", "content": {"parts": ["structured"]}}, 101)
        src.commit()
        src.close()
        stats = am.ingest_devin(self.conn, src_path)
        self.assertEqual(stats["inserted"], 2)
        row = self.conn.execute("SELECT role, content, metadata FROM messages WHERE external_id='1'").fetchone()
        self.assertEqual(row[0], "unknown")
        self.assertEqual(row[1], "not-json")
        self.assertTrue(json.loads(row[2])["parse_error"])
        structured = self.conn.execute("SELECT content FROM messages WHERE external_id='2'").fetchone()[0]
        self.assertIn("structured", structured)

    def test_claude_jsonl_ingest_normalizes_blocks_and_incremental_append(self):
        path = self.root / "session-one.jsonl"
        user = rec_user("u1", "первый вопрос")
        assistant = {
            "type": "assistant", "uuid": "a1", "parentUuid": "u1", "timestamp": "2026-01-01T10:01:00Z",
            "message": {"role": "assistant", "content": [
                {"type": "text", "text": "ответ"},
                {"type": "thinking", "thinking": "hidden reasoning"},
                {"type": "tool_use", "name": "exec", "input": {"command": "python test.py"}},
            ]},
        }
        tool_result = {
            "type": "user", "uuid": "u2", "parentUuid": "a1", "timestamp": "2026-01-01T10:02:00Z",
            "message": {"role": "user", "content": [{"type": "tool_result", "content": "ok output"}]},
        }
        path.write_bytes(jsonl({"type": "custom-title", "customTitle": "Память", "sessionId": "session-one"}, user, assistant, tool_result, {"type": "api-request", "timestamp": "2026-01-01T10:03:00Z"}))

        stats = am.ingest_claude(self.conn, path)
        self.assertEqual((stats["sessions"], stats["messages"], stats["inserted"]), (1, 3, 3))
        session = self.conn.execute("SELECT title, started_at, ended_at FROM sessions").fetchone()
        self.assertEqual(session[0], "Память")
        self.assertIsNotNone(session[1])
        content = self.conn.execute("SELECT content FROM messages WHERE external_id='a1'").fetchone()[0]
        self.assertIn("ответ", content)
        self.assertIn("[tool_use:exec]", content)
        self.assertIn("python test.py", content)
        meta = json.loads(self.conn.execute("SELECT metadata FROM messages WHERE external_id='a1'").fetchone()[0])
        self.assertEqual(meta["thinking"], ["hidden reasoning"])
        self.assertIn("ok output", self.conn.execute("SELECT content FROM messages WHERE external_id='u2'").fetchone()[0])

        extra = rec_user("u3", "дополнение", parent="u2", ts="2026-01-01T10:04:00Z")
        with path.open("ab") as handle:
            handle.write(jsonl(extra))
        second = am.ingest_claude(self.conn, path)
        self.assertEqual(second["messages"], 1, "byte cursor must reread only the appended line")
        self.assertEqual(second["inserted"], 1)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 4)
        times = self.conn.execute("SELECT started_at, ended_at FROM sessions").fetchone()
        self.assertEqual(times[0], "2026-01-01T10:00:00Z")
        self.assertEqual(times[1], "2026-01-01T10:04:00Z")

    def test_claude_unterminated_tail_is_reprocessed_after_completion(self):
        path = self.root / "partial.jsonl"
        first = json.dumps(rec_user("u1", "complete"), ensure_ascii=False) + "\n"
        second_line = json.dumps(rec_user("u2", "completed later"), ensure_ascii=False) + "\n"
        split = len(second_line) // 2
        path.write_bytes(first.encode("utf-8") + second_line[:split].encode("utf-8"))
        first_run = am.ingest_claude(self.conn, path)
        self.assertEqual(first_run["inserted"], 1)

        with path.open("ab") as handle:
            handle.write(second_line[split:].encode("utf-8"))
        second_run = am.ingest_claude(self.conn, path)
        self.assertEqual(second_run["inserted"], 1, "partial tail must not be permanently skipped")
        self.assertEqual(len(am.search_messages(self.conn, "completed later")), 1)

    def test_claude_tar_archive_and_unchanged_archive_skip(self):
        tar_path = self.root / "raw.tar.gz"
        payload = jsonl(rec_user("u1", "inside archive"))
        with tarfile.open(tar_path, "w:gz") as archive:
            info = tarfile.TarInfo("raw/projects/D--knowledge-graph/session-a.jsonl")
            info.size = len(payload)
            archive.addfile(info, io.BytesIO(payload))

        stats = am.ingest_claude(self.conn, tar_path)
        self.assertEqual((stats["sessions"], stats["inserted"]), (1, 1))
        second = am.ingest_claude(self.conn, tar_path)
        self.assertEqual(second["skipped_sessions"], 1)
        self.assertEqual(second["messages"], 0)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 1)

    def test_plain_search_escapes_fts_syntax_and_supports_unicode(self):
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src)
        self.add_devin_message(src, "s1", 1, None, {"role": "user", "content": "русская память про SQLite"})
        src.commit()
        src.close()
        am.ingest_devin(self.conn, src_path)
        self.assertEqual(len(am.search_messages(self.conn, "русская память")), 1)
        try:
            rows = am.search_messages(self.conn, 'OR ( "broken')
        except sqlite3.Error as exc:  # pragma: no cover - the test asserts absence of this path
            self.fail(f"plain query leaked into FTS syntax: {exc}")
        self.assertIsInstance(rows, list)

    def test_same_external_session_id_can_exist_for_different_agents(self):
        devin_path = self.root / "devin.db"
        src = self.create_devin_source(devin_path)
        self.add_devin_session(src, session_id="same", title="Devin copy")
        self.add_devin_message(src, "same", 1, None, {"role": "user", "content": "devin body"})
        src.commit()
        src.close()
        claude_path = self.root / "same.jsonl"
        claude_path.write_bytes(jsonl(rec_user("u1", "claude body")))
        am.ingest_devin(self.conn, devin_path)
        am.ingest_claude(self.conn, claude_path)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM sessions WHERE external_id='same'").fetchone()[0], 2)
        with self.assertRaises(ValueError):
            am.resolve_session(self.conn, "same")

    def test_empty_and_large_content_survive(self):
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src)
        self.add_devin_message(src, "s1", 1, None, {"role": "user", "content": ""})
        large = "x" * 100_000 + " unique-boundary-token " + "y" * 100_000
        self.add_devin_message(src, "s1", 2, 1, {"role": "assistant", "content": large}, 101)
        src.commit()
        src.close()
        stats = am.ingest_devin(self.conn, src_path)
        self.assertEqual(stats["inserted"], 2)
        self.assertEqual(self.conn.execute("SELECT length(content) FROM messages WHERE external_id='2'").fetchone()[0], len(large))
        self.assertEqual(len(am.search_messages(self.conn, "unique-boundary-token")), 1)

    def test_backup_writes_valid_sqlite_gzip(self):
        self.conn.execute("INSERT INTO agents(name,tool,created_at) VALUES('A','T','now')")
        self.conn.commit()
        out = am.backup_database(self.db, dest=self.root / "backups", output=Path("memory.sqlite.gz"))
        self.assertIsNotNone(out)
        with gzip.open(out, "rb") as handle:
            self.assertEqual(handle.read(16), b"SQLite format 3\x00")

    def create_deepseek_source(self, path: Path):
        src = sqlite3.connect(path)
        src.executescript(
            """
            CREATE TABLE t_sessions(
              f_id INTEGER PRIMARY KEY AUTOINCREMENT, f_session_id TEXT NOT NULL UNIQUE,
              f_head_event_id TEXT NOT NULL DEFAULT '', f_head_sequence INTEGER NOT NULL DEFAULT -1,
              f_version INTEGER NOT NULL, f_created_at INTEGER NOT NULL, f_cwd TEXT,
              f_parent_session TEXT, f_seed_length INTEGER, f_origin TEXT,
              f_delegation_depth INTEGER, f_agent_preset TEXT, f_incarnation TEXT NOT NULL,
              f_revision INTEGER NOT NULL, f_archived_at INTEGER, f_pinned_seq INTEGER,
              f_last_event_at INTEGER, f_title TEXT, f_title_seq INTEGER
            );
            CREATE TABLE t_events(
              f_id INTEGER PRIMARY KEY AUTOINCREMENT, f_event_id TEXT NOT NULL UNIQUE,
              f_parent_id TEXT NOT NULL DEFAULT '', f_type TEXT NOT NULL DEFAULT '',
              f_kind TEXT NOT NULL DEFAULT '', f_role TEXT NOT NULL DEFAULT '',
              f_name TEXT NOT NULL DEFAULT '', f_action_id TEXT NOT NULL DEFAULT '',
              f_encoding TEXT NOT NULL DEFAULT '', f_data TEXT NOT NULL,
              f_created_at INTEGER NOT NULL DEFAULT 0
            );
            CREATE TABLE t_session_events(
              f_id INTEGER PRIMARY KEY AUTOINCREMENT, f_session_id TEXT NOT NULL,
              f_event_id TEXT NOT NULL, f_sequence INTEGER NOT NULL, f_surface_op TEXT
            );
            """
        )
        src.execute(
            "INSERT INTO t_sessions(f_session_id,f_version,f_created_at,f_cwd,f_origin,f_delegation_depth,f_agent_preset,f_incarnation,f_revision,f_last_event_at,f_title) "
            "VALUES('ds1',4,100000,'D:\\knowledge-graph','user',0,'default','inc',1,200000,'DeepSeek session')"
        )
        return src

    def add_deepseek_event(self, src, event_id, parent, seq, typ, data, kind="", role="", name="", ts=100000):
        envelope = {"type": typ, "seq": seq, "time": ts, "data": data}
        src.execute(
            "INSERT INTO t_events(f_event_id,f_parent_id,f_type,f_kind,f_role,f_name,f_encoding,f_data,f_created_at) VALUES(?,?,?,?,?,?,'json',?,?)",
            (event_id, parent or "", typ, kind, role, name, json.dumps(envelope, ensure_ascii=False), ts),
        )
        src.execute(
            "INSERT INTO t_session_events(f_session_id,f_event_id,f_sequence) VALUES('ds1',?,?)",
            (event_id, seq),
        )

    def test_deepseek_ingest_normalizes_messages_tools_compaction_and_fts(self):
        src_path = self.root / "deepseek.sqlite"
        src = self.create_deepseek_source(src_path)
        self.add_deepseek_event(src, "u1", "", 0, "user/message", {"role": "user", "content": [{"type": "text", "text": "deepseek memory needle"}], "source": {"kind": "user"}}, kind="message", role="user")
        self.add_deepseek_event(src, "a1", "u1", 1, "assistant/message", {
            "turn": 1, "step": 1,
            "message": {"role": "assistant", "id": "m-a1", "source": {"kind": "model", "provider": "deepseek"}, "content": [
                {"type": "reasoning", "text": "private reasoning"},
                {"type": "text", "text": "visible answer"},
                {"type": "tool-call", "id": "call1", "name": "read", "arguments": "{\"path\":\"x\"}"},
            ]},
            "usage": {"inputTokens": 10, "outputTokens": 2}, "stream": [{"chunk": 1}],
        }, kind="thinking", role="assistant")
        self.add_deepseek_event(src, "t1", "a1", 2, "tool/result", {"message": {"role": "tool", "toolCallId": "call1", "content": [{"type": "text", "text": "tool output needle"}]}}, kind="tool", role="tool")
        self.add_deepseek_event(src, "c1", "t1", 3, "compaction/summary", {"summary": [{"type": "text", "text": "compressed memory"}], "shadowedRange": {"start": 0, "end": 2}})
        self.add_deepseek_event(src, "x1", "c1", 4, "step/start", {"turn": 1}, kind="turn")
        src.commit()
        src.close()

        stats = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual((stats["sessions"], stats["messages"], stats["inserted"]), (1, 4, 4))
        self.assertEqual(stats["skipped"], 1)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages_fts").fetchone()[0], 4)
        assistant = self.conn.execute("SELECT role, content, metadata, parent_external_id FROM messages WHERE external_id='a1'").fetchone()
        self.assertEqual(assistant[0], "assistant")
        self.assertIn("visible answer", assistant[1])
        self.assertIn("[tool_call:read]", assistant[1])
        self.assertNotIn("private reasoning", assistant[1])
        meta = json.loads(assistant[2])
        self.assertEqual(meta["reasoning"], ["private reasoning"])
        self.assertEqual(meta["tool_calls"][0]["name"], "read")
        self.assertEqual(meta["stream_chunks"], 1)
        self.assertEqual(assistant[3], "u1")
        self.assertEqual(self.conn.execute("SELECT role FROM messages WHERE external_id='c1'").fetchone()[0], "system")
        self.assertEqual(len(am.search_messages(self.conn, "deepseek needle")), 1)
        self.assertEqual(len(am.search_messages(self.conn, "tool needle")), 1)

    def test_deepseek_incremental_cursor_counts_only_new_message_events(self):
        src_path = self.root / "deepseek.sqlite"
        src = self.create_deepseek_source(src_path)
        self.add_deepseek_event(src, "u1", "", 0, "user/message", {"role": "user", "content": [{"type": "text", "text": "one"}]})
        src.commit()
        first = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual(first["messages"], 1)
        self.add_deepseek_event(src, "x1", "u1", 1, "step/start", {"turn": 1}, ts=100001)
        self.add_deepseek_event(src, "u2", "x1", 2, "user/message", {"role": "user", "content": [{"type": "text", "text": "two"}]}, ts=100002)
        src.commit()
        src.close()
        second = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual((second["messages"], second["skipped"], second["inserted"]), (1, 1, 1))
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 2)
        third = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual((third["messages"], third["skipped"]), (0, 0))

    def test_deepseek_max_messages_cap_does_not_skip_the_first_unread_event(self):
        src_path = self.root / "deepseek.sqlite"
        src = self.create_deepseek_source(src_path)
        self.add_deepseek_event(src, "u1", "", 0, "user/message", {"role": "user", "content": [{"type": "text", "text": "one"}]})
        self.add_deepseek_event(src, "u2", "u1", 1, "user/message", {"role": "user", "content": [{"type": "text", "text": "two"}]}, ts=100001)
        src.commit()
        src.close()
        first = am.ingest_deepseek(self.conn, src_path, max_messages=1)
        self.assertEqual(first["messages"], 1)
        second = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual(second["messages"], 1, "the event at the cap boundary must be read on the next run")
        self.assertEqual(second["inserted"], 1)
        self.assertEqual(self.conn.execute("SELECT count(*) FROM messages").fetchone()[0], 2)

    def test_deepseek_malformed_json_is_archived_not_dropped(self):
        src_path = self.root / "deepseek.sqlite"
        src = self.create_deepseek_source(src_path)
        src.execute("INSERT INTO t_events(f_event_id,f_parent_id,f_type,f_kind,f_role,f_name,f_encoding,f_data,f_created_at) VALUES('bad','', 'user/message','message','user','','json','not-json',100000)")
        src.execute("INSERT INTO t_session_events(f_session_id,f_event_id,f_sequence) VALUES('ds1','bad',0)")
        src.commit()
        src.close()
        stats = am.ingest_deepseek(self.conn, src_path)
        self.assertEqual(stats["inserted"], 1)
        row = self.conn.execute("SELECT role, content, metadata FROM messages WHERE external_id='bad'").fetchone()
        self.assertEqual((row[0], row[1]), ("unknown", "not-json"))
        self.assertTrue(json.loads(row[2])["parse_error"])

    def test_missing_inputs_are_reported(self):
        with self.assertRaises(FileNotFoundError):
            am.ingest_devin(self.conn, self.root / "absent.db")
        with self.assertRaises(FileNotFoundError):
            am.ingest_claude(self.conn, self.root / "absent.tar.gz")
        with self.assertRaises(FileNotFoundError):
            am.ingest_deepseek(self.conn, self.root / "absent.sqlite")

    def test_cli_search_show_recent_stats(self):
        script = HERE / "agent_memory.py"
        src_path = self.root / "devin.db"
        src = self.create_devin_source(src_path)
        self.add_devin_session(src, session_id="cli-session", title="CLI session")
        self.add_devin_message(src, "cli-session", 1, None, {"role": "user", "content": "cli needle"})
        src.commit()
        src.close()

        def run(*args):
            return subprocess.run(
                [sys.executable, str(script), *args, "--db", str(self.db)],
                capture_output=True,
                text=True,
                cwd=HERE.parents[1],
            )

        result = run("ingest", "devin", "--source", str(src_path))
        self.assertEqual(result.returncode, 0, result.stderr)
        result = run("search", "cli needle")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("matches: 1", result.stdout)
        result = run("show", "cli-session", "--max-chars", "100")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("cli needle", result.stdout)
        result = run("recent", "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("cli-session", result.stdout)
        result = run("stats", "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        data = json.loads(result.stdout)
        self.assertEqual(data["messages"], 1)


def main() -> int:
    return unittest.main(verbosity=2)


if __name__ == "__main__":
    main()
