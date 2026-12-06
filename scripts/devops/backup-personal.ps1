# Backup script for personal Knowledge Graph instance (Windows)
# Supports two modes:
#   daily  - default, 7 days local retention
#   weekly - Sunday snapshot, 90 days local retention
#
# Usage:
#   .\scripts\devops\backup-personal.ps1 [-Mode daily]
#   $env:BACKUP_MODE = "weekly"; .\scripts\devops\backup-personal.ps1

[CmdletBinding()]
param(
    [ValidateSet("daily", "weekly")]
    [string]$Mode = $(if ($env:BACKUP_MODE) { $env:BACKUP_MODE } else { "daily" })
)

$ErrorActionPreference = "Stop"

# Configuration: backup directory.
# Container callers set $env:BACKUP_DIR to the in-container path (/backups).
# Host callers read the canonical default from scripts/devops/backup-policy.env
# and may override it with $env:KG_BACKUP_DIR.
$PolicyFile = Join-Path $PSScriptRoot "backup-policy.env"
$BackupDir = $env:BACKUP_DIR
if (-not $BackupDir) {
    $KG_BACKUP_DIR = $env:KG_BACKUP_DIR
    if (-not $KG_BACKUP_DIR -and (Test-Path $PolicyFile)) {
        $line = Get-Content $PolicyFile | Where-Object { $_ -match '^\s*KG_BACKUP_DIR\s*=' } | Select-Object -First 1
        if ($line) { $KG_BACKUP_DIR = ($line -split '=', 2)[1].Trim() }
    }
    if (-not $KG_BACKUP_DIR) {
        throw "KG_BACKUP_DIR not set and not found in $PolicyFile"
    }
    # Expand a leading ~ and resolve a relative tail from the home directory.
    if ($KG_BACKUP_DIR -match '^~') {
        $KG_BACKUP_DIR = $KG_BACKUP_DIR -replace '^~', $env:USERPROFILE
    }
    if ([System.IO.Path]::IsPathRooted($KG_BACKUP_DIR)) {
        $BackupDir = $KG_BACKUP_DIR
    } else {
        $BackupDir = Join-Path $env:USERPROFILE $KG_BACKUP_DIR
    }
}
$Timestamp = Get-Date -Format "yyyy-MM-dd-HHmmss"
$BackupFile = Join-Path $BackupDir "backup-personal-${Mode}-${Timestamp}.sql"

# Database connection (can be overridden by environment variables)
$DbHost = if ($env:PERSONAL_POSTGRES_HOST) { $env:PERSONAL_POSTGRES_HOST } else { "localhost" }
$DbPort = if ($env:PERSONAL_POSTGRES_PORT) { $env:PERSONAL_POSTGRES_PORT } else { "5433" }
$DbUser = if ($env:PERSONAL_POSTGRES_USER) { $env:PERSONAL_POSTGRES_USER } else { "personal" }
$DbPassword = if ($env:PERSONAL_POSTGRES_PASSWORD) { $env:PERSONAL_POSTGRES_PASSWORD } else { "personal_password" }
$DbName = if ($env:PERSONAL_POSTGRES_DB) { $env:PERSONAL_POSTGRES_DB } else { "knowledge_personal" }

# Local retention: cloud backups are never deleted
$RetentionDays = if ($Mode -eq "weekly") {
    if ($env:BACKUP_WEEKLY_RETENTION_DAYS) { [int]$env:BACKUP_WEEKLY_RETENTION_DAYS } else { 90 }
} else {
    if ($env:BACKUP_DAILY_RETENTION_DAYS) { [int]$env:BACKUP_DAILY_RETENTION_DAYS } else { 7 }
}

# Create backup directory if it doesn't exist
if (-not (Test-Path $BackupDir)) {
    New-Item -ItemType Directory -Path $BackupDir -Force | Out-Null
}

Write-Host "Starting ${Mode} backup of personal Knowledge Graph database..."
Write-Host "Backup file: $BackupFile"

# Set PGPASSWORD environment variable for pg_dump
$env:PGPASSWORD = $DbPassword

