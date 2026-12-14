param([string]$OutputDirectory,[string]$RequestFile,[string]$PrimaryWork)
$ErrorActionPreference='Stop'
$request=Get-Content -LiteralPath $RequestFile -Raw -Encoding UTF8 | ConvertFrom-Json
if ($request.job -notmatch '^job-[a-f0-9]+$') { throw 'Invalid build task ID' }
$work=$PrimaryWork
$job=Join-Path $work $request.job
$log=Join-Path $job 'build.log'
$candidateLog=Join-Path ('C:\XTBuild\relay\candidates\XTBox-2.1.0-'+$request.job) 'build.log'
if (Test-Path -LiteralPath $candidateLog) { $log=$candidateLog }
$report=[ordered]@{job=$request.job;checked=[DateTime]::UtcNow.ToString('o');processes=@();packs=@();log_bytes=0;native_environment_ready=(Test-Path -LiteralPath 'C:\XTBuild\relay\xtbox-2.1.0-environment.json')}
if (Test-Path -LiteralPath $log) {
    $report.log_bytes=(Get-Item -LiteralPath $log).Length
    Get-Content -LiteralPath $log -Tail 180 -Encoding UTF8 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'active-build-tail.log') -Encoding UTF8
}
try {
    $all=Get-CimInstance Win32_Process
    $ids=New-Object 'System.Collections.Generic.HashSet[System.UInt32]'
    foreach ($p in $all) {
        if (([string]$p.CommandLine).IndexOf($request.job,[StringComparison]::OrdinalIgnoreCase) -ge 0) { [void]$ids.Add([uint32]$p.ProcessId) }
    }
    do {
        $added=$false
        foreach ($p in $all) {
            if ($ids.Contains([uint32]$p.ParentProcessId) -and $ids.Add([uint32]$p.ProcessId)) { $added=$true }
        }
    } while ($added)
    foreach ($p in $all) {
        if ($ids.Contains([uint32]$p.ProcessId)) {
            $sources=@([regex]::Matches(([string]$p.CommandLine),'https://(?:github\.com|chromium\.googlesource\.com)/[A-Za-z0-9_./-]+') | ForEach-Object { $_.Value })
            $report.processes+=@{name=$p.Name;pid=$p.ProcessId;parent=$p.ParentProcessId;read_bytes=$p.ReadTransferCount;write_bytes=$p.WriteTransferCount;sources=$sources}
        }
    }
} catch { $report.process_error=$_.Exception.Message }
$db='C:\XTBuild\relay\cargo\git\db'
if (Test-Path -LiteralPath $db) {
    $report.packs=@(Get-ChildItem -LiteralPath $db -Recurse -File -Filter '*pack*' | Sort-Object LastWriteTimeUtc -Descending | Select-Object -First 20 FullName,Length,LastWriteTimeUtc)
}
$downloads='C:\XTBuild\relay\vcpkg\9e593bb1\downloads'
if (Test-Path -LiteralPath $downloads) {
    $report.downloads=@(Get-ChildItem -LiteralPath $downloads -File -Force | Sort-Object LastWriteTimeUtc -Descending | Select-Object -First 10 Name,Length,LastWriteTimeUtc)
}
$report | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'live-build.json') -Encoding UTF8
