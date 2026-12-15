param(
    [Parameter(Mandatory = $true)][string]$OutputDirectory,
    [ValidateRange(10, 604800)][int]$DurationSeconds = 259200,
    [ValidateRange(1, 3600)][int]$SampleSeconds = 60,
    [ValidatePattern('^[a-z0-9][a-z0-9_-]*$')][string]$Project
)

$ErrorActionPreference = 'Stop'
$composeFile = Join-Path (Split-Path -Parent $PSScriptRoot) 'compose.yaml'
$composeArgs = @('compose', '-f', $composeFile)
if ($Project) { $composeArgs += @('-p', $Project) }

function Get-ContainerState([string]$Id) {
    $line = docker inspect --format '{{.Id}}|{{.Image}}|{{.RestartCount}}|{{.State.StartedAt}}|{{.State.Running}}' $Id
    if ($LASTEXITCODE -ne 0 -or !$line) { throw 'The original Compose container is no longer inspectable.' }
    $fields = $line -split '\|'
    if ($fields.Count -ne 5) { throw 'Invalid container state output.' }
    return [ordered]@{ id=$fields[0]; imageId=$fields[1]; restartCount=[int]$fields[2]; startedAt=$fields[3]; running=$fields[4] -eq 'true' }
}

$ids = @(docker @composeArgs ps -q talon)
if ($LASTEXITCODE -ne 0 -or $ids.Count -ne 1) { throw 'Start exactly one TALON Compose service before sampling.' }
$container = Get-ContainerState $ids[0]
if (!$container.running) { throw 'TALON container is not running.' }
$ports = @(docker port $container.id '18760/tcp')
if ($LASTEXITCODE -ne 0 -or $ports.Count -ne 1 -or $ports[0] -notmatch '^127\.0\.0\.1:[1-9][0-9]{0,4}$') {
    throw 'Sampling requires exactly one IPv4 loopback publishing rule.'
}
$base = "http://$($ports[0])"
$OutputDirectory = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Use a new evidence directory.' }
New-Item -Path $OutputDirectory -ItemType Directory | Out-Null
$runPath = Join-Path $OutputDirectory 'run.json'
$samplesPath = Join-Path $OutputDirectory 'samples.jsonl'
$record = [ordered]@{
    startedAt = [DateTimeOffset]::UtcNow.ToString('o')
    output = $OutputDirectory
    container = $container
    composeSha256 = (Get-FileHash -LiteralPath $composeFile).Hash
    loopback = $ports[0]
    durationRequestedSeconds = $DurationSeconds
    sampleIntervalSeconds = $SampleSeconds
    result = 'running'
}
$record | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $runPath -Encoding utf8
$clock = [Diagnostics.Stopwatch]::StartNew()
$observed, $failures, $marketReady, $newsReady, $gaps = 0, 0, 0, 0, 0
$previous = $null
$identityStable = $true
$appVersion = $null

try {
    while ($true) {
        $elapsed = $clock.Elapsed.TotalSeconds
        $sample = [ordered]@{ at=[DateTimeOffset]::UtcNow.ToString('o'); elapsedSeconds=[Math]::Round($elapsed, 3); httpError=$false }
        if ($null -ne $previous -and $elapsed - $previous -gt $SampleSeconds + 16) { $gaps++ }
        $previous = $elapsed
        try { $active = Get-ContainerState $container.id }
        catch { $identityStable = $false; throw }
        if (!$active.running -or $active.imageId -ne $container.imageId -or $active.restartCount -ne $container.restartCount -or $active.startedAt -ne $container.startedAt) {
            $identityStable = $false
            throw 'Original container stopped, changed, or restarted; this observation is not continuous.'
        }
        try {
            $latency = [Diagnostics.Stopwatch]::StartNew()
            $health = Invoke-RestMethod -TimeoutSec 5 -Uri "$base/api/v1/health"
            $sample.healthMs = [Math]::Round($latency.Elapsed.TotalMilliseconds, 3)
            if ($health.ready -ne $true -or !$health.version) { throw 'Health endpoint did not report ready and version.' }
            if ($appVersion -and $appVersion -ne $health.version) { throw 'TALON version changed during observation.' }
            $appVersion = $health.version
            $resources = Invoke-RestMethod -TimeoutSec 5 -Uri "$base/api/v1/system"
            $news = (Invoke-RestMethod -TimeoutSec 5 -Uri "$base/api/v1/news-sources").data
            $sample.sources = $health.sources
            $sample.process = $resources.process
            $sample.goMemoryBytes = $resources.go_memory_bytes
            $sample.gcCount = $resources.gc_count
            $sample.disk = $resources.disk
            $sample.queues = $resources.queues
            $sample.webSocket = $resources.websocket
            $sample.quotePipeline = $resources.quote_pipeline
            $sample.archiveCompaction = $resources.archive_compaction
            $sample.news = @($news | Select-Object key,status,success_at)
            $required = @($health.sources.SPOT, $health.sources.USDT_PERP)
            if ($health.market -eq 'online' -and @($required | Where-Object { $_.events -gt 0 -and $_.quote_at -gt 0 -and $_.quote_at -le $health.as_of -and $_.quote_at -ge $health.as_of - 30000 }).Count -eq 2) { $marketReady++ }
            if (@($news | Where-Object status -eq 'ready').Count -gt 0) { $newsReady++ }
        } catch {
            $failures++
            $sample.httpError = $true
            $sample.error = $_.Exception.Message
        }
        $sample | ConvertTo-Json -Compress -Depth 7 | Add-Content -LiteralPath $samplesPath -Encoding utf8
        $observed++
        $remaining = $DurationSeconds - $clock.Elapsed.TotalSeconds
        if ($remaining -le 0) { break }
        $sleep = [Math]::Max(0, [Math]::Min($remaining, $SampleSeconds - ($clock.Elapsed.TotalSeconds - $elapsed)))
        Start-Sleep -Milliseconds ([int]($sleep * 1000))
    }
    $record.result = if ($failures -or $gaps) { 'completed_with_gaps' } else { 'completed' }
} catch {
    $record.result = 'failed'
    $record.error = $_.Exception.Message
    throw
} finally {
    $record.finishedAt = [DateTimeOffset]::UtcNow.ToString('o')
    $record.durationObservedSeconds = [Math]::Round($clock.Elapsed.TotalSeconds, 3)
    $record.appVersion = $appVersion
    $record.samples = $observed
    $record.httpFailures = $failures
    $record.samplingGaps = $gaps
    $record.containerIdentityStable = $identityStable
    $record.dualMarketReadySamples = $marketReady
    $record.newsReadySamples = $newsReady
    $record.dualMarketCoverageComplete = $record.result -eq 'completed' -and $observed -gt 0 -and $marketReady -eq $observed
    $record | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $runPath -Encoding utf8
}

Write-Output $runPath
