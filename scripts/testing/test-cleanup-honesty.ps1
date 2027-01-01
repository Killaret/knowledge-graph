# CLEAN-1/CLEAN-3 regression test: the Docker cleanup scripts must report
# failures honestly, keep destructive dry-run gates honest, and never force-stop
# or restart Docker Desktop/WSL while preparing a WSL VHD compaction.
#
# Runs against stub `docker` executables on PATH so no real Docker, volume,
# WSL distribution, VHD, or Personal-stack data is touched.

$ErrorActionPreference = "Continue"
$repoRoot = (git rev-parse --show-toplevel 2>$null).Trim()
if (-not $repoRoot) { $repoRoot = (Resolve-Path "$PSScriptRoot\..\..").Path }

$script:Failures = 0
function Check {
    param([string]$Name, [bool]$Ok, [string]$Detail = "")
    if ($Ok) { Write-Host "  [PASS] $Name" -ForegroundColor Green }
    else { $script:Failures++; Write-Host "  [FAIL] $Name - $Detail" -ForegroundColor Red }
}

$stubDir = Join-Path $env:TEMP "kg-cleanup-stub-$(Get-Random)"
$backupDir = Join-Path $env:TEMP "kg-clean3-backups-$(Get-Random)"
New-Item -ItemType Directory -Path $stubDir -Force | Out-Null
New-Item -ItemType Directory -Path $backupDir -Force | Out-Null

$cleanupPs1 = Join-Path $repoRoot "scripts\cleanup\cleanup-docker.ps1"
$cleanupSh = Join-Path $repoRoot "scripts\cleanup\cleanup-docker.sh"
$script:HexVolume = 'a' * 64
$prevPath = $env:PATH
$prevBackupDirEnv = $env:KG_BACKUP_DIR
$env:PATH = "$stubDir;$env:PATH"

function Invoke-PsCleanup {
    param([string[]]$Arguments)
    $out = pwsh -NoProfile -File $cleanupPs1 @Arguments 2>&1 | Out-String
    [pscustomobject]@{ Output = $out; Code = $LASTEXITCODE }
}

function Use-TestBackupDir {
    # Git Bash understands C:/... and PowerShell accepts it too, unlike C:\...
    $env:KG_BACKUP_DIR = ($backupDir -replace '\\', '/')
}

function Write-FreshBackupPair {
    New-Item -ItemType Directory -Path $backupDir -Force | Out-Null
    'pg raw test data' | Set-Content (Join-Path $backupDir 'personal-volumes-raw-clean3-pgdata.tar') -Encoding ASCII
    'mongo raw test data' | Set-Content (Join-Path $backupDir 'personal-volumes-raw-clean3-mongodbdata.tar') -Encoding ASCII
}

function Set-BackupAgeHours {
    param([double]$Hours)
    Get-ChildItem $backupDir -File | ForEach-Object { $_.LastWriteTime = (Get-Date).AddHours(-$Hours) }
}

function Clear-BackupDir {
    Get-ChildItem $backupDir -File -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
}

function Write-DockerStub {
    param([ValidateSet('success', 'failure')][string]$Kind)

    if ($Kind -eq 'failure') {
        @'
@echo off
echo error during connect: docker daemon is not running 1>&2
exit /b 1
'@ | Set-Content (Join-Path $stubDir "docker.cmd") -Encoding ASCII
        @'
#!/bin/sh
echo "error during connect: docker daemon is not running" >&2
exit 1
'@ | Set-Content (Join-Path $stubDir "docker") -Encoding ASCII
        return
    }

    $cmdStub = @"
@echo off
if "%1"=="system" (
    echo TYPE            TOTAL     ACTIVE    SIZE      RECLAIMABLE
    echo Images          0         0         0B        0B
    echo Build Cache     0                   0B        0B
)
if "%1"=="volume" (
    if /i "%~4"=="dangling" (
        if /i "%~5"=="true" (
            echo $script:HexVolume
        )
    )
)
exit /b 0
"@
    $cmdStub | Set-Content (Join-Path $stubDir "docker.cmd") -Encoding ASCII

    $shStub = @'
#!/bin/sh
args="$*"
if [ "$1" = "system" ]; then
    echo "TYPE            TOTAL     ACTIVE    SIZE      RECLAIMABLE"
    echo "Images          0         0         0B        0B"
    echo "Build Cache     0                   0B        0B"
fi
if [ "$1" = "volume" ]; then
    case "$args" in
        *dangling=true*) echo "__HEX__" ;;
    esac
