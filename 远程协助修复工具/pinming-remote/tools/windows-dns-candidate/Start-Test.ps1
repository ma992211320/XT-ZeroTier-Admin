#Requires -RunAsAdministrator
$ErrorActionPreference = 'Stop'
$exe = Join-Path $PSScriptRoot 'XTMeshHelper.exe'
$existing = @(Get-CimInstance Win32_Process -Filter "Name='XTMeshHelper.exe'")
if ($existing.Count -gt 0) { throw '已有 XT 助手进程。请先关闭界面并停止旧后台；本包不会自动结束其他版本。' }
$oldReadTest = $env:XT_DNS_NATIVE_READ_TEST
try {
  $env:XT_DNS_NATIVE_READ_TEST = '1'
  $testArguments = @('-test.run=TestWindowsAdapterDiscovery', '-test.v=true')
  & (Join-Path $PSScriptRoot 'XTMeshDNS-Windows-tests.exe') @testArguments
  if ($LASTEXITCODE -ne 0) { throw 'Windows DNS 配置读取测试失败，未启动候选后台。' }
} finally { $env:XT_DNS_NATIVE_READ_TEST = $oldReadTest }
$watch = Start-Process -FilePath $exe -ArgumentList '--watch' -WorkingDirectory $PSScriptRoot -PassThru
Start-Sleep -Seconds 2
if ($watch.HasExited) { throw '候选后台未能启动，请检查权限或已有后台。' }
Start-Process -FilePath $exe -WorkingDirectory $PSScriptRoot
Write-Host '候选后台已启动。请登录、选择出口并启用应用保护。测试后运行 Stop-Recover.cmd 恢复设置。'
