param(
    [Parameter(Mandatory = $true)][ValidatePattern('^[0-9a-zA-Z][0-9a-zA-Z._-]{0,63}$')][string]$Version,
    [string]$OutputDirectory = 'bin/release'
)

$ErrorActionPreference = 'Stop'
$ProjectRoot = Split-Path -Parent $PSScriptRoot
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$image = "talon-local:$Version"
if ($Version -eq 'dev') { throw 'Choose an explicit release version; the dev image is not a release candidate.' }

Push-Location $ProjectRoot
try {
    $metadata = docker image inspect $image --format '{{json .}}' | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $metadata.Os -ne 'linux' -or $metadata.Config.User -ne '10001:10001') { throw "Build the TALON Linux image before packaging: $image" }
    $name = "TALON-$Version-linux-$($metadata.Architecture)-compose"
    $stage = Join-Path $destination $name
    $archive = "$stage.zip"
    if ((Test-Path -LiteralPath $stage) -or (Test-Path -LiteralPath $archive) -or (Test-Path -LiteralPath "$archive.sha256")) {
        throw "Package destination already exists: $stage"
    }
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    Copy-Item -LiteralPath 'compose.yaml' -Destination $stage
    (Get-Content -Raw -LiteralPath '.env.example') -replace '(?m)^TALON_VERSION=.*$', "TALON_VERSION=$Version" |
        Set-Content -LiteralPath (Join-Path $stage '.env.example') -Encoding utf8
    Copy-Item -LiteralPath 'deploy' -Destination $stage -Recurse
    $storagePath = Join-Path $stage 'internal/storage'
    New-Item -ItemType Directory -Path $storagePath -Force | Out-Null
    Copy-Item -LiteralPath 'internal/storage/postgres_migrations' -Destination $storagePath -Recurse
    Copy-Item -LiteralPath 'docs/10_部署与运维/04_Windows_Docker_Compose部署.md' -Destination (Join-Path $stage 'DOCKER.md')
    Copy-Item -LiteralPath 'docs/09_测试与验收/03_Compose候选现场验收.md' -Destination (Join-Path $stage 'ACCEPTANCE.md')
    $packageScripts = Join-Path $stage 'scripts'
    New-Item -ItemType Directory -Path $packageScripts | Out-Null
    Copy-Item -LiteralPath 'scripts/soak-compose.ps1' -Destination $packageScripts
    docker image save --output (Join-Path $stage 'talon-image.tar') $image 'postgres:17-alpine'
    if ($LASTEXITCODE -ne 0) { throw 'Docker image export failed.' }
    [ordered]@{ image = $image; imageId = $metadata.Id; architecture = $metadata.Architecture } | ConvertTo-Json |
        Set-Content -LiteralPath (Join-Path $stage 'image.json') -Encoding ascii
    Compress-Archive -LiteralPath $stage -DestinationPath $archive -CompressionLevel Optimal
    $digest = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    "$digest  $name.zip" | Set-Content -LiteralPath "$archive.sha256" -Encoding ascii
    Write-Output $archive
} finally {
    Pop-Location
}
