<#
  PinmingLockAgent.ps1
  运行位置：锁主机（插锁、装了品茗网络锁服务的那台）
  作用：常驻后台，在进程内读取品茗网络锁的“明文”信息（锁号 / 各软件 已用-总数 / 在线客户端），
        并通过一个只读 HTTP 端口（默认 7810）以统一 JSON 暴露，供你电脑上的监控界面经 ZeroTier 远程读取。

  只读：只加载品茗自带的托管 DLL 并调用其读锁方法，不修改任何品茗文件、配置或服务。

  启动（建议以管理员身份运行 PowerShell，HttpListener 绑定所有网卡需要权限）：
    powershell -ExecutionPolicy Bypass -File .\PinmingLockAgent.ps1
  可选参数：
    -InstallDir 'D:\品茗软件\品茗网络锁V2.2'   品茗网络锁安装目录
    -Port 7810                                  只读 HTTP 端口
    -BindHost '+'                               绑定主机（'+' 全部网卡，需管理员；也可填 ZeroTier IP）

  访问：
    http://<锁主机ZeroTierIP>:7810/lockinfo     返回统一 JSON
    http://<锁主机ZeroTierIP>:7810/health       健康检查
    http://<锁主机ZeroTierIP>:7810/status       锁主机运行状态（ZeroTier / 服务 / 端口）
#>

[CmdletBinding()]
param(
    [string]$InstallDir = 'D:\品茗软件\品茗网络锁V2.2',
    [int]$Port = 7810,
    [string]$BindHost = '+',
    [int]$OnlineWindowMinutes = 30,  # 会话模型：登录后多少分钟内且未被判定“不在线”即算在线
    [switch]$TestLog   # 只解析一次日志并打印 /lockinfo JSON，不启动 HTTP 服务（现场排查用）
)

