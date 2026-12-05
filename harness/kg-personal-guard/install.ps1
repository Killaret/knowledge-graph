# Install kg-personal-guard into a stable location outside any git worktree.
#
# Why: the desktop profile links the bundle by path. A link into a task worktree
# dies silently when the worktree is removed or rewound, and the guard then
# vanishes without a word (review В2). The stable copy also carries a snapshot
# of scripts/devops/guard-personal-data.py + backup-policy.env, so the policy
# does not depend on whichever workdir a command happens to run in (review В3).
#
# Usage (Harness must be fully stopped first — tray -> Quit DeepSeek Harness):
#   powershell -File harness/kg-personal-guard/install.ps1
#
# Re-run after any update of the bundle or the Python policy: the copy is a
# snapshot, not a symlink, so updates never apply themselves.

param(
    [string]$Target = (Join-Path $env:LOCALAPPDATA 'kg-personal-guard'),
    [string]$Profile = 'desktop'
)

$ErrorActionPreference = 'Stop'

if (Get-Process -Name 'DeepSeek Harness' -ErrorAction SilentlyContinue) {
    Write-Error 'DeepSeek Harness is running. Quit it fully (tray -> Quit DeepSeek Harness) and re-run.'
    exit 1
}

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$repoRoot = Resolve-Path (Join-Path $here '..\..')

# 1. Copy the bundle itself.
New-Item -ItemType Directory -Force -Path $Target | Out-Null
foreach ($file in 'index.js', 'guard-core.js', 'package.json', 'cordis.patch.yml', 'README.md') {
    Copy-Item (Join-Path $here $file) (Join-Path $Target $file) -Force
}

# 2. Copy the policy snapshot the guard delegates to.
$devops = Join-Path $Target 'scripts\devops'
New-Item -ItemType Directory -Force -Path $devops | Out-Null
foreach ($file in 'guard-personal-data.py', 'backup-policy.env') {
    Copy-Item (Join-Path $repoRoot "scripts\devops\$file") (Join-Path $devops $file) -Force
}

# 3. Register the stable copy with the desktop profile.
$dsh = Join-Path $env:LOCALAPPDATA 'Programs\DeepSeek Harness\resources\runtime\cli\bin\dsh.cmd'
if (-not (Test-Path $dsh)) {
    Write-Error "dsh CLI not found at $dsh"
    exit 1
}
& $dsh plugin --profile $Profile remove kg-personal-guard 2>$null
& $dsh plugin --profile $Profile add $Target
if ($LASTEXITCODE -ne 0) {
    Write-Error "dsh plugin add failed with exit code $LASTEXITCODE"
    exit $LASTEXITCODE
}

Write-Host "kg-personal-guard installed to $Target and registered in profile '$Profile'."
Write-Host 'Add or keep in the profile cordis.patch.yml:'
Write-Host '  - id: kg-personal-guard'
Write-Host '    config:'
Write-Host ('      repoRoot: ' + ($Target -replace '\\', '/'))
Write-Host 'Do NOT set backupDir/backupMaxAgeHours there: the snapshot backup-policy.env'
Write-Host 'is the single source of truth (review 41 — a divergent backupDir made fresh'
Write-Host 'backups fail to unlock destructive commands).'
