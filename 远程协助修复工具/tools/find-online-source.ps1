<#
  find-online-source.ps1
  Run on the LOCK HOST (read-only). Scan ONE folder (the official
  "single-machine service" install dir) and find the file that records
  real LAN IP + machine name + connect/disconnect events.

  Read-only. Usage (on the lock host):
    powershell -ExecutionPolicy Bypass -File .\find-online-source.ps1
  Optional:
    -Root  "D:\品茗软件\品茗网络锁V2.2"   folder to scan (default is this)
    -Days  60                              only scan files modified within N days
    -MaxMB 200                             skip files larger than this (MB)
#>
[CmdletBinding()]
param(
    [string]$Root = '',
    [int]$Days = 60,
    [int]$MaxMB = 200,
    [int]$Tail = 80
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

$reportPath = Join-Path $PSScriptRoot 'find-online-source-result.txt'
$rep = New-Object System.Collections.ArrayList
function Emit([string]$t) { Write-Host $t; [void]$rep.Add($t) }

# 中文用码点拼，脚本纯 ASCII，GBK 系统不乱码
$PM   = [string][char]0x54C1 + [char]0x8317                          # 品茗
$RUAN = [string][char]0x8F6F + [char]0x4EF6                          # 软件
$WLS2 = [string][char]0x7F51 + [char]0x7EDC + [char]0x9501 + 'V2.2'  # 网络锁V2.2

if (-not $Root) { $Root = 'D:\' + $PM + $RUAN + '\' + $PM + $WLS2 }  # D:\品茗软件\品茗网络锁V2.2

$P_FirstConn = [string][char]0x9996 + [char]0x6B21 + [char]0x8FDE + [char]0x63A5           # 首次连接
$P_Disconn   = [string][char]0x65AD + [char]0x5F00 + [char]0x8FDE + [char]0x63A5           # 断开连接
$P_LastAct   = [string][char]0x6700 + [char]0x540E + [char]0x6D3B + [char]0x52A8           # 最后活动
$P_Machine   = [string][char]0x8BA1 + [char]0x7B97 + [char]0x673A + [char]0x540D + [char]0x79F0  # 计算机名称
$P_Conn      = [string][char]0x8FDE + [char]0x63A5                                          # 连接
$P_Online    = [string][char]0x5728 + [char]0x7EBF                                          # 在线
$strongMarkers = @($P_FirstConn, $P_Disconn, $P_LastAct, $P_Machine)
$softMarkers   = @($P_Conn, $P_Online, 'IP:')
$ipRx = [regex]'\b(192\.168|10\.\d{1,3}|172\.(1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}\b'

# 读文本：UTF8-BOM -> GBK(本地默认) -> UTF8
function Read-Lines([string]$path) {
    try {
        $bytes = [IO.File]::ReadAllBytes($path)
        if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
            return [Text.Encoding]::UTF8.GetString($bytes) -split "`r?`n"
        }
        return [Text.Encoding]::Default.GetString($bytes) -split "`r?`n"
    } catch {
        return @()
    }
}

function Test-Line([string]$ln) {
    if (-not $ln) { return $false }
    foreach ($m in $strongMarkers) { if ($ln.IndexOf($m) -ge 0) { return $true } }
    if ($ipRx.IsMatch($ln)) {
        foreach ($m in $softMarkers) { if ($ln.IndexOf($m) -ge 0) { return $true } }
    }
    return $false
}

Emit ("find-online-source  {0}" -f (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ("scan folder = {0}" -f $Root)
Emit ("markers: 首次连接 / 断开连接 / 最后活动 / 计算机名称  或  LAN-IP + 连接/在线/IP:")
Emit ("files modified within {0} days, size < {1} MB" -f $Days, $MaxMB)
Emit ('=' * 70)

if (-not (Test-Path -LiteralPath $Root)) {
    Emit ("folder not found: {0}" -f $Root)
    Emit "请用 -Root 指定官方【单机服务模式】程序所在文件夹再跑。"
} else {
    $cut = (Get-Date).AddDays(-1 * $Days)
    $maxBytes = $MaxMB * 1MB
    $binExt = @('.dll', '.exe', '.pdb', '.zip', '.cab', '.rar', '.7z', '.png', '.jpg', '.jpeg', '.gif', '.ico', '.ttf', '.msi', '.bmp', '.mui')

    $all = @()
    try { $all = @(Get-ChildItem -LiteralPath $Root -Recurse -File -ErrorAction SilentlyContinue) } catch { }
    Emit ("total files under folder = {0}" -f $all.Count)

    # 今天/近1天在写的文件（最能暴露活动日志）
    $today = (Get-Date).AddDays(-1)
    $recent = @($all | Where-Object { $_.LastWriteTime -ge $today } | Sort-Object LastWriteTime -Descending)
    Emit ("---- files modified within last 24h (共 {0}) ----" -f $recent.Count)
    foreach ($f in $recent) {
        Emit ("  {0,10:N0}  {1}  {2}" -f $f.Length, $f.LastWriteTime.ToString('MM-dd HH:mm:ss'), $f.FullName)
    }
    Emit ('-' * 70)

    # 全量扫描匹配
    $scanned = 0
    $hitFiles = New-Object System.Collections.ArrayList
    foreach ($f in $all) {
        if ($f.LastWriteTime -lt $cut) { continue }
        if ($f.Length -gt $maxBytes) { continue }
        $ext = ''; try { $ext = $f.Extension.ToLowerInvariant() } catch { }
        if ($binExt -contains $ext) { continue }
        $scanned++
        $lines = Read-Lines $f.FullName
        if (-not $lines -or $lines.Count -eq 0) { continue }
        $matched = New-Object System.Collections.ArrayList
        foreach ($ln in $lines) { if (Test-Line $ln) { [void]$matched.Add($ln) } }
        if ($matched.Count -gt 0) {
            [void]$hitFiles.Add($f.FullName)
            Emit ('*' * 70)
            Emit ("HIT FILE : {0}" -f $f.FullName)
            Emit ("size={0} bytes  mtime={1}  matched={2} lines" -f $f.Length, $f.LastWriteTime.ToString('yyyy-MM-dd HH:mm:ss'), $matched.Count)
            Emit ("---- last {0} matched lines ----" -f $Tail)
            $s = [Math]::Max(0, $matched.Count - $Tail)
            for ($i = $s; $i -lt $matched.Count; $i++) { Emit $matched[$i] }
        }
    }

    Emit ('=' * 70)
    Emit ("scanned {0} text files；hit {1} files" -f $scanned, $hitFiles.Count)
    if ($hitFiles.Count -gt 0) {
        Emit "found file(s) with IP + machine/connect info:"
        foreach ($h in $hitFiles) { Emit ('   ' + $h) }
        Emit "把整份结果发回，我按这份文件的真实格式，把 Agent 的在线来源换成带 IP 的官方连接日志。"
    } else {
        Emit "此文件夹内没有任何文本文件含 IP+连接 记录。"
        Emit "结合上面【近24小时在写文件】清单看：若只有 log_YYYYMMDD.log 在变(那只有127.0.0.1)，"
        Emit "说明官方那个连接面板只在内存显示、不落盘，带 IP 的日志方案到此为止，改用会话模型(有电脑名/无IP)。"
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
Write-Host 'If the console looks garbled, read the opened notepad find-online-source-result.txt.'
try { Read-Host 'Done. Press Enter to close' } catch { Start-Sleep -Seconds 30 }
