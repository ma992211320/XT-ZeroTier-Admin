# Unit test for Get-OnlineGroupsFromEvents (agent v1.4.11 live-connection model).
# v1.4.11 起：连接只作正向证据；没匹配到连接的机器退窗口判定（不再直接判下线）。
# Extracts the functions from the agent file and mocks Get-LiveLockConnectionsCached.
$ErrorActionPreference = 'Stop'

# 依次找 Agent 脚本：标准工程结构(上级\agent\)、同目录、上级目录（锁主机上常平铺存放）
$agent = ''
foreach ($cand in @(
        (Join-Path (Split-Path $PSScriptRoot -Parent) 'agent\PinmingLockAgent.ps1'),
        (Join-Path $PSScriptRoot 'PinmingLockAgent.ps1'),
        (Join-Path $PSScriptRoot 'agent\PinmingLockAgent.ps1'),
        (Join-Path (Split-Path $PSScriptRoot -Parent) 'PinmingLockAgent.ps1')
    )) {
    if (Test-Path -LiteralPath $cand) { $agent = $cand; break }
}
if (-not $agent) {
    Write-Host 'PinmingLockAgent.ps1 not found. Put this script in the same folder as PinmingLockAgent.ps1 (or keep the tools\ + agent\ structure).'
    try { Read-Host 'Press Enter to close' } catch { Start-Sleep -Seconds 15 }
    exit 1
}
Write-Host ("agent script = {0}" -f $agent)
$src = [IO.File]::ReadAllText($agent)

function Extract([string]$startMark, [string]$endMark) {
    $s = $src.IndexOf($startMark)
    if ($s -lt 0) { throw "start mark not found: $startMark" }
    $e = $src.IndexOf($endMark, $s)
    if ($e -lt 0) { throw "end mark not found: $endMark" }
    return $src.Substring($s, $e - $s)
}

Invoke-Expression (Extract 'function ConvertTo-LogTime' 'function Get-LogOccupancy')

# 基准取当前时间：v1.4.11 的窗口锚点是 max(最新事件, 当前时间)，用固定日期会导致窗口全部过期
$T0 = Get-Date
function Ev([string]$type, [string]$sid, [string]$hw, [string]$pss, [string]$mach, [int]$minAgo) {
    return @{ Time = $T0.AddMinutes(-1 * $minAgo); Type = $type; SoftId = $sid; Hwid = $hw; Pss = $pss; Machine = $mach }
}

# 事件：A 机开了 261(70分钟前) 和 19(60分钟前)；B 机开了 19(50分钟前)；C 机开了 1(5分钟前)
# 另有一条“现在”的锚点事件（C 机 1 号软件再次申请）确定 latest=T0
$events = @(
    (Ev 'token' '261' 'aaa1' 'pss_1' 'MACH-A' 70),
    (Ev 'token' '19'  'aaa1' 'pss_2' 'MACH-A' 60),
    (Ev 'token' '19'  'bbb2' 'pss_3' 'MACH-B' 50),
    (Ev 'token' '1'   'ccc3' 'pss_4' 'MACH-C' 5),
    (Ev 'token' '1'   'ccc3' 'pss_4' 'MACH-C' 0)
)

$failed = 0
function Assert([string]$name, $cond) {
    if ($cond) { Write-Host ("PASS  " + $name) }
    else { Write-Host ("FAIL  " + $name); $script:failed++ }
}
function OnlineOf($groups, [string]$sid) {
    if (-not $groups.ContainsKey($sid)) { return @() }
    $r = New-Object System.Collections.ArrayList
    foreach ($k in $groups[$sid].Keys) { [void]$r.Add([string]$k) }
    return @($r.ToArray() | Sort-Object)
}

# ---- 场景1：A 连2条、B 断开、C 连1条，全部反查到名字 ----
function Get-LiveLockConnectionsCached {
    return @{ NetstatOk = $true; Count = 2; Ips = @(
        @{ Ip = '10.0.0.1'; Machine = 'MACH-A'; Conns = 2; Ports = @('4000') },
        @{ Ip = '10.0.0.3'; Machine = 'MACH-C'; Conns = 1; Ports = @('4000') }
    ) }
}
$g = Get-OnlineGroupsFromEvents $events 30
Assert 'S1 A两条连接: 261+19 都在线' ((OnlineOf $g '261') -contains 'MACH-A' -and (OnlineOf $g '19') -contains 'MACH-A')
Assert 'S1 B无连接: 退窗口判定，50分钟前登录已超窗 → 不算' (-not ((OnlineOf $g '19') -contains 'MACH-B'))
Assert 'S1 C在线: 1 含 C' ((OnlineOf $g '1') -contains 'MACH-C')

# ---- 场景2：A 只剩1条连接 → 只算最近登录的 19，261 掉线 ----
function Get-LiveLockConnectionsCached {
    return @{ NetstatOk = $true; Count = 2; Ips = @(
        @{ Ip = '10.0.0.1'; Machine = 'MACH-A'; Conns = 1; Ports = @('4000') },
        @{ Ip = '10.0.0.3'; Machine = 'MACH-C'; Conns = 1; Ports = @('4000') }
    ) }
}
$g = Get-OnlineGroupsFromEvents $events 30
Assert 'S2 A单连接: 19(较新)在线' ((OnlineOf $g '19') -contains 'MACH-A')
Assert 'S2 A单连接: 261(较旧)不算' (-not ((OnlineOf $g '261') -contains 'MACH-A'))

# ---- 场景3：有一条反查不到名字的连接 → 不在名单的机器退窗口判定 ----
function Get-LiveLockConnectionsCached {
    return @{ NetstatOk = $true; Count = 2; Ips = @(
        @{ Ip = '10.0.0.1'; Machine = 'MACH-A'; Conns = 2; Ports = @('4000') },
        @{ Ip = '10.0.0.9'; Machine = ''; Conns = 1; Ports = @('4000') }
    ) }
}
$g = Get-OnlineGroupsFromEvents $events 30
Assert 'S3 未识别连接存在: C(5分钟前,窗口内)在线' ((OnlineOf $g '1') -contains 'MACH-C')
Assert 'S3 未识别连接存在: B(50分钟前,窗口外)不算' (-not ((OnlineOf $g '19') -contains 'MACH-B'))

# ---- 场景4：netstat 失败 → 全部退窗口判定（老行为）----
function Get-LiveLockConnectionsCached {
    return @{ NetstatOk = $false; Count = 0; Ips = @() }
}
$g = Get-OnlineGroupsFromEvents $events 30
Assert 'S4 无实时数据: C 在窗口内在线' ((OnlineOf $g '1') -contains 'MACH-C')
Assert 'S4 无实时数据: A/B 窗口外不算' ($g.Keys.Count -eq 1)

# ---- 场景5：netstat 正常但无任何连接 → 不判死刑，退窗口判定（客户端是间歇轮询）----
function Get-LiveLockConnectionsCached {
    return @{ NetstatOk = $true; Count = 0; Ips = @() }
}
$g = Get-OnlineGroupsFromEvents $events 30
Assert 'S5 快照无连接: C(5分钟前,窗口内)仍算在线' ((OnlineOf $g '1') -contains 'MACH-C')
Assert 'S5 快照无连接: A/B 窗口外不算' ($g.Keys.Count -eq 1)

Write-Host ''
if ($failed -eq 0) { Write-Host 'ALL PASS' } else { Write-Host ("{0} FAILED" -f $failed) }
try { Read-Host 'Done. Press Enter to close' } catch { Start-Sleep -Seconds 15 }
if ($failed -gt 0) { exit 1 }
