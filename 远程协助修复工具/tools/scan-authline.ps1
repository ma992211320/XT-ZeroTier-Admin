<#
  scan-authline.ps1
  Run on the LOCK HOST (read-only). Scan CommonDll\error.log (whole file,
  shared read) for anything that looks like the plaintext authorization
  line (totals + expiry per softid), print the real format so the Agent
  parser can be adapted.

  Usage: double-click 查找授权行.cmd
#>
[CmdletBinding()]
param(
    [string]$ErrorLog = '',
    [int]$MaxShow = 60
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

$reportPath = Join-Path $PSScriptRoot 'scan-authline-result.txt'
$rep = New-Object System.Collections.ArrayList
function Emit([string]$t) { Write-Host $t; [void]$rep.Add($t) }

$PM   = [string][char]0x54C1 + [char]0x8317
$RUAN = [string][char]0x8F6F + [char]0x4EF6
$WLS2 = [string][char]0x7F51 + [char]0x7EDC + [char]0x9501 + 'V2.2'
if (-not $ErrorLog) { $ErrorLog = 'D:\' + $PM + $RUAN + '\' + $PM + $WLS2 + '\CommonDll\error.log' }

Emit ("scan-authline  {0}" -f (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ("file = {0}" -f $ErrorLog)
Emit ('=' * 70)

if (-not (Test-Path -LiteralPath $ErrorLog)) {
    Emit "file not found. 用 -ErrorLog 指定 CommonDll\error.log 完整路径再跑。"
} else {
    $text = $null
    $fs = $null
    try {
        $fs = [IO.File]::Open($ErrorLog, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite)
        $sr = New-Object IO.StreamReader($fs, [Text.Encoding]::Default)
        $text = $sr.ReadToEnd()
        $sr.Close()
    } catch {
        Emit ("read failed: " + $_.Exception.Message)
    } finally { if ($fs) { try { $fs.Close() } catch { } } }

    if ($text) {
        $lines = $text -split "`r?`n"
        Emit ("size = {0} bytes   lines = {1}" -f $text.Length, $lines.Count)
        Emit ('-' * 70)

        # 各种“像授权行”的特征，宽进严出，把真实格式钓出来
        $rxList = @(
            @{ Name = 'True||item';    Rx = [regex]'True\|\|' },
            @{ Name = 'Item-json';     Rx = [regex]'"Item"' },
            @{ Name = 'sid,total,exp'; Rx = [regex]'\d{1,4},\d{1,4},(\d{4}-\d{1,2}-\d{1,2}|9999)' },
            @{ Name = 'PMS-lock';      Rx = [regex]'PMS-\w+' },
            @{ Name = 'pipe-3+';       Rx = [regex]'\|[^|]*\|[^|]*\|' }
        )

        foreach ($r in $rxList) {
            $hits = New-Object System.Collections.ArrayList
            foreach ($ln in $lines) {
                if ($ln -and $r.Rx.IsMatch($ln)) { [void]$hits.Add($ln) }
            }
            Emit ('*' * 70)
            Emit ("pattern [{0}]  matched {1} lines" -f $r.Name, $hits.Count)
            $s = [Math]::Max(0, $hits.Count - $MaxShow)
            for ($i = $s; $i -lt $hits.Count; $i++) {
                $ln = [string]$hits[$i]
                if ($ln.Length -gt 400) { $ln = $ln.Substring(0, 400) + ' ...(truncated)' }
                Emit ('  ' + $ln)
            }
        }
        Emit ('=' * 70)
        Emit "把整份结果发回。哪个 pattern 命中了真授权行，就按那个真实格式改 Agent 解析。"
        Emit "若全部为空：锁主机 error.log 里没有授权明文，总数改从别处取（如官方面板/读锁工具）。"
    }
}

try {
    $utf8bom = New-Object System.Text.UTF8Encoding $true
    [IO.File]::WriteAllLines($reportPath, $rep, $utf8bom)
    Write-Host ''
    Write-Host ("result saved: {0}" -f $reportPath)
    try { Start-Process notepad.exe -ArgumentList $reportPath } catch { }
} catch {
    Write-Host ("save result failed: {0}" -f $_.Exception.Message)
}

Write-Host ''
try { Read-Host 'Done. Press Enter to close' } catch { Start-Sleep -Seconds 30 }
