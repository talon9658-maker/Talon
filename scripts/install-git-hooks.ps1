#requires -Version 7.0
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    git config core.hooksPath .githooks
    if ($LASTEXITCODE -ne 0) { throw 'Failed to configure core.hooksPath.' }
    Write-Host 'Git hooks installed (core.hooksPath=.githooks).'
} finally {
    Pop-Location
}
