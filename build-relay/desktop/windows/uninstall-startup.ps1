$ErrorActionPreference = 'Stop'
$task = Get-ScheduledTask -TaskName 'XTBuildRelay' -ErrorAction SilentlyContinue
if ($task) {
    Stop-ScheduledTask -TaskName 'XTBuildRelay' -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName 'XTBuildRelay' -Confirm:$false
}
Write-Host 'Startup task removed. Work files and private configuration were retained.'
