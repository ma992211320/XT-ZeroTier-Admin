<#
  probe-api.ps1
  Pinming network-lock HTTP API prober.

  Purpose: run from YOUR PC (over ZeroTier) against the lock host's port 7800.
  It walks every known controller x action x prefix combination, and reports
  only the endpoints that do NOT return 404 (i.e. endpoints that actually exist).

  This is a READ-ONLY diagnostic. It only issues HTTP GET requests.

  Usage:
    powershell -ExecutionPolicy Bypass -File .\probe-api.ps1
    powershell -ExecutionPolicy Bypass -File .\probe-api.ps1 -HostPort 192.168.42.41:7800
#>

[CmdletBinding()]
param(
    [string]$HostPort = '192.168.42.41:7800',
    [int]$TimeoutSec = 4
)

$ErrorActionPreference = 'Stop'

# Controllers discovered from the .NET assemblies (PMSoft.NetServer.Bll).
$controllers = @('Home', 'Auth', 'Client', 'Dog', 'Service', 'Session', 'Token')

# Candidate actions. Empty string = hit the controller root.
$actions = @(
    '',
    'GetAllLockInfo', 'GetAllLockInfoNew', 'TestGetAllLockInfo', 'GetLockInfo',
    'GetAuthorizeInfo', 'GetAuthInfoShow', 'ShowAuth',
    'GetAllSoft', 'GetSoftInfo', 'GetSoftPowers',
    'GetCurrentNodeCount', 'ClientCheck'
)

# Two common Web API route shapes.
$prefixes = @('', 'api/')

$results = New-Object System.Collections.Generic.List[object]

function Add-Result($url, $code, $body) {
    $snippet = ''
    if ($body) {
        $snippet = ($body -replace '\s+', ' ').Trim()
        if ($snippet.Length -gt 600) { $snippet = $snippet.Substring(0, 600) + ' ...(truncated)' }
    }
    $results.Add([pscustomobject]@{
        Url  = $url
        Code = $code
        Body = $snippet
    }) | Out-Null
}

Write-Host "Probing http://$HostPort ... (this can take up to a minute)" -ForegroundColor Cyan

foreach ($p in $prefixes) {
    foreach ($c in $controllers) {
        foreach ($a in $actions) {
            $path = "$p$c"
            if ($a) { $path = "$path/$a" }
            $url = "http://$HostPort/$path"
            try {
                $r = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec $TimeoutSec
                Add-Result $url ([int]$r.StatusCode) $r.Content
                Write-Host ("  {0,-3} {1}" -f [int]$r.StatusCode, $url) -ForegroundColor Green
            }
            catch {
                $resp = $_.Exception.Response
                $code = $null
                if ($resp -and $resp.StatusCode) { $code = [int]$resp.StatusCode }
                # 404 = endpoint does not exist -> ignore. Anything else is interesting.
                if ($code -and $code -ne 404) {
                    Add-Result $url $code '(exists but returned error / requires auth)'
                    Write-Host ("  {0,-3} {1}" -f $code, $url) -ForegroundColor Yellow
                }
                elseif (-not $code) {
                    # Timeout / connection failure only matters for the very first probe.
                    if ($results.Count -eq 0 -and $p -eq '' -and $c -eq 'Home' -and $a -eq '') {
                        Write-Host "  Cannot reach $HostPort : $($_.Exception.Message)" -ForegroundColor Red
                    }
                }
            }
        }
    }
}

$outFile = Join-Path ([Environment]::GetFolderPath('Desktop')) 'pm_api_probe.txt'
$header = "Pinming API probe against http://$HostPort  ($(Get-Date))"
$header | Out-File -FilePath $outFile -Encoding utf8
('=' * 60) | Out-File -FilePath $outFile -Append -Encoding utf8

if ($results.Count -eq 0) {
    "No non-404 endpoints found (or host unreachable)." | Out-File -FilePath $outFile -Append -Encoding utf8
} else {
    $results | Sort-Object Code, Url | Format-List | Out-String -Width 500 |
        Out-File -FilePath $outFile -Append -Encoding utf8
}

Write-Host ''
Write-Host "Found $($results.Count) interesting endpoint(s)." -ForegroundColor Cyan
Write-Host "Full report written to: $outFile" -ForegroundColor Cyan
Write-Host ''
Write-Host "Please open that file and paste its contents back." -ForegroundColor Cyan
