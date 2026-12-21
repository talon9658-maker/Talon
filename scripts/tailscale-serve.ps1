#requires -Version 7.0
[CmdletBinding()]
param(
    [ValidateRange(1, 65535)][int]$ProxyPort = 18761,
    [switch]$SkipCompose
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path -Parent $PSScriptRoot

Push-Location $root
try {
    if (!$SkipCompose) {
        $env:TALON_TUNNEL_PORT = "$ProxyPort"
        docker compose -f compose.yaml -f compose.tailscale.yaml up -d --no-build --wait --wait-timeout 90
        if ($LASTEXITCODE -ne 0) { throw "docker compose up failed ($LASTEXITCODE). Run .\scripts\deploy.ps1 first." }
    }

    $status = tailscale status --json | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or !$status -or $status.BackendState -ne 'Running') {
        throw 'Tailscale is not connected. Sign in and bring the tailnet up first.'
    }

    tailscale serve --bg "http://127.0.0.1:$ProxyPort"
    if ($LASTEXITCODE -ne 0) { throw "tailscale serve failed ($LASTEXITCODE)" }

    $hostName = $status.Self.DNSName.TrimEnd('.')
    Write-Host "TALON is available on your tailnet at https://$hostName/ (tailnet only, not Funnel)."
    tailscale serve status
}
finally {
    Pop-Location
}