# Perform pg_dump
& pg_dump -h $DbHost -p $DbPort -U $DbUser -d $DbName `
    --format=plain `
    --no-owner `
    --no-acl `
    --verbose `
    --file=$BackupFile

# Unset PGPASSWORD
$env:PGPASSWORD = $null

# Compress the backup
$CompressedFile = "${BackupFile}.gz"
& gzip $BackupFile
$BackupFile = $CompressedFile

Write-Host "Backup completed successfully: $BackupFile"

# MongoDB (BACKUP-4 item 2): nlp_artifacts and quality_log live there and
# were not backed up by anything. Same cadence and naming as the SQL dump.
$MongoDb = if ($env:PERSONAL_MONGO_DATABASE) { $env:PERSONAL_MONGO_DATABASE } else { "knowledge_personal" }
$MongoFile = Join-Path $BackupDir "backup-personal-${Mode}-${Timestamp}.mongo.gz"
Write-Host "Dumping MongoDB $MongoDb to $MongoFile..."
if (Get-Command mongodump -ErrorAction SilentlyContinue) {
    $MongoHost = if ($env:PERSONAL_MONGO_HOST) { $env:PERSONAL_MONGO_HOST } else { "localhost" }
    $MongoPort = if ($env:PERSONAL_MONGO_PORT) { $env:PERSONAL_MONGO_PORT } else { "27018" }
    & mongodump --host $MongoHost --port $MongoPort --db $MongoDb "--archive=$MongoFile" --gzip
    if ($LASTEXITCODE -ne 0) { throw "mongodump failed (exit $LASTEXITCODE)" }
} else {
    # No mongo tools on the host: dump inside the running container, then
    # docker cp - a PowerShell pipeline would corrupt the binary archive.
    $running = @(docker ps --format "{{.Names}}" 2>$null | Where-Object { $_ -eq "kg-mongo-personal" })
    if ($running.Count -eq 0) {
        throw "Cannot dump MongoDB: no mongodump on PATH and kg-mongo-personal is not running"
    }
    & docker exec kg-mongo-personal sh -c "mongodump --db $MongoDb --archive=/tmp/kg-backup.mongo.gz --gzip"
    if ($LASTEXITCODE -ne 0) { throw "mongodump in kg-mongo-personal failed (exit $LASTEXITCODE)" }
    & docker cp "kg-mongo-personal:/tmp/kg-backup.mongo.gz" $MongoFile
    if ($LASTEXITCODE -ne 0) { throw "docker cp of the mongo dump failed (exit $LASTEXITCODE)" }
    & docker exec kg-mongo-personal rm -f /tmp/kg-backup.mongo.gz | Out-Null
}
Write-Host "MongoDB backup completed: $MongoFile"

# Agent-memory SQLite transcripts (AGMEM-1). The primary file is host-local by
# design; containerized cron callers do not mount it and simply skip this step.
$AgmemScript = Join-Path $PSScriptRoot "..\agmem\agent_memory.py"
$AgmemFile = Join-Path $BackupDir "backup-personal-${Mode}-${Timestamp}.agmem.sqlite.gz"
if ((Get-Command python -ErrorAction SilentlyContinue) -and (Test-Path $AgmemScript)) {
    & python $AgmemScript backup --dest $BackupDir --output $AgmemFile --missing-ok | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "agent-memory backup failed (exit $LASTEXITCODE)" }
    if (Test-Path $AgmemFile) { Write-Host "Agent-memory backup completed: $AgmemFile" }
}

# Optional: Upload to Yandex.Disk via REST API
if ($env:BACKUP_CLOUD_ENABLED -eq "true") {
    Write-Host "Uploading to Yandex.Disk..."
    try {
        $Token = if ($env:BACKUP_YANDEX_OAUTH_TOKEN) { $env:BACKUP_YANDEX_OAUTH_TOKEN } else { $env:BACKUP_YANDEX_TOKEN }
        $BackupFolder = if ($env:BACKUP_YANDEX_FOLDER) { $env:BACKUP_YANDEX_FOLDER } else { "/KnowledgeGraphBackups" }

        if (-not $Token) {
            Write-Host "Warning: BACKUP_YANDEX_OAUTH_TOKEN or BACKUP_YANDEX_TOKEN not set"
        } else {
            $BaseUrl = "https://cloud-api.yandex.net/v1/disk"
            $Headers = @{ Authorization = "OAuth $Token" }

            # Ensure the backup folder exists (ignore 409 - already exists)
            try {
                Invoke-RestMethod -Uri "${BaseUrl}/resources?path=${BackupFolder}" `
                    -Method PUT `
                    -Headers $Headers `
                    -ErrorAction SilentlyContinue | Out-Null
            } catch {
                $status = $_.Exception.Response.StatusCode.value__
                if ($status -ne 409) {
                    Write-Host "Warning: failed to ensure backup folder on Yandex.Disk (HTTP $status)"
                }
            }

            foreach ($FileToUpload in @($BackupFile, $MongoFile)) {
                $RemotePath = "${BackupFolder}/$(Split-Path $FileToUpload -Leaf)"

                # Get pre-signed upload URL
                $UploadLink = Invoke-RestMethod -Uri "${BaseUrl}/resources/upload?path=${RemotePath}&overwrite=true" `
                    -Method GET `
                    -Headers $Headers

                # Upload file to the pre-signed URL
                Invoke-RestMethod -Uri $UploadLink.href `
                    -Method PUT `
                    -InFile $FileToUpload `
                    -ContentType "application/octet-stream" | Out-Null

                Write-Host "Successfully uploaded to Yandex.Disk: $RemotePath"
            }
        }
    } catch {
        Write-Host "Warning: Yandex.Disk upload failed: $_"
    }
}

# Clean up old local backups (cloud backups are never deleted)
if ($env:CLEANUP_OLD_BACKUPS -ne "false" -and $RetentionDays -gt 0) {
    Write-Host "Cleaning up old ${Mode} local backups (keeping last ${RetentionDays} days)..."
    @("backup-personal-${Mode}-*.sql.gz", "backup-personal-${Mode}-*.mongo.gz", "backup-personal-${Mode}-*.agmem.sqlite.gz") | ForEach-Object {
        Get-ChildItem -Path $BackupDir -Filter $_ |
            Where-Object { $_.LastWriteTime -lt (Get-Date).AddDays(-$RetentionDays) } |
            Remove-Item -Force
    }
}

Write-Host "Backup process completed."
