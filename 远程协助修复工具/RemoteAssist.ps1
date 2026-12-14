<#
  RemoteAssist.ps1
  品茗远程协助诊断（在你自己的电脑上运行）

  和官方「读锁工具」一样：连锁主机、看网络锁是否开着、能读则列出授权。
  不同之处：先查 ZeroTier，再查锁服务运行状态，最后才读锁。
  授权明细来自锁主机上的只读 Agent（7810）；7800 只做连通检测，不解密品茗协议。

  运行：
    双击 启动远程诊断.cmd
    或： powershell -STA -ExecutionPolicy Bypass -File .\RemoteAssist.ps1
#>

[CmdletBinding()]
param(
    [string]$HostIp = '192.168.42.41',
    [int]$LockPort = 7800,
    [int]$AgentPort = 7810,
    [switch]$SelfTest
)

Set-StrictMode -Off
$ErrorActionPreference = 'Stop'

if (-not $SelfTest -and [Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA') {
    $argList = @('-STA', '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $PSCommandPath)
    if ($HostIp) { $argList += @('-HostIp', $HostIp) }
    if ($LockPort) { $argList += @('-LockPort', "$LockPort") }
    if ($AgentPort) { $argList += @('-AgentPort', "$AgentPort") }
    Start-Process -FilePath 'powershell.exe' -ArgumentList $argList -Wait
    exit $LASTEXITCODE
}

# ---------------------------------------------------------------------------
# SoftId 映射
# ---------------------------------------------------------------------------
$script:SoftIdMap = @{}
$mapPath = Join-Path $PSScriptRoot 'data\softid-map.json'
if (Test-Path $mapPath) {
    try {
        $obj = (Get-Content -Path $mapPath -Raw -Encoding UTF8) | ConvertFrom-Json
        foreach ($p in $obj.PSObject.Properties) { $script:SoftIdMap[[string]$p.Name] = [string]$p.Value }
    } catch { }
}
function Get-SoftName([string]$id) {
    if ($id -and $script:SoftIdMap.ContainsKey($id)) { return $script:SoftIdMap[$id] }
    if ($id) { return "SoftId $id" }
    return ''
}

$script:CfgPath = Join-Path $env:APPDATA 'PinmingRemoteAssist\config.json'
function Read-AppConfig {
    if (-not (Test-Path $script:CfgPath)) { return $null }
    try { return (Get-Content -LiteralPath $script:CfgPath -Raw -Encoding UTF8) | ConvertFrom-Json } catch { return $null }
}
function Save-AppConfig([string]$ip, [int]$lp, [int]$ap) {
    try {
        $dir = Split-Path $script:CfgPath
        if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir | Out-Null }
        @{ hostIp = $ip; lockPort = $lp; agentPort = $ap } | ConvertTo-Json | Set-Content -LiteralPath $script:CfgPath -Encoding UTF8
    } catch { }
}

# ---------------------------------------------------------------------------
# 探测（本机 ZeroTier / 对端端口 / Agent）
# ---------------------------------------------------------------------------
function Find-ZeroTierCli {
    $cands = @(
        (Join-Path $env:ProgramFiles 'ZeroTier\One\zerotier-cli.bat'),
        (Join-Path $env:ProgramFiles 'ZeroTier\One\zerotier-cli.exe'),
        (Join-Path ${env:ProgramFiles(x86)} 'ZeroTier\One\zerotier-cli.bat'),
        (Join-Path ${env:ProgramFiles(x86)} 'ZeroTier\One\zerotier-cli.exe')
    )
    foreach ($p in $cands) { if ($p -and (Test-Path -LiteralPath $p)) { return $p } }
    $cmd = Get-Command zerotier-cli -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    return $null
}

function Invoke-ZeroTierCli([string[]]$cliArgs) {
    $cli = Find-ZeroTierCli
    if (-not $cli) { return $null }
    try {
        $out = & $cli @cliArgs 2>&1 | ForEach-Object { $_.ToString() }
        return ($out -join "`n").Trim()
    } catch { return $null }
}

function Get-Prop($obj, [string[]]$names) {
    if ($null -eq $obj) { return $null }
    foreach ($n in $names) {
        foreach ($pp in $obj.PSObject.Properties) {
            if ($pp.Name -ieq $n) { return $pp.Value }
        }
    }
    return $null
}

function Test-TcpOpen([string]$ip, [int]$port, [int]$ms = 2500) {
    $c = New-Object System.Net.Sockets.TcpClient
    try {
        $iar = $c.BeginConnect($ip, $port, $null, $null)
        if (-not $iar.AsyncWaitHandle.WaitOne($ms, $false)) { return $false }
        $c.EndConnect($iar)
        return [bool]$c.Connected
    } catch { return $false } finally { try { $c.Close() } catch { } }
}

function Test-HttpAlive([string]$url, [int]$sec = 4) {
    try {
        $r = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec $sec
        return [pscustomobject]@{ Ok = $true; Code = [int]$r.StatusCode; Detail = "HTTP $($r.StatusCode)" }
    } catch {
        $resp = $_.Exception.Response
        if ($resp) {
            $code = 0
            try { $code = [int]$resp.StatusCode } catch { }
            return [pscustomobject]@{ Ok = $true; Code = $code; Detail = "HTTP $code（服务有应答）" }
        }
        return [pscustomobject]@{ Ok = $false; Code = 0; Detail = $_.Exception.Message }
    }
}

function Get-JsonUrl([string]$url, [int]$sec = 8) {
    $text = $null
    try {
        $r = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec $sec
        $text = [string]$r.Content
    } catch {
        $resp = $_.Exception.Response
        if ($resp) {
            try {
                $sr = New-Object IO.StreamReader($resp.GetResponseStream(), [Text.Encoding]::UTF8)
                $text = $sr.ReadToEnd()
                $sr.Close()
            } catch { }
        }
        if (-not $text) {
            return [pscustomobject]@{ _pmagent = $true; error = $_.Exception.Message; softwares = @() }
        }
    }
    if (-not $text) { return $null }
    try { return $text | ConvertFrom-Json } catch {
        return [pscustomobject]@{ _pmagent = $true; error = "返回不是JSON: $text"; softwares = @() }
    }
}

function Get-LocalZeroTier {
    $svc = $null
    try { $svc = Get-Service -Name 'ZeroTierOneService' -ErrorAction SilentlyContinue } catch { }
    $infoRaw = Invoke-ZeroTierCli @('info')
    $node = $null; $ver = $null; $state = $null
    if ($infoRaw -match 'info\s+(\S+)\s+(\S+)\s+(\S+)') {
        $node = $Matches[1]; $ver = $Matches[2]; $state = $Matches[3]
    }
    $netLines = @()
    $ips = @()
    $hasOk = $false
    $netsRaw = Invoke-ZeroTierCli @('listnetworks')
    if ($netsRaw) {
        foreach ($ln in ($netsRaw -split "`r?`n")) {
            if ($ln -match 'listnetworks\s+(\S+)\s+(\S+)\s+\S+\s+(\S+)' -and $ln -notmatch '<nwid>') {
                $netLines += $ln.Trim()
                if ($Matches[3] -eq 'OK') { $hasOk = $true }
            }
            if ($ln -match '(\d{1,3}(?:\.\d{1,3}){3})/\d+') { $ips += $Matches[1] }
        }
    }
    if ($ips.Count -eq 0) {
        try {
            $ips = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
                Where-Object { $_.InterfaceAlias -match 'ZeroTier' -and $_.IPAddress -notmatch '^169\.' } |
                ForEach-Object { $_.IPAddress })
        } catch { }
    }
    $profile = $null
    try {
        $p = Get-NetConnectionProfile -ErrorAction SilentlyContinue |
            Where-Object { $_.InterfaceAlias -match 'ZeroTier' } | Select-Object -First 1
        if ($p) { $profile = [string]$p.NetworkCategory }
    } catch { }

    return [pscustomobject]@{
        Installed      = [bool]($svc -or (Find-ZeroTierCli))
        ServiceRunning = [bool]($svc -and $svc.Status -eq 'Running')
        ServiceStatus  = if ($svc) { [string]$svc.Status } else { '未安装' }
        NodeId         = $node
        Version        = $ver
        State          = $state
        NetworksOk     = $hasOk
        Networks       = $netLines
        Ips            = @($ips | Select-Object -Unique)
        Profile        = $profile
        InfoRaw        = $infoRaw
    }
}

