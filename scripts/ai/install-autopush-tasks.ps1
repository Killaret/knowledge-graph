# Install Windows Scheduled Tasks for the agent autopush family.
#
# Production invocation from the repository root:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts/ai/install-autopush-tasks.ps1
#
# Tasks are created for the current user without a password and run in that user's
# interactive session: origin credentials stay in the user session and are not moved
# to SYSTEM/service accounts. Default paths must not contain whitespace because
# schtasks command-line quoting is fragile; this is checked explicitly.
#
# NOTE: keep this file ASCII-only. Windows PowerShell 5.1 misreads UTF-8 Cyrillic
# in .ps1 files unless the file has a BOM; mojibake inside strings can break parsing.

param(
    [string]$OwnerRepo = 'D:\knowledge-graph',
    [string]$BaseBranch = 'ai-agents',
    [string]$AutopushTaskName = 'kg-autopush',
    [string]$FoldersTaskName = 'project-agents-folders',
    [switch]$Uninstall,
    [switch]$NoRegister
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Remove-TaskIfExists([string]$Name) {
    schtasks /Query /TN $Name 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) {
        schtasks /Delete /TN $Name /F | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "Failed to remove task $Name" }
        Write-Output "removed: $Name"
    } else {
        Write-Output "absent:  $Name"
    }
}

if ($Uninstall) {
    Remove-TaskIfExists $AutopushTaskName
    Remove-TaskIfExists $FoldersTaskName
    exit 0
}

$ownerRepoFull = [System.IO.Path]::GetFullPath($OwnerRepo)
if ($ownerRepoFull -match '\s') {
    throw "Owner repository path must not contain whitespace: $ownerRepoFull"
}
if (-not (Test-Path (Join-Path $ownerRepoFull '.git'))) {
    throw "No .git found in owner repository: $ownerRepoFull"
}

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$runtime = Join-Path $ownerRepoFull '.git\autopush-runtime'
New-Item -ItemType Directory -Force -Path $runtime | Out-Null

$files = @(
    'autopush-runner.sh',
    'autopush.sh',
    'ff-agent-folders.sh',
    'heal-analyst-folder.sh',
    'agent-folders.sh',
    'run-hidden.vbs'
)
foreach ($file in $files) {
    $src = Join-Path $scriptDir $file
    if (-not (Test-Path $src)) { throw "Missing file next to installer: $src" }
    Copy-Item -Force $src (Join-Path $runtime $file)
}

if ($NoRegister) {
    Write-Output "runtime seeded: $runtime"
    Write-Output 'task registration skipped: -NoRegister'
    exit 0
}

$ownerRepoMsys = $ownerRepoFull -replace '\\','/'
$runnerMsys = "$ownerRepoMsys/.git/autopush-runtime/autopush-runner.sh"
$vbsWin = Join-Path $runtime 'run-hidden.vbs'
if (($vbsWin -match '\s') -or ($runnerMsys -match '\s')) {
    throw "Runtime path must not contain whitespace: $vbsWin"
}

$autopushAction = "wscript.exe //B //Nologo $vbsWin $runnerMsys autopush $BaseBranch"
$foldersAction = "wscript.exe //B //Nologo $vbsWin $runnerMsys agent-folders $BaseBranch"

# schtasks /SC MINUTE creates a repetition without an explicit Duration; on this
# machine the window closed after several hours and the task stayed Ready but never
# ran again. Register an explicit long duration instead. 3650 days is the practical
# "until uninstalled" value supported by Windows PowerShell 5.1.
$trigger = New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) `
    -RepetitionInterval (New-TimeSpan -Minutes 1) `
    -RepetitionDuration (New-TimeSpan -Days 3650)
$principal = New-ScheduledTaskPrincipal -UserId "$env:USERDOMAIN\$env:USERNAME" -LogonType Interactive
$settings = New-ScheduledTaskSettingsSet -MultipleInstances IgnoreNew
# Agent sync must not stop when the owner unplugs the laptop. PS 5.1 exposes
# these as settings properties rather than New-ScheduledTaskSettingsSet switches.
$settings.DisallowStartIfOnBatteries = $false
$settings.StopIfGoingOnBatteries = $false

$action = New-ScheduledTaskAction -Execute 'wscript.exe' -Argument ($autopushAction -replace '^wscript.exe ','')
Register-ScheduledTask -TaskName $AutopushTaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
$action = New-ScheduledTaskAction -Execute 'wscript.exe' -Argument ($foldersAction -replace '^wscript.exe ','')
Register-ScheduledTask -TaskName $FoldersTaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null

Write-Output "runtime seeded: $runtime"
Write-Output "installed: $AutopushTaskName (every minute)"
Write-Output "installed: $FoldersTaskName (every minute)"
Write-Output "base branch: $BaseBranch (runtime self-update uses origin/$BaseBranch)"
Write-Output 'verify: schtasks /Query /TN kg-autopush /V /FO LIST'
