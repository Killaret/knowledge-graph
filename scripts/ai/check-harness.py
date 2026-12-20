#!/usr/bin/env python
# Проверка обвязки (команда /kg-check-harness): здорова ли инфраструктура агентов в этом
# каталоге — входные точки, config.yml, гитхуки, сводка доски, карта скиллов.
# Заведена 2026-11-30 после потери kg-work в контуре .claude: команда исчезла
# молча, и узнали об этом от владельца. Код 0 — обвязка здорова; 1 — есть сбои.
import os, re, subprocess, sys
from pathlib import Path

for stream in (sys.stdout, sys.stderr):
    try:
        stream.reconfigure(encoding="utf-8")
    except (AttributeError, OSError, ValueError):
        pass

ROOT = Path(__file__).resolve().parent.parent.parent
fails = []

def ok(msg): print(f"  OK  {msg}")
def fail(msg):
    fails.append(msg)
    print(f" FAIL {msg}")

def check(cond, msg):
    ok(msg) if cond else fail(msg)

print("check-harness: входные точки")
for rel in ["AGENTS.md", ".windsurfrules", "docs/AI_AGENT_PROTOCOL.md", "docs/AI_HANDOFF.md"]:
    check((ROOT / rel).is_file(), rel)
claude = ROOT / "CLAUDE.md"
if claude.is_file():
    check("AGENTS.md" in claude.read_text(encoding="utf-8"), "CLAUDE.md — указатель на AGENTS.md")
else:
    fail("CLAUDE.md отсутствует")

print("check-harness: .devin/config.yml")
cfg = ROOT / ".devin" / "config.yml"
if not cfg.is_file():
    fail(".devin/config.yml отсутствует")
else:
    t = cfg.read_text(encoding="utf-8")
    for path in re.findall(r"path:\s*(\S+)", t):
        check((ROOT / path).is_file(), f"config.yml → {path}")
    for script in re.findall(r"node\s+(scripts/\S+)", t):
        check((ROOT / script).is_file(), f"config.yml → {script}")

print("check-harness: гитхуки")
try:
    gitdir = subprocess.run(
        ["git", "rev-parse", "--git-path", "hooks"], capture_output=True, text=True, cwd=ROOT
    ).stdout.strip()
    hooks = (ROOT / gitdir) if gitdir and not Path(gitdir).is_absolute() else Path(gitdir)
    for h in ["pre-commit", "pre-push"]:
        check((hooks / h).is_file() or (hooks / f"{h}.exe").is_file(), f"хук {h}")
except Exception as e:
    fail(f"гитхуки: {e}")

print("check-harness: сводка доски (board-status.mjs)")
r = subprocess.run(
    ["node", "scripts/testing/board-status.mjs", "."], capture_output=True, text=True, cwd=ROOT
)
check(r.returncode == 0, "board-status.mjs отрабатывает" if r.returncode == 0
      else f"board-status.mjs упал: {(r.stderr or r.stdout).splitlines()[:1]}")

print("check-harness: карта скиллов (check-skills.py)")
r = subprocess.run(
    [sys.executable, "scripts/ai/check-skills.py"], capture_output=True, text=True, cwd=ROOT
)
tail = (r.stdout or "").strip().splitlines()
check(r.returncode == 0, tail[-1] if tail else "check-skills без вывода")
if r.returncode != 0:
    for line in tail[:-1]:
        print("       ", line)

print("check-harness: автопуш планировщика")
if os.name != "nt":
    print("  SKIP проверка Windows Scheduled Tasks вне Windows")
else:
    runtime = Path("D:/knowledge-graph/.git/autopush-runtime")
    for rel in ["autopush-runner.sh", "autopush.sh", "ff-agent-folders.sh", "agent-folders.sh", "run-hidden.vbs"]:
        check((runtime / rel).is_file(), f"autopush runtime → {rel}")
    for task in ["kg-autopush", "project-agents-folders"]:
        r = subprocess.run(["schtasks", "/Query", "/TN", task], capture_output=True, text=True)
        check(r.returncode == 0, f"задача планировщика {task}")
        ps = subprocess.run(
            ["powershell", "-NoProfile", "-Command", f"(Get-ScheduledTask -TaskName '{task}').Triggers[0].Repetition.Duration"],
            capture_output=True,
            text=True,
        )
        duration = ps.stdout.strip() if ps.returncode == 0 else ""
        check(duration not in {"", "P0D"}, f"задача планировщика {task} → явный repetition duration")

print()
if fails:
    print(f"check-harness: FAIL — {len(fails)} сбоёв")
    sys.exit(1)
print("check-harness: OK — обвязка здорова")