function Test-SameLan([string]$hostIp, [string[]]$localIps) {
    if (-not $hostIp -or -not $localIps) { return $false }
    $h = ($hostIp -split '\.')[0..2] -join '.'
    foreach ($ip in $localIps) {
        $p = ($ip -split '\.')[0..2] -join '.'
        if ($p -eq $h) { return $true }
    }
    return $false
}

function Test-PingMs([string]$ip, [int]$count = 2) {
    try {
        $replies = @(Test-Connection -ComputerName $ip -Count $count -ErrorAction Stop)
        $ok = @($replies | Where-Object { $_.StatusCode -eq 0 -or $_.ResponseTime -ge 0 })
        if ($ok.Count -eq 0) { return [pscustomobject]@{ Ok = $false; Ms = $null; Detail = '无应答' } }
        $ms = [int](($ok | Measure-Object -Property ResponseTime -Average).Average)
        return [pscustomobject]@{ Ok = $true; Ms = $ms; Detail = "${ms} ms" }
    } catch {
        return [pscustomobject]@{ Ok = $false; Ms = $null; Detail = $_.Exception.Message }
    }
}

# ---- 本机读锁明文（官方 ReadLock/RockTool 写的 error.log）----
# 已实锤：锁主机服务自己的 CommonDll\error.log 没有授权明文（只有心跳XML），
# 授权总数/到期只能从协助端官方读锁工具拿：用 ReadLock.exe 读一次锁（可远程 IP:7800），
# 其目录 error.log 里就有 "Item":"True||锁号|硬件号|softId,总数,到期;..." 明文。
function Find-LocalReadLockLog {
    $known = @(
        'F:\PinMing\PMSS\*\Tools\RockTool\error.log',
        'D:\PinMing\PMSS\*\Tools\RockTool\error.log',
        'C:\PinMing\PMSS\*\Tools\RockTool\error.log'
    )
    foreach ($g in $known) {
        $hit = Get-ChildItem -Path $g -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -First 1
        if ($hit) { return $hit.FullName }
    }
    return $null
}

function Get-LocalReadLockAuth {
    $path = Find-LocalReadLockLog
    if (-not $path) { return $null }
    $text = $null
    try { $text = [IO.File]::ReadAllText($path, [Text.Encoding]::Default) } catch { return $null }
    if (-not $text) { return $null }
    $rx = [regex]'"Item"\s*:\s*"(?<item>True\|\|[^"]*)"'
    $ms = $rx.Matches($text)
    if ($ms.Count -eq 0) { return $null }
    $item = $ms[$ms.Count - 1].Groups['item'].Value
    $parts = $item.Split('|')
    $lockIdx = -1
    for ($i = 0; $i -lt $parts.Count; $i++) { if ($parts[$i] -match '^PMS-') { $lockIdx = $i; break } }
    if ($lockIdx -lt 0) { return $null }
    $auth = @{}
    $seg = ''
    if ($lockIdx + 2 -lt $parts.Count) { $seg = $parts[$lockIdx + 2] }
    foreach ($entry in ($seg -split ';')) {
        $e = $entry.Trim()
        if (-not $e) { continue }
        $f = $e.Split(',')
        if ($f.Count -lt 3) { continue }
        $sid = $f[0].Trim()
        if (-not $sid) { continue }
        $expire = $f[2].Trim()
        if ($expire -like '9999-*') { $expire = '永久' }
        $auth[$sid] = @{ total = $f[1].Trim(); expire = $expire }
    }
    if ($auth.Count -eq 0) { return $null }
    $mtime = ''
    try { $mtime = (Get-Item -LiteralPath $path).LastWriteTime.ToString('yyyy-MM-dd HH:mm') } catch { }
    return @{ Path = $path; Time = $mtime; LockCode = $parts[$lockIdx]; Auth = $auth }
}

