#requires -Version 7.0
[CmdletBinding()]
param(
    [ValidateSet('Auto','Docker','Local')][string]$Build = 'Auto',
    [ValidatePattern('^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$')][string]$Version,
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path -Parent $PSScriptRoot
$envPath = Join-Path $root '.env'
$previousVersion = $env:TALON_VERSION
$previousDirectory = $env:TALON_DATA_DIR_NAME

function Invoke-Compose {
    docker compose @args
    if ($LASTEXITCODE -ne 0) { throw "docker compose $($args[0]) failed ($LASTEXITCODE)" }
}

function Build-TalonImage {
    # The Docker context's built-in builder shares the image store with docker image inspect.
    $builder = docker context show
    if ($LASTEXITCODE -ne 0 -or !$builder) {
        Write-Warning 'Unable to determine the Docker context.'
        return $false
    }
    $images = Select-String -LiteralPath 'Dockerfile' -Pattern '^ARG (?:GO_IMAGE|NODE_IMAGE)=(\S+)'
    foreach ($entry in $images) {
        $image = $entry.Matches[0].Groups[1].Value
        docker image inspect $image --format '{{.Id}}' 2>$null | Out-Null
        if ($LASTEXITCODE -eq 0) {
            Write-Host "Using local build image $image"
            continue
        }
        Write-Host "Build image $image missing locally. Pulling from registry."
        docker pull $image | Out-Host
        if ($LASTEXITCODE -ne 0) {
            Write-Warning "Unable to pull build image $image."
            return $false
        }
    }
    docker compose build --builder $builder --pull=false talon | Out-Host
    return $LASTEXITCODE -eq 0
}

function Set-Setting([string]$Text, [string]$Key, [string]$Value) {
    $pattern = [regex]::new("(?m)^[ \t]*(?:export[ \t]+)?$Key[ \t]*=[^\r\n]*")
    if ($pattern.IsMatch($Text)) { return $pattern.Replace($Text, "$Key=$Value") }
    $newline = if ($Text.Contains("`r`n")) { "`r`n" } else { "`n" }
    if ($Text -and !$Text.EndsWith("`n")) { $Text += $newline }
    return $Text + "$Key=$Value" + $newline
}

function Start-Talon {
    Invoke-Compose up -d --no-build --wait --wait-timeout 90 talon
    $health = Invoke-RestMethod -Uri "$url/api/v1/health" -TimeoutSec 10 -NoProxy
    if (!$health.ready -or !$health.live -or $health.version -cne $env:TALON_VERSION) {
        throw "Unexpected health response from $url"
    }
    Write-Host "TALON $($health.version) ready at $url (market: $($health.market))"
}

Push-Location $root
$lock = $null
try {
    $config = Invoke-Compose config --format json | ConvertFrom-Json
    $service = $config.services.talon
    $url = 'http://127.0.0.1:' + $service.ports[0].published
    $directoryArg = $service.command | Where-Object { $_ -like '-data-dir=*' }
    if ($directoryArg -notmatch '^-data-dir=/data/([a-zA-Z0-9][a-zA-Z0-9._-]*)$') { throw 'Invalid TALON data directory' }
    $directory = $Matches[1]
    $oldTag = $service.image -replace '^talon-local:', ''
    $lock = [Threading.Mutex]::new($false, "talon-deploy-$($config.name)")
    try { $locked = $lock.WaitOne(0) } catch [Threading.AbandonedMutexException] { $locked = $true }
    if (!$locked) { throw 'A deployment is already in progress.' }
    $original = if (Test-Path -LiteralPath $envPath) { [IO.File]::ReadAllText($envPath) } else { '' }
    $container = Invoke-Compose ps -a -q talon
    $running = $false
    if ($container) {
        $state = docker inspect --format '{{.State.Running}} {{.Config.Image}} {{json .Config.Cmd}}' $container
        if ($LASTEXITCODE -ne 0) { throw 'Unable to inspect the current container.' }
        $running = $state.StartsWith('true ')
        if (!$state.Contains(" $($service.image) ") -or !$state.Contains('"' + $directoryArg + '"')) {
            throw 'Compose image or data directory differs from the existing container. Check .env before deploying.'
        }
    }
    if (!$Version) {
        $revision = git rev-parse --short HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Provide -Version when deploying outside Git.' }
        $Version = "git-$revision"
        if ($Version -ceq $oldTag) { $Version += '-rebuild' }
    }
    if ($container -and $Version -ceq $oldTag) { throw 'Choose a version distinct from the running image.' }
    $env:TALON_VERSION = $Version
    $env:TALON_DATA_DIR_NAME = $directory
    Write-Host "Building talon-local:$Version for $($config.name)"
    if ($Build -ne 'Local' -and !(Build-TalonImage)) {
        if ($Build -eq 'Docker') { throw 'Docker build failed.' }
        Write-Warning 'Docker build failed. Trying the local Linux cross-build.'
        $Build = 'Local'
    }
    if ($Build -eq 'Local') {
        & (Join-Path $PSScriptRoot 'build-docker-local.ps1') -Version $Version -SkipInstall:$SkipInstall
    }
    $status = Invoke-Compose run --rm --no-deps -T talon -check-upgrade $directoryArg
    if ($status -notin 'current','new','upgrade' -or ($container -and $status -eq 'new')) {
        throw "Unexpected database status for $directory ($status)"
    }
    Write-Host "Database $directory ($status)"
    $stopped = $false
    $switching = $false
    try {
        if ($status -eq 'upgrade') {
            $next = 'workspace-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff')
            if ($running) {
                $stopped = $true
                Invoke-Compose stop talon
            }
            Invoke-Compose run --rm --no-deps -T talon "-upgrade-from=/data/$directory" "-data-dir=/data/$next"
            $env:TALON_DATA_DIR_NAME = $next
        }
        $updated = Set-Setting $original 'TALON_VERSION' $Version
        if ($status -eq 'upgrade') { $updated = Set-Setting $updated 'TALON_DATA_DIR_NAME' $next }
        $switching = $true
        Start-Talon
        # Commit the settings only after both Docker and the published HTTP endpoint are ready.
        $latest = if (Test-Path -LiteralPath $envPath) { [IO.File]::ReadAllText($envPath) } else { '' }
        if ($latest -cne $original) { throw '.env changed during deployment.' }
        $temp = "$envPath.$PID.tmp"
        try {
            [IO.File]::WriteAllText($temp, $updated)
            [IO.File]::Move($temp, $envPath, $true)
        } finally {
            if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
        }
    } catch {
        $failure = $_
        if ($switching -and !$running) {
            Invoke-Compose rm --stop --force talon
        } elseif ($running -and ($stopped -or $switching)) {
            Write-Warning "Restoring talon-local:$oldTag with $directory"
            $env:TALON_VERSION = $oldTag
            $env:TALON_DATA_DIR_NAME = $directory
            Start-Talon
        }
        throw $failure
    }
} finally {
    $env:TALON_VERSION = $previousVersion
    $env:TALON_DATA_DIR_NAME = $previousDirectory
    if ($lock) {
        if ($locked) { $lock.ReleaseMutex() }
        $lock.Dispose()
    }
    Pop-Location
}
