#!/usr/bin/env python3
"""Regression tests for the Personal stack destructive-command guard.

Run: python scripts/devops/test_guard_personal_data.py
"""

from __future__ import annotations

import gzip
import importlib.util
import json
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

GUARD = Path(__file__).with_name("guard-personal-data.py")
EMPTY_DUMP = Path(__file__).parent / "testdata" / "backup-personal-empty-envelope.dump"

spec = importlib.util.spec_from_file_location("guard_personal_data", GUARD)
guard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(guard)

# (command, expected to be treated as destructive to Personal data)
COMMAND_CASES: list[tuple[str, bool]] = [
    # Test and dev stack work must never be blocked.
    ("docker compose -f docker-compose.test.yml down -v", False),
    ("docker compose -f docker-compose.test.yml down --volumes", False),
    ("docker compose -f docker-compose.personal.yml down", False),
    ("docker volume rm kg_test_pgdata", False),
    ("cd backend && go test ./...", False),
    ("npm run test:unit", False),
    ("rm -rf frontend/node_modules", False),
    # Quoting a dangerous command is not running it.
    ("grep -rn personal docker-compose.personal.yml", False),
    ('git commit -m "fix: docker volume prune && down -v в тексте"', False),
    ('git commit -m "docker compose -f docker-compose.personal.yml down -v"', False),
    ("echo 'docker volume prune' > notes.txt", False),
    # Genuinely destructive to Personal data.
    ("docker compose -f docker-compose.personal.yml down -v", True),
    ("docker compose -f docker-compose.personal.yml down --volumes", True),
    ("docker compose -p knowledge-graph-personal down -v", True),
    ("docker volume prune -f", True),
    ("docker system prune -a", True),
    ("docker volume rm pgdata_personal", True),
    ("docker volume rm redisdata_personal mongodbdata_personal", True),
    ("rm -rf ./backups/personal-old", True),
    ("cd /d/knowledge-graph && docker volume prune", True),
    ("DOCKER_HOST=tcp://x docker volume prune", True),
    # A chain is caught even when only the tail is destructive.
    ("docker compose -f docker-compose.personal.yml down -v && docker volume prune", True),
    ("npm run test:unit && docker volume prune", True),
    # A shell wrapper is not a bypass.
    ('bash -c "docker volume prune"', True),
    ('pwsh -Command "docker volume rm pgdata_personal"', True),
    ('bash -c "npm run test:unit"', False),
]


def check_commands() -> int:
    failures = 0
    for command, expected in COMMAND_CASES:
        actual = guard.targets_personal_data(command)
        if actual != expected:
            failures += 1
            print(f"FAIL targets_personal_data expected={expected} actual={actual} | {command}")
    return failures


def with_home_env(tmp: str) -> None:
    """Point resolve_backup_dir at a temporary home for these tests."""
    home = Path(tmp) / "home"
    home.mkdir(exist_ok=True)
    os.environ["HOME"] = str(home)
    os.environ["USERPROFILE"] = str(home)


def check_resolve_backup_dir() -> int:
    """resolve_backup_dir expands a relative tail from the user's home."""
    failures = 0
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp) / "home"
        home.mkdir()
        os.environ["HOME"] = str(home)
        os.environ["USERPROFILE"] = str(home)

        # Relative tail from policy expands under the fake home.
        policy = Path(tmp) / "backup-policy.env"
        policy.write_text("KG_BACKUP_DIR=Desktop/my items\n")
        os.environ["KG_BACKUP_DIR"] = ""
        # Point the guard to the fake policy by making a temporary copy of the guard
        # in a directory where the policy lives next to it.
        guard_dir = Path(tmp) / "devops"
        guard_dir.mkdir()
        policy_copy = guard_dir / "backup-policy.env"
        policy_copy.write_text(policy.read_text())
        guard_copy = guard_dir / "guard-personal-data.py"
        guard_copy.write_bytes(GUARD.read_bytes())
        spec = importlib.util.spec_from_file_location("guard_personal_data_test", guard_copy)
        guard_test = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(guard_test)

        resolved = guard_test.resolve_backup_dir()
        if resolved != home / "Desktop" / "my items":
            failures += 1
            print(f"FAIL resolve_backup_dir relative: {resolved}")

        # Absolute env override wins.
        os.environ["KG_BACKUP_DIR"] = str(home / "external-backups")
        resolved = guard_test.resolve_backup_dir()
        if resolved != home / "external-backups":
            failures += 1
            print(f"FAIL resolve_backup_dir env override: {resolved}")

    return failures