# 把本机读锁明文的 总数/到期 合并进 Agent 返回的 softwares：Agent 缺什么补什么；
# 授权里有、日志里没出现过的软件补一行 used=0（和官方面板一样全量列出）。
function Merge-LocalAuthIntoLockInfo($info) {
    if (-not $info) { return $null }
    $la = $null
    try { $la = Get-LocalReadLockAuth } catch { }
    if (-not $la) { return $null }
    try {
        $rows = New-Object System.Collections.ArrayList
        $index = @{}
        foreach ($s in @($info.softwares)) {
            if ($null -eq $s) { continue }
            [void]$rows.Add($s)
            $index[[string](Get-Prop $s @('softId'))] = $s
        }
        foreach ($sid in $la.Auth.Keys) {
            $a = $la.Auth[$sid]
            if ($index.ContainsKey($sid)) {
                $s = $index[$sid]
                $curTotal = Get-Prop $s @('total')
                if ($null -eq $curTotal -or [string]$curTotal -eq '') {
                    try { $s.total = [int]$a.total } catch { }
                }
                $curExp = Get-Prop $s @('expire')
                if (-not $curExp) { try { $s.expire = [string]$a.expire } catch { } }
            } else {
                $t = $null
                try { $t = [int]$a.total } catch { }
                [void]$rows.Add([pscustomobject]@{ softId = $sid; softName = ''; total = $t; used = 0; expire = [string]$a.expire; clients = @() })
            }
        }
        # 按软件ID数字排序
        $arr = $rows.ToArray()
        $keys = New-Object int[] $arr.Length
        for ($i = 0; $i -lt $arr.Length; $i++) {
            $n = 0
            try { $n = [int][string](Get-Prop $arr[$i] @('softId')) } catch { }
            $keys[$i] = $n
        }
        # 必须显式转 [Array]，否则 PS 会把数组转换成副本传给泛型重载，原数组排不动
        [Array]::Sort([Array]$keys, [Array]$arr)
        $info.softwares = $arr
    } catch { }
    return $la
}

