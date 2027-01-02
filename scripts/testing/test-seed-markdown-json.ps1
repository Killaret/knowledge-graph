# Regression guard for the markdown seed serialization trap: Windows PowerShell
# annotates Get-Content output with ETS file properties. Unless the value is
# explicitly cast to string, ConvertTo-Json emits content as an object and the
# backend correctly rejects it because createNoteRequest.content is a string.

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
$seedScript = Join-Path $repoRoot "scripts\testing\seed-test-data.ps1"
$markdownFile = Join-Path $repoRoot "scripts\testing\seed-markdown\plain-multiline.md"

if (-not (Test-Path $seedScript)) { throw "missing seed script: $seedScript" }
if (-not (Test-Path $markdownFile)) { throw "missing markdown fixture: $markdownFile" }

$source = Get-Content $seedScript -Raw
if ($source -notmatch '\[string\]\(Get-Content\s+-Path\s+\$path\s+-Raw\s+-Encoding\s+UTF8\)') {
    throw "seed-test-data.ps1 lost the explicit string cast for markdown content"
}

# Behavioural check of the exact serialization shape the API receives. This is
# red when the cast above is removed: ConvertFrom-Json then returns a PSCustomObject.
$content = [string](Get-Content -Path $markdownFile -Raw -Encoding UTF8)
$note = @{ title = "serialization probe"; content = $content; type = "star" }
$decoded = ($note | ConvertTo-Json) | ConvertFrom-Json
if ($decoded.content -isnot [string]) {
    throw "markdown note content serializes as $($decoded.content.GetType().FullName), not string"
}

Write-Host "PASS: markdown seed content serializes as a JSON string" -ForegroundColor Green
