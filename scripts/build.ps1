param(
    [string]$GoExe = 'go',
    [ValidatePattern('^[0-9a-zA-Z][0-9a-zA-Z._-]{0,63}$')][string]$Version,
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'
$ProjectRoot = Split-Path -Parent $PSScriptRoot

Push-Location $ProjectRoot
try {
    $Go = Get-Command $GoExe -CommandType Application -ErrorAction SilentlyContinue
    if (!$Go) { throw '需要 Go 1.26 或更新版本。请将 Go 加入 PATH，或通过 -GoExe 传入 go.exe 的完整路径。' }
    if (!$SkipInstall) {
        pnpm.cmd --dir web install --frozen-lockfile --ignore-scripts
        if ($LASTEXITCODE -ne 0) { throw '前端依赖安装失败。' }
    }
    pnpm.cmd --dir web run build
    if ($LASTEXITCODE -ne 0) { throw '前端构建失败。' }
    New-Item -Path bin -ItemType Directory -Force | Out-Null
    $arguments = @('build', '-trimpath', '-o', 'bin/talon.exe')
    if ($Version) { $arguments += @('-ldflags', "-X talon/internal/app.version=$Version") }
    & $Go.Source @arguments ./cmd/talon
    if ($LASTEXITCODE -ne 0) { throw 'Go 构建失败。' }
    Write-Output 'bin/talon.exe'
} finally {
    Pop-Location
}
