#requires -Version 7.0
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path -Parent $PSScriptRoot
$exportDirectory = Join-Path $root 'data/navicat'
$destination = Join-Path $exportDirectory 'talon.db'
$temporaryName = 'talon-' + [guid]::NewGuid().ToString('N') + '.pending.db'
$temporary = Join-Path $exportDirectory $temporaryName
$helper = $null

$snapshot = @'
import { DatabaseSync } from 'node:sqlite';

const [source, destination] = process.argv.slice(2);
const live = new DatabaseSync(source, { readOnly: true, timeout: 5000 });
try {
    live.prepare('VACUUM INTO ?').run(destination);
} finally {
    live.close();
}

const copy = new DatabaseSync(destination);
try {
    if (copy.prepare('PRAGMA journal_mode=DELETE').get().journal_mode !== 'delete') {
        throw new Error('The exported database is not a standalone SQLite file.');
    }
    const check = copy.prepare('PRAGMA quick_check').all();
    if (check.length !== 1 || check[0].quick_check !== 'ok') {
        throw new Error('The exported database failed SQLite quick_check.');
    }
} finally {
    copy.close();
}
'@

Push-Location $root
try {
    $container = docker compose ps --status running -q talon
    if ($LASTEXITCODE -ne 0 -or !$container) { throw 'Start the TALON Compose service before exporting its SQLite data.' }

    $details = docker inspect --format '{{json .Config.Cmd}}{{println}}{{.Config.User}}' $container
    if ($LASTEXITCODE -ne 0) { throw 'Unable to inspect the running TALON service.' }
    $dataArgument = @($details[0] | ConvertFrom-Json | Where-Object { $_ -like '-data-dir=*' })
    if ($dataArgument.Count -ne 1 -or $dataArgument[0] -notmatch '^-data-dir=(/data/[a-zA-Z0-9][a-zA-Z0-9._-]*)$') {
        throw 'The running TALON service does not have a recognized data directory.'
    }
    $source = $Matches[1] + '/talon.db'
    $mounts = docker inspect --format '{{json .Mounts}}' $container | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Unable to inspect the TALON data volume.' }
    $volumes = @($mounts | Where-Object { $_.Type -eq 'volume' -and $_.Destination -eq '/data' })
    if ($volumes.Count -ne 1) { throw 'The running TALON service must have a named volume mounted at /data.' }

    $imageSetting = Select-String -LiteralPath 'Dockerfile' -Pattern '^ARG NODE_IMAGE=(\S+)$' | Select-Object -First 1
    if (!$imageSetting) { throw 'The SQLite export needs the Node build image declared in Dockerfile.' }
    $image = $imageSetting.Matches[0].Groups[1].Value
    New-Item -ItemType Directory -Path $exportDirectory -Force | Out-Null

    $arguments = @('create', '-i', '--network', 'none', '--volume', ($volumes[0].Name + ':/data:ro'))
    if ($details[1]) { $arguments += @('--user', $details[1]) }
    $arguments += @($image, 'node', '--disable-warning=ExperimentalWarning', '--input-type=module', '-', $source, '/tmp/talon.db')
    $created = docker @arguments
    if ($LASTEXITCODE -ne 0 -or $created -notmatch '^[a-f0-9]{64}$') { throw 'Unable to create the SQLite export container.' }
    $helper = $created
    $snapshot | docker start -a -i $helper | Out-Host
    if ($LASTEXITCODE -ne 0) { throw 'SQLite snapshot export failed.' }
    $exitCode = docker inspect --format '{{.State.ExitCode}}' $helper
    if ($LASTEXITCODE -ne 0 -or $exitCode -ne '0') { throw 'SQLite snapshot validation failed.' }
    docker cp "${helper}:/tmp/talon.db" $temporary
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $temporary -PathType Leaf)) { throw 'Unable to copy the SQLite snapshot to Windows.' }

    foreach ($suffix in '-wal', '-shm', '-journal') {
        if (Test-Path -LiteralPath ($destination + $suffix)) { throw 'Close the Navicat connection before replacing its SQLite snapshot.' }
    }
    try {
        [IO.File]::Move($temporary, $destination, $true)
    } catch [IO.IOException], [UnauthorizedAccessException] {
        throw "Unable to replace the SQLite snapshot. Close it in Navicat and rerun the export. $($_.Exception.GetBaseException().Message)"
    }
    Write-Output $destination
} finally {
    if ($helper) { docker rm -f $helper | Out-Null }
    if (Test-Path -LiteralPath $temporary -PathType Leaf) { Remove-Item -LiteralPath $temporary }
    Pop-Location
}