function Invoke-Diagnose([string]$ip, [int]$lockPort, [int]$agentPort) {
    $d = [pscustomobject]@{
        Time        = Get-Date
        HostIp      = $ip
        LockPort    = $lockPort
        AgentPort   = $agentPort
        LocalZt     = $null
        SameLan     = $false
        Ping        = $null
        TcpLock     = $false
        HttpLock    = $null
        TcpAgent    = $false
        AgentHealth = $null
        AgentStatus = $null
        LockInfo    = $null
        Lines       = New-Object System.Collections.Generic.List[object]
        Conclusion  = ''
        LevelZt     = 'bad'
        LevelRun    = 'bad'
        LevelLock   = 'bad'
        SummaryZt   = ''
        SummaryRun  = ''
        SummaryLock = ''
    }

    function Add-Line($list, [string]$kind, [string]$text) {
        $list.Add([pscustomobject]@{ Kind = $kind; Text = $text }) | Out-Null
    }

    Add-Line $d.Lines 'title' '======== ZeroTier 网络检查 ========'
    $zt = Get-LocalZeroTier
    $d.LocalZt = $zt
    if (-not $zt.Installed) {
        Add-Line $d.Lines 'bad' '本机未检测到 ZeroTier（服务和命令行都不在）'
    } else {
        $svcText = if ($zt.ServiceRunning) { 'Running' } else { $zt.ServiceStatus }
        Add-Line $d.Lines $(if ($zt.ServiceRunning) { 'ok' } else { 'bad' }) "本机 ZeroTier 服务: $svcText"
        if ($zt.State) {
            Add-Line $d.Lines $(if ($zt.State -eq 'ONLINE') { 'ok' } else { 'warn' }) ("本机节点: {0}  版本 {1}  状态 {2}" -f $zt.NodeId, $zt.Version, $zt.State)
        } elseif ($zt.ServiceRunning) {
            Add-Line $d.Lines 'warn' '服务在跑，但 zerotier-cli 无输出（可尝试以管理员运行本工具）'
        }
        if ($zt.Networks.Count -gt 0) {
            foreach ($n in $zt.Networks) { Add-Line $d.Lines 'info' $n }
        } else {
            Add-Line $d.Lines 'warn' '未列出已加入的 ZeroTier 网络'
        }
        if ($zt.Ips.Count -gt 0) { Add-Line $d.Lines 'info' ("本机 ZeroTier IP: " + ($zt.Ips -join ', ')) }
        if ($zt.Profile) {
            $pk = if ($zt.Profile -match 'Private|专用') { 'ok' } else { 'warn' }
            Add-Line $d.Lines $pk "本机 ZeroTier 网卡网络类别: $($zt.Profile)"
            if ($pk -eq 'warn') { Add-Line $d.Lines 'warn' '类别若为公用/Public，Windows 防火墙容易拦入站。建议改为专用/Private。' }
        }
    }

    $d.SameLan = Test-SameLan $ip $zt.Ips
    if ($zt.Ips.Count -gt 0 -and -not $d.SameLan) {
        Add-Line $d.Lines 'warn' "本机 ZeroTier IP 与锁主机 $ip 不在同一网段，可能未加入 team 网"
    }

    Add-Line $d.Lines 'title' ''
    Add-Line $d.Lines 'title' "======== 连通锁主机 $ip ========"
    $d.Ping = Test-PingMs $ip
    if ($d.Ping.Ok) {
        Add-Line $d.Lines 'ok' "ping $ip  通  平均 $($d.Ping.Detail)"
    } else {
        Add-Line $d.Lines 'bad' "ping $ip  不通  $($d.Ping.Detail)"
    }

    $d.TcpLock = Test-TcpOpen $ip $lockPort
    Add-Line $d.Lines $(if ($d.TcpLock) { 'ok' } else { 'bad' }) $(if ($d.TcpLock) { "TCP ${ip}:$lockPort  通" } else { "TCP ${ip}:$lockPort  不通" })

    $lockUrl = "http://${ip}:$lockPort/"
    $d.HttpLock = Test-HttpAlive $lockUrl
    if ($d.HttpLock.Ok) {
        Add-Line $d.Lines 'ok' "测试网络锁服务连接开始"
        Add-Line $d.Lines 'ok' "访问 $lockUrl  $($d.HttpLock.Detail)"
        Add-Line $d.Lines 'ok' '网络锁服务已开启'
    } else {
        Add-Line $d.Lines 'bad' "访问 $lockUrl  失败: $($d.HttpLock.Detail)"
    }

    $d.TcpAgent = Test-TcpOpen $ip $agentPort
    $agentLoop = $false
    $targetIsThisPc = ($ip -eq '127.0.0.1') -or ($zt.Ips -contains $ip)
    if (-not $d.TcpAgent -and $targetIsThisPc) {
        $agentLoop = Test-TcpOpen '127.0.0.1' $agentPort 800
    }
    if ($d.TcpAgent) {
        Add-Line $d.Lines 'ok' "TCP ${ip}:$agentPort Agent  通"
    } elseif ($agentLoop) {
        Add-Line $d.Lines 'warn' "TCP ${ip}:$agentPort Agent  不通，但本机 127.0.0.1:$agentPort 已通"
        Add-Line $d.Lines 'warn' "Agent 窗口是开着的，被防火墙拦住了。7800 有品茗现成规则，7810 没有。"
        Add-Line $d.Lines 'info' '在锁主机管理员运行 agent\放行7810防火墙.cmd，不必关 Agent 窗口。'
    } elseif ($d.TcpLock) {
        Add-Line $d.Lines 'warn' "TCP ${ip}:$agentPort Agent  不通"
        Add-Line $d.Lines 'warn' "网络锁 7800 是通的。若锁主机上 Agent 窗口已显示「已启动」，几乎一定是防火墙拦了 7810。"
        Add-Line $d.Lines 'info' '在锁主机管理员运行 agent\放行7810防火墙.cmd，然后回到这里再点检测。'
    } else {
        Add-Line $d.Lines 'warn' "TCP ${ip}:$agentPort Agent  不通（锁主机上可能未启动助手）"
    }

    $agentVerOld = $false
    if ($d.TcpAgent) {
        $d.AgentHealth = Get-JsonUrl "http://${ip}:$agentPort/health" 4
        $d.AgentStatus = Get-JsonUrl "http://${ip}:$agentPort/status" 6
        $d.LockInfo = Get-JsonUrl "http://${ip}:$agentPort/lockinfo" 20

        # 版本检查：v1.4.0 起 /lockinfo 只读服务日志。旧版会直接碰加密狗，报英文 COM 错。
        $agentVer = $null
        if ($d.AgentHealth) { $agentVer = [string](Get-Prop $d.AgentHealth @('agentVer')) }
        $agentVerOld = $true
        if ($agentVer) {
            try { $agentVerOld = ([version]$agentVer -lt [version]'1.4.0') } catch { $agentVerOld = $true }
        }
        if ($agentVerOld) {
            $verText = if ($agentVer) { "版本 $agentVer" } else { '版本过旧（/health 无 agentVer 字段）' }
            Add-Line $d.Lines 'bad' "锁主机 Agent $verText，低于 1.4.0，读锁走的还是旧逻辑！"
            Add-Line $d.Lines 'warn' '请把本工具目录下 agent\PinmingLockAgent.ps1 复制到锁主机覆盖旧文件，'
            Add-Line $d.Lines 'warn' '先关掉锁主机上正在跑的旧 Agent 窗口，再重新运行 启动Agent.cmd。'
        } else {
            Add-Line $d.Lines 'ok' "锁主机 Agent 版本 $agentVer"
        }

        if ($d.LockInfo -and $d.LockInfo.error) {
            Add-Line $d.Lines 'warn' ("Agent /lockinfo: " + $d.LockInfo.error)
        }
    }

    # 总数/到期兜底：锁主机日志无授权明文，用本机官方读锁工具(RockTool)的明文合并
    $localAuth = $null
    if ($d.LockInfo -and $d.LockInfo._pmagent) {
        $localAuth = Merge-LocalAuthIntoLockInfo $d.LockInfo
    }

    Add-Line $d.Lines 'title' ''
    Add-Line $d.Lines 'title' '======== 运行状态 ========'
    if ($d.AgentStatus -and $d.AgentStatus.kind -eq 'status') {
        $st = $d.AgentStatus
        Add-Line $d.Lines 'ok' ("锁主机: {0}  采集时间 {1}" -f $st.host, $st.generatedAt)
        $zts = Get-Prop $st.zeroTier @('service')
        $zti = Get-Prop $st.zeroTier @('info')
        Add-Line $d.Lines $(if ($zts -eq 'Running') { 'ok' } else { 'warn' }) "对端 ZeroTier 服务: $(if ($zts) { $zts } else { '未知' })"
        if ($zti) { Add-Line $d.Lines 'info' $zti }
        $znets = @(Get-Prop $st.zeroTier @('networks'))
        foreach ($n in $znets) { if ($n) { Add-Line $d.Lines 'info' [string]$n } }
        $zips = @(Get-Prop $st.zeroTier @('adapterIps'))
        if ($zips.Count -gt 0) { Add-Line $d.Lines 'info' ("对端 ZeroTier IP: " + (($zips | ForEach-Object { "$_" }) -join ', ')) }
        $pms = Get-Prop $st.pinming @('service')
        Add-Line $d.Lines $(if ($pms -eq 'Running') { 'ok' } else { 'bad' }) "PMNetService: $(if ($pms) { $pms } else { '未找到' })"
        $procs = @(Get-Prop $st.pinming @('processes'))
        if ($procs.Count -gt 0) {
            foreach ($pr in $procs) {
                Add-Line $d.Lines 'info' ("  进程 {0}  PID {1}  内存 {2} KB" -f (Get-Prop $pr @('name')), (Get-Prop $pr @('pid')), (Get-Prop $pr @('memKB')))
            }
        } else {
            Add-Line $d.Lines 'warn' '未看到 PMNetService / PMNetServer 进程'
        }
        $listen = @(Get-Prop $st.pinming @('listen'))
        if ($listen.Count -gt 0) {
            foreach ($ln in $listen) { Add-Line $d.Lines 'info' "  监听 $ln" }
        }
        $lb80 = [bool](Get-Prop $st.pinming @('loopback7800'))
        $lb99 = [bool](Get-Prop $st.pinming @('loopback7799'))
        Add-Line $d.Lines $(if ($lb80) { 'ok' } else { 'bad' }) ("锁主机本机 127.0.0.1:7800 => " + $lb80)
        Add-Line $d.Lines $(if ($lb99) { 'ok' } else { 'warn' }) ("锁主机本机 127.0.0.1:7799 => " + $lb99)
        $fw = Get-Prop $st.firewall @('ztProfile')
        if ($fw) {
            $fk = if ($fw -match 'Private|专用') { 'ok' } else { 'warn' }
            Add-Line $d.Lines $fk "对端 ZeroTier 网卡网络类别: $fw"
        }
    } else {
        Add-Line $d.Lines 'warn' '没有 Agent /status，只能从本机侧做黑盒判断：'
        if ($d.Ping.Ok -and $d.TcpLock) {
            Add-Line $d.Lines 'ok' 'ping 通且 7800 通 → 对端 ZeroTier 和网络锁服务都在工作'
        } elseif ($d.Ping.Ok -and -not $d.TcpLock) {
            Add-Line $d.Lines 'bad' 'ping 通但 7800 不通 → 多半是 PMNetService 没监听，或对端防火墙拦了 7800'
        } elseif (-not $d.Ping.Ok) {
            Add-Line $d.Lines 'bad' 'ping 不通 → 先修 ZeroTier，再查锁服务'
        }
        Add-Line $d.Lines 'info' '要看对端内部状态：Agent 窗口开着仍不通时，先运行 agent\放行7810防火墙.cmd'
    }

    Add-Line $d.Lines 'title' ''
    Add-Line $d.Lines 'title' '======== 远程读锁 ========'
    $info = $d.LockInfo
    if ($info -and $info._pmagent -and -not $info.error -and ($info.lockNumber -or $info.softwares)) {
        $lockNo = [string]$info.lockNumber
        $hw = [string](Get-Prop $info @('hardwareId', 'HardwareId'))
        $co = [string](Get-Prop $info @('company'))
        if ($lockNo) { Add-Line $d.Lines 'ok' "加密锁号：$lockNo" }
        if ($hw) { Add-Line $d.Lines 'ok' "硬件编号：$hw" }
        if ($co) { Add-Line $d.Lines 'info' "公司：$co" }
        $src = [string](Get-Prop $info @('source'))
        $note = [string](Get-Prop $info @('note'))
        if ($src -match 'log') { Add-Line $d.Lines 'ok' '来源：锁主机服务日志（申请Token记录）' }
        if ($note) { Add-Line $d.Lines 'info' $note }
        if ($localAuth) {
            Add-Line $d.Lines 'ok' ("总数/到期来自本机读锁明文（读锁时间 {0}）：{1}" -f $localAuth.Time, $localAuth.Path)
            Add-Line $d.Lines 'info' '授权有变动时，用「日志占用」里的[运行读锁工具]重新读一次锁即可更新。'
        } elseif ($d.LockInfo -and $d.LockInfo._pmagent) {
            Add-Line $d.Lines 'warn' '未找到本机读锁明文（RockTool\error.log），总数/到期为空。'
            Add-Line $d.Lines 'info' '先运行官方读锁工具 ReadLock.exe 读一次锁（锁主机 IP:7800），再点检测。'
        }
        # 实时在线：Agent v1.4.5 起返回锁服务端口的已建立 TCP 连接（真实客户端 IP，断开即消失）
        $liveObj = Get-Prop $info @('liveOnline')
        if ($liveObj) {
            $liveClients = @($(Get-Prop $liveObj @('clients')))
            if ($liveClients.Count -gt 0) {
                Add-Line $d.Lines 'ok' ("实时在线（锁服务TCP连接）：{0} 台" -f $liveClients.Count)
                foreach ($lc in $liveClients) {
                    if (-not $lc) { continue }
                    $lip = Get-Prop $lc @('ip')
                    $lm = Get-Prop $lc @('machine')
                    $lcn = Get-Prop $lc @('conns')
                    Add-Line $d.Lines 'info' ("      {0}  {1}  连接数 {2}" -f $lip, $lm, $lcn)
                }
            } else {
                Add-Line $d.Lines 'info' '实时在线：当前无客户端与锁服务保持TCP连接'
            }
        }
        $softs = @($info.softwares)
        Add-Line $d.Lines 'title' '加密锁软件授权信息：'
        $i = 1
        foreach ($s in $softs) {
            $sid = [string](Get-Prop $s @('softId'))
            $sn = [string](Get-Prop $s @('softName'))
            if (-not $sn) { $sn = Get-SoftName $sid }
            $used = Get-Prop $s @('used')
            $total = Get-Prop $s @('total')
            $exp = Get-Prop $s @('expire')
            $clients = @($(Get-Prop $s @('clients')))
            $nodeTxt = ''
            if ($null -ne $used -or $null -ne $total) { $nodeTxt = "  已用/总数: $used/$total" }
            $expTxt = if ($exp) { "  到期: $exp" } else { '' }
            $kind = 'info'
            if ($total -and $used -and ([int]$used -ge [int]$total)) { $kind = 'bad' }
            Add-Line $d.Lines $kind ("  {0}. {1}  (ID {2}){3}{4}" -f $i, $sn, $sid, $nodeTxt, $expTxt)
            foreach ($c in $clients) {
                if (-not $c) { continue }
                $cip = Get-Prop $c @('ip')
                $cm = Get-Prop $c @('machine')
                $cla = Get-Prop $c @('lastActive')
                Add-Line $d.Lines 'info' ("      在线: {0}  {1}  {2}" -f $cip, $cm, $cla)
            }
            $i++
        }
        if ($softs.Count -eq 0) { Add-Line $d.Lines 'warn' 'Agent 已连通，但授权列表为空' }
    } elseif ($info -and $info.error) {
        Add-Line $d.Lines 'warn' "Agent 已连通，读锁返回: $($info.error)"
        if ($d.HttpLock.Ok) { Add-Line $d.Lines 'info' '7800 服务是开的。读锁明细取决于锁是否插好、是否被服务独占。' }
    } elseif ($d.HttpLock.Ok) {
        Add-Line $d.Lines 'warn' '网络锁服务已开启，但读不到授权明细。'
        Add-Line $d.Lines 'info' '7800 对外是加密接口，本工具不解密。请在锁主机启动只读 Agent 后重新检测。'
    } else {
        Add-Line $d.Lines 'bad' '未读到锁信息。'
    }

    # 分层结论
    if (-not $zt.Installed -or -not $zt.ServiceRunning) {
        $d.LevelZt = 'bad'; $d.SummaryZt = '本机 ZeroTier 未运行'
    } elseif ($zt.State -and $zt.State -ne 'ONLINE') {
        $d.LevelZt = 'warn'; $d.SummaryZt = "本机状态 $($zt.State)"
    } elseif (-not $d.Ping.Ok -and -not $d.TcpLock -and -not $d.TcpAgent) {
        $d.LevelZt = 'bad'; $d.SummaryZt = '本机在线，对端 ping 不通'
    } elseif (-not $d.Ping.Ok) {
        $d.LevelZt = 'ok'; $d.SummaryZt = '端口已通（ping 被拦，可忽略）'
    } else {
        $d.LevelZt = 'ok'; $d.SummaryZt = "通路正常  $($d.Ping.Detail)"
    }
    if (-not $d.SameLan -and $zt.Ips.Count -gt 0) {
        if ($d.LevelZt -eq 'ok') { $d.LevelZt = 'warn' }
        if ($d.SummaryZt -notmatch '网段') { $d.SummaryZt += '（网段可能不一致）' }
    }

    if ($d.HttpLock.Ok -or $d.TcpLock) {
        $d.LevelRun = 'ok'
        $d.SummaryRun = "网络锁 :$lockPort 已开启"
        if (-not $d.TcpAgent) { $d.SummaryRun += '；Agent 端口被拦或未开' }
        elseif ($d.AgentStatus) {
            $pms = Get-Prop $d.AgentStatus.pinming @('service')
            if ($pms -and $pms -ne 'Running') { $d.LevelRun = 'warn'; $d.SummaryRun = "7800 通，但 PMNetService=$pms" }
        }
    } elseif ($d.Ping.Ok) {
        $d.LevelRun = 'bad'; $d.SummaryRun = ":$lockPort 无响应"
    } else {
        $d.LevelRun = 'bad'; $d.SummaryRun = '网络未通，尚未测到服务'
    }

    $softCount = 0
    if ($info -and $info.softwares) { $softCount = @($info.softwares).Count }
    if ($info -and ($info.lockNumber -or $softCount -gt 0)) {
        $d.LevelLock = 'ok'
        if ($info.lockNumber) { $d.SummaryLock = "$($info.lockNumber)  授权 $softCount 项" }
        elseif ([string]$info.source -match 'log') { $d.SummaryLock = "服务日志 $softCount 项" }
        else { $d.SummaryLock = "授权 $softCount 项" }
    } elseif ($d.TcpAgent -and $agentVerOld) {
        $d.LevelLock = 'warn'; $d.SummaryLock = 'Agent 版本过旧，请更新锁主机 Agent'
    } elseif ($info -and $info.error) {
        $d.LevelLock = 'warn'; $d.SummaryLock = 'Agent 已通，锁被服务占用'
    } elseif ($d.TcpAgent) {
        $d.LevelLock = 'warn'; $d.SummaryLock = 'Agent 已通，尚无授权明细'
    } elseif ($d.HttpLock.Ok) {
        $d.LevelLock = 'warn'; $d.SummaryLock = '服务开着，明细需 Agent'
    } else {
        $d.LevelLock = 'bad'; $d.SummaryLock = '未读到锁'
    }

    $bits = @()
    if ($d.LevelZt -eq 'bad') { $bits += $d.SummaryZt }
    elseif ($d.LevelRun -eq 'bad') { $bits += $d.SummaryRun }
    elseif ($d.LevelLock -eq 'warn' -or $d.LevelLock -eq 'bad') { $bits += $d.SummaryLock }
    else { $bits += '网络、锁服务、读锁均正常' }
    $d.Conclusion = ($bits -join '；') + '。'
    Add-Line $d.Lines 'title' ''
    Add-Line $d.Lines 'title' '======== 结论 ========'
    $ck = if ($d.LevelZt -eq 'bad' -or $d.LevelRun -eq 'bad') { 'bad' } elseif ($d.LevelLock -ne 'ok') { 'warn' } else { 'ok' }
    Add-Line $d.Lines $ck $d.Conclusion
    return $d
}

