param(
    [string]$Executable = (Join-Path (Split-Path -Parent $PSScriptRoot) 'bin/talon.exe'),
    [Parameter(Mandatory = $true)][string]$OutputDirectory,
    [ValidateRange(10, 604800)][int]$DurationSeconds = 259200,
    [ValidateRange(1, 3600)][int]$SampleSeconds = 60,
    [ValidateRange(1024, 65535)][int]$Port = 18763,
    [switch]$Offline
)

$ErrorActionPreference = 'Stop'
$Executable = (Resolve-Path -LiteralPath $Executable).Path
$OutputDirectory = [IO.Path]::GetFullPath($OutputDirectory)
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Use a new directory for each run.' }
New-Item -Path $OutputDirectory -ItemType Directory | Out-Null
$dataDirectory = Join-Path $OutputDirectory 'data'
$samplesFile = Join-Path $OutputDirectory 'samples.jsonl'
$baseUrl = "http://127.0.0.1:$Port"
$run = [ordered]@{
    executableSha256 = (Get-FileHash -LiteralPath $Executable).Hash
    startedAt = [DateTimeOffset]::UtcNow.ToString('o')
    requestedDurationSeconds = $DurationSeconds
    sampleSeconds = $SampleSeconds
    os = [System.Runtime.InteropServices.RuntimeInformation]::OSDescription
    logicalProcessors = [Environment]::ProcessorCount
    offline = [bool]$Offline
    port = $Port
    result = 'running'
}
$run | ConvertTo-Json | Set-Content -Encoding utf8 -LiteralPath (Join-Path $OutputDirectory 'run.json')

$info = [Diagnostics.ProcessStartInfo]::new($Executable)
$info.UseShellExecute = $false
$info.CreateNoWindow = $true
$info.RedirectStandardOutput = $true
$info.RedirectStandardError = $true
$info.ArgumentList.Add('-listen')
$info.ArgumentList.Add("127.0.0.1:$Port")
$info.ArgumentList.Add('-data-dir')
$info.ArgumentList.Add($dataDirectory)
if ($Offline) { $info.ArgumentList.Add('-offline') }
$info.Environment.Remove('TALON_FEISHU_WEBHOOK') | Out-Null
$info.Environment.Remove('TALON_ALERT_WEBHOOK') | Out-Null
$process = [Diagnostics.Process]::Start($info)
$outputLog = [IO.File]::Create((Join-Path $OutputDirectory 'stdout.log'))
$errorLog = [IO.File]::Create((Join-Path $OutputDirectory 'stderr.log'))
$outputCopy = $process.StandardOutput.BaseStream.CopyToAsync($outputLog)
$errorCopy = $process.StandardError.BaseStream.CopyToAsync($errorLog)
$duration = [Diagnostics.Stopwatch]::StartNew()
$samples = 0
$requestFailures = 0
$marketReady = 0
$newsReady = 0
$previousCpu = 0.0
$previousSeconds = 0.0

try {
    $ready = $false
    while (!$ready -and $duration.Elapsed.TotalSeconds -lt 20) {
        if ($process.HasExited) { throw "TALON exited during startup ($($process.ExitCode))." }
        try { $ready = (Invoke-RestMethod -TimeoutSec 2 -Uri "$baseUrl/api/v1/health").ready -eq $true -and (Test-Path -LiteralPath (Join-Path $dataDirectory 'talon.db')) }
        catch { $ready = $false }
        if (!$ready) { Start-Sleep -Milliseconds 300 }
    }
    if (!$ready) { throw 'TALON did not become ready.' }
    $duration.Restart()
    while ($true) {
        if ($process.HasExited) { throw "TALON exited during sampling ($($process.ExitCode))." }
        $process.Refresh()
        $now = $duration.Elapsed.TotalSeconds
        $cpu = $process.TotalProcessorTime.TotalSeconds
        $sample = [ordered]@{
            at = [DateTimeOffset]::UtcNow.ToString('o')
            elapsedSeconds = [Math]::Round($now, 3)
            workingSetBytes = $process.WorkingSet64
            privateBytes = $process.PrivateMemorySize64
            handles = $process.HandleCount
            processCpuPercent = if ($samples -eq 0) { $null } else { [Math]::Round(100 * ($cpu - $previousCpu) / (($now - $previousSeconds) * [Environment]::ProcessorCount), 3) }
            httpError = $false
        }
        $previousCpu, $previousSeconds = $cpu, $now
        $request = [Diagnostics.Stopwatch]::StartNew()
        try {
            $health = Invoke-RestMethod -TimeoutSec 5 -Uri "$baseUrl/api/v1/health"
            $sample.healthMs = [Math]::Round($request.Elapsed.TotalMilliseconds, 3)
            $sample.market = $health.market
            $sample.sources = $health.sources
            $sample.resources = Invoke-RestMethod -TimeoutSec 5 -Uri "$baseUrl/api/v1/system"
            $sample.news = (Invoke-RestMethod -TimeoutSec 5 -Uri "$baseUrl/api/v1/news-sources").data
            if ($health.market -eq 'online') { $marketReady++ }
            if (@($sample.news | Where-Object status -eq 'ready').Count -gt 0) { $newsReady++ }
        } catch {
            $requestFailures++
            $sample.httpError = $true
            $sample.error = $_.Exception.Message
        }
        $sample | ConvertTo-Json -Depth 8 -Compress | Add-Content -LiteralPath $samplesFile -Encoding utf8
        $samples++
        if ($duration.Elapsed.TotalSeconds -ge $DurationSeconds) { break }
        $sleep = [Math]::Min($SampleSeconds, $DurationSeconds - $duration.Elapsed.TotalSeconds)
        if ($sleep -gt 0) { Start-Sleep -Milliseconds ([int]($sleep * 1000)) }
    }
    $run.result = if ($requestFailures -eq 0) { 'completed' } else { 'completed_with_http_failures' }
} catch {
    $run.result = 'failed'
    $run.error = $_.Exception.Message
    throw
} finally {
    if (!$process.HasExited) { $process.Kill(); $process.WaitForExit() }
    $outputCopy.GetAwaiter().GetResult() | Out-Null
    $errorCopy.GetAwaiter().GetResult() | Out-Null
    $outputLog.Dispose()
    $errorLog.Dispose()
    $process.Dispose()
    $run.finishedAt = [DateTimeOffset]::UtcNow.ToString('o')
    $run.samples = $samples
    $run.httpFailures = $requestFailures
    $run.dualMarketOnlineSamples = $marketReady
    $run.samplesWithReadyNews = $newsReady
    $run.dualMarketCoverageComplete = $marketReady -eq $samples -and $samples -gt 0
    $run | ConvertTo-Json | Set-Content -Encoding utf8 -LiteralPath (Join-Path $OutputDirectory 'run.json')
}
