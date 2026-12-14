<#
  dump-connfiles.ps1
  Run on the LOCK HOST (read-only). Dump every file under
  CommonDll\LogFiles (date-named, no extension) in 3 encodings
  (GBK / UTF-8 / UTF-16LE) so we can see which one holds the
  IP + machine-name connect/disconnect records shown by the
  official panel.

  Usage: double-click 查看连接日志.cmd, or
    powershell -ExecutionPolicy Bypass -File .\dump-connfiles.ps1
  Optional:
    -Dir "D:\...\CommonDll\LogFiles"   folder to dump (default below)
#>
[CmdletBinding()]
param(
    [string]$Dir = '',
    [int]$MaxKB = 512
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

$reportPath = Join-Path $PSScriptRoot 'dump-connfiles-result.txt'
$rep = New-Object System.Collections.ArrayList
function Emit([string]$t) { Write-Host $t; [void]$rep.Add($t) }

# D:\品茗软件\品茗网络锁V2.2\CommonDll\LogFiles （码点拼，纯 ASCII 防乱码）
$PM   = [string][char]0x54C1 + [char]0x8317
$RUAN = [string][char]0x8F6F + [char]0x4EF6
$WLS2 = [string][char]0x7F51 + [char]0x7EDC + [char]0x9501 + 'V2.2'
if (-not $Dir) { $Dir = 'D:\' + $PM + $RUAN + '\' + $PM + $WLS2 + '\CommonDll\LogFiles' }

Emit ("dump-connfiles  {0}" -f (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ("dir = {0}" -f $Dir)
Emit ('=' * 70)

if (-not (Test-Path -LiteralPath $Dir)) {
    Emit "folder not found. 请确认路径，或用 -Dir 指定 CommonDll\LogFiles 的完整路径。"
} else {
    $files = @(Get-ChildItem -LiteralPath $Dir -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending)
    Emit ("files = {0}" -f $files.Count)
    foreach ($f in $files) {
        Emit ('*' * 70)
        Emit ("FILE : {0}" -f $f.FullName)
        Emit ("size = {0} bytes   mtime = {1}" -f $f.Length, $f.LastWriteTime.ToString('yyyy-MM-dd HH:mm:ss'))
        $bytes = $null
        try { $bytes = [IO.File]::ReadAllBytes($f.FullName) } catch { Emit ("  read failed: " + $_.Exception.Message); continue }
        if ($bytes.Length -eq 0) { Emit "  (empty file)"; continue }

        $take = [Math]::Min($bytes.Length, 64)
        $hex = New-Object System.Text.StringBuilder
        for ($i = 0; $i -lt $take; $i++) { [void]$hex.AppendFormat('{0:X2} ', $bytes[$i]) }
        Emit ("first {0} bytes hex: {1}" -f $take, $hex.ToString())

        $cap = $MaxKB * 1024
        $body = $bytes
        if ($bytes.Length -gt $cap) {
            $body = New-Object byte[] $cap
            [Array]::Copy($bytes, $bytes.Length - $cap, $body, 0, $cap)   # 取尾部（最新记录在后）
            Emit ("(file larger than {0} KB, dumping last {0} KB only)" -f $MaxKB)
        }

        # 猜编码：BOM 优先，其次看 0x00 占比（UTF-16 的 ASCII 区高位字节为 0）
        $zeros = 0
        $chk = [Math]::Min($body.Length, 4096)
        for ($i = 0; $i -lt $chk; $i++) { if ($body[$i] -eq 0) { $zeros++ } }
        $guess = 'GBK/ANSI'
        if ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE) { $guess = 'UTF-16LE(BOM)' }
        elseif ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) { $guess = 'UTF-8(BOM)' }
        elseif ($zeros -gt ($chk / 4)) { $guess = 'UTF-16LE(no BOM)' }
        Emit ("encoding guess: {0}" -f $guess)

        $dec = ''
        try {
            switch ($guess) {
                'UTF-16LE(BOM)'    { $dec = [Text.Encoding]::Unicode.GetString($body) }
                'UTF-16LE(no BOM)' { $dec = [Text.Encoding]::Unicode.GetString($body) }
                'UTF-8(BOM)'       { $dec = [Text.Encoding]::UTF8.GetString($body) }
                default            { $dec = [Text.Encoding]::Default.GetString($body) }
            }
        } catch { }
        Emit "---- decoded content ----"
        foreach ($ln in ($dec -split "`r?`n")) { if ($ln.Trim().Length -gt 0) { Emit ('  ' + $ln) } }

        # 若首选解码没读出中文/IP，再用另外两种各解一次前 2KB 供比对
        if ($dec -notmatch '\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}' -and $dec -notmatch '[\u4e00-\u9fff]') {
            $head = $body
            if ($body.Length -gt 2048) { $head = New-Object byte[] 2048; [Array]::Copy($body, 0, $head, 0, 2048) }
            Emit "---- fallback GBK head ----"
            try { Emit ('  ' + ([Text.Encoding]::Default.GetString($head) -replace "`0", '')) } catch { }
            Emit "---- fallback UTF-16 head ----"
            try { Emit ('  ' + ([Text.Encoding]::Unicode.GetString($head) -replace "`0", '')) } catch { }
            Emit "---- fallback UTF-8 head ----"
            try { Emit ('  ' + ([Text.Encoding]::UTF8.GetString($head) -replace "`0", '')) } catch { }
        }
    }
    Emit ('=' * 70)
    Emit "把整份结果发回。若里面就是 IP+计算机名称 的连接记录，我把 Agent 在线数据源换成这份文件。"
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
Write-Host 'If the console looks garbled, read the opened notepad dump-connfiles-result.txt.'
try { Read-Host 'Done. Press Enter to close' } catch { Start-Sleep -Seconds 30 }
