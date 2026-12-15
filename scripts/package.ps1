param(
    [Parameter(Mandatory = $true)][ValidatePattern('^[0-9a-zA-Z][0-9a-zA-Z._-]{0,63}$')][string]$Version,
    [string]$GoExe = 'go',
    [string]$OutputDirectory = 'bin/release',
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'
$ProjectRoot = Split-Path -Parent $PSScriptRoot
$Destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$LicensePattern = '^(LICEN[CS]E|COPYING|NOTICE|PATENTS|COPYRIGHT)(?:[._-]|$)'

function Copy-LicenseFiles($Source, $Destination, $Component) {
    $files = @(Get-ChildItem -LiteralPath $Source -File | Where-Object { $_.Name -match $LicensePattern })
    if ($files.Count -eq 0) { throw "No license text found for $Component" }
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null
    foreach ($file in $files) { Copy-Item -LiteralPath $file.FullName -Destination $Destination }
}

Push-Location $ProjectRoot
$previousCgo = $env:CGO_ENABLED
try {
    $Go = (Get-Command $GoExe -CommandType Application).Source
    $env:CGO_ENABLED = '0'
    & (Join-Path $PSScriptRoot 'build.ps1') -GoExe $Go -Version $Version -SkipInstall:$SkipInstall
    $binary = Resolve-Path -LiteralPath 'bin/talon.exe'
    $buildInfo = & $Go version -m $binary
    if ($LASTEXITCODE -ne 0 -or -not ($buildInfo -match 'build\s+GOOS=windows\s*$') -or -not ($buildInfo -match 'build\s+CGO_ENABLED=0\s*$')) {
        throw 'Expected a standalone Windows binary built with CGO_ENABLED=0.'
    }
    $architecture = [regex]::Match(($buildInfo -join "`n"), '(?m)build\s+GOARCH=(?<arch>\w+)').Groups['arch'].Value
    if (-not $architecture) { throw 'Cannot identify package architecture.' }
    $packageName = "TALON-$Version-windows-$architecture"
    $stage = Join-Path $Destination $packageName
    $archive = "$stage.zip"
    if ((Test-Path -LiteralPath $stage) -or (Test-Path -LiteralPath $archive) -or (Test-Path -LiteralPath "$archive.sha256")) {
        throw "Package destination already exists: $stage"
    }
    $modules = foreach ($entry in $buildInfo) {
        if ($entry -match '^\s*dep\s+(?<module>\S+)\s+(?<version>\S+)') { "$($Matches.module)@$($Matches.version)" }
    }
    $paths = & $Go list -m -f '{{.Path}}@{{.Version}}|{{.Dir}}' all
    if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve Go module license locations.' }
    $location = @{}
    foreach ($entry in $paths) {
        $module, $directory = $entry -split '\|', 2
        $location[$module] = $directory
    }
    $goroot = & $Go env GOROOT
    if ($LASTEXITCODE -ne 0 -or -not $goroot) { throw 'Cannot resolve Go runtime license.' }

    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    Copy-Item -LiteralPath $binary -Destination $stage
    Copy-Item -LiteralPath 'scripts/start-talon.cmd' -Destination $stage
    Copy-Item -LiteralPath 'docs/10_部署与运维/01_Windows部署配置与使用.md' -Destination (Join-Path $stage 'WINDOWS.md')
    Copy-Item -LiteralPath 'web/dist/third-party-web.md' -Destination $stage
    Copy-Item -LiteralPath 'docs/10_部署与运维/03_前端第三方补充许可.md' -Destination (Join-Path $stage 'third-party-web-addenda.md')
    $buildInfo | Set-Content -LiteralPath (Join-Path $stage 'build-info.txt') -Encoding utf8
    Copy-LicenseFiles $goroot (Join-Path $stage 'licenses/go/runtime') 'Go runtime'
    foreach ($module in $modules) {
        if (-not $location[$module]) { throw "Cannot locate module $module" }
        Copy-LicenseFiles $location[$module] (Join-Path $stage ('licenses/go/' + $module.Replace('/', '__'))) $module
    }
    Compress-Archive -LiteralPath $stage -DestinationPath $archive -CompressionLevel Optimal
    $digest = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    "$digest  $packageName.zip" | Set-Content -LiteralPath "$archive.sha256" -Encoding ascii
    Write-Output $archive
} finally {
    $env:CGO_ENABLED = $previousCgo
    Pop-Location
}
