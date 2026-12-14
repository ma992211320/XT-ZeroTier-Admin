param([string]$ClientRoot,[string]$JobDirectory,[int]$ParentId,[string]$ExpectedSha256)
$ErrorActionPreference='Stop'
$ProgressPreference='SilentlyContinue'
$log=Join-Path $ClientRoot 'client-upgrade.log'
try {
    $deadline=(Get-Date).AddMinutes(10)
    $done=Join-Path $JobDirectory 'done.json'
    while (-not (Test-Path -LiteralPath $done)) {
        if ((Get-Date) -gt $deadline) { throw 'Result delivery timeout; old client retained. Operator can resume assignments.' }
        Start-Sleep -Milliseconds 250
    }
    $delivery=Get-Content -LiteralPath $done -Raw -Encoding UTF8 | ConvertFrom-Json
    if (-not $delivery.success) { throw 'Upgrade task did not finish successfully; old client retained' }
    $pending=Join-Path $ClientRoot 'xt-build.pending.exe'
    if ((Get-FileHash -LiteralPath $pending -Algorithm SHA256).Hash.ToLowerInvariant() -ne $ExpectedSha256) { throw 'Pending binary changed; old client retained' }
    $configFile=Join-Path $ClientRoot 'agent.json'
    Copy-Item -LiteralPath $configFile -Destination (Join-Path $ClientRoot 'agent.before-0.2.0.json') -Force
    $config=Get-Content -LiteralPath $configFile -Raw -Encoding UTF8 | ConvertFrom-Json
    if (-not ($config.PSObject.Properties.Name -contains 'environments')) { $config | Add-Member NoteProperty environments ([pscustomobject]@{}) }
    $config.environments | Add-Member NoteProperty 'xtbox-native-2.1' 'C:\XTBuild\relay\xtbox-2.1.0-environment.json' -Force
    if (-not ($config.PSObject.Properties.Name -contains 'project_outputs')) { $config | Add-Member NoteProperty project_outputs ([pscustomobject]@{}) }
    $config.project_outputs | Add-Member NoteProperty 'xtbox-native' @('C:\XTBuild\relay\candidates\XTBox-{version}-{job}') -Force
    $next=Join-Path $ClientRoot 'agent.next.json'
    [IO.File]::WriteAllText($next,($config | ConvertTo-Json -Depth 20),(New-Object Text.UTF8Encoding $false))
    $old=Get-CimInstance Win32_Process -Filter ('ProcessId='+$ParentId)
    if (-not $old -or $old.Name -ine 'xt-build.exe' -or $old.ExecutablePath -ine (Join-Path $ClientRoot 'xt-build.exe')) { throw 'Client parent changed; replacement stopped' }
    Stop-Process -Id $ParentId -Force
    Wait-Process -Id $ParentId -Timeout 10 -ErrorAction SilentlyContinue
    $exe=Join-Path $ClientRoot 'xt-build.exe'
    $backup=Join-Path $ClientRoot 'xt-build.previous.exe'
    Move-Item -LiteralPath $exe -Destination $backup -Force
    try {
        Move-Item -LiteralPath $pending -Destination $exe
        Move-Item -LiteralPath $next -Destination $configFile -Force
        Start-Process -FilePath $exe -ArgumentList @('agent','--config',('"'+$configFile+'"')) -WorkingDirectory $ClientRoot | Out-Null
        'Client 0.2.0 started with the original worker identity and caches.' | Add-Content -LiteralPath $log
    } catch {
        Copy-Item -LiteralPath $backup -Destination $exe -Force
        Copy-Item -LiteralPath (Join-Path $ClientRoot 'agent.before-0.2.0.json') -Destination $configFile -Force
        Start-Process -FilePath $exe -ArgumentList @('agent','--config',('"'+$configFile+'"')) -WorkingDirectory $ClientRoot | Out-Null
        throw
    }
} catch {
    ('Upgrade error: '+$_.Exception.Message) | Add-Content -LiteralPath $log
    throw
}