if ($SelfTest) {
    $r = Invoke-Diagnose -ip $HostIp -lockPort $LockPort -agentPort $AgentPort
    $r.Lines | ForEach-Object { Write-Host $_.Text }
    Write-Host ''
    Write-Host ("结论: " + $r.Conclusion)
    return
}

# ---------------------------------------------------------------------------
# 界面
# ---------------------------------------------------------------------------
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()

$saved = Read-AppConfig
if ($saved) {
    if ($HostIp -eq '192.168.42.41' -and $saved.hostIp) { $HostIp = [string]$saved.hostIp }
    if ($LockPort -eq 7800 -and $saved.lockPort) { $LockPort = [int]$saved.lockPort }
    if ($AgentPort -eq 7810 -and $saved.agentPort) { $AgentPort = [int]$saved.agentPort }
}

$script:ColorOk = [Drawing.Color]::FromArgb(22, 163, 74)
$script:ColorWarn = [Drawing.Color]::FromArgb(217, 119, 6)
$script:ColorBad = [Drawing.Color]::FromArgb(220, 38, 38)
$script:ColorInfo = [Drawing.Color]::FromArgb(37, 99, 235)
$script:ColorMuted = [Drawing.Color]::FromArgb(100, 116, 139)
$script:ColorTitle = [Drawing.Color]::FromArgb(15, 23, 42)