def write_sql_gz(path: Path, line: bytes = b"COPY public.notes (id) FROM stdin;\n") -> None:
    path.write_bytes(gzip.compress(line))


def write_mongo_gz(path: Path, ns: bytes = b"\x02db\x00\x13\x00\x00\x00knowledge_personal\x00") -> None:
    path.write_bytes(gzip.compress(b"\x00hdr\x00" + ns + b"\x00data"))


def check_backup_has_data() -> int:
    """backup_has_data is the BACKUP-4 item-1 gate: an envelope must fail."""
    failures = 0
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)

        good = root / "good.sql.gz"
        write_sql_gz(good)
        if not guard.backup_has_data(good):
            failures += 1
            print("FAIL backup_has_data rejected a sql.gz with COPY notes")

        insert_only = root / "insert.sql.gz"
        write_sql_gz(insert_only, b"INSERT INTO public.notes VALUES (1);\n")
        if not guard.backup_has_data(insert_only):
            failures += 1
            print("FAIL backup_has_data rejected INSERT INTO notes")

        sibling = root / "sibling.sql.gz"
        write_sql_gz(sibling, b"COPY public.notes_archive (id) FROM stdin;\n")
        if guard.backup_has_data(sibling):
            failures += 1
            print("FAIL backup_has_data counted notes_archive as notes")

        garbage = root / "garbage.sql.gz"
        garbage.write_bytes(b"not a gzip at all")
        if guard.backup_has_data(garbage):
            failures += 1
            print("FAIL backup_has_data counted non-gzip bytes as sql.gz")

        empty_dump = root / "backup-personal-auto-empty.dump"
        empty_dump.write_bytes(EMPTY_DUMP.read_bytes())
        if guard.backup_has_data(empty_dump):
            failures += 1
            print("FAIL the 913-byte envelope dump was counted as a backup")

        mongo = root / "ok.mongo.gz"
        write_mongo_gz(mongo)
        if not guard.backup_has_data(mongo):
            failures += 1
            print("FAIL backup_has_data rejected mongo.gz with the DB namespace")

        mongo_empty = root / "empty.mongo.gz"
        write_mongo_gz(mongo_empty, b"nothing-real-here")
        if guard.backup_has_data(mongo_empty):
            failures += 1
            print("FAIL backup_has_data counted mongo.gz without the namespace")

        raw = root / "personal-volumes-raw-x-pgdata_personal.tar.gz"
        raw.write_bytes(b"tar-bytes")
        if not guard.backup_has_data(raw):
            failures += 1
            print("FAIL backup_has_data rejected a non-empty raw volume archive")
    return failures


def check_newest_usable_backup() -> int:
    """newest_usable_backup ignores unusable files and splits pg from mongo."""
    failures = 0
    with tempfile.TemporaryDirectory() as tmp:
        with_home_env(tmp)
        backups = Path(tmp) / "home" / "Desktop" / "my items"
        backups.mkdir(parents=True)
        os.environ["KG_BACKUP_DIR"] = str(backups)

        found, _, _ = guard.newest_usable_backup(guard.resolve_backup_dir(), "pg")
        if found is not None:
            failures += 1
            print(f"FAIL pg lookup on empty dir returned {found}")

        (backups / "backup-personal-2026-01-01.sql.gz").write_bytes(b"")
        found, _, _ = guard.newest_usable_backup(guard.resolve_backup_dir(), "pg")
        if found is not None:
            failures += 1
            print(f"FAIL pg lookup counted a zero-byte file: {found}")

        old = backups / "backup-personal-2026-01-02.sql.gz"
        write_sql_gz(old)
        os.utime(old, (time.time() - 7200, time.time() - 7200))
        new = backups / "personal-volumes-raw-2026-01-03-pgdata_personal.tar.gz"
        new.write_bytes(b"new")

        found, _, size = guard.newest_usable_backup(guard.resolve_backup_dir(), "pg")
        if found != new:
            failures += 1
            print(f"FAIL pg lookup picked {found}, expected {new.name}")
        if size != 3:
            failures += 1
            print(f"FAIL pg lookup reported size {size}, expected 3")

        # A fresh mongo dump must not leak into the pg answer.
        mongo = backups / "backup-personal-2026-01-04.mongo.gz"
        write_mongo_gz(mongo)
        found, _, _ = guard.newest_usable_backup(guard.resolve_backup_dir(), "pg")
        if found != new:
            failures += 1
            print(f"FAIL pg lookup counted the mongo dump: {found}")
        found, _, _ = guard.newest_usable_backup(guard.resolve_backup_dir(), "mongo")
        if found != mongo:
            failures += 1
            print(f"FAIL mongo lookup picked {found}, expected {mongo.name}")
    return failures


