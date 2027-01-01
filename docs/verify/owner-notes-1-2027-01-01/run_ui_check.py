#!/usr/bin/env python3
"""Run the OWNER-NOTES-1 browser check with an in-memory owner JWT.

The token is generated only for the child process environment. It is not printed,
written to the repository, or stored in browser localStorage by the test.
"""

from __future__ import annotations

import os
import subprocess
import sys
from pathlib import Path

ARTIFACT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(ARTIFACT_DIR))

import owner_notes_ops as ops  # noqa: E402


def main() -> int:
    env_values = ops.read_env_file(ops.OWNER_ENV)
    jwt_secret = env_values.get("JWT_SECRET", "")
    if not jwt_secret:
        raise RuntimeError("JWT_SECRET is missing in the owner env; value required but never printed")
    user_id = ops.select_owner_user_id()
    token = ops.make_access_token(jwt_secret, user_id)
    env = os.environ.copy()
    env["OWNER_NOTES_UI_TOKEN"] = token
    proc = subprocess.run(
        ["node", str(ARTIFACT_DIR / "ui_check.cjs")],
        cwd=ARTIFACT_DIR,
        env=env,
        text=True,
        encoding="utf-8",
        errors="replace",
        capture_output=True,
    )
    output = proc.stdout + proc.stderr
    (ARTIFACT_DIR / "ui-check-run.log").write_text(output, encoding="utf-8")
    print(output, end="")
    return proc.returncode


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)