function Get-LevelColor([string]$level) {
    switch ($level) {
        'ok' { return $script:ColorOk }
        'warn' { return $script:ColorWarn }
        'bad' { return $script:ColorBad }
        default { return $script:ColorMuted }
    }
}
function Get-LevelDot([string]$level) {
    switch ($level) {
        'ok' { return '● 正常' }
        'warn' { return '● 注意' }
        'bad' { return '● 异常' }
        default { return '○ 未测' }
    }
}

$form = New-Object Windows.Forms.Form
$form.Text = '品茗远程协助诊断'
$form.StartPosition = 'CenterScreen'
$form.Size = New-Object Drawing.Size(1040, 740)
$form.MinimumSize = New-Object Drawing.Size(900, 600)
$form.Font = New-Object Drawing.Font('Microsoft YaHei UI', 9)
$form.BackColor = [Drawing.Color]::FromArgb(245, 247, 250)

$lblHost = New-Object Windows.Forms.Label
$lblHost.Text = '锁主机'
$lblHost.Location = New-Object Drawing.Point(14, 16)
$lblHost.AutoSize = $true
$form.Controls.Add($lblHost)

$txtHost = New-Object Windows.Forms.TextBox
$txtHost.Location = New-Object Drawing.Point(64, 13)
$txtHost.Size = New-Object Drawing.Size(150, 25)
$txtHost.Text = $HostIp
$form.Controls.Add($txtHost)

$lblLp = New-Object Windows.Forms.Label
$lblLp.Text = '锁端口'
$lblLp.Location = New-Object Drawing.Point(222, 16)
$lblLp.AutoSize = $true
$form.Controls.Add($lblLp)

$txtLockPort = New-Object Windows.Forms.TextBox
$txtLockPort.Location = New-Object Drawing.Point(272, 13)
$txtLockPort.Size = New-Object Drawing.Size(52, 25)
$txtLockPort.Text = "$LockPort"
$form.Controls.Add($txtLockPort)