def run_guard(cwd: Path, command: str, env_extra: dict[str, str] | None = None) -> dict:
    """Run the guard as the hook does and return its parsed output."""
    env = {**os.environ, **(env_extra or {})}
    payload = json.dumps({"tool_name": "Bash", "tool_input": {"command": command}})
    result = subprocess.run(
        [sys.executable, str(GUARD)],
        input=payload,
        capture_output=True,
        text=True,
        cwd=cwd,
        env=env,
    )
    out = result.stdout.strip()
    return json.loads(out) if out else {}


def decision_of(output: dict) -> str:
    hook = output.get("hookSpecificOutput", {})
    if hook.get("permissionDecision") == "deny":
        return "deny"
    if "systemMessage" in output:
        return "allow"
    return "pass"


def check_backup_gate() -> int:
    """The deny branches of main() are the safety-critical path."""
    failures = 0
    destructive = "docker volume prune -f"

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        subprocess.run(["git", "init", "-q"], cwd=root, capture_output=True)
        backups = root / "home" / "Desktop" / "my items"
        backups.mkdir(parents=True)
        kg_backup_dir = str(backups)

        # No backup at all: directory does not even exist.
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL no backup at all: expected deny, got {got}")

        backups.mkdir(parents=True, exist_ok=True)
        (backups / "backup-personal-empty.sql.gz").write_bytes(b"")
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL only an empty backup: expected deny, got {got}")

        # An envelope with no tables is not a backup either (BACKUP-4 item 1).
        envelope = backups / "backup-personal-auto-empty.dump"
        envelope.write_bytes(EMPTY_DUMP.read_bytes())
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL only a tableless .dump: expected deny, got {got}")
        envelope.unlink()

        # Stale backups on both sides are denied at the default threshold.
        stale = backups / "backup-personal-stale.sql.gz"
        write_sql_gz(stale)
        stale_mongo = backups / "backup-personal-stale.mongo.gz"
        write_mongo_gz(stale_mongo)
        old = time.time() - 72 * 3600
        os.utime(stale, (old, old))
        os.utime(stale_mongo, (old, old))
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL stale backups: expected deny, got {got}")

        # The same stale backups pass once the threshold is raised.
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir, "KG_BACKUP_MAX_AGE_HOURS": "999"}))
        if got != "allow":
            failures += 1
            print(f"FAIL raised threshold: expected allow, got {got}")

        # Fresh files on both sides pass at the default threshold.
        fresh_sql = backups / "backup-personal-fresh.sql.gz"
        write_sql_gz(fresh_sql)
        fresh_mongo = backups / "backup-personal-fresh.mongo.gz"
        write_mongo_gz(fresh_mongo)
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "allow":
            failures += 1
            print(f"FAIL fresh pg + mongo: expected allow, got {got}")

        # Fresh pg backup alone is not enough: MongoDB needs its own file.
        stale_mongo.unlink()
        fresh_mongo.unlink()
        got = decision_of(run_guard(root, destructive, {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL fresh pg without mongo: expected deny, got {got}")

        # A harmless command is never gated, backup or not.
        got = decision_of(run_guard(root, "npm run test:unit", {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "pass":
            failures += 1
            print(f"FAIL harmless command: expected pass, got {got}")
    return failures


# (command, backup dir or None, expected to target backup storage)
BACKUP_STORAGE_CASES: list[tuple[str, str | None, bool]] = [
    ("rm -rf backups", None, True),
    ("rm -rf backups/probe-123", None, True),
    ("rm -rf ./backups/old", None, True),
    ("rmdir backups", None, True),
    ("echo hi", None, False),
    ("rm -rf frontend/node_modules", None, False),
    ("rm backups-old-file.sql", None, False),
    ("rm -rf D:/kgbackups/probe", "D:/kgbackups", True),
    ("rm -rf /d/kgbackups/probe", "D:/kgbackups", True),
    ("rm -rf D:/kgbackups", "D:/kgbackups", True),
    ('bash -c "rm -rf backups/x"', None, True),
    ("Remove-Item -Recurse backups", None, True),
    ("cd backend && rm -rf backups", None, True),
    ("rm -rf D:/temp/build-cache", "D:/kgbackups", False),
    # Review 40: the backslash is a path separator in pwsh, not just a POSIX
    # escape — unquoted spellings must not slip past the policy.
    (r"rm -rf backups\probe", None, True),
    (r"rm -rf .\backups\probe", None, True),
    (r"Remove-Item -Recurse -Force backups\probe", None, True),
    # A directory change into the backup storage makes a later relative
    # deletion in the same chain risky even when the target itself says nothing.
    ("cd backups && rm -rf *", None, True),
    ("pushd backups && rm -rf probe", None, True),
    ("cd backups && echo hi", None, False),
    ("cd frontend && rm -rf node_modules", None, False),
    # GUARD-POLICY-1: deletion can be performed by find, a move/renaming
    # utility, or git clean rather than by a command named rm.
    ("find backups -type f -delete", None, True),
    ("find backups -type f -exec rm {} \\;", None, True),
    ("find backups -type f -execdir rm {} \\;", None, True),
    ('find backups -type f -exec sh -c "rm $1" _ {} \\;', None, True),
    ("find backups -type f -exec mv {} /tmp \\;", None, True),
    ("find * -type f -delete", None, True),
    ("find D:/kgbackups -type f -delete", "D:/kgbackups", True),
    ("find backups -type f -print", None, False),
    ("find frontend -type f -delete", None, False),
    ("mv backups /tmp/backups-old", None, True),
    ("Move-Item backups D:/tmp/backups-old", None, True),
    ("rename backups backups-old", None, True),
    ("Rename-Item backups backups-old", None, True),
    ("mv D:/kgbackups D:/tmp/stolen", "D:/kgbackups", True),
    ("mv D:/backup-parent D:/tmp/stolen", "D:/backup-parent/backups", True),
    ("mv frontend/node_modules /tmp/node_modules", None, False),
    ("git clean -xfd", None, True),
    ("git clean -xfd backups", None, True),
    ("git clean -xfd -- backups", None, True),
    ("git clean -xfd frontend", None, False),
    ("git clean -xfdn backups", None, False),
    ("git clean -n", None, False),
    ("git status", None, False),
    ('git commit -m "git clean -xfd"', None, False),
    ('echo "find backups -delete"', None, False),
    ("git log --oneline -- backups", None, False),
    ('bash -c "find backups -type f -delete"', None, True),
]


def check_backup_storage() -> int:
    """Backup-storage deletion is destructive in its own right (review Б2):
    without it `rm -rf backups` sailed through while `docker volume prune`
    was gated."""
    failures = 0
    for command, backup_dir, expected in BACKUP_STORAGE_CASES:
        actual = guard.targets_backup_storage(command, backup_dir)
        if actual != expected:
            failures += 1
            print(f"FAIL targets_backup_storage expected={expected} actual={actual} | {command}")

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        subprocess.run(["git", "init", "-q"], cwd=root, capture_output=True)
        backups = root / "home" / "Desktop" / "my items"
        backups.mkdir(parents=True)
        kg_backup_dir = str(backups)

        # No usable backup: deleting the backup storage is denied outright.
        got = decision_of(run_guard(root, "rm -rf backups", {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "deny":
            failures += 1
            print(f"FAIL rm -rf backups without backups: expected deny, got {got}")

        # GUARD-POLICY-1: the three review-42 bypasses reach the same deny
        # branch rather than passing through before backup lookup.
        for command in (
            "find backups -type f -delete",
            "find backups -type f -exec rm {} \\;",
            "mv backups /tmp/backups-old",
            "Move-Item backups D:/tmp/backups-old",
            "git clean -xfd backups",
        ):
            got = decision_of(run_guard(root, command, {"KG_BACKUP_DIR": kg_backup_dir}))
            if got != "deny":
                failures += 1
                print(f"FAIL {command} without backups: expected deny, got {got}")

        # Fresh pg + mongo: the same command passes the gate.
        write_sql_gz(backups / "backup-personal-fresh.sql.gz")
        write_mongo_gz(backups / "backup-personal-fresh.mongo.gz")
        got = decision_of(run_guard(root, "rm -rf backups", {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "allow":
            failures += 1
            print(f"FAIL rm -rf backups with fresh backups: expected allow, got {got}")

        # An absolute path inside the backup directory is gated as well.
        probe = str(backups).replace("\\", "/") + "/probe"
        got = decision_of(run_guard(root, f'rm -rf "{probe}"', {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "allow":
            failures += 1
            print(f"FAIL rm -rf inside backup dir with fresh backups: expected allow, got {got}")

        # An unrelated deletion is never gated.
        got = decision_of(run_guard(root, "rm -rf frontend/node_modules", {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "pass":
            failures += 1
            print(f"FAIL rm -rf frontend/node_modules: expected pass, got {got}")

        # A shell-wrapped deletion of backups does not bypass the gate.
        got = decision_of(run_guard(root, 'bash -c "rm -rf backups/x"', {"KG_BACKUP_DIR": kg_backup_dir}))
        if got != "allow":
            failures += 1
            print(f"FAIL bash-wrapped rm -rf backups/x: expected allow, got {got}")
    return failures


def run_guard_copy(guard_copy: Path, cwd: Path, command: str, home: Path) -> dict:
    """Run a copied guard with a fake home and no KG_BACKUP_DIR override."""
    env = {k: v for k, v in os.environ.items() if k != "KG_BACKUP_DIR"}
    env["HOME"] = str(home)
    env["USERPROFILE"] = str(home)
    payload = json.dumps({"tool_name": "Bash", "tool_input": {"command": command}})
    result = subprocess.run(
        [sys.executable, str(guard_copy)],
        input=payload,
        capture_output=True,
        text=True,
        cwd=cwd,
        env=env,
    )
    out = result.stdout.strip()
    return json.loads(out) if out else {}


def check_backup_dir_layout() -> int:
    """Review 41 regression: the guard must honour exactly the canonical
    backup directory named by the committed backup-policy.env — neither the
    parent nor a missing one. A mismatch here is what made a fresh backup
    fail to unlock destructive commands live.

    The committed value may be absolute on the owner's machine (since
    2026-12-12 it is `G:/My Drive/knowledge-graph-backups`). A fixture home
    cannot mirror an absolute path, so the fixture tail is derived from the
    committed value: the value itself when relative, its last two segments
    when absolute. The exact-directory-vs-parent regression does not depend
    on the machine-specific prefix; end-to-end verification of the real
    absolute path is the live `check-personal-backup` run, not a unit test.
    """
    failures = 0
    policy_text = GUARD.with_name("backup-policy.env").read_text(encoding="utf-8")
    dir_lines = [l.split("=", 1)[1].strip() for l in policy_text.splitlines() if l.strip().startswith("KG_BACKUP_DIR=")]
    if len(dir_lines) != 1 or not dir_lines[0].replace("\\", "/").rstrip("/").endswith("backups"):
        failures += 1
        print(f"FAIL committed KG_BACKUP_DIR must end with the backups subdirectory: {dir_lines}")
        return failures

    committed = dir_lines[0].replace("\\", "/").rstrip("/")
    is_absolute = committed.startswith("/") or (len(committed) > 2 and committed[1] == ":")
    if is_absolute:
        segs = [s for s in committed.split("/") if s and not s.endswith(":")]
        tail = "/".join(segs[-2:]) if len(segs) >= 2 else segs[-1]
    else:
        tail = committed
    fixture_policy = policy_text.replace(dir_lines[0], tail, 1)

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        subprocess.run(["git", "init", "-q"], cwd=root, capture_output=True)
        home = root / "home"
        backups = home / Path(tail)
        backups.mkdir(parents=True)

        guard_dir = root / "devops"
        guard_dir.mkdir()
        (guard_dir / "backup-policy.env").write_text(fixture_policy, encoding="utf-8")
        guard_copy = guard_dir / "guard-personal-data.py"
        guard_copy.write_bytes(GUARD.read_bytes())

        destructive = "docker volume prune -f"

        # Dumps inside the canonical backups subdirectory unlock the gate.
        write_sql_gz(backups / "backup-personal-fresh.sql.gz")
        write_mongo_gz(backups / "backup-personal-fresh.mongo.gz")
        got = decision_of(run_guard_copy(guard_copy, root, destructive, home))
        if got != "allow":
            failures += 1
            print(f"FAIL fresh dumps in the canonical backups subdirectory: expected allow, got {got}")

        # The review-41 mismatch: the same dumps in the parent directory must
        # NOT count — the policy names the subdirectory exactly.
        parent = backups.parent
        for f in parent.iterdir():
            if f.is_file():
                f.unlink()
        for f in backups.iterdir():
            f.rename(parent / f.name)
        got = decision_of(run_guard_copy(guard_copy, root, destructive, home))
        if got != "deny":
            failures += 1
            print(f"FAIL dumps in the parent dir instead of backups/: expected deny, got {got}")

    return failures


def main() -> int:
    failures = (
        check_commands()
        + check_resolve_backup_dir()
        + check_backup_has_data()
        + check_newest_usable_backup()
        + check_backup_gate()
        + check_backup_storage()
        + check_backup_dir_layout()
    )
    total = len(COMMAND_CASES) + 2 + 8 + 6 + 8 + len(BACKUP_STORAGE_CASES) + 10 + 3
    if failures:
        print(f"\n{failures} checks failed")
        return 1
    print(f"All checks passed ({total} assertions)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