# 品茗 DLL 为 32 位(x86)，读锁控件还需要 STA。64 位或非 STA 时自动重启。
$need32 = [Environment]::Is64BitProcess
$needSta = ([Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA')
if ($need32 -or $needSta) {
    $ps32 = Join-Path $env:WINDIR 'SysWOW64\WindowsPowerShell\v1.0\powershell.exe'
    if (Test-Path $ps32) {
        Write-Host "改用 32 位 STA 重新运行 Agent (64位=$need32, 非STA=$needSta)..." -ForegroundColor Yellow
        $argv32 = @('-NoProfile', '-Sta', '-ExecutionPolicy', 'Bypass', '-File', $PSCommandPath,
            '-InstallDir', $InstallDir, '-Port', "$Port", '-BindHost', $BindHost,
            '-OnlineWindowMinutes', "$OnlineWindowMinutes")
        if ($TestLog) { $argv32 += '-TestLog' }
        & $ps32 @argv32
        exit $LASTEXITCODE
    } else {
        Write-Host '警告：找不到 32 位 PowerShell，加载 x86 DLL 可能失败。' -ForegroundColor Red
    }
}

Set-StrictMode -Off
$ErrorActionPreference = 'Continue'
$script:AgentVer = '1.4.11'
$script:OnlineWindowMinutes = $OnlineWindowMinutes

$script:DllDir = Join-Path $InstallDir 'CommonDll'
$script:Loaded = $false
$script:WorkingCall = $null   # 记录首次成功的 类型.方法

# 已由 probe-managed.ps1 确认：读锁走 DogManager
#   实例：静态工厂 NetLockInstance() / CtrlLockInstance()
#   数据：GetAllLockInfo(int readFromLock) 返回 JSON 字符串（1=从锁实时读，0=读缓存）
#   锁号：GetLockCode()；公司：GetCompanyName()

function Initialize-Assemblies {
    if ($script:Loaded) { return }
    if (-not (Test-Path $script:DllDir)) { throw "找不到品茗 DLL 目录: $script:DllDir" }
    $env:PATH = "$script:DllDir;$env:PATH"
    $resolve = {
        param($s, $e)
        $name = ($e.Name -split ',')[0]
        $cand = Join-Path $script:DllDir "$name.dll"
        if (Test-Path $cand) { return [System.Reflection.Assembly]::LoadFrom($cand) }
        return $null
    }
    [System.AppDomain]::CurrentDomain.add_AssemblyResolve($resolve)
    Add-Type -Path (Join-Path $script:DllDir 'Newtonsoft.Json.dll') -ErrorAction SilentlyContinue
    foreach ($d in 'PMSoft.Common.dll', 'PMSoft.CloudCommon.Model.dll', 'PMSoft.NetServer.Lib.dll', 'PMSoft.NetServer.Bll.dll') {
        $p = Join-Path $script:DllDir $d
        if (Test-Path $p) { [void][System.Reflection.Assembly]::LoadFrom($p) }
    }
    $script:Loaded = $true
}

function Find-Type([string]$name) {
    foreach ($asm in [System.AppDomain]::CurrentDomain.GetAssemblies()) {
        $t = $null
        try { $t = $asm.GetTypes() | Where-Object { $_ -and $_.Name -eq $name } | Select-Object -First 1 } catch { }
        if ($t) { return $t }
    }
    return $null
}

$script:FlagsAll = [System.Reflection.BindingFlags]'Public,NonPublic,Instance,Static'

# 通过静态工厂拿到已初始化的 DogManager 实例（普通构造函数拿到的实例未初始化，读不出数据）
function Get-DogManager {
    $t = Find-Type 'DogManager'
    if (-not $t) { throw 'DogManager 类型未找到' }
    foreach ($fn in 'NetLockInstance', 'CtrlLockInstance') {
        $mf = $t.GetMethods($script:FlagsAll) | Where-Object { $_.Name -eq $fn -and $_.IsStatic -and $_.GetParameters().Count -eq 0 } | Select-Object -First 1
        if ($mf) { try { $o = $mf.Invoke($null, @()); if ($o) { return $o } } catch { } }
    }
    $ctor0 = $t.GetConstructors($script:FlagsAll) | Where-Object { $_.GetParameters().Count -eq 0 } | Select-Object -First 1
    if ($ctor0) { try { return $ctor0.Invoke(@()) } catch { } }
    throw '无法获得 DogManager 实例'
}

function Invoke-InstMethod($obj, [string]$name) {
    $argv = @()
    if ($args.Count -gt 0) { $argv = @($args) }
    if ($null -eq $obj) { return $null }
    $argc = $argv.Count
    $cands = @($obj.GetType().GetMethods($script:FlagsAll) | Where-Object { $_.Name -eq $name -and $_.GetParameters().Count -eq $argc })
    foreach ($m in $cands) {
        try {
            $ps = $m.GetParameters()
            $fixed = New-Object object[] $argc
            for ($i = 0; $i -lt $argc; $i++) {
                $want = $ps[$i].ParameterType
                $val = $argv[$i]
                if ($null -eq $val) { $fixed[$i] = $null }
                elseif ($want.IsInstanceOfType($val)) { $fixed[$i] = $val }
                elseif ($want -eq [bool]) { $fixed[$i] = [bool][int]$val }
                elseif ($want -eq [int] -or $want -eq [int32]) { $fixed[$i] = [int]$val }
                else { $fixed[$i] = [Convert]::ChangeType($val, $want) }
            }
            return $m.Invoke($obj, $fixed)
        } catch { }
    }
    return $null
}

function Get-SoftIdMapFromIni {
    $map = @{}
    $ini = Join-Path $InstallDir 'ServerConfig.ini'
    if (-not (Test-Path -LiteralPath $ini)) { return $map }
    $in = $false
    $lines = @()
    try { $lines = [IO.File]::ReadAllLines($ini, [Text.Encoding]::Default) } catch { try { $lines = Get-Content -LiteralPath $ini } catch { return $map } }
    foreach ($line in $lines) {
        if ($line -match '^\[SoftId\]') { $in = $true; continue }
        if ($line -match '^\[') { $in = $false; continue }
        if ($in -and $line -match '^\s*(\d+)\s*=\s*(.+)$') { $map[$Matches[1]] = $Matches[2].Trim() }
    }
    return $map
}

# 读服务端读锁明文 CommonDll\error.log，拿每个 softId 的授权节点数(total)与到期日。
# 明文格式： "Item":"True||PMS-N00001|10000001|softId,节点数,到期日;...|明细段"
# 文件很大(可达十几MB)且持续增长，只读尾部一段，取最后一条 Item。
function Get-AuthFromErrorLog {
    $path = Join-Path $InstallDir 'CommonDll\error.log'
    if (-not (Test-Path -LiteralPath $path)) { return $null }
    $rx = [regex]'"Item"\s*:\s*"(?<item>True\|\|[^"]*)"'

    # 授权行只在服务启动/读锁时写一次，error.log 又一直在涨（可到几十MB），
    # 先读尾部快路径；尾部没有就整文件搜（上限 64MB），取最后一条。
    $text = $null
    try {
        $fs = [IO.File]::Open($path, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite)
        try {
            $tail = 262144L
            if ($fs.Length -gt $tail) { [void]$fs.Seek(-$tail, [IO.SeekOrigin]::End) }
            $sr = New-Object IO.StreamReader($fs, [Text.Encoding]::Default)
            $text = $sr.ReadToEnd()
            $sr.Close()
        } finally { $fs.Close() }
    } catch { }
    if (-not $text -or -not $rx.IsMatch($text)) {
        $full = $null
        try {
            $fi = New-Object IO.FileInfo($path)
            if ($fi.Length -le 64MB) { $full = Read-TextShared $path ([Text.Encoding]::Default) }
        } catch { }
        if ($full) { $text = $full }
    }
    if (-not $text) { return $null }

    $ms = $rx.Matches($text)
    if ($ms.Count -eq 0) { return $null }
    $item = $ms[$ms.Count - 1].Groups['item'].Value
    $parts = $item.Split('|')

    $lockIdx = -1
    for ($i = 0; $i -lt $parts.Count; $i++) {
        if ($parts[$i] -match '^PMS-') { $lockIdx = $i; break }
    }
    if ($lockIdx -lt 0) { return $null }

    $lockCode = $parts[$lockIdx]
    $hardware = ''
    if ($lockIdx + 1 -lt $parts.Count) { $hardware = $parts[$lockIdx + 1] }
    $authSeg = ''
    if ($lockIdx + 2 -lt $parts.Count) { $authSeg = $parts[$lockIdx + 2] }

    $auth = @{}
    foreach ($entry in ($authSeg -split ';')) {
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
    return @{ LockCode = $lockCode; Hardware = $hardware; Auth = $auth }
}

function ConvertFrom-AllSoft($allSoft) {
    $softs = New-Object System.Collections.Generic.List[object]
    if ($null -eq $allSoft) { return $softs }
    $obj = $allSoft
    if ($allSoft -is [string]) {
        $s = $allSoft.Trim()
        if ($s.StartsWith('{') -or $s.StartsWith('[')) { try { $obj = $s | ConvertFrom-Json } catch { $obj = $allSoft } }
    }
    $names = Get-SoftIdMapFromIni
    function Add-SoftId([string]$id, [string]$nm) {
        if (-not $id) { return }
        if (-not $nm -and $names.ContainsKey($id)) { $nm = $names[$id] }
        $softs.Add([pscustomobject]@{
            softId = $id; softName = $nm; total = $null; used = $null; expire = $null; clients = @()
        }) | Out-Null
    }
    if ($obj -is [pscustomobject] -and -not (Test-IsEnum $obj)) {
        $hit = $false
        foreach ($pp in $obj.PSObject.Properties) {
            if ($pp.Name -match '^\d+$') { Add-SoftId $pp.Name ([string]$pp.Value); $hit = $true }
        }
        if ($hit) { return $softs }
    }
    foreach ($it in @($obj)) {
        if ($null -eq $it) { continue }
        if ($it -is [int] -or $it -is [long] -or ($it -is [string] -and "$it" -match '^\d+$')) {
            Add-SoftId ([string][int]$it) ''
        } elseif ($it -is [pscustomobject]) {
            $sid = [string](Get-Prop $it @('SoftId','SoftID','soft_id','Id','id'))
            $sn = [string](Get-Prop $it @('SoftName','soft_name','Name','name'))
            Add-SoftId $sid $sn
        } else {
            $s = [string]$it
            if ($s -match '(\d+)') { Add-SoftId $Matches[1] '' }
        }
    }
    return $softs
}

# 兼容老版 PowerShell：只用 ArrayList / 哈希表 / 普通数组，不把泛型 List 挂在返回对象上
function ConvertTo-LogTime([string]$s) {
    $t = [datetime]::MinValue
    try { $t = [datetime]::ParseExact($s, 'yyyy-MM-dd HH:mm:ss', [Globalization.CultureInfo]::InvariantCulture) } catch { }
    return $t
}

# 会话模型：以 (softId | 客户端硬件ID | 进程pss) 为一个会话。
#   token/login 事件 => 会话登录；offline 事件(用户不在线) => 会话已结束。
# 在线判定：连接信号只加分、不一票否决（实测客户端是间歇轮询，
#   快照瞬间没有连接不代表下线；反查名字也可能被客户端防火墙拦）：
#   机器名匹配到实时连接 => 按登录时间取最近 K 个软件会话（K=连接数，24小时内登录）；
#   没匹配到 => 退回窗口判定（登录时间在 WindowMinutes 内）。
#   所有情况都要求登录后没出现过“不在线”。
#   返回： softId -> (机器名 -> 最近登录时间)，与旧结构兼容，下游不用改。
function Get-OnlineGroupsFromEvents($events, [int]$WindowMinutes) {
    $groups = @{}
    $ev = @($events)
    if ($ev.Count -eq 0) { return $groups }

    $latest = [datetime]::MinValue
    foreach ($e in $ev) { if ($null -ne $e -and $e.Time -gt $latest) { $latest = $e.Time } }
    # 锚点取"最新日志事件"与"当前时间"的较大者：长时间没人登录时，旧会话也要按钟点过期，
    # 而不是因为没有新事件而永远挂着。（日志与本机同钟，不存在跨机时差。）
    $anchor = $latest
    $nowT = Get-Date
    if ($nowT -gt $anchor) { $anchor = $nowT }
    if ($WindowMinutes -le 0) { $WindowMinutes = 30 }
    $threshold = $anchor.AddMinutes(-1 * $WindowMinutes)

    # 硬件ID -> 机器名（只有 token 行带机器名，用它给会话补名字）
    $hwMachine = @{}
    foreach ($e in $ev) {
        if ($null -eq $e) { continue }
        if ($e.Type -eq 'token' -and $e.Machine) { $hwMachine[[string]$e.Hwid] = [string]$e.Machine }
    }

    $sessions = @{}
    foreach ($e in $ev) {
        if ($null -eq $e) { continue }
        $sid = [string]$e.SoftId
        if (-not $sid) { continue }
        $key = $sid + '|' + [string]$e.Hwid + '|' + [string]$e.Pss
        if (-not $sessions.ContainsKey($key)) {
            $sessions[$key] = @{ SoftId = $sid; Hwid = [string]$e.Hwid; Machine = ''; Login = [datetime]::MinValue; Offline = [datetime]::MinValue }
        }
        $s = $sessions[$key]
        if ($e.Machine -and -not $s.Machine) { $s.Machine = [string]$e.Machine }
        if ($e.Type -eq 'offline') {
            if ($e.Time -gt $s.Offline) { $s.Offline = $e.Time }
        } else {
            if ($e.Time -gt $s.Login) { $s.Login = $e.Time }
        }
    }

    # 实时连接：机器名(大写) -> 连接数（同名多IP累加）。只作正向证据用。
    $liveNames = @{}
    $liveOk = $false
    try {
        $lv = Get-LiveLockConnectionsCached
        if ($lv -and $lv.NetstatOk) {
            $liveOk = $true
            foreach ($li in @($lv.Ips)) {
                if ($null -eq $li) { continue }
                if ($li.Machine) {
                    $k = ([string]$li.Machine).ToUpperInvariant()
                    if ($liveNames.ContainsKey($k)) { $liveNames[$k] = [int]$liveNames[$k] + [int]$li.Conns }
                    else { $liveNames[$k] = [int]$li.Conns }
                }
            }
        }
    } catch { }
    $liveThreshold = $anchor.AddHours(-24)

    # 按机器聚合：机器 -> (softId -> 最近登录时间)。同一软件多次启动只留最新一次。
    $byMachine = @{}
    foreach ($key in $sessions.Keys) {
        $s = $sessions[$key]
        if ($s.Offline -gt $s.Login) { continue }          # 登录后又被判定不在线 → 已下线
        $mach = [string]$s.Machine
        if (-not $mach) { $mach = [string]$hwMachine[$s.Hwid] }
        if (-not $mach) {
            $h = [string]$s.Hwid
            if ($h.Length -gt 8) { $h = $h.Substring(0, 8) }
            $mach = '未知机器(' + $h + ')'
        }
        $mk = $mach.ToUpperInvariant()
        if (-not $byMachine.ContainsKey($mk)) { $byMachine[$mk] = @{ Machine = $mach; Softs = @{} } }
        $softs = $byMachine[$mk].Softs
        $sid = [string]$s.SoftId
        $cur = $softs[$sid]
        if ($null -eq $cur -or $s.Login -gt $cur) { $softs[$sid] = $s.Login }
    }

    foreach ($mk in $byMachine.Keys) {
        $mach = [string]$byMachine[$mk].Machine
        $softs = $byMachine[$mk].Softs

        # 展开成数组并按登录时间从新到旧排（负 Ticks 做键，避免 Sort-Object 脚本块兼容性问题）
        $sidArr2 = New-Object string[] $softs.Count
        $tArr2 = New-Object datetime[] $softs.Count
        $i2 = 0
        foreach ($sk in $softs.Keys) { $sidArr2[$i2] = [string]$sk; $tArr2[$i2] = $softs[$sk]; $i2++ }
        $negTicks = New-Object long[] $softs.Count
        for ($i2 = 0; $i2 -lt $tArr2.Length; $i2++) { $negTicks[$i2] = -1L * $tArr2[$i2].Ticks }
        $negTicks2 = [long[]]$negTicks.Clone()
        [Array]::Sort([Array]$negTicks, [Array]$sidArr2)
        [Array]::Sort([Array]$negTicks2, [Array]$tArr2)

        $keepN = 0
        if ($liveOk -and $liveNames.ContainsKey($mk)) {
            # 匹配到实时连接（正向证据）：最多算 K 个软件会话（K=连接数），且登录须在24小时内
            $cap = [int]$liveNames[$mk]
            if ($cap -lt 1) { $cap = 1 }
            for ($i2 = 0; $i2 -lt $sidArr2.Length -and $keepN -lt $cap; $i2++) {
                if ($tArr2[$i2] -lt $liveThreshold) { break }
                $keepN++
            }
        } else {
            # 没匹配到连接不等于下线（客户端间歇轮询/反查被拦）→ 退回窗口判定
            for ($i2 = 0; $i2 -lt $sidArr2.Length; $i2++) {
                if ($tArr2[$i2] -ge $threshold) { $keepN++ } else { break }
            }
        }

        for ($i2 = 0; $i2 -lt $keepN; $i2++) {
            $sid = $sidArr2[$i2]
            if (-not $groups.ContainsKey($sid)) { $groups[$sid] = @{} }
            $cur = $groups[$sid][$mach]
            if ($null -eq $cur -or $tArr2[$i2] -gt $cur) { $groups[$sid][$mach] = $tArr2[$i2] }
        }
    }
    return $groups
}

# 共享方式读整个文件（FileShare.ReadWrite）：当天日志被服务持写锁，
# ReadAllText 会报“另一个进程正在使用”而读不到，必须共享读。
function Read-TextShared([string]$path, $enc) {
    $fs = $null
    try {
        $fs = [IO.File]::Open($path, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite)
        $sr = New-Object IO.StreamReader($fs, $enc)
        $t = $sr.ReadToEnd()
        $sr.Close()
        return $t
    } catch { return $null } finally { if ($fs) { try { $fs.Close() } catch { } } }
}

function Get-LogOccupancy {
    $logDir = Join-Path $InstallDir 'log'
    $files = @()
    if (Test-Path -LiteralPath $logDir) {
        $files = @(Get-ChildItem -LiteralPath $logDir -Filter 'log_*.log' -File -ErrorAction SilentlyContinue |
            Sort-Object LastWriteTime -Descending | Select-Object -First 2)
    }
    $rxToken   = [regex]'(?<ts>\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?TokenController\s*-\s*用户,(?<machine>.+?)\s*申请Token[:：]\s*(?<hwid>[0-9a-fA-F]+)@softid@(?<softid>\d+)@(?<pss>\S*)'
    $rxLogin   = [regex]'(?<ts>\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?SessionManager\s*-\s*用户首次登录[:：]\s*(?<hwid>[0-9a-fA-F]+)@softid@(?<softid>\d+)@(?<pss>\S*)'
    $rxOffline = [regex]'(?<ts>\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?SessionManager\s*-\s*用户不在线\(Session不存在\)[:：]\s*(?<hwid>[0-9a-fA-F]+)@softid@(?<softid>\d+)@(?<pss>\S*)'
    $rxLock = [regex]'LockCode:\s*(\S+)'
    $rxSerial = [regex]'LockSerial:\s*(\S+)'
    $events = New-Object System.Collections.ArrayList
    $usedFiles = New-Object System.Collections.ArrayList
    $lockCode = ''
    $lockSerial = ''
    foreach ($f in $files) {
        $txt = Read-TextShared $f.FullName ([Text.Encoding]::Default)
        if (-not $txt -or -not $rxToken.IsMatch($txt)) {
            $txt2 = Read-TextShared $f.FullName ([Text.Encoding]::UTF8)
            if ($txt2 -and $rxToken.IsMatch($txt2)) { $txt = $txt2 }
        }
        if (-not $txt) { continue }
        $hit = 0
        foreach ($m in $rxToken.Matches($txt)) {
            [void]$events.Add(@{ Time = (ConvertTo-LogTime $m.Groups['ts'].Value); Type = 'token'; SoftId = [string]$m.Groups['softid'].Value; Hwid = [string]$m.Groups['hwid'].Value; Pss = [string]$m.Groups['pss'].Value; Machine = ([string]$m.Groups['machine'].Value).Trim() })
            $hit++
        }
        foreach ($m in $rxLogin.Matches($txt)) {
            [void]$events.Add(@{ Time = (ConvertTo-LogTime $m.Groups['ts'].Value); Type = 'login'; SoftId = [string]$m.Groups['softid'].Value; Hwid = [string]$m.Groups['hwid'].Value; Pss = [string]$m.Groups['pss'].Value; Machine = '' })
        }
        foreach ($m in $rxOffline.Matches($txt)) {
            [void]$events.Add(@{ Time = (ConvertTo-LogTime $m.Groups['ts'].Value); Type = 'offline'; SoftId = [string]$m.Groups['softid'].Value; Hwid = [string]$m.Groups['hwid'].Value; Pss = [string]$m.Groups['pss'].Value; Machine = '' })
        }
        if ($hit -gt 0) { [void]$usedFiles.Add([string]$f.Name) }
        foreach ($m in $rxLock.Matches($txt)) { $lockCode = [string]$m.Groups[1].Value }
        foreach ($m in $rxSerial.Matches($txt)) { $lockSerial = [string]$m.Groups[1].Value }
    }
    return @{
        Events     = $events.ToArray()
        Files      = $usedFiles.ToArray()
        LogDir     = [string]$logDir
        LockCode   = $lockCode
        LockSerial = $lockSerial
    }
}

function Read-LockFromLogs {
    $names = Get-SoftIdMapFromIni
    $pack = Get-LogOccupancy
    $events = @($pack.Events)
    $packFiles = @($pack.Files)

    # 授权明文（total/expire/锁号/硬件号）——优先来源
    $authPack = $null
    try { $authPack = Get-AuthFromErrorLog } catch { }
    $auth = @{}
    if ($authPack -and $authPack.Auth) { $auth = $authPack.Auth }
    $hasAuth = ($auth.Count -gt 0)

    # 锁号/硬件号：error.log 优先，日志兜底
    $lockNo = [string]$pack.LockCode
    $hwId = [string]$pack.LockSerial
    if ($authPack) {
        if ($authPack.LockCode) { $lockNo = [string]$authPack.LockCode }
        if ($authPack.Hardware) { $hwId = [string]$authPack.Hardware }
    }

    # note / source
    if ($hasAuth) {
        $source = 'errorlog+service-log'
        $note = "授权总数/到期来自读锁明文 CommonDll\error.log；在线=日志会话(窗口$($script:OnlineWindowMinutes)分钟)，匹配到实时TCP连接的机器按连接数放宽；刚关闭的软件最多滞后一个窗口期消失；实时IP见 liveOnline"
    } else {
        $source = 'service-log'
        $note = "在线=日志会话(窗口$($script:OnlineWindowMinutes)分钟)，匹配到实时TCP连接的机器按连接数放宽；刚关闭的软件最多滞后一个窗口期消失；无授权明文时总数/到期为空；实时IP见 liveOnline"
    }
    if ($packFiles.Count -gt 0) { $note += '：' + ($packFiles -join ', ') }

    # 会话模型：softId -> (机器名 -> 最近登录时间)
    $groups = Get-OnlineGroupsFromEvents $events $script:OnlineWindowMinutes

    # 授权读不到且日志也没有 → 报错（保持 1.4.2 行为）
    if (-not $hasAuth -and $groups.Count -eq 0) {
        return @{
            generatedAt = (Get-Date).ToString('s')
            source      = 'service-log'
            lockNumber  = $lockNo
            company     = ''
            hardwareId  = $hwId
            note        = $note
            error       = "日志目录 $([string]$pack.LogDir) 里没有解析到申请Token记录，CommonDll\error.log 也没读到授权明文"
            softwares   = @()
        }
    }

    # softId 全集 = 授权段 ∪ 日志出现
    $sidSet = @{}
    foreach ($k in $auth.Keys) { $sidSet[[string]$k] = $true }
    foreach ($k in $groups.Keys) { $sidSet[[string]$k] = $true }

    # 数字排序（[Array]::Sort 并行键排序，不用 Sort-Object 脚本块）
    $sidList = New-Object System.Collections.ArrayList
    foreach ($k in $sidSet.Keys) { [void]$sidList.Add([string]$k) }
    $sidArr = $sidList.ToArray()
    $intKeys = New-Object int[] $sidArr.Length
    for ($i = 0; $i -lt $sidArr.Length; $i++) {
        $n = 0
        try { $n = [int]$sidArr[$i] } catch { }
        $intKeys[$i] = $n
    }
    # 显式转 [Array] 走非泛型重载原地排序（否则 PS 传副本，排不动）
    [Array]::Sort([Array]$intKeys, [Array]$sidArr)

    $list = New-Object System.Collections.ArrayList
    foreach ($sid in $sidArr) {
        $nm = ''
        if ($names.ContainsKey($sid)) { $nm = [string]$names[$sid] }

        $clList = New-Object System.Collections.ArrayList
        if ($groups.ContainsKey($sid)) {
            $machMap = $groups[$sid]
            foreach ($mk in $machMap.Keys) {
                $t = $machMap[$mk]
                [void]$clList.Add(@{ ip = ''; machine = [string]$mk; lastActive = $t.ToString('s') })
            }
        }

        $total = $null
        $expire = ''
        if ($auth.ContainsKey($sid)) {
            $total = $auth[$sid].total
            $expire = [string]$auth[$sid].expire
        }

        [void]$list.Add(@{
            softId   = $sid
            softName = $nm
            total    = $total
            used     = $clList.Count
            expire   = $expire
            clients  = $clList.ToArray()
        })
    }
    return @{
        generatedAt = (Get-Date).ToString('s')
        source      = $source
        lockNumber  = $lockNo
        company     = ''
        hardwareId  = $hwId
        note        = $note
        error       = $null
        softwares   = $list.ToArray()
    }
}

function Merge-LogIntoSofts($softs, $events) {
    $groups = Get-OnlineGroupsFromEvents $events $script:OnlineWindowMinutes
    if ($groups.Count -eq 0) { return }
    $index = @{}
    foreach ($s in @($softs)) { if ($s -and $s.softId) { $index[[string]$s.softId] = $s } }
    $names = Get-SoftIdMapFromIni
    foreach ($sid in $groups.Keys) {
        $machMap = $groups[$sid]
        $clients = New-Object System.Collections.ArrayList
        foreach ($mk in $machMap.Keys) {
            [void]$clients.Add([pscustomobject]@{ ip = ''; machine = [string]$mk; lastActive = $machMap[$mk].ToString('s') })
        }
        $clArr = $clients.ToArray()
        if (-not $index.ContainsKey($sid)) {
            $nm = ''; if ($names.ContainsKey($sid)) { $nm = $names[$sid] }
            $n = [pscustomobject]@{ softId = $sid; softName = $nm; total = $null; used = $clArr.Count; expire = $null; clients = $clArr }
            [void]$softs.Add($n)
            $index[$sid] = $n
        } else {
            $s = $index[$sid]
            $s.used = $clArr.Count
            $s.clients = $clArr
        }
    }
}

function Convert-DogResultToString($val) {
    if ($null -eq $val) { return $null }
    if ($val -is [string]) { return $val }
    if ($val -is [ValueType]) { return [string]$val }
    try {
        $m = [Newtonsoft.Json.JsonConvert].GetMethod('SerializeObject', [type[]]@([object]))
        if ($m) {
            $s = [string]$m.Invoke($null, @(, [object]$val))
            if ($s) { return $s }
        }
    } catch { }
    try { return [string]$val } catch { return $null }
}

function Get-SoftIdsFromValue($val) {
    $ids = New-Object System.Collections.Generic.List[string]
    if ($null -eq $val) { return $ids }
    $s = Convert-DogResultToString $val
    if (-not $s) { return $ids }
    if ($s.Trim().StartsWith('[') -or $s.Trim().StartsWith('{')) {
        try {
            $j = $s | ConvertFrom-Json
            if ($j -is [pscustomobject] -and $j.PSObject) {
                foreach ($p in $j.PSObject.Properties) {
                    if ($p.Name -match '^\d+$') { [void]$ids.Add($p.Name) }
                    else {
                        $sid = [string](Get-Prop $p.Value @('SoftId','soft_id','Id'))
                        if ($sid -match '^\d+$') { [void]$ids.Add($sid) }
                    }
                }
            } else {
                foreach ($it in @($j)) {
                    $t = [string]$it
                    if ($t -match '^\d+$') { [void]$ids.Add($t) }
                    elseif ($it -is [pscustomobject]) {
                        $sid = [string](Get-Prop $it @('SoftId','soft_id','Id'))
                        if ($sid -match '^\d+$') { [void]$ids.Add($sid) }
                    }
                }
            }
        } catch { }
    } elseif ($s -match '^\d+$') {
        [void]$ids.Add($s)
    } else {
        foreach ($m in [regex]::Matches($s, '\b(\d{1,4})\b')) { [void]$ids.Add($m.Groups[1].Value) }
    }
    return $ids
}

function Invoke-ReadRaw {
    $dog = Get-DogManager
    $json = $null
    try { $json = Convert-DogResultToString (Invoke-InstMethod $dog 'GetAllLockInfo' 1) } catch { }
    if (-not $json) {
        try { [void](Invoke-InstMethod $dog 'ReadInfoFromLock') } catch { }
        try { $json = Convert-DogResultToString (Invoke-InstMethod $dog 'GetAllLockInfo' 0) } catch { }
    }
    $lockCode = $null; $company = $null; $serial = $null
    $softIds = New-Object System.Collections.Generic.List[string]
    try { $lockCode = Convert-DogResultToString (Invoke-InstMethod $dog 'GetLockCode') } catch { }
    try { $company = Convert-DogResultToString (Invoke-InstMethod $dog 'GetCompanyName') } catch { }
    try { $serial = Convert-DogResultToString (Invoke-InstMethod $dog 'GetLockSerial') } catch { }
    try {
        foreach ($id in @(Get-SoftIdsFromValue (Invoke-InstMethod $dog 'GetAllSoft'))) {
            if ($id) { [void]$softIds.Add([string]$id) }
        }
    } catch { }
    if (-not $lockCode) {
        try { $lockCode = Convert-DogResultToString (Invoke-InstMethod $dog 'GetLockCodeAndCompanyName' 1) } catch { }
    }
    return [pscustomobject]@{
        Source     = $(if ($json) { 'managed:DogManager.GetAllLockInfo' } elseif ($softIds.Count -gt 0) { 'managed:DogManager.GetAllSoft' } else { 'managed:fallback' })
        Json       = $json
        SoftIds    = @($softIds)
        LockCode   = $lockCode
        Company    = $company
        HardwareId = $serial
    }
}

# ---- 统一 JSON 规整（与界面约定的 schema）----
function Get-Prop($obj, [string[]]$names) {
    if ($null -eq $obj -or -not ($obj -is [pscustomobject])) { return $null }
    foreach ($n in $names) { foreach ($pp in $obj.PSObject.Properties) { if ($pp.Name -ieq $n) { return $pp.Value } } }
    return $null
}
function Test-IsEnum($o) { if ($null -eq $o -or $o -is [string]) { return $false }; return ($o -is [System.Collections.IEnumerable]) }

function Find-SoftwareArray($obj, [int]$depth) {
    if ($null -eq $obj -or $depth -gt 12 -or $obj -is [string]) { return $null }
    if (Test-IsEnum $obj) {
        $arr = @($obj)
        if ($arr.Count -gt 0 -and ($arr[0] -is [pscustomobject])) {
            if (@($arr[0].PSObject.Properties.Name) | Where-Object { $_ -match '(?i)^(soft_?id|soft_?name)$' }) { return $arr }
        }
        foreach ($it in $arr) {
            $r = Find-SoftwareArray $it ($depth + 1)
            if ($null -ne $r) { return $r }
        }
        return $null
    }
    if ($obj -is [pscustomobject]) {
        foreach ($pp in $obj.PSObject.Properties) {
            $r = Find-SoftwareArray $pp.Value ($depth + 1)
            if ($null -ne $r) { return $r }
        }
    }
    return $null
}
function Find-LockNumber($obj, [int]$depth) {
    if ($null -eq $obj -or $depth -gt 12) { return $null }
    if ($obj -is [string]) { if ($obj -match '^[A-Za-z]{2,}-?N[Oo]?\.?\d{2,}') { return $obj }; return $null }
    if ($obj -is [pscustomobject]) {
        foreach ($pp in $obj.PSObject.Properties) { if ($pp.Name -match '(?i)(lock.?(no|number|code|id)|dog.?(id|no|code))' -and $pp.Value -is [string] -and $pp.Value) { return $pp.Value } }
        foreach ($pp in $obj.PSObject.Properties) { $r = Find-LockNumber $pp.Value ($depth + 1); if ($r) { return $r } }
        return $null
    }
    if (Test-IsEnum $obj) { foreach ($it in @($obj)) { $r = Find-LockNumber $it ($depth + 1); if ($r) { return $r } } }
    return $null
}
function Get-ClientsFromSoft($s) {
    $list = New-Object System.Collections.Generic.List[object]
    if (-not ($s -is [pscustomobject])) { return $list }
    foreach ($pp in $s.PSObject.Properties) {
        if (Test-IsEnum $pp.Value) {
            foreach ($c in @($pp.Value)) {
                if ($c -is [pscustomobject]) {
                    $ip = Get-Prop $c @('ClientIp','ClientIP','Ip','IP','ip')
                    $nm = Get-Prop $c @('ClientIdentityName','MachineName','ClientName','ComputerName','ClientSessionName','Name')
                    $la = Get-Prop $c @('LastActiveTime','LastActive','LastHeartTime','HeartTime','ActiveTime','LastTime')
                    if ($ip -or $nm) { $list.Add([pscustomobject]@{ ip = [string]$ip; machine = [string]$nm; lastActive = [string]$la }) | Out-Null }
                }
            }
        }
    }
    return $list
}

function ConvertTo-AgentSchema([string]$rawJson, [string]$source) {
    $obj = $rawJson | ConvertFrom-Json
    $lock = Find-LockNumber $obj 0
    if (-not $lock -and $rawJson -match '([A-Za-z]{2,}-?N[Oo]\.?\d{2,})') { $lock = $Matches[1] }
    $foundArr = Find-SoftwareArray $obj 0
    $softs = New-Object System.Collections.Generic.List[object]
    if ($null -ne $foundArr) {
        foreach ($s in @($foundArr)) {
            $softs.Add([pscustomobject]@{
                softId   = [string](Get-Prop $s @('SoftId','SoftID','soft_id'))
                softName = [string](Get-Prop $s @('SoftName','soft_name'))
                total    = Get-Prop $s @('NodeCount','NodeNum','TotalCount','Total','MaxCount','Count')
                used     = Get-Prop $s @('CurrentNodeCount','CurNodeCount','UsedNodeCount','UsedCount','Used','OnlineCount')
                expire   = Get-Prop $s @('ExpireDate','EndDate','AuthEndTime','ExpiredTime','ValidDate','ExpireTime')
                clients  = (Get-ClientsFromSoft $s)
            }) | Out-Null
        }
    }
    return [pscustomobject]@{
        _pmagent    = $true
        generatedAt = (Get-Date).ToString('s')
        source      = $source
        lockNumber  = $lock
        softwares   = @($softs)
        error       = $null
    }
}

function Read-LockData {
    $warns = New-Object System.Collections.Generic.List[string]
    $model = [pscustomobject]@{
        _pmagent = $true; generatedAt = (Get-Date).ToString('s'); source = $null
        lockNumber = $null; softwares = @(); error = $null
    }
    $list = New-Object System.Collections.Generic.List[object]
    try { return (Read-LockDataCore $warns $model $list) } catch {
        try {
            Merge-LogIntoSofts $list @((Get-LogOccupancy).Events)
            $model.softwares = @($list)
            $model.error = $(if ($list.Count -eq 0) { [string]$_.Exception.Message } else { $null })
            $model.source = 'log-fallback'
            Add-Member -InputObject $model -NotePropertyName note -NotePropertyValue ([string]$_.Exception.Message) -Force
            return $model
        } catch {
            return [pscustomobject]@{
                _pmagent = $true; generatedAt = (Get-Date).ToString('s'); source = $null
                lockNumber = $null; softwares = @(); error = [string]$_.Exception.Message
            }
        }
    }
}

function Read-LockDataCore($warns, $model, $list) {
    try { Initialize-Assemblies } catch { $warns.Add("加载DLL: $($_.Exception.Message)") | Out-Null }

    $raw = $null
    try { $raw = Invoke-ReadRaw } catch { $warns.Add("读锁: $($_.Exception.Message)") | Out-Null }

    if ($raw -and $raw.Json) {
        try {
            $parsed = ConvertTo-AgentSchema $raw.Json $raw.Source
            if ($parsed) {
                $model = $parsed
                foreach ($s in @($parsed.softwares)) { if ($s) { $list.Add($s) | Out-Null } }
            }
        } catch { $warns.Add("解析锁JSON: $($_.Exception.Message)") | Out-Null }
    }
    if ($raw) {
        if (-not $model.lockNumber -and $raw.LockCode) { $model.lockNumber = $raw.LockCode }
        try { Add-Member -InputObject $model -NotePropertyName company -NotePropertyValue $raw.Company -Force } catch { }
        if ($raw.HardwareId) { try { Add-Member -InputObject $model -NotePropertyName hardwareId -NotePropertyValue $raw.HardwareId -Force } catch { } }
        if ($list.Count -eq 0 -and $raw.SoftIds) {
            try {
                $names = Get-SoftIdMapFromIni
                foreach ($id in @($raw.SoftIds)) {
                    if (-not $id) { continue }
                    $nm = ''; if ($names.ContainsKey([string]$id)) { $nm = $names[[string]$id] }
                    [void]$list.Add([pscustomobject]@{ softId = [string]$id; softName = $nm; total = $null; used = $null; expire = $null; clients = @() })
                }
                if ($list.Count -gt 0) { $model.source = 'managed:DogManager.GetAllSoft' }
            } catch { $warns.Add("解析授权软件: $($_.Exception.Message)") | Out-Null }
        }
    }
    try {
        $events = @((Get-LogOccupancy).Events)
        Merge-LogIntoSofts $list $events
    } catch { $warns.Add("解析日志: $($_.Exception.Message)") | Out-Null }

    $model.softwares = @($list)
    if ($list.Count -eq 0 -and -not $model.lockNumber) {
        $msg = '加密狗被 PMNetService 占用，进程内读不到锁；服务日志里也没有今日申请Token记录。'
        if ($warns.Count -gt 0) { $msg = ($warns -join ' | ') }
        $model.error = $msg
    } elseif ($warns.Count -gt 0) {
        Add-Member -InputObject $model -NotePropertyName note -NotePropertyValue ($warns -join ' | ') -Force
    } elseif ($raw -and -not $raw.Json -and $list.Count -gt 0) {
        Add-Member -InputObject $model -NotePropertyName note -NotePropertyValue '锁被服务占用，授权列表来自 GetAllSoft + 今日日志占用' -Force
    }
    return $model
}

function Test-LocalTcp([string]$ip, [int]$port, [int]$ms = 800) {
    $c = New-Object System.Net.Sockets.TcpClient
    try {
        $iar = $c.BeginConnect($ip, $port, $null, $null)
        if (-not $iar.AsyncWaitHandle.WaitOne($ms, $false)) { return $false }
        $c.EndConnect($iar)
        return $c.Connected
    } catch { return $false } finally { try { $c.Close() } catch { } }
}

# NetBIOS 直查机器名（自发 NBSTAT 查询包到 UDP137，不依赖 DNS）。
# 不用 nbtstat 命令：它会逐网卡查询，无响应时一次要 20 秒以上，接口挂不起。
# 单包 + 700ms 超时；名字是 OEM 编码（中文机器名按 GBK 解）。查不到返回空串。
function Get-NbtName([string]$ip) {
    $udp = $null
    try {
        $udp = New-Object System.Net.Sockets.UdpClient
        $udp.Client.ReceiveTimeout = 700
        $q = New-Object byte[] 50
        $q[0] = 0xA2; $q[1] = 0x48                            # 事务ID（任意）
        $q[5] = 1                                             # QDCOUNT=1
        $q[12] = 0x20                                         # 名字段长 32
        $q[13] = 0x43; $q[14] = 0x4B                          # 'CK' = 通配名 '*' 的编码头
        for ($i = 15; $i -lt 45; $i++) { $q[$i] = 0x41 }      # 其余补 'A'
        $q[47] = 0x21                                         # 类型 NBSTAT
        $q[49] = 0x01                                         # 类 IN
        $udp.Connect($ip, 137)
        [void]$udp.Send($q, $q.Length)
        $ep = New-Object System.Net.IPEndPoint([System.Net.IPAddress]::Any, 0)
        $r = $udp.Receive([ref]$ep)
        if ($r.Length -lt 57) { return '' }
        $num = [int]$r[56]
        $pos = 57
        for ($i = 0; $i -lt $num; $i++) {
            if ($pos + 18 -gt $r.Length) { break }
            $suffix = $r[$pos + 15]
            $flags = ([int]$r[$pos + 16] -shl 8) -bor [int]$r[$pos + 17]
            # 后缀 0x00 + UNIQUE（组标志位为0）= 计算机名
            if ($suffix -eq 0 -and (($flags -band 0x8000) -eq 0)) {
                $nm = ''
                try { $nm = [Text.Encoding]::Default.GetString($r, $pos, 15).Trim() } catch { }
                if ($nm) { return $nm.ToUpperInvariant() }
            }
            $pos += 18
        }
    } catch { } finally { if ($udp) { try { $udp.Close() } catch { } } }
    return ''
}

# IP -> 机器名，带粘性缓存：
#   成功结果缓存10分钟；失败结果60秒内不重试；
#   这次查失败但2小时内成功过 → 沿用旧名字（偶发丢包会让名单抖动、把在线机器误判成身份不明）。
$script:NbtCache = @{}
function Get-MachineNameCached([string]$ip) {
    $now = Get-Date
    $c = $null
    if ($script:NbtCache.ContainsKey($ip)) { $c = $script:NbtCache[$ip] }
    if ($c) {
        $age = ($now - $c.At).TotalSeconds
        if ($c.Name -and $age -lt 600) { return [string]$c.Name }
        if (-not $c.Name -and $age -lt 60) { return '' }
    }
    $n = Get-NbtName $ip
    if (-not $n) {
        try {
            $ar = [System.Net.Dns]::BeginGetHostEntry($ip, $null, $null)
            if ($ar.AsyncWaitHandle.WaitOne(800, $false)) {
                $he = [System.Net.Dns]::EndGetHostEntry($ar)
                if ($he -and $he.HostName) { $n = ([string]$he.HostName).Split('.')[0].ToUpperInvariant() }
            }
        } catch { }
    }
    if ($n) {
        $script:NbtCache[$ip] = @{ Name = $n; At = $now }
        return $n
    }
    if ($c -and $c.Name -and ($now - $c.At).TotalHours -lt 2) {
        return [string]$c.Name    # 沿用旧名字，不覆盖缓存
    }
    $script:NbtCache[$ip] = @{ Name = ''; At = $now }
    return ''
}

# 实时在线：枚举锁服务的已建立 TCP 连接（客户端用锁必须和 4000/7800 保持连接，断开即下线）。
# 与官方监控面板同源，能拿到真实客户端局域网 IP。netstat 解析，兼容老 PowerShell。
function Get-LiveLockConnections {
    $lockPids = @{}
    foreach ($pn in @('PMNetServer', 'PMNetService')) {
        try {
            foreach ($p in @(Get-Process -Name $pn -ErrorAction SilentlyContinue)) { $lockPids[[string]$p.Id] = $true }
        } catch { }
    }
    $lockPorts = @{ '4000' = $true; '7800' = $true }

    $lines = @()
    try { $lines = @(netstat -ano -p TCP 2>$null) } catch { }
    $rx = [regex]'^\s*TCP\s+(?<lip>\S+):(?<lport>\d+)\s+(?<rip>\S+):(?<rport>\d+)\s+ESTABLISHED\s+(?<pid>\d+)\s*$'
    $byIp = @{}
    foreach ($ln in $lines) {
        $m = $rx.Match([string]$ln)
        if (-not $m.Success) { continue }
        $rip = $m.Groups['rip'].Value
        if ($rip -eq '127.0.0.1' -or $rip -eq '[::1]' -or $rip -eq '::1' -or $rip -eq '0.0.0.0') { continue }
        $lport = $m.Groups['lport'].Value
        $ownerPid = $m.Groups['pid'].Value
        if (-not ($lockPids.ContainsKey($ownerPid) -or $lockPorts.ContainsKey($lport))) { continue }
        if (-not $byIp.ContainsKey($rip)) { $byIp[$rip] = @{ Conns = 0; Ports = @{} } }
        $byIp[$rip].Conns = [int]$byIp[$rip].Conns + 1
        $byIp[$rip].Ports[$lport] = $true
    }

    $list = New-Object System.Collections.ArrayList
    $resolved = 0
    foreach ($ip in $byIp.Keys) {
        # 反查机器名：NetBIOS(700ms) -> DNS(800ms) -> 2小时内的旧成功结果。最多 16 个。
        $name = ''
        if ($resolved -lt 16) {
            $resolved++
            $name = Get-MachineNameCached ([string]$ip)
        }
        $pl = New-Object System.Collections.ArrayList
        foreach ($pk in $byIp[$ip].Ports.Keys) { [void]$pl.Add([string]$pk) }
        [void]$list.Add(@{ Ip = [string]$ip; Machine = $name; Conns = [int]$byIp[$ip].Conns; Ports = $pl.ToArray() })
    }
    # NetstatOk：netstat 有输出（哪怕无连接也有表头）。false = 命令本身失败，在线判定退窗口模式
    return @{ Count = $list.Count; Ips = $list.ToArray(); NetstatOk = ($lines.Count -gt 0) }
}

# 缓存 10 秒：/lockinfo 的 JSON 输出和会话在线判定都要用，避免一次请求跑两遍 netstat/nbtstat
$script:LiveCache = $null
$script:LiveCacheAt = [datetime]::MinValue
function Get-LiveLockConnectionsCached {
    $now = Get-Date
    if ($script:LiveCache -and ($now - $script:LiveCacheAt).TotalSeconds -lt 10) { return $script:LiveCache }
    $script:LiveCache = Get-LiveLockConnections
    $script:LiveCacheAt = $now
    return $script:LiveCache
}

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

function Get-HostRuntimeStatus {
    $zt = [ordered]@{ service = $null; info = $null; networks = @(); adapterIps = @() }
    $pm = [ordered]@{ service = $null; processes = @(); listen = @(); loopback7799 = $false; loopback7800 = $false }
    $fw = [ordered]@{ ztProfile = $null }

    try {
        $s = Get-Service -Name 'ZeroTierOneService' -ErrorAction SilentlyContinue
        if ($s) { $zt.service = [string]$s.Status }
    } catch { }
    $info = Invoke-ZeroTierCli @('info')
    if ($info) { $zt.info = $info }
    $nets = Invoke-ZeroTierCli @('listnetworks')
    if ($nets) {
        $lines = @($nets -split "`r?`n" | Where-Object { $_ -match 'listnetworks\s+\S+' -and $_ -notmatch '<nwid>' })
        $zt.networks = @($lines)
        $ips = @()
        foreach ($ln in $lines) {
            if ($ln -match '(\d{1,3}(?:\.\d{1,3}){3})/\d+') { $ips += $Matches[1] }
        }
        $zt.adapterIps = @($ips | Select-Object -Unique)
    }
    if (-not $zt.adapterIps -or $zt.adapterIps.Count -eq 0) {
        try {
            $na = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
                Where-Object { $_.InterfaceAlias -match 'ZeroTier' -and $_.IPAddress -notmatch '^169\.' }
            $zt.adapterIps = @($na | ForEach-Object { $_.IPAddress })
        } catch { }
    }

    try {
        $ps = Get-Service -Name 'PMNetService' -ErrorAction SilentlyContinue
        if ($ps) { $pm.service = [string]$ps.Status }
    } catch { }
    try {
        $pm.processes = @(Get-Process -Name 'PMNetService','PMNetServer' -ErrorAction SilentlyContinue | ForEach-Object {
            [pscustomobject]@{ name = $_.Name; pid = $_.Id; memKB = [int]($_.WorkingSet64 / 1KB) }
        })
    } catch { }
    try {
        $pm.listen = @(Get-NetTCPConnection -LocalPort 7799,7800 -State Listen -ErrorAction SilentlyContinue | ForEach-Object {
            "$($_.LocalAddress):$($_.LocalPort)"
        } | Select-Object -Unique)
    } catch {
        try {
            $pm.listen = @(netstat -ano | Select-String -Pattern ':7799|:7800' | ForEach-Object { $_.ToString().Trim() })
        } catch { }
    }
    $pm.loopback7799 = Test-LocalTcp '127.0.0.1' 7799
    $pm.loopback7800 = Test-LocalTcp '127.0.0.1' 7800

    try {
        $prof = Get-NetConnectionProfile -ErrorAction SilentlyContinue |
            Where-Object { $_.InterfaceAlias -match 'ZeroTier' } | Select-Object -First 1
        if ($prof) { $fw.ztProfile = [string]$prof.NetworkCategory }
    } catch { }

    return [pscustomobject]@{
        _pmagent    = $true
        kind        = 'status'
        generatedAt = (Get-Date).ToString('s')
        host        = $env:COMPUTERNAME
        zeroTier    = [pscustomobject]$zt
        pinming     = [pscustomobject]$pm
        firewall    = [pscustomobject]$fw
        error       = $null
    }
}

function Escape-JsonText([string]$s) {
    if ($null -eq $s) { return '' }
    $t = New-Object System.Text.StringBuilder
    foreach ($ch in $s.ToCharArray()) {
        $n = [int]$ch
        switch ($n) {
            34 { [void]$t.Append('\"') }
            92 { [void]$t.Append('\\') }
            8  { [void]$t.Append('\b') }
            12 { [void]$t.Append('\f') }
            10 { [void]$t.Append('\n') }
            13 { [void]$t.Append('\r') }
            9  { [void]$t.Append('\t') }
            default {
                if ($n -lt 32) { [void]$t.Append('\u'); [void]$t.Append($n.ToString('x4')) }
                else { [void]$t.Append($ch) }
            }
        }
    }
    return $t.ToString()
}

function ConvertTo-ManualJson($obj) {
    if ($null -eq $obj) { return 'null' }
    if ($obj -is [bool]) { if ($obj) { return 'true' } else { return 'false' } }
    if ($obj -is [byte] -or $obj -is [int16] -or $obj -is [int] -or $obj -is [int64] -or $obj -is [double] -or $obj -is [decimal]) {
        return ([string]$obj)
    }
    if ($obj -is [string]) { return ('"' + (Escape-JsonText $obj) + '"') }
    if ($obj -is [System.Collections.IDictionary]) {
        $parts = New-Object System.Collections.Generic.List[string]
        foreach ($k in $obj.Keys) {
            [void]$parts.Add(('"' + (Escape-JsonText ([string]$k)) + '":' + (ConvertTo-ManualJson $obj[$k])))
        }
        return ('{' + ($parts -join ',') + '}')
    }
    if (($obj -is [System.Collections.IEnumerable]) -and -not ($obj -is [string])) {
        $parts = New-Object System.Collections.Generic.List[string]
        foreach ($it in $obj) { [void]$parts.Add((ConvertTo-ManualJson $it)) }
        return ('[' + ($parts -join ',') + ']')
    }
    if ($obj.PSObject -and $obj.PSObject.Properties) {
        $parts = New-Object System.Collections.Generic.List[string]
        foreach ($p in $obj.PSObject.Properties) {
            [void]$parts.Add(('"' + (Escape-JsonText $p.Name) + '":' + (ConvertTo-ManualJson $p.Value)))
        }
        return ('{' + ($parts -join ',') + '}')
    }
    return ('"' + (Escape-JsonText ([string]$obj)) + '"')
}

function ConvertTo-IntOrNull($v) {
    if ($null -eq $v) { return $null }
    if (($v -is [string]) -and $v.Trim() -eq '') { return $null }
    try { return [int]$v } catch { return $null }
}

function Get-ErrorDetail($err) {
    $msg = ''
    try { $msg = [string]$err.Exception.Message } catch { }
    $pos = ''
    try { $pos = [string]$err.InvocationInfo.PositionMessage } catch { }
    if ($pos) { return ($msg + "`n" + $pos) }
    return $msg
}

# /lockinfo 的完整 JSON（读日志 -> 规整 -> 手工序列化），供 HTTP 处理器和 -TestLog 共用
function Get-LockInfoJson {
    $data = $null
    try { $data = Read-LockFromLogs } catch {
        return '{"_pmagent":true,"source":"service-log","softwares":[],"error":"' + (Escape-JsonText (Get-ErrorDetail $_)) + '"}'
    }
    try {
        $softOut = New-Object System.Collections.ArrayList
        foreach ($s in @($data.softwares)) {
            if ($null -eq $s) { continue }
            $cls = New-Object System.Collections.ArrayList
            foreach ($c in @($s.clients)) {
                if ($null -eq $c) { continue }
                [void]$cls.Add([ordered]@{ ip = [string]$c.ip; machine = [string]$c.machine; lastActive = [string]$c.lastActive })
            }
            [void]$softOut.Add([ordered]@{
                softId   = [string]$s.softId
                softName = [string]$s.softName
                used     = (ConvertTo-IntOrNull $s.used)
                total    = (ConvertTo-IntOrNull $s.total)
                expire   = [string]$s.expire
                clients  = $cls.ToArray()
            })
        }
        # 实时在线（锁服务端口 TCP 连接，真实客户端 IP）
        $liveOut = New-Object System.Collections.ArrayList
        $liveCount = 0
        try {
            $live = Get-LiveLockConnectionsCached
            if ($live) {
                $liveCount = [int]$live.Count
                foreach ($li in @($live.Ips)) {
                    if ($null -eq $li) { continue }
                    [void]$liveOut.Add([ordered]@{
                        ip      = [string]$li.Ip
                        machine = [string]$li.Machine
                        conns   = [int]$li.Conns
                        ports   = @($li.Ports)
                    })
                }
            }
        } catch { }

        $plain = [ordered]@{
            _pmagent    = $true
            generatedAt = [string]$data.generatedAt
            source      = [string]$data.source
            lockNumber  = [string]$data.lockNumber
            company     = [string]$data.company
            hardwareId  = [string]$data.hardwareId
            note        = [string]$data.note
            error       = [string]$data.error
            liveOnline  = [ordered]@{ count = $liveCount; clients = $liveOut.ToArray() }
            softwares   = $softOut.ToArray()
        }
        return (ConvertTo-ManualJson $plain)
    } catch {
        return '{"_pmagent":true,"source":"service-log","softwares":[],"error":"' + (Escape-JsonText (Get-ErrorDetail $_)) + '"}'
    }
}

# -TestLog：只解析一次日志、打印 JSON 就退出，不启动 HTTP（现场排查用）
if ($TestLog) {
    Write-Host ("TestLog 模式  Agent {0}  PowerShell {1}" -f $script:AgentVer, $PSVersionTable.PSVersion) -ForegroundColor Cyan
    Write-Host (Get-LockInfoJson)
    exit 0
}

# ---------------- HTTP 服务 ----------------
$prefix = "http://$BindHost`:$Port/"
$listener = New-Object System.Net.HttpListener
$listener.Prefixes.Add($prefix)
try {
    $listener.Start()
} catch {
    Write-Host "无法在 $prefix 启动监听: $($_.Exception.Message)" -ForegroundColor Red
    Write-Host "多为权限问题。请以【管理员身份】运行 PowerShell 再启动；" -ForegroundColor Yellow
    Write-Host "或先执行一次(管理员): netsh http add urlacl url=$prefix user=Everyone" -ForegroundColor Yellow
    return
}

function Enable-AgentFirewall([int]$listenPort) {
    $ruleName = "PinmingLockAgent $listenPort"
    try {
        $existing = Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue
        if (-not $existing) {
            New-NetFirewallRule -DisplayName $ruleName -Direction Inbound -Action Allow -Protocol TCP -LocalPort $listenPort -Profile Any -ErrorAction Stop | Out-Null
            Write-Host "已添加防火墙入站规则: $ruleName （所有配置文件）" -ForegroundColor Green
        } else {
            Set-NetFirewallRule -DisplayName $ruleName -Enabled True -Action Allow -Profile Any -ErrorAction SilentlyContinue
            Write-Host "防火墙入站规则已存在: $ruleName" -ForegroundColor Green
        }
        return $true
    } catch {
        try {
            $null = netsh advfirewall firewall add rule name="$ruleName" dir=in action=allow protocol=TCP localport=$listenPort profile=any
            Write-Host "已用 netsh 添加防火墙规则: $ruleName" -ForegroundColor Green
            return $true
        } catch {
            Write-Host "未能自动放行 $listenPort。请管理员另开一个窗口执行：" -ForegroundColor Yellow
            Write-Host "  netsh advfirewall firewall add rule name=`"$ruleName`" dir=in action=allow protocol=TCP localport=$listenPort profile=any" -ForegroundColor Yellow
            return $false
        }
    }
}

Write-Host "品茗只读 Agent $script:AgentVer 已启动: $prefix" -ForegroundColor Green
Write-Host ("  PowerShell {0}  {1} 位进程" -f $PSVersionTable.PSVersion, $(if ([Environment]::Is64BitProcess) { '64' } else { '32' })) -ForegroundColor Gray
Write-Host "  锁信息: http://<本机ZeroTierIP>:$Port/lockinfo  （读锁明文error.log+服务日志，不碰加密狗）" -ForegroundColor Green
Write-Host "  状态:   http://<本机ZeroTierIP>:$Port/status" -ForegroundColor Green
Write-Host "  健康:   http://<本机ZeroTierIP>:$Port/health" -ForegroundColor Green
[void](Enable-AgentFirewall $Port)
$loopOk = Test-LocalTcp '127.0.0.1' $Port 800
if ($loopOk) {
    Write-Host "本机回环 127.0.0.1:$Port 已通。若协助端仍显示 Agent 未开，把上面的防火墙规则加上后再测。" -ForegroundColor Green
} else {
    Write-Host "本机回环 127.0.0.1:$Port 不通，监听可能没真正起来。" -ForegroundColor Red
}

# 启动自检：立即读一次服务日志，现场就能看出 /lockinfo 有没有数据
try {
    $selfPack = Get-LogOccupancy
    $selfDir = [string]$selfPack.LogDir
    if (-not (Test-Path -LiteralPath $selfDir)) {
        Write-Host "日志自检: 目录不存在 $selfDir （请核对 -InstallDir 参数）" -ForegroundColor Red
    } else {
        $allLogs = @(Get-ChildItem -LiteralPath $selfDir -Filter 'log_*.log' -File -ErrorAction SilentlyContinue)
        Write-Host ("日志自检: 目录 {0}  共 {1} 个 log_*.log 文件" -f $selfDir, $allLogs.Count) -ForegroundColor Cyan

        # 授权明文自检（error.log）
        $selfAuth = $null
        try { $selfAuth = Get-AuthFromErrorLog } catch { }
        if ($selfAuth -and $selfAuth.Auth -and $selfAuth.Auth.Count -gt 0) {
            Write-Host ("授权自检: 读锁明文 error.log  锁号 {0}  硬件号 {1}  授权软件 {2} 个" -f $selfAuth.LockCode, $selfAuth.Hardware, $selfAuth.Auth.Count) -ForegroundColor Green
        } else {
            Write-Host "授权自检: 未从 CommonDll\error.log 读到授权明文，授权总数/到期日将为空，仅按服务日志给在线数。" -ForegroundColor Yellow
        }

        $selfLock = [string]$selfPack.LockCode
        $selfHw = [string]$selfPack.LockSerial
        if ($selfLock -or $selfHw) {
            Write-Host ("日志自检: 日志锁号 {0}  硬件号 {1}" -f $selfLock, $selfHw) -ForegroundColor Green
        }
        $selfEvents = @($selfPack.Events)
        $selfFiles = @($selfPack.Files)
        $selfTokens = 0
        foreach ($se in $selfEvents) { if ($null -ne $se -and $se.Type -eq 'token') { $selfTokens++ } }
        if ($selfEvents.Count -gt 0) {
            $selfGroups = Get-OnlineGroupsFromEvents $selfEvents $script:OnlineWindowMinutes
            $selfOnline = 0
            foreach ($gk in $selfGroups.Keys) { $selfOnline += @($selfGroups[$gk].Keys).Count }
            Write-Host ("日志自检: 从 {0} 解析到 {1} 条登录记录；会话模型(窗口{2}分钟)当前在线 {3} 台(跨{4}个软件)。" -f ($selfFiles -join ', '), $selfTokens, $script:OnlineWindowMinutes, $selfOnline, $selfGroups.Count) -ForegroundColor Green
        } elseif ($allLogs.Count -eq 0) {
            Write-Host "日志自检: 目录里没有 log_*.log 文件。若日志文件名不同，请把文件名发给协助方。" -ForegroundColor Yellow
        } else {
            Write-Host "日志自检: 最新日志里没有解析到申请Token记录。让一台客户端打开一次品茗软件后，/lockinfo 才会有占用数据。" -ForegroundColor Yellow
        }

        # 实时在线自检：锁服务端口(4000/7800)的已建立 TCP 连接 = 官方面板同源的真实客户端 IP
        try {
            $selfLive = Get-LiveLockConnectionsCached
            if ($selfLive -and $selfLive.Count -gt 0) {
                Write-Host ("实时自检: 锁服务端口当前有 {0} 个客户端IP保持连接:" -f $selfLive.Count) -ForegroundColor Green
                foreach ($li in @($selfLive.Ips)) {
                    if ($null -eq $li) { continue }
                    Write-Host ("    {0}  {1}  连接数{2}  端口{3}" -f $li.Ip, $li.Machine, $li.Conns, (@($li.Ports) -join '/')) -ForegroundColor Green
                }
            } else {
                Write-Host "实时自检: 当前没有客户端与锁服务(4000/7800)保持TCP连接。客户端开品茗软件后这里会出现其局域网IP。" -ForegroundColor Yellow
            }
        } catch {
            Write-Host "实时自检失败: $($_.Exception.Message)" -ForegroundColor Yellow
        }
    }
} catch {
    Write-Host "日志自检失败: $($_.Exception.Message)" -ForegroundColor Red
    $selfPos = ''
    try { $selfPos = [string]$_.InvocationInfo.PositionMessage } catch { }
    if ($selfPos) { Write-Host $selfPos -ForegroundColor DarkYellow }
}
Write-Host "按 Ctrl+C 停止。" -ForegroundColor Green

try {
    while ($listener.IsListening) {
        $ctx = $listener.GetContext()
        $req = $ctx.Request
        $res = $ctx.Response
        $res.Headers.Add('Access-Control-Allow-Origin', '*')
        $path = $req.Url.AbsolutePath.ToLowerInvariant()
        $bodyText = ''
        try {
            if ($path -eq '/health') {
                $res.ContentType = 'application/json; charset=utf-8'
                $bodyText = '{"status":"ok","agentVer":"' + $script:AgentVer + '","time":"' + (Get-Date).ToString('s') + '","endpoints":["/health","/lockinfo","/status"]}'
            }
            elseif ($path -eq '/status') {
                $res.ContentType = 'application/json; charset=utf-8'
                $bodyText = (Get-HostRuntimeStatus | ConvertTo-Json -Depth 6)
            }
            elseif ($path -eq '/lockinfo' -or $path -eq '/') {
                $res.ContentType = 'application/json; charset=utf-8'
                $res.StatusCode = 200
                $bodyText = Get-LockInfoJson
            }
            else {
                $res.StatusCode = 404
                $bodyText = '{"error":"not found"}'
            }
        } catch {
            $res.StatusCode = 500
            $bodyText = '{"error":"' + ($_.Exception.Message -replace '"', "'") + '"}'
        }
        $buf = [System.Text.Encoding]::UTF8.GetBytes($bodyText)
        $res.ContentLength64 = $buf.Length
        $res.OutputStream.Write($buf, 0, $buf.Length)
        $res.OutputStream.Close()
    }
} finally {
    $listener.Stop()
    $listener.Close()
}