$lblAp = New-Object Windows.Forms.Label
$lblAp.Text = 'Agent'
$lblAp.Location = New-Object Drawing.Point(332, 16)
$lblAp.AutoSize = $true
$form.Controls.Add($lblAp)

$txtAgentPort = New-Object Windows.Forms.TextBox
$txtAgentPort.Location = New-Object Drawing.Point(380, 13)
$txtAgentPort.Size = New-Object Drawing.Size(52, 25)
$txtAgentPort.Text = "$AgentPort"
$form.Controls.Add($txtAgentPort)

$btnGo = New-Object Windows.Forms.Button
$btnGo.Text = '开始检测'
$btnGo.Location = New-Object Drawing.Point(446, 11)
$btnGo.Size = New-Object Drawing.Size(92, 28)
$btnGo.BackColor = [Drawing.Color]::FromArgb(37, 99, 235)
$btnGo.ForeColor = [Drawing.Color]::White
$btnGo.FlatStyle = 'Flat'
$form.Controls.Add($btnGo)

$btnCopy = New-Object Windows.Forms.Button
$btnCopy.Text = '复制报告'
$btnCopy.Location = New-Object Drawing.Point(544, 11)
$btnCopy.Size = New-Object Drawing.Size(84, 28)
$form.Controls.Add($btnCopy)

$btnLog = New-Object Windows.Forms.Button
$btnLog.Text = '日志占用'
$btnLog.Location = New-Object Drawing.Point(634, 11)
$btnLog.Size = New-Object Drawing.Size(84, 28)
$form.Controls.Add($btnLog)

$chkAuto = New-Object Windows.Forms.CheckBox
$chkAuto.Text = '自动(30秒)'
$chkAuto.Location = New-Object Drawing.Point(728, 15)
$chkAuto.AutoSize = $true
$form.Controls.Add($chkAuto)

function New-StatusCard([int]$x, [string]$title) {
    $panel = New-Object Windows.Forms.Panel
    $panel.Location = New-Object Drawing.Point($x, 50)
    $panel.Size = New-Object Drawing.Size(328, 96)
    $panel.BackColor = [Drawing.Color]::White
    $panel.Anchor = 'Top,Left'
    $bar = New-Object Windows.Forms.Panel
    $bar.Location = New-Object Drawing.Point(0, 0)
    $bar.Size = New-Object Drawing.Size(6, 96)
    $bar.BackColor = $script:ColorMuted
    $panel.Controls.Add($bar)
    $t = New-Object Windows.Forms.Label
    $t.Text = $title
    $t.Location = New-Object Drawing.Point(16, 8)
    $t.AutoSize = $true
    $t.ForeColor = $script:ColorMuted
    $panel.Controls.Add($t)
    $dot = New-Object Windows.Forms.Label
    $dot.Text = '○ 未测'
    $dot.Location = New-Object Drawing.Point(16, 30)
    $dot.AutoSize = $true
    $dot.Font = New-Object Drawing.Font('Microsoft YaHei UI', 11, [Drawing.FontStyle]::Bold)
    $dot.ForeColor = $script:ColorMuted
    $panel.Controls.Add($dot)
    $body = New-Object Windows.Forms.Label
    $body.Text = '点「开始检测」'
    $body.Location = New-Object Drawing.Point(16, 58)
    $body.Size = New-Object Drawing.Size(300, 32)
    $body.ForeColor = $script:ColorTitle
    $panel.Controls.Add($body)
    $form.Controls.Add($panel)
    return [pscustomobject]@{ Panel = $panel; Bar = $bar; Dot = $dot; Body = $body }
}

$cardZt = New-StatusCard 14 'ZeroTier 网络'
$cardRun = New-StatusCard 352 '运行状态'
$cardLock = New-StatusCard 690 '远程读锁'
$cardLock.Panel.Anchor = 'Top,Left,Right'

$tabs = New-Object Windows.Forms.TabControl
$tabs.Location = New-Object Drawing.Point(14, 156)
$tabs.Size = New-Object Drawing.Size(996, 508)
$tabs.Anchor = 'Top,Bottom,Left,Right'
$form.Controls.Add($tabs)

$tabLog = New-Object Windows.Forms.TabPage
$tabLog.Text = '检测日志'
$tabs.TabPages.Add($tabLog)

$tabAuth = New-Object Windows.Forms.TabPage
$tabAuth.Text = '授权明细'
$tabs.TabPages.Add($tabAuth)

$log = New-Object Windows.Forms.RichTextBox
$log.Dock = 'Fill'
$log.ReadOnly = $true
$log.BackColor = [Drawing.Color]::White
$log.Font = New-Object Drawing.Font('Consolas', 9)
$log.HideSelection = $false
$tabLog.Controls.Add($log)

# 授权明细：树状图，样式对齐官方面板（软件(已用/总数) -> IP(机器名)）
$tree = New-Object Windows.Forms.TreeView
$tree.Dock = 'Fill'
$tree.Font = New-Object Drawing.Font('Microsoft YaHei', 9.5)
$tree.ShowLines = $true
$tree.HideSelection = $false
$tabAuth.Controls.Add($tree)

$status = New-Object Windows.Forms.StatusStrip
$statusLabel = New-Object Windows.Forms.ToolStripStatusLabel
$statusLabel.Text = '就绪。本工具只做连通与只读查询，不修改品茗配置。'
[void]$status.Items.Add($statusLabel)
$form.Controls.Add($status)

$timer = New-Object Windows.Forms.Timer
$timer.Interval = 30000
$script:Busy = $false
$script:LastResult = $null

function Set-Card($card, [string]$level, [string]$summary) {
    $c = Get-LevelColor $level
    $card.Bar.BackColor = $c
    $card.Dot.ForeColor = $c
    $card.Dot.Text = Get-LevelDot $level
    $card.Body.Text = $summary
}

function Write-LogFromResult($result) {
    $log.Clear()
    foreach ($ln in $result.Lines) {
        switch ($ln.Kind) {
            'ok' { $c = $script:ColorOk }
            'warn' { $c = $script:ColorWarn }
            'bad' { $c = $script:ColorBad }
            'title' { $c = $script:ColorTitle }
            default { $c = $script:ColorInfo }
        }
        $log.SelectionStart = $log.TextLength
        $log.SelectionColor = $c
        $log.AppendText($ln.Text + "`r`n")
    }
    $log.SelectionStart = 0
    $log.ScrollToCaret()
}

