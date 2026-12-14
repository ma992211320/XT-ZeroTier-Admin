# UTF-8 BOM is added when packaging for Windows PowerShell 5.1.
$ErrorActionPreference = 'Stop'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    $child = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -ArgumentList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $PSCommandPath + '"'))
    exit $child.ExitCode
}

$backup = $null
$target = $null
try {
    $payload = Join-Path $PSScriptRoot 'XTMeshHelper.exe'
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $payload).Hash -ne '__PAYLOAD_SHA256__') {
        throw '更新文件校验失败，请重新下载并完整解压更新包。'
    }
    $install = $null
    foreach ($key in @(
        'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{9B3D7E52-4C18-4F6A-8D2E-61A7C0F59E34}_is1',
        'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\{9B3D7E52-4C18-4F6A-8D2E-61A7C0F59E34}_is1'
    )) {
        $entry = Get-ItemProperty -LiteralPath $key -ErrorAction SilentlyContinue
        if ($entry -and $entry.InstallLocation) { $install = $entry.InstallLocation; break }
    }
    if (-not $install) { $install = Join-Path $env:ProgramFiles 'XTMeshHelper' }
    $target = Join-Path $install 'XTMeshHelper.exe'
    if (-not (Test-Path -LiteralPath $target)) { throw '未找到已安装的 XT组网助手，请先安装正式版。' }
    $task = Get-ScheduledTask -TaskName 'XTMeshHelperWatch' -ErrorAction SilentlyContinue
    if (-not $task) { throw '未找到组网助手后台任务，请先重新安装正式版，再运行本更新包。' }
    if ([IO.Path]::GetFullPath($target) -eq [IO.Path]::GetFullPath($payload)) { throw '请将更新包解压到单独文件夹后再运行。' }
    $backup = $target + '.before-latency-' + (Get-Date -Format 'yyyyMMddHHmmss') + '.bak'
    Copy-Item -LiteralPath $target -Destination $backup
    Stop-ScheduledTask -TaskName 'XTMeshHelperWatch' -ErrorAction SilentlyContinue
    Get-Process -Name 'XTMeshHelper' -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $target } | Stop-Process -Force
    Start-Sleep -Seconds 2
    Copy-Item -LiteralPath $payload -Destination $target -Force
    Start-ScheduledTask -TaskName 'XTMeshHelperWatch'
    Write-Host '已更新到 __VERSION__，后台已重新启动。账号和出口设置已保留。' -ForegroundColor Green
    Write-Host '打开网站「组网助手」，约 30 秒后显示本设备到首尔及其他出口的实测延迟。'
} catch {
    if ($backup -and $target -and (Test-Path -LiteralPath $backup)) {
        try {
            Copy-Item -LiteralPath $backup -Destination $target -Force
            Start-ScheduledTask -TaskName 'XTMeshHelperWatch'
            Write-Host '已恢复原程序。'
        } catch { Write-Host ('恢复失败，原程序备份位于：' + $backup) }
    }
    Write-Host ('更新失败：' + $_.Exception.Message) -ForegroundColor Red
    Read-Host '按回车退出'
    exit 1
}
Read-Host '按回车退出'
