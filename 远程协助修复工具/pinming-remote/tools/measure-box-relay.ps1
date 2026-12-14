# Record local resource usage during a Windows pilot. Does not change routes,
# service settings or firewall rules. Use a fresh output file for each trial.
[CmdletBinding()]
param(
    [ValidateRange(1, 168)][int]$Hours = 72,
    [ValidateRange(30, 600)][int]$IntervalSeconds = 60,
    [string]$OutputFile = (Join-Path (Get-Location) ("xtbox-relay-usage-{0}.csv" -f (Get-Date -Format 'yyyyMMdd-HHmmss')))
)
$ErrorActionPreference = 'Stop'
if (Test-Path -LiteralPath $OutputFile) { throw 'Output file already exists.' }
$root = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'XTBoxRelay\journal'
$deadline = [DateTime]::UtcNow.AddHours($Hours)
do {
    $svc = Get-CimInstance Win32_Service -Filter "Name='XTBoxRelay'"
    $proc = if ($svc -and $svc.ProcessId) { Get-Process -Id $svc.ProcessId -ErrorAction SilentlyContinue }
    $status = try { Get-Content -Raw -LiteralPath (Join-Path $root 'status.json') | ConvertFrom-Json } catch { $null }
    $sockets = if ($proc) {
        $tcp = @(Get-NetTCPConnection -OwningProcess $proc.Id -ErrorAction SilentlyContinue).Count
        $udp = @(Get-NetUDPEndpoint -OwningProcess $proc.Id -ErrorAction SilentlyContinue).Count
        $tcp + $udp
    }
    [pscustomobject]@{
        utc = [DateTime]::UtcNow.ToString('o')
        process_id = $svc.ProcessId
        service = $svc.State
        private_bytes = $proc.PrivateMemorySize64
        working_set_bytes = $proc.WorkingSet64
        threads = if ($proc) { $proc.Threads.Count }
        handles = $proc.HandleCount
        sockets = $sockets
        trials = $status.trials
        verified = $status.verified
        queued = $status.queued
        dropped = $status.dropped
        journal_bytes = if (Test-Path -LiteralPath $root) {
            (Get-ChildItem -LiteralPath $root -File | Measure-Object -Property Length -Sum).Sum
        }
    } | Export-Csv -LiteralPath $OutputFile -Append -NoTypeInformation -Encoding UTF8
    $remaining = ($deadline - [DateTime]::UtcNow).TotalSeconds
    if ($remaining -gt 0) { Start-Sleep -Seconds ([Math]::Min($IntervalSeconds, [Math]::Ceiling($remaining))) }
} while ([DateTime]::UtcNow -lt $deadline)
