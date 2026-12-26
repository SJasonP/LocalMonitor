$ErrorActionPreference = "Stop"

$TaskName = "LocalMonitor"

if (Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue) {
    Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
}

Get-Process -Name "localmonitor" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

Write-Host "已卸载 Windows 后台任务: $TaskName（data/ 历史数据已保留）"