fi
exit 0
'@
    $shStub = $shStub.Replace('__HEX__', $script:HexVolume)
    $shStub | Set-Content (Join-Path $stubDir "docker") -Encoding ASCII
}

try {
    Write-Host "Case 0: static CLEAN-3 safety checks" -ForegroundColor Cyan
    $ps1Text = Get-Content $cleanupPs1 -Raw
    Check "ps1 has no forced process termination" ($ps1Text -notmatch 'Stop-Process') "Stop-Process found"
    Check "ps1 has no automatic WSL shutdown" ($ps1Text -notmatch 'wsl\s+--shutdown') "automatic WSL shutdown found"
    Check "ps1 does not restart Docker Desktop or WSL" (($ps1Text -notmatch 'Start-Process') -and ($ps1Text -notmatch 'wsl\s+-e\s+ls')) "restart logic found"
    Check "ps1 has a Docker/WSL running-environment blocker" (($ps1Text -match 'Get-WslOptimizeEnvironmentBlockers') -and ($ps1Text -match 'must be stopped before compacting')) "blocker not found"
    $optimizeFailCount = [regex]::Matches($ps1Text, 'Register-Phase "optimize-disk" -ExitCode 1').Count
    Check "ps1 fails optimize-disk for running environment or locked VHD" ($optimizeFailCount -ge 2) "explicit failure count=$optimizeFailCount"
    $blockerIndex = $ps1Text.IndexOf('Get-WslOptimizeEnvironmentBlockers')
    $openIndex = $ps1Text.IndexOf('[System.IO.File]::Open')
    $diskpartIndex = $ps1Text.IndexOf('& diskpart /s')
    Check "diskpart is behind environment and exclusive-VHD checks" (($blockerIndex -ge 0) -and ($openIndex -gt $blockerIndex) -and ($diskpartIndex -gt $openIndex)) "order: blocker=$blockerIndex open=$openIndex diskpart=$diskpartIndex"

    Write-DockerStub failure

    Write-Host "Case 1: docker unreachable -> failures reported" -ForegroundColor Cyan
    $r = Invoke-PsCleanup
    Check "ps1 exits non-zero when docker is down" ($r.Code -ne 0) "exit=$($r.Code)"
    Check "ps1 prints [FAIL] not [SUCCESS]" (($r.Output -match '\[FAIL\]') -and ($r.Output -notmatch '\[SUCCESS\]')) "exit=$($r.Code)"
    foreach ($phase in @('stop-containers', 'prune-dangling-images', 'prune-stopped-containers', 'prune-networks', 'prune-build-cache')) {
        Check "ps1 phase '$phase' fails when docker is down" ($r.Output -match "\[FAIL\] $phase") "phase output:`n$($r.Output)"
    }

    Write-DockerStub success
    Use-TestBackupDir

    Write-Host "Case 2: basic -DryRun previews and changes nothing" -ForegroundColor Cyan
    $r = Invoke-PsCleanup '-DryRun'
    Check "ps1 dry-run exits zero" ($r.Code -eq 0) "exit=$($r.Code)`n$($r.Output)"
    Check "ps1 dry-run marks steps skipped" ($r.Output -match 'dry-run') "no dry-run markers`n$($r.Output)"
    Check "ps1 dry-run does not remove anything" ($r.Output -notmatch 'Removed') "unexpected removal output`n$($r.Output)"

    Write-Host "Case 3: -RemoveVolumes backup gate is honest in dry-run and real mode" -ForegroundColor Cyan
    Clear-BackupDir
    $r = Invoke-PsCleanup '-DryRun','-RemoveVolumes'
    Check "ps1 dry-run without backup exits non-zero" ($r.Code -ne 0) "exit=$($r.Code)`n$($r.Output)"
    Check "ps1 dry-run without backup marks volume-cleanup failed" ($r.Output -match '\[FAIL\] volume-cleanup') "phase missing`n$($r.Output)"
    Check "ps1 dry-run without backup lists no volume candidates" (($r.Output -notmatch [regex]::Escape($script:HexVolume)) -and ($r.Output -notmatch 'Would remove 1 anonymous')) "candidate leaked`n$($r.Output)"
    Check "ps1 dry-run without backup has no green final summary" ($r.Output -notmatch 'TEST CYCLE COMPLETE') "green summary`n$($r.Output)"

    Write-FreshBackupPair
    Set-BackupAgeHours 72
    $r = Invoke-PsCleanup '-DryRun','-RemoveVolumes'
    Check "ps1 dry-run with stale backup exits non-zero" ($r.Code -ne 0) "exit=$($r.Code)`n$($r.Output)"
    Check "ps1 dry-run with stale backup lists no volume candidates" (($r.Output -notmatch [regex]::Escape($script:HexVolume)) -and ($r.Output -notmatch 'Would remove 1 anonymous')) "candidate leaked`n$($r.Output)"

    Write-FreshBackupPair
    $r = Invoke-PsCleanup '-DryRun','-RemoveVolumes'
    Check "ps1 dry-run with fresh backup exits zero" ($r.Code -eq 0) "exit=$($r.Code)`n$($r.Output)"
    Check "ps1 dry-run with fresh backup previews the stub volume" (($r.Output -match [regex]::Escape($script:HexVolume)) -and ($r.Output -match 'Would remove 1 anonymous dangling volume')) "preview missing`n$($r.Output)"
    Check "ps1 dry-run with fresh backup does not remove the volume" ($r.Output -notmatch 'Removed 1 anonymous') "unexpected removal`n$($r.Output)"

    Clear-BackupDir
    $r = Invoke-PsCleanup '-RemoveVolumes'
    Check "ps1 real -RemoveVolumes without backup refuses" (($r.Code -ne 0) -and ($r.Output -match '\[FAIL\] volume-cleanup')) "exit=$($r.Code)`n$($r.Output)"

    Write-Host "Case 4: -Full uses the same backup gate in dry-run" -ForegroundColor Cyan
    Clear-BackupDir
    $r = Invoke-PsCleanup '-DryRun','-Full'
    Check "ps1 -Full dry-run without backup exits non-zero" (($r.Code -ne 0) -and ($r.Output -match '\[FAIL\] full-cleanup')) "exit=$($r.Code)`n$($r.Output)"
    Write-FreshBackupPair
    $r = Invoke-PsCleanup '-DryRun','-Full'
    Check "ps1 -Full dry-run with fresh backup previews safely" (($r.Code -eq 0) -and ($r.Output -match '\[SKIP\] full-cleanup - dry-run')) "exit=$($r.Code)`n$($r.Output)"

    Write-Host "Case 5: -DryRun -WslOptimize states the manual-stop requirement and stays safe" -ForegroundColor Cyan
    $r = Invoke-PsCleanup '-DryRun','-WslOptimize'
    Check "ps1 -DryRun -WslOptimize states the manual-stop requirement" ($r.Output -match 'must already be stopped manually') "requirement missing`n$($r.Output)"
    Check "ps1 -DryRun -WslOptimize does not report optimize-disk success" ($r.Output -notmatch '\[PASS\] optimize-disk') "phase reported success`n$($r.Output)"
    Check "ps1 -DryRun -WslOptimize performs no compaction" ($r.Output -notmatch 'VHD: .* -> ') "unexpected compact output`n$($r.Output)"

    # Bash version, when available - same contract. Prefer Git Bash: it
    # understands Windows paths; a bare `bash` here may be WSL.
    $bash = $null
    $gitBash = "C:\Program Files\Git\bin\bash.exe"
    if (Test-Path $gitBash) {
        $bash = $gitBash
    } elseif (Get-Command bash -ErrorAction SilentlyContinue) {
        $bash = "bash"
    }
    if ($bash) {
        function Invoke-ShCleanup {
            param([string[]]$Arguments)
            $shScript = (Join-Path $repoRoot "scripts/cleanup/cleanup-docker.sh") -replace '\\', '/'
            $out = & $bash $shScript @Arguments 2>&1 | Out-String
            [pscustomobject]@{ Output = $out; Code = $LASTEXITCODE }
        }

        Write-DockerStub failure
        Write-Host "Case 6 (sh): docker unreachable -> failures reported" -ForegroundColor Cyan
        $r = Invoke-ShCleanup
        Check "sh exits non-zero when docker is down" ($r.Code -ne 0) "exit=$($r.Code)"
        Check "sh prints [FAIL]" ($r.Output -match '\[FAIL\]') "no [FAIL]`n$($r.Output)"
        foreach ($phase in @('stop-containers', 'prune-dangling-images', 'prune-stopped-containers', 'prune-networks', 'prune-build-cache')) {
            Check "sh phase '$phase' fails when docker is down" ($r.Output -match "\[FAIL\] $phase") "phase output:`n$($r.Output)"
        }

        Write-DockerStub success
        Write-Host "Case 7 (sh): dry-run backup gates and candidates match ps1" -ForegroundColor Cyan
        Clear-BackupDir
        $r = Invoke-ShCleanup '--dry-run','--remove-volumes'
        Check "sh dry-run without backup exits non-zero" (($r.Code -ne 0) -and ($r.Output -match '\[FAIL\] volume-cleanup')) "exit=$($r.Code)`n$($r.Output)"
        Check "sh dry-run without backup lists no volume candidates" (($r.Output -notmatch [regex]::Escape($script:HexVolume)) -and ($r.Output -notmatch 'Would remove 1 anonymous')) "candidate leaked`n$($r.Output)"
        $r = Invoke-ShCleanup '--dry-run','--full'
        Check "sh -Full dry-run without backup exits non-zero" (($r.Code -ne 0) -and ($r.Output -match '\[FAIL\] full-cleanup')) "exit=$($r.Code)`n$($r.Output)"

        Write-FreshBackupPair
        $r = Invoke-ShCleanup '--dry-run','--remove-volumes'
        Check "sh dry-run with fresh backup previews the stub volume" (($r.Code -eq 0) -and ($r.Output -match [regex]::Escape($script:HexVolume)) -and ($r.Output -match 'Would remove 1 anonymous dangling volume')) "exit=$($r.Code)`n$($r.Output)"
        $r = Invoke-ShCleanup '--dry-run','--full'
        Check "sh -Full dry-run with fresh backup previews safely" (($r.Code -eq 0) -and ($r.Output -match '\[SKIP\] full-cleanup - dry-run')) "exit=$($r.Code)`n$($r.Output)"
    } else {
        Write-Host "  [SKIP] bash not available - sh cases skipped" -ForegroundColor Yellow
    }
} finally {
    $env:PATH = $prevPath
    $env:KG_BACKUP_DIR = $prevBackupDirEnv
    Remove-Item $stubDir -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item $backupDir -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host ""
if ($script:Failures -eq 0) {
    Write-Host "CLEAN honesty test: ALL PASSED" -ForegroundColor Green
    exit 0
} else {
    Write-Host "CLEAN honesty test: $($script:Failures) FAILED" -ForegroundColor Red
    exit 1
}
