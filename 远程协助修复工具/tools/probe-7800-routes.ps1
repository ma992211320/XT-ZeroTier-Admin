<#
  probe-7800-routes.ps1
  在【锁主机本机】运行（只读探测）。
  思路：找到监听 7800 的进程 → 定位其安装目录 → 扫 DLL/EXE 里真实的
        控制器名(XxxController)和方法名(GetXxx/ShowXxx...) → 自动拼 /api/{控制器}/{方法}
        逐个只读 GET，命中返回明文数据的接口就标出来。

  只发 GET，不改任何东西。
  用法（锁主机本机）：
    powershell -ExecutionPolicy Bypass -File .\probe-7800-routes.ps1
#>
[CmdletBinding()]
param(
    [string]$BaseUrl = 'http://127.0.0.1:7800',
    [int]$Show = 800,
    [int]$MaxProbe = 300,
    [string]$SvcDir = ''
)

$ErrorActionPreference = 'Continue'
[Net.ServicePointManager]::Expect100Continue = $false
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

$reportPath = Join-Path $PSScriptRoot 'probe-7800-routes-result.txt'
$rep = New-Object System.Collections.ArrayList
function Emit([string]$t) { Write-Host $t; [void]$rep.Add($t) }

function Show-Body([string]$s) {
    if ($null -eq $s) { return '' }
    $t = $s.Trim()
    if ($t.Length -gt $Show) { return ($t.Substring(0, $Show) + ' ...[截断]') }
    return $t
}

