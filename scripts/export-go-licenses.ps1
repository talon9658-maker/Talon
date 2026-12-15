param(
    [Parameter(Mandatory = $true)][string]$GoExe,
    [Parameter(Mandatory = $true)][string]$Binary,
    [Parameter(Mandatory = $true)][string]$Destination
)

$ErrorActionPreference = 'Stop'
$licensePattern = '^(LICEN[CS]E|COPYING|NOTICE|PATENTS|COPYRIGHT)(?:[._-]|$)'
function Copy-ModuleLicenses([string]$Source, [string]$Target) {
    $files = @(Get-ChildItem -LiteralPath $Source -File | Where-Object { $_.Name -match $licensePattern })
    if ($files.Count -eq 0) { throw "No license files found: $Source" }
    New-Item -ItemType Directory -Path $Target -Force | Out-Null
    foreach ($file in $files) { Copy-Item -LiteralPath $file.FullName -Destination $Target }
}

$buildInfo = & $GoExe version -m $Binary
if ($LASTEXITCODE -ne 0) { throw 'Cannot read binaries for the license inventory.' }
$buildInfo | Set-Content -LiteralPath (Join-Path $Destination 'go-build-info.txt') -Encoding utf8
$modulePaths = & $GoExe list -m -f '{{.Path}}@{{.Version}}|{{.Dir}}' all
if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve Go module directories.' }
$locations = @{}
foreach ($entry in $modulePaths) {
    $name, $directory = $entry -split '\|', 2
    $locations[$name] = $directory
}
$goRoot = & $GoExe env GOROOT
if ($LASTEXITCODE -ne 0 -or !$goRoot) { throw 'Cannot resolve Go runtime license.' }
Copy-ModuleLicenses $goRoot (Join-Path $Destination 'go/runtime')
foreach ($entry in $buildInfo) {
    if ($entry -match '^\s*dep\s+(?<module>\S+)\s+(?<version>\S+)') {
        $name = "$($Matches.module)@$($Matches.version)"
        if (!$locations[$name]) { throw "Cannot locate Go module: $name" }
        Copy-ModuleLicenses $locations[$name] (Join-Path $Destination ('go/' + $name.Replace('/', '__')))
    }
}
