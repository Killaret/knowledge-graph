# Cold raw snapshot of the personal stack volumes (BACKUP-5).
# Unlike backup-personal.ps1 (logical pg_dump/mongodump against a running
# stack) this archives the volumes directly with tar and needs NO running
# containers — it is the only producer that works while the personal stack
# is down for weeks. Crash-consistent is enough: Postgres and MongoDB are
# journaled, and the snapshot taken before `start-personal.ps1` boots the
# stack is even fully cold.
#
# Naming matches guard-personal-data.py expectations:
#   personal-volumes-raw-<yyyy-MM-dd-HHmmss>-<volume-suffix>.tar.gz
# verified by check-personal-backup.ps1 (volume name probe).
param()

$ErrorActionPreference = 'Stop'

# Same backup directory resolution as check-personal-backup.ps1.
$policyFile = Join-Path $PSScriptRoot 'backup-policy.env'
$KG_BACKUP_DIR = $env:KG_BACKUP_DIR
if (-not $KG_BACKUP_DIR -and (Test-Path $policyFile)) {
    $line = Get-Content $policyFile | Where-Object { $_ -match '^\s*KG_BACKUP_DIR\s*=' } | Select-Object -First 1
    if ($line) { $KG_BACKUP_DIR = ($line -split '=', 2)[1].Trim() }
}
if (-not $KG_BACKUP_DIR) {
    Write-Host "  [ERROR] KG_BACKUP_DIR not set and not found in $policyFile" -ForegroundColor Red
    exit 1
}
if ($KG_BACKUP_DIR -match '^~') { $KG_BACKUP_DIR = $KG_BACKUP_DIR -replace '^~', $env:USERPROFILE }
if ([System.IO.Path]::IsPathRooted($KG_BACKUP_DIR)) { $dest = $KG_BACKUP_DIR } else { $dest = Join-Path $env:USERPROFILE $KG_BACKUP_DIR }

# Compose project prefix — same rule as start-personal.ps1.
$projectName = $env:COMPOSE_PROJECT_NAME
if (-not $projectName) { $projectName = 'knowledge-graph' }

# Helper image: nginx:alpine is already pulled for the gateway; alpine otherwise.
$helperImage = 'nginx:alpine'
if (-not (docker images -q $helperImage 2>$null)) { $helperImage = 'alpine' }

$ts = Get-Date -Format 'yyyy-MM-dd-HHmmss'
$made = @()
$missing = @()
foreach ($v in @('pgdata_personal', 'mongodbdata_personal', 'redisdata_personal')) {
    $vol = "${projectName}_$v"
    docker volume inspect $vol 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { $missing += $vol; continue }
    $out = "personal-volumes-raw-$ts-$v.tar.gz"
    docker run --rm -v "${vol}:/data" -v "${dest}:/backup" $helperImage tar czf "/backup/$out" -C /data . 2>&1 | Out-Null
    $f = Join-Path $dest $out
    if ((Test-Path $f) -and (Get-Item $f).Length -gt 0) {
        $made += "$out ($([math]::Round((Get-Item $f).Length/1KB)) KB)"
    } else {
        Write-Host "  [ERROR] $out not created or empty" -ForegroundColor Red
        exit 1
    }
}
foreach ($m in $missing) { Write-Host "  [WARN] volume $m not found — skipped" -ForegroundColor Yellow }
if (-not ($made -match 'pgdata') -or -not ($made -match 'mongodbdata')) {
    Write-Host "  [ERROR] pgdata/mongodbdata snapshot missing — check-personal-backup will not pass" -ForegroundColor Red
    exit 1
}
Write-Host "Raw volume snapshot done:" -ForegroundColor Green
$made | ForEach-Object { Write-Host "  $_" }