function Write-AuthList($info) {
    $tree.BeginUpdate()
    $tree.Nodes.Clear()
    $rows = @()
    if ($info -and $info.softwares) { $rows = @($info.softwares) }
    if ($rows.Count -eq 0) {
        $msg = '暂无授权明细'
        if ($info -and $info.error) { $msg = [string]$info.error }
        elseif ($info) { $msg = 'Agent 已连通，但没有授权明细（锁被服务占用，或读锁未返回列表）' }
        else { $msg = 'Agent 端口通，但 /lockinfo 没有数据' }
        $n = $tree.Nodes.Add($msg)
        $n.ForeColor = $script:ColorWarn
        $tree.EndUpdate()
        return
    }

    # 机器名(大写) -> 实时连接 IP。日志会话没有 IP，靠实时连接名单反查补上。
    $ipByMachine = @{}
    $liveObj = Get-Prop $info @('liveOnline')
    if ($liveObj) {
        foreach ($lc in @($(Get-Prop $liveObj @('clients')))) {
            if (-not $lc) { continue }
            $lm = [string](Get-Prop $lc @('machine'))
            $lip = [string](Get-Prop $lc @('ip'))
            if ($lm -and $lip -and -not $ipByMachine.ContainsKey($lm.ToUpperInvariant())) {
                $ipByMachine[$lm.ToUpperInvariant()] = $lip
            }
        }
    }

    $lockNo = ''
    if ($info.lockNumber) { $lockNo = [string]$info.lockNumber }
    $rootText = if ($lockNo) { "软件授权($lockNo)" } else { '软件授权' }
    $root = $tree.Nodes.Add($rootText)
    $root.NodeFont = New-Object Drawing.Font($tree.Font, [Drawing.FontStyle]::Bold)

    foreach ($s in $rows) {
        $sid = [string](Get-Prop $s @('softId'))
        $sn = [string](Get-Prop $s @('softName'))
        if (-not $sn) { $sn = Get-SoftName $sid }
        $used = Get-Prop $s @('used')
        $total = Get-Prop $s @('total')
        $exp = [string](Get-Prop $s @('expire'))
        $clients = @($(Get-Prop $s @('clients')))
        $txt = "$sn($used/$total)"
        if ($exp -and $exp -ne '永久') { $txt += "  到期 $exp" }
        $node = $root.Nodes.Add($txt)
        if ($total -and $used -and ([int]$used -ge [int]$total)) { $node.ForeColor = $script:ColorBad }
        foreach ($c in $clients) {
            if (-not $c) { continue }
            $cm = [string](Get-Prop $c @('machine'))
            $cip = [string](Get-Prop $c @('ip'))
            if (-not $cip -and $cm -and $ipByMachine.ContainsKey($cm.ToUpperInvariant())) {
                $cip = $ipByMachine[$cm.ToUpperInvariant()]
            }
            $leaf = if ($cip -and $cm) { "$cip($cm)" } elseif ($cip) { $cip } else { $cm }
            if ($leaf) { [void]$node.Nodes.Add($leaf) }
        }
    }
    $tree.ExpandAll()
    if ($tree.Nodes.Count -gt 0) { $tree.Nodes[0].EnsureVisible() }
    $tree.EndUpdate()
}

function Invoke-UiDiagnose {
    if ($script:Busy) { return }
    $ip = $txtHost.Text.Trim()
    $lp = 0; $ap = 0
    if (-not [int]::TryParse($txtLockPort.Text.Trim(), [ref]$lp)) { $statusLabel.Text = '锁端口必须是数字'; return }
    if (-not [int]::TryParse($txtAgentPort.Text.Trim(), [ref]$ap)) { $statusLabel.Text = 'Agent 端口必须是数字'; return }
    if (-not $ip) { $statusLabel.Text = '请填写锁主机地址'; return }

    $script:Busy = $true
    $btnGo.Enabled = $false
    $statusLabel.Text = "正在检测 $ip ..."
    $form.UseWaitCursor = $true
    [Windows.Forms.Application]::DoEvents()
    try {
        $r = Invoke-Diagnose -ip $ip -lockPort $lp -agentPort $ap
        $script:LastResult = $r
        Write-LogFromResult $r
        Write-AuthList $r.LockInfo
        Set-Card $cardZt $r.LevelZt $r.SummaryZt
        Set-Card $cardRun $r.LevelRun $r.SummaryRun
        Set-Card $cardLock $r.LevelLock $r.SummaryLock
        $statusLabel.Text = ("{0}  |  {1}" -f $r.Time.ToString('HH:mm:ss'), $r.Conclusion)
        $shown = 0
        if ($r.LockInfo -and $r.LockInfo.softwares) { $shown = @($r.LockInfo.softwares).Count }
        if ($shown -gt 0) { $tabs.SelectedTab = $tabAuth }
        Save-AppConfig $ip $lp $ap
    } catch {
        $statusLabel.Text = '检测失败: ' + $_.Exception.Message
        Set-Card $cardZt 'bad' $_.Exception.Message
    } finally {
        $script:Busy = $false
        $btnGo.Enabled = $true
        $form.UseWaitCursor = $false
    }
}

$btnGo.Add_Click({ Invoke-UiDiagnose })
$chkAuto.Add_CheckedChanged({ if ($chkAuto.Checked) { $timer.Start() } else { $timer.Stop() } })
$timer.Add_Tick({ Invoke-UiDiagnose })

$btnCopy.Add_Click({
        if ($log.Text) {
            [Windows.Forms.Clipboard]::SetText($log.Text)
            $statusLabel.Text = '检测日志已复制到剪贴板'
        }
    })

$btnLog.Add_Click({
        $mon = Join-Path $PSScriptRoot 'PinmingLockMonitor.ps1'
        if (Test-Path $mon) {
            Start-Process -FilePath 'powershell.exe' -ArgumentList @('-STA', '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $mon)
        } else {
            $statusLabel.Text = '找不到 PinmingLockMonitor.ps1'
        }
    })

$form.Add_FormClosed({
        $timer.Stop()
        Save-AppConfig $txtHost.Text.Trim() ([int]$txtLockPort.Text) ([int]$txtAgentPort.Text)
    })

$form.Add_Shown({ Invoke-UiDiagnose })
[void]$form.ShowDialog()
$timer.Stop()
$timer.Dispose()