Emit ("探测 {0}  {1}" -f $BaseUrl, (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ('=' * 64)

# 1) 定位监听 7800 的进程及其目录
$pid7800 = $null; $procPath = $null; $svcDir = $null
try {
    $c = Get-NetTCPConnection -LocalPort 7800 -State Listen -ErrorAction Stop | Select-Object -First 1
    if ($c) { $pid7800 = [int]$c.OwningProcess }
} catch {
    try {
        $ln = netstat -ano | Select-String ':7800\s' | Select-Object -First 1
        if ($ln) { $pid7800 = [int](($ln.ToString().Trim() -split '\s+')[-1]) }
    } catch { }
}
if ($pid7800) {
    try { $p = Get-Process -Id $pid7800 -ErrorAction Stop; $procPath = $p.Path } catch { }
}
if ($procPath) { $svcDir = Split-Path $procPath -Parent }
Emit ("监听 7800 的进程 PID={0} (=4 通常表示端口被 HTTP.sys 内核接管，属正常)" -f $pid7800)
Emit ("进程路径 = {0}" -f $procPath)
Emit ('-' * 64)

# 2) 定位品茗安装目录（服务/进程/已知路径），可用 -SvcDir 手动指定
$dirs = New-Object System.Collections.ArrayList
function Add-Dir([string]$d) {
    if ($d -and (Test-Path $d) -and -not ($dirs -contains $d)) { [void]$dirs.Add($d) }
}
$kw = '品茗|pinming|网络锁|加密狗|dog|授权|Authoriz|Pinming'

if ($SvcDir) { Add-Dir $SvcDir; Emit ("手动指定目录 = {0}" -f $SvcDir) }

try {
    Get-CimInstance Win32_Service -ErrorAction Stop | ForEach-Object {
        if ($_.PathName -and ($_.PathName -match $kw)) {
            $exe = $_.PathName
            if ($exe -match '"([^"]+)"') { $exe = $matches[1] } else { $exe = ($exe -split '\s+')[0] }
            Emit ("发现服务: {0} -> {1}" -f $_.Name, $exe)
            Add-Dir (Split-Path $exe -Parent)
        }
    }
} catch { }

try {
    Get-Process -ErrorAction SilentlyContinue | ForEach-Object {
        $pp = $null; try { $pp = $_.Path } catch { }
        if ($pp -and ($pp -match $kw)) {
            Emit ("发现进程: PID={0} {1}" -f $_.Id, $pp)
            Add-Dir (Split-Path $pp -Parent)
        }
    }
} catch { }

foreach ($k in @('D:\品茗软件\品茗网络锁V2.2', 'C:\品茗软件\品茗网络锁V2.2', 'D:\品茗软件', 'C:\品茗软件', 'E:\品茗软件')) { Add-Dir $k }

if ($dirs.Count -eq 0) {
    Emit "未定位到任何品茗目录。可重跑并加参数：-SvcDir 'D:\品茗软件\品茗网络锁V2.2'"
} else {
    Emit "将扫描以下目录："
    foreach ($d in $dirs) { Emit ('   ' + $d) }
}
Emit ('-' * 64)

# 3) 扫 DLL/EXE 提取控制器名与方法名
$controllers = New-Object System.Collections.Generic.HashSet[string]
$actions     = New-Object System.Collections.Generic.HashSet[string]
$routeLits   = New-Object System.Collections.Generic.HashSet[string]
$rxCtrl   = [regex]'([A-Z][A-Za-z0-9]{1,30})Controller'
$rxAct    = [regex]'\b(Get|Show|Query|List|Load|Fetch|All|Online|Lock|Auth|Soft|Client)[A-Za-z0-9]{2,40}\b'
$rxRoute  = [regex]'(?i)api/[A-Za-z0-9_/]{2,60}'
$scanCount = 0
foreach ($d in $dirs) {
    $files = Get-ChildItem -Path $d -Recurse -Include *.dll,*.exe -ErrorAction SilentlyContinue |
             Where-Object { $_.Length -lt 40MB }
    foreach ($f in $files) {
        try {
            $bytes = [IO.File]::ReadAllBytes($f.FullName)
            $tA = [Text.Encoding]::ASCII.GetString($bytes)
            foreach ($m in $rxCtrl.Matches($tA))  { [void]$controllers.Add($m.Groups[1].Value) }
            foreach ($m in $rxAct.Matches($tA))   { [void]$actions.Add($m.Value) }
            foreach ($m in $rxRoute.Matches($tA)) { [void]$routeLits.Add($m.Value) }
            $tU = [Text.Encoding]::Unicode.GetString($bytes)
            foreach ($m in $rxRoute.Matches($tU)) { [void]$routeLits.Add($m.Value) }
            $scanCount++
        } catch { }
    }
}
Emit ("扫描文件数 = {0}；控制器 = {1}；方法 = {2}；路由字面量 = {3}" -f $scanCount, $controllers.Count, $actions.Count, $routeLits.Count)
if ($controllers.Count -gt 0) { Emit ("控制器: " + (($controllers | Sort-Object) -join ', ')) }
if ($routeLits.Count -gt 0)   { Emit ("路由字面量: " + ((($routeLits | Sort-Object) | Select-Object -First 40) -join ', ')) }
Emit ('-' * 64)

# 3) 组装候选 URL（保序去重，优先级：已知/发现文档 → 路由字面量 → /api/{控制器} → 组合）
$seen = New-Object System.Collections.Generic.HashSet[string]
$ordered = New-Object System.Collections.ArrayList
function Add-Url([string]$path) {
    if (-not $path) { return }
    if (-not $path.StartsWith('/')) { $path = '/' + $path }
    $path = $path -replace '/{2,}', '/'
    if ($seen.Add($path)) { [void]$ordered.Add($path) }
}

# 数据相关的控制器优先
$dataCtrlPri = @('Dog', 'Auth', 'Session', 'Client', 'Service', 'Token', 'Apply', 'Actual', 'Home', 'Api')
# 从扫描出的真实方法名里挑“像数据查询”的（含关键词且以查询动词开头）
$actKw = [regex]'(?i)lock|online|session|auth|soft|client|node|machine|dog|token|all|list|info|status|detail|user|count'
$realDataActs = New-Object System.Collections.ArrayList
foreach ($a in ($actions | Sort-Object)) {
    if ($a -match '^(Get|Show|Query|List|Load|Fetch|All|Online)' -and $actKw.IsMatch($a)) {
        if ($realDataActs.Count -lt 80) { [void]$realDataActs.Add($a) }
    }
}
# 常见命名的补充猜测
$curatedActs = @('GetAllLockInfo', 'GetAll', 'GetLockInfo', 'GetLock', 'GetOnline', 'GetOnlineClients', 'GetOnlineList', 'GetClients', 'GetSessions', 'GetAllSession', 'GetSession', 'ShowAuth', 'GetAuth', 'GetAllAuth', 'GetSoft', 'GetAllSoft', 'GetSoftList', 'List', 'Query', 'GetInfo', 'Info', 'Status', 'GetStatus', 'GetNodes', 'All', 'Online')

# 优先级 1：发现/文档端点
foreach ($x in @('/', '/api/home', '/api/home/index', '/swagger', '/swagger/v1/swagger.json', '/api/help', '/help')) { Add-Url $x }
# 优先级 2：数据控制器 × (真实数据方法 + 常见猜测)
foreach ($c in $dataCtrlPri) {
    foreach ($a in $realDataActs) { Add-Url ("/api/$c/$a") }
    foreach ($a in $curatedActs) { Add-Url ("/api/$c/$a") }
    Add-Url ("/api/$c")
}
# 优先级 3：路由字面量
foreach ($r in $routeLits) { Add-Url ('/' + $r.TrimStart('/')) }
# 优先级 4：其余所有控制器（裸路径）
foreach ($c in $controllers) { Add-Url ("/api/$c") }
# 优先级 5：其余控制器 × 数据方法（受 MaxProbe 限制）
foreach ($c in $controllers) {
    if ($ordered.Count -ge $MaxProbe) { break }
    foreach ($a in $realDataActs) {
        if ($ordered.Count -ge $MaxProbe) { break }
        Add-Url ("/api/$c/$a")
    }
}

if ($realDataActs.Count -gt 0) { Emit ("数据相关方法名(取样): " + (($realDataActs | Select-Object -First 60) -join ', ')) }
$probeList = @($ordered | Select-Object -First $MaxProbe)
Emit ("待探测候选 = {0}（上限 {1}）" -f $probeList.Count, $MaxProbe)
Emit ('=' * 64)

# 4) 逐个只读 GET，并区分 明文JSON / 加密base64 / 欢迎语
$bannerRx = [regex]'this is pinming authorized service'
$b64Rx    = [regex]'^[A-Za-z0-9+/=\r\n]+$'
$plainHits = New-Object System.Collections.ArrayList
$encHits   = New-Object System.Collections.ArrayList

function Classify([string]$b) {
    if (-not $b) { return 'empty' }
    $t = $b.Trim().Trim('"')
    if ($bannerRx.IsMatch($t)) { return 'banner' }
    if ($t.StartsWith('{') -or $t.StartsWith('[')) { return 'json' }
    if ($t.Length -gt 40 -and $b64Rx.IsMatch($t)) { return 'base64' }
    return 'other'
}

foreach ($path in $probeList) {
    $url = $BaseUrl.TrimEnd('/') + $path
    $code = ''; $body = ''; $ok = $false
    try {
        $resp = Invoke-WebRequest -Uri $url -Method GET -UseBasicParsing -TimeoutSec 6
        $code = [int]$resp.StatusCode; $body = [string]$resp.Content; $ok = $true
    } catch {
        $r = $_.Exception.Response
        if ($r) {
            try { $code = [int]$r.StatusCode } catch { }
            try { $rs = New-Object IO.StreamReader($r.GetResponseStream()); $body = $rs.ReadToEnd(); $rs.Close() } catch { }
        } else { $code = 'ERR'; $body = $_.Exception.Message }
    }

    if ($ok -and $code -eq 200) {
        $kind = Classify $body
        switch ($kind) {
            'json' {
                Emit ("[200][明文JSON] {0}   <== 命中!" -f $path)
                Emit ('      ' + (Show-Body $body))
                [void]$plainHits.Add($path)
            }
            'base64' {
                Emit ("[200][加密base64] {0}" -f $path)
                Emit ('      ' + (Show-Body $body))
                [void]$encHits.Add($path)
            }
            'other' {
                Emit ("[200][其它] {0}" -f $path)
                Emit ('      ' + (Show-Body $body))
            }
            default { }
        }
    }
}

Emit ('=' * 64)
if ($plainHits.Count -gt 0) {
    Emit ("命中明文 JSON 接口 {0} 个（可直接用作实时源）：" -f $plainHits.Count)
    foreach ($h in $plainHits) { Emit ('   ' + $h) }
} else {
    Emit "未发现明文 JSON 接口。"
}
if ($encHits.Count -gt 0) {
    Emit ("返回加密 base64 的接口 {0} 个（需官方密钥才能解，暂不可用）：" -f $encHits.Count)
    foreach ($h in $encHits) { Emit ('   ' + $h) }
}
Emit '请把本文件整份发回。若全是加密 base64，则 7800 走不通，改用 error.log + 服务日志会话行方案。'

# 写带 BOM 的 UTF-8，记事本正常显示中文；写完自动打开
try {
    $utf8bom = New-Object System.Text.UTF8Encoding $true
    [IO.File]::WriteAllLines($reportPath, $rep, $utf8bom)
    Write-Host ''
    Write-Host ("结果已保存: {0}" -f $reportPath)
    try { Start-Process notepad.exe -ArgumentList $reportPath } catch { }
} catch {
    Write-Host ("保存结果文件失败: {0}" -f $_.Exception.Message)
}

Write-Host ''
Write-Host '若屏幕乱码，直接看刚打开的记事本 probe-7800-routes-result.txt。'
try { Read-Host '探测完成，按回车键关闭本窗口' } catch { Start-Sleep -Seconds 30 }
