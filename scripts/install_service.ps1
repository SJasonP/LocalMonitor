param(
    [switch]$RebuildWeb
)

$ErrorActionPreference = "Stop"

$TaskName = "LocalMonitor"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$ProjectDir = Split-Path -Parent $ScriptDir
$BinDir = Join-Path $ProjectDir "bin"
$BinPath = Join-Path $BinDir "localmonitor.exe"
$WebDir = Join-Path $ProjectDir "web"
$DistDir = Join-Path $WebDir "dist"

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

if ($RebuildWeb -or -not (Test-Path $DistDir)) {
    Write-Host "正在构建前端 (pnpm)..."
    Push-Location $WebDir
    try {
        pnpm install --frozen-lockfile
        pnpm build
    } finally {
        Pop-Location
    }
}

Write-Host "正在编译 Windows 二进制 ($BinPath)..."
Push-Location $ProjectDir
try {
    go build -ldflags "-H=windowsgui" -o $BinPath ./cmd/localmonitor
} finally {
    Pop-Location
}

# Stop existing process if running
Get-Process -Name "localmonitor" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

$Action = New-ScheduledTaskAction -Execute $BinPath -Argument "-dir `"$ProjectDir`"" -WorkingDirectory $ProjectDir
$Trigger = New-ScheduledTaskTrigger -AtLogOn
$Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)

Register-ScheduledTask -TaskName $TaskName -Action $Action -Trigger $Trigger -Settings $Settings -Description "LocalMonitor local-only monitoring daemon" -Force | Out-Null
Start-ScheduledTask -TaskName $TaskName

Write-Host "已安装并启动 Windows 后台任务: $TaskName"
Write-Host "Binary: $BinPath"
Write-Host "Web UI: http://127.0.0.1:19097"
