param([string]$OutputDirectory,[string]$Project)
$ErrorActionPreference='Stop'
$root=(Get-Item -LiteralPath $env:XT_BUILD_SOURCE).Parent.Parent.Parent.FullName
$jobDirectory=(Get-Item -LiteralPath $env:XT_BUILD_SOURCE).Parent.FullName
$metadata=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'upgrade.json') -Raw | ConvertFrom-Json
$binary=Join-Path $PSScriptRoot 'xt-build.exe'
if ((Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash.ToLowerInvariant() -ne $metadata.sha256) { throw 'Upgrade binary checksum mismatch' }
$version=(& $binary version | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $version -ne 'XT Build Relay 0.2.0 windows amd64') { throw 'Unexpected client version' }
$parseTokens=$null; $parseErrors=$null
$null=[Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'finish-upgrade.ps1'),[ref]$parseTokens,[ref]$parseErrors)
if ($parseErrors.Count -gt 0) { throw ('Upgrade helper parse error: '+$parseErrors[0].Message) }
$process=Get-CimInstance Win32_Process -Filter "ProcessId=$PID"
$parent=Get-CimInstance Win32_Process -Filter ('ProcessId='+$process.ParentProcessId)
if ($parent.Name -ine 'xt-build.exe' -or $parent.ExecutablePath -ine (Join-Path $root 'xt-build.exe')) { throw 'Refusing an unrecognized parent client' }
$config=Get-Content -LiteralPath (Join-Path $root 'agent.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$assignment=Get-Content -LiteralPath (Join-Path $jobDirectory 'assignment.json') -Raw -Encoding UTF8 | ConvertFrom-Json
Copy-Item -LiteralPath $binary -Destination (Join-Path $root 'xt-build.pending.exe') -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'finish-upgrade.ps1') -Destination (Join-Path $root 'finish-upgrade.ps1') -Force
# Existing worker and lease only. This prevents the old client taking another
# task during replacement; completion plus the new version resumes assignment.
$uri=([string]$config.server).TrimEnd('/')+'/v1/jobs/'+$env:XT_BUILD_JOB+'/handoff'
Invoke-WebRequest -Uri $uri -Method Post -Headers @{Authorization=('Bearer '+$config.token);'X-Lease'=$assignment.lease;'X-Agent-Version'='0.2.0'} -UseBasicParsing -TimeoutSec 20 | Out-Null
$upgradeArguments=@('-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',('"'+(Join-Path $root 'finish-upgrade.ps1')+'"'),'-ClientRoot',('"'+$root+'"'),'-JobDirectory',('"'+$jobDirectory+'"'),'-ParentId',[string]$parent.ProcessId,'-ExpectedSha256',[string]$metadata.sha256)
Start-Process -FilePath 'powershell.exe' -ArgumentList $upgradeArguments -WorkingDirectory $root | Out-Null
@{status='staged';version='0.2.0';existing_pairing_preserved=$true;restart_after_result_delivery=$true} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $OutputDirectory 'upgrade.json') -Encoding UTF8
Write-Host 'Client upgrade staged. The existing task result will be delivered before the client restarts.'
