#!/usr/bin/env python3
"""Cross-platform linter dispatcher for repository scripts.

Runs PSScriptAnalyzer on PowerShell scripts when available and shellcheck on Bash
scripts when available.
"""

import os
import shutil
import subprocess
import sys
from pathlib import Path


def project_root() -> Path:
    return Path(__file__).resolve().parents[2]


def run_powershell_lint(scripts_dir: Path) -> int:
    """Run PSScriptAnalyzer if available."""
    try:
        subprocess.run(
            ["pwsh", "-Command", "Get-Command Invoke-ScriptAnalyzer"],
            check=True,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
    except (subprocess.CalledProcessError, FileNotFoundError):
        print("PSScriptAnalyzer not available; skipping PowerShell lint")
        return 0

    print("Running PSScriptAnalyzer on scripts/*.ps1")
    result = subprocess.run(
        [
            "pwsh",
            "-Command",
            f"Invoke-ScriptAnalyzer -Path '{scripts_dir}' -Recurse -Severity Error",
        ],
        cwd=project_root(),
    )
    return result.returncode


def run_shell_lint(scripts_dir: Path) -> int:
    """Run shellcheck on Bash scripts if available."""
    shellcheck = shutil.which("shellcheck")  # noqa: F821
    if not shellcheck:
        print("shellcheck not available; skipping Bash lint")
        return 0

    sh_files = list(scripts_dir.rglob("*.sh"))
    if not sh_files:
        print("No Bash scripts found")
        return 0

    print(f"Running shellcheck on {len(sh_files)} Bash scripts")
    result = subprocess.run([shellcheck] + [str(f) for f in sh_files], cwd=project_root())
    return result.returncode




# Bytes below 0x20 except tab/LF/CR have no legitimate business inside a shell
# script. A backspace or escape byte inside a path string is invisible in every
# editor and parses as valid PowerShell — the FB-54 class, where the
# two characters backslash+b of a path segment collapsed into 0x08 and the
# cold-backup step silently never ran.
CONTROL_BYTE_EXCLUDES = {0x09, 0x0A, 0x0D}
SCRIPT_SUFFIXES = (".ps1", ".psm1", ".sh", ".py", ".bash")


def find_control_bytes(path):
    """Return [(offset, byte)] of control bytes in a file, [] when clean."""
    try:
        raw = path.read_bytes()
    except OSError:
        return []
    return [
        (i, b)
        for i, b in enumerate(raw)
        if b < 0x20 and b not in CONTROL_BYTE_EXCLUDES
    ]


def run_control_byte_scan(scripts_dir: Path) -> int:
    """Scan repo shell scripts for control bytes. Root-level entry scripts are
    included: the FB-54 file lives at the repository root, not under scripts/."""
    root = project_root()
    targets = [
        f
        for f in scripts_dir.rglob("*")
        if f.is_file() and f.suffix.lower() in SCRIPT_SUFFIXES
    ]
    targets += [
        f
        for f in root.glob("*.ps1")
        if f.is_file()
    ]
    targets += [
        f
        for f in root.glob("*.sh")
        if f.is_file()
    ]
    infected = []
    for f in targets:
        hits = find_control_bytes(f)
        if hits:
            infected.append((f, hits))
    if not infected:
        print(f"Control-byte scan clean across {len(targets)} scripts")
        return 0
    for f, hits in infected:
        rel = f.relative_to(root) if f.is_relative_to(root) else f
        first = ", ".join(f"offset {i} byte 0x{b:02x}" for i, b in hits[:3])
        print(f"CONTROL BYTES: {rel}: {first}")
    return 1

def main() -> int:
    scripts_dir = project_root() / "scripts"
    cb_rc = run_control_byte_scan(scripts_dir)
    ps_rc = run_powershell_lint(scripts_dir)
    sh_rc = run_shell_lint(scripts_dir)
    return max(cb_rc, ps_rc, sh_rc)


if __name__ == "__main__":
    sys.exit(main())
