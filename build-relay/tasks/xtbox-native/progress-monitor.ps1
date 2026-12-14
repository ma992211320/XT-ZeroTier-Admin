function Start-XTNativeProgressMonitor {
    param([string]$OutputDirectory)
    $work=(Get-Item -LiteralPath $env:XT_BUILD_SOURCE).Parent.Parent.FullName
    $client=(Get-Item -LiteralPath $work).Parent.FullName
    $request=Join-Path $OutputDirectory 'live-build-request.json'
    @{job=$env:XT_BUILD_JOB} | ConvertTo-Json | Set-Content -LiteralPath $request -Encoding UTF8
    $reader=Join-Path $PSScriptRoot 'read-build.ps1'
    $config=Join-Path $client 'agent.json'
    return Start-Job -ArgumentList @($reader,$work,$request,$OutputDirectory,$config) -ScriptBlock {
        param($Reader,$Work,$Request,$Output,$ConfigPath)
        Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force
        $ProgressPreference='SilentlyContinue'
        [Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12
        $connection=Get-Content -LiteralPath $ConfigPath -Raw -Encoding UTF8 | ConvertFrom-Json
        while ($true) {
            try {
                & $Reader -OutputDirectory $Output -RequestFile $Request -PrimaryWork $Work
                $live=Get-Content -LiteralPath (Join-Path $Output 'live-build.json') -Raw -Encoding UTF8 | ConvertFrom-Json
                $tail=(@(Get-Content -LiteralPath (Join-Path $Output 'active-build-tail.log') -Tail 60 -Encoding UTF8) -join "`n")
                $stage=@($live.processes | ForEach-Object { $_.sources } | Where-Object { $_ } | Select-Object -Unique) -join ', '
                if (-not $stage) { $stage='Build process and cache activity snapshot' }
                $report=@{platform='windows';arch='amd64';hostname=$env:COMPUTERNAME;status='checking';environment=@{product='XTBox';version='2.1.0';stage=$stage;live=$live};log=$tail}
                $body=[Text.Encoding]::UTF8.GetBytes(($report | ConvertTo-Json -Depth 12))
                Invoke-WebRequest -Uri (([string]$connection.server).TrimEnd('/')+'/v1/health') -Method Post -Headers @{Authorization=('Bearer '+$connection.token)} -Body $body -ContentType 'application/json' -UseBasicParsing -TimeoutSec 15 | Out-Null
            } catch { Write-Output ('Live diagnostics could not be uploaded: '+$_.Exception.Message) }
            Start-Sleep -Seconds 10
        }
    }
}

function Stop-XTNativeProgressMonitor {
    param($Monitor)
    if ($Monitor) {
        Stop-Job -Job $Monitor
        Remove-Job -Job $Monitor -Force
    }
}
