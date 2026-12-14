#Requires -RunAsAdministrator
$ErrorActionPreference = 'Stop'
$exe = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'XTMeshHelper.exe'))
$core = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'core\XTMeshCore.exe'))
$processes = @(Get-CimInstance Win32_Process -Filter "Name='XTMeshHelper.exe' OR Name='XTMeshCore.exe'")
foreach ($process in $processes) {
  if ($process.ExecutablePath -and (($process.ExecutablePath -eq $exe) -or ($process.ExecutablePath -eq $core))) {
    Stop-Process -Id $process.ProcessId -Force -ErrorAction Stop
  }
}
$clear = Start-Process -FilePath $exe -ArgumentList '--clear' -WorkingDirectory $PSScriptRoot -Wait -PassThru
if ($clear.ExitCode -ne 0) { throw '恢复失败，恢复记录已保留。请保留本目录，重新接入原网卡并检查 XTMeshHelper 的 watch.log 后重试。' }
Write-Host '已恢复由本候选管理的 DNS 和浏览器策略，并解除系统阻断。用户后来修改的值会保留。'
