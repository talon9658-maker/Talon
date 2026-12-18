param(
    [ValidatePattern('^[0-9a-zA-Z][0-9a-zA-Z._-]{0,63}$')][string]$Version = 'dev',
    [string]$GoExe = 'go',
    [string]$CABundle,
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'
$ProjectRoot = Split-Path -Parent $PSScriptRoot
$tempRoot = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path
$stageName = 'talon-docker-build-' + [guid]::NewGuid().ToString('N')
$stage = Join-Path $tempRoot $stageName
$originalGoOS, $originalGoArch, $originalCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED

if (!$CABundle) {
    $git = Get-Command git -CommandType Application -ErrorAction SilentlyContinue
    if ($git) { $CABundle = Join-Path (Split-Path -Parent (Split-Path -Parent $git.Source)) 'mingw64/etc/ssl/certs/ca-bundle.crt' }
}
if (!$CABundle -or !(Test-Path -LiteralPath $CABundle -PathType Leaf)) { throw 'Pass -CABundle with a trusted public CA PEM bundle, such as the one shipped with Git for Windows.' }
$CABundle = (Resolve-Path -LiteralPath $CABundle).Path
if (!(Select-String -LiteralPath $CABundle -Pattern '^-----BEGIN CERTIFICATE-----$' -Quiet) -or (Select-String -LiteralPath $CABundle -Pattern 'PRIVATE KEY-----' -Quiet)) {
    throw 'CA bundle must contain public PEM certificates without private keys.'
}

Push-Location $ProjectRoot
try {
    $go = (Get-Command $GoExe -CommandType Application).Source
    $engine = docker info --format '{{.OSType}}/{{.Architecture}}'
    if ($LASTEXITCODE -ne 0) { throw 'Start Docker Desktop in Linux containers mode.' }
    $env:GOARCH = switch ($engine) {
        'linux/x86_64' { 'amd64' }
        'linux/aarch64' { 'arm64' }
        default { throw "Unsupported Docker engine: $engine" }
    }
    $env:GOOS = 'linux'
    $env:CGO_ENABLED = '0'
    if (!$SkipInstall) {
        pnpm.cmd --dir web install --frozen-lockfile --ignore-scripts
        if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency install failed.' }
    }
    pnpm.cmd --dir web run build
    if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed.' }

    New-Item -ItemType Directory -Path $stage | Out-Null
    & $go build -trimpath -buildvcs=false -ldflags "-s -w -X talon/internal/app.version=$Version" -o (Join-Path $stage 'talon') ./cmd/talon
    if ($LASTEXITCODE -ne 0) { throw 'Linux Go cross-build failed.' }
    Copy-Item -LiteralPath $CABundle -Destination (Join-Path $stage 'ca-certificates.crt')
    Copy-Item -LiteralPath 'scripts/docker-prebuilt.Dockerfile' -Destination (Join-Path $stage 'Dockerfile')
    New-Item -ItemType Directory -Path (Join-Path $stage 'volume'), (Join-Path $stage 'licenses') | Out-Null
    New-Item -ItemType File -Path (Join-Path $stage 'volume/.talon-volume') | Out-Null
    Copy-Item -LiteralPath 'web/dist/third-party-web.md' -Destination (Join-Path $stage 'licenses')
    Copy-Item -LiteralPath 'docs/10_部署与运维/03_前端第三方补充许可.md' -Destination (Join-Path $stage 'licenses/third-party-web-addenda.md')
    & (Join-Path $PSScriptRoot 'export-go-licenses.ps1') -GoExe $go -Binary (Join-Path $stage 'talon') -Destination (Join-Path $stage 'licenses')
    docker build --pull=false --tag "talon-local:$Version" $stage
    if ($LASTEXITCODE -ne 0) { throw 'Local Docker image build failed.' }
    Write-Output "talon-local:$Version"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $originalGoOS, $originalGoArch, $originalCGO
    Pop-Location
    if (Test-Path -LiteralPath $stage) {
        $resolved = (Resolve-Path -LiteralPath $stage).Path
        if ((Split-Path -Parent $resolved) -eq $tempRoot -and (Split-Path -Leaf $resolved) -eq $stageName) {
            Remove-Item -LiteralPath $resolved -Recurse
        }
    }
}
