<#
  probe-managed.ps1
  运行位置：锁主机（插着品茗网络锁、装了品茗网络锁服务的那台）
  右键本文件 -> 使用 PowerShell 运行；或
  powershell -ExecutionPolicy Bypass -File .\probe-managed.ps1

  目的：找出在锁主机本地读取“明文锁信息”的最佳方式，供后台助手 Agent 使用。
  它会尝试三条路并把结果写到桌面 pm_managed_probe.txt：
    A) 反射加载品茗托管 DLL，枚举读锁相关的类型/方法，并尝试在进程内直接调用
    B) 尝试品茗自带的 AuthorizeInfoCtrl COM 控件
    C) 尝试连接本机 127.0.0.1:7799 Socket 并观察返回

  只读：不修改品茗任何文件、配置或服务。
#>

[CmdletBinding()]
param(
    [string]$InstallDir = 'D:\品茗软件\品茗网络锁V2.2'
)

# 品茗 DLL 为 32 位(x86)，必须在 32 位 PowerShell 中加载。若当前是 64 位则自动改用 32 位重启。
if ([Environment]::Is64BitProcess) {
    $ps32 = Join-Path $env:WINDIR 'SysWOW64\WindowsPowerShell\v1.0\powershell.exe'
    if (Test-Path $ps32) {
        Write-Host '检测到 64 位 PowerShell，正在改用 32 位重新运行...' -ForegroundColor Yellow
        & $ps32 -NoProfile -ExecutionPolicy Bypass -File $PSCommandPath -InstallDir $InstallDir
        exit $LASTEXITCODE
    } else {
        Write-Host '警告：找不到 32 位 PowerShell，加载 x86 DLL 可能失败。' -ForegroundColor Red
    }
}

Set-StrictMode -Off
$ErrorActionPreference = 'Continue'

$out = Join-Path ([Environment]::GetFolderPath('Desktop')) 'pm_managed_probe.txt'
"Pinming managed probe  ($(Get-Date))" | Out-File $out -Encoding utf8
"InstallDir = $InstallDir" | Out-File $out -Append -Encoding utf8
('=' * 70) | Out-File $out -Append -Encoding utf8

function Log($msg) { $msg | Out-File $out -Append -Encoding utf8; Write-Host $msg }

$dllDir = Join-Path $InstallDir 'CommonDll'

# ---------- A) 反射加载 + 枚举 + 尝试调用 ----------
Log "`n===== A) 托管 DLL 反射与调用 ====="

$targetDlls = @(
    'PMSoft.NetServer.Lib.dll',
    'PMSoft.NetServer.Bll.dll',
    'PMSoft.Common.dll',
    'PMSoft.CloudCommon.Model.dll'
)

# 先加载依赖，避免 LoadFile 时找不到引用程序集
$env:PATH = "$dllDir;$env:PATH"
Add-Type -Path (Join-Path $dllDir 'Newtonsoft.Json.dll') -ErrorAction SilentlyContinue

$onResolve = {
    param($s, $e)
    $name = ($e.Name -split ',')[0]
    $cand = Join-Path $dllDir "$name.dll"
    if (Test-Path $cand) { return [System.Reflection.Assembly]::LoadFrom($cand) }
    return $null
}
[System.AppDomain]::CurrentDomain.add_AssemblyResolve($onResolve)

$loaded = @{}
foreach ($d in $targetDlls) {
    $p = Join-Path $dllDir $d
    if (-not (Test-Path $p)) { Log "  缺少: $p"; continue }
    try {
        $asm = [System.Reflection.Assembly]::LoadFrom($p)
        $loaded[$d] = $asm
        Log "  已加载: $d"
    } catch {
        Log "  加载失败: $d -> $($_.Exception.Message)"
    }
}

# 枚举读锁相关的公开/非公开方法
Log "`n----- 读锁相关方法（类型.方法(参数)）-----"
$readMethodNames = 'GetAllLockInfo|GetAllLockInfoNew|GetLockInfo|ReadLockInfo|ReadInfoFromLock|GetAllSoft|GetSoftPowers|GetAuthorizeInfo|GetAuthInfoShow|GetCurrentNodeCount'
$flags = [System.Reflection.BindingFlags]'Public,NonPublic,Instance,Static'
$readTargets = New-Object System.Collections.Generic.List[object]
foreach ($asm in $loaded.Values) {
    $types = @()
    try { $types = $asm.GetTypes() } catch { $types = $_.Exception.Types | Where-Object { $_ } }
    foreach ($t in $types) {
        if (-not $t) { continue }
        $methods = @()
        try { $methods = $t.GetMethods($flags) } catch { continue }
        foreach ($m in $methods) {
            if ($m.Name -match $readMethodNames) {
                $ps = ($m.GetParameters() | ForEach-Object { "$($_.ParameterType.Name) $($_.Name)" }) -join ', '
                $line = "  {0}.{1}({2}) : {3} [static={4}]" -f $t.FullName, $m.Name, $ps, $m.ReturnType.Name, $m.IsStatic
                Log $line
                $readTargets.Add([pscustomobject]@{ Type = $t; Method = $m }) | Out-Null
            }
        }
    }
}

# 列出关键管理类的构造方式
Log "`n----- 关键类型构造函数 -----"
foreach ($tn in 'DogManager', 'SoftAuthorizeMan', 'PrivateSoftAuthorizeMan') {
    foreach ($asm in $loaded.Values) {
        $t = $asm.GetTypes() | Where-Object { $_ -and $_.Name -eq $tn } | Select-Object -First 1
        if ($t) {
            $ctors = $t.GetConstructors($flags)
            $props = ($t.GetProperties($flags) | Where-Object { $_.PropertyType.Name -match 'Singleton|Instance' }) 
            Log "  $($t.FullName): ctorCount=$($ctors.Count) isAbstract=$($t.IsAbstract)"
            foreach ($ctor in $ctors) {
                $ps = ($ctor.GetParameters() | ForEach-Object { $_.ParameterType.Name }) -join ', '
                Log "     ctor($ps) [public=$($ctor.IsPublic)]"
            }
            $inst = $t.GetProperties($flags) | Where-Object { $_.Name -match '(?i)instance' }
            foreach ($ip in $inst) { Log "     static-prop: $($ip.Name) : $($ip.PropertyType.Name)" }
        }
    }
}

# 完整转储关键类型的全部方法/属性，便于确定调用方式与初始化步骤
Log "`n----- 关键类型完整成员转储 -----"
$keyTypeNames = 'DogManager', 'SoftAuthorizeMan', 'PrivateSoftAuthorizeMan', 'HomeController', 'ClientController', 'ServiceController', 'SessionController', 'AuthHelper'
foreach ($tn in $keyTypeNames) {
    foreach ($asm in $loaded.Values) {
        $t = $null
        try { $t = $asm.GetTypes() | Where-Object { $_ -and $_.Name -eq $tn } | Select-Object -First 1 } catch { }
        if (-not $t) { continue }
        Log "  == $($t.FullName) (abstract=$($t.IsAbstract), sealed=$($t.IsSealed)) =="
        foreach ($m in ($t.GetMethods($flags) | Sort-Object Name)) {
            if ($m.Name -match '^(get_|set_|add_|remove_|ToString|GetHashCode|Equals|GetType|Finalize|MemberwiseClone)') { continue }
            $ps = ($m.GetParameters() | ForEach-Object { "$($_.ParameterType.Name) $($_.Name)" }) -join ', '
            Log ("     M {0}({1}) : {2} [static={3} public={4}]" -f $m.Name, $ps, $m.ReturnType.Name, $m.IsStatic, $m.IsPublic)
        }
        foreach ($pr in ($t.GetProperties($flags) | Sort-Object Name)) {
            Log ("     P {0} : {1}" -f $pr.Name, $pr.PropertyType.Name)
        }
    }
}

# 尝试实际调用（无参、静态或单例优先）
Log "`n----- 尝试调用读锁方法 -----"
function Try-InvokeReturn($obj, $method) {
    try {
        if ($method.GetParameters().Count -ne 0) { return $null }
        $r = $method.Invoke($obj, @())
        return $r
    } catch { Log "     调用 $($method.Name) 异常: $($_.Exception.InnerException.Message; $_.Exception.Message)"; return $null }
}

foreach ($rt in $readTargets) {
    $t = $rt.Type; $m = $rt.Method
    if ($m.GetParameters().Count -ne 0) { continue }
    $result = $null
    if ($m.IsStatic) {
        Log "  [static] $($t.FullName).$($m.Name)()"
        $result = Try-InvokeReturn $null $m
    } else {
        # 尝试单例属性
        $instObj = $null
        $instProp = $t.GetProperties($flags) | Where-Object { $_.Name -match '(?i)instance' -and $_.GetIndexParameters().Count -eq 0 } | Select-Object -First 1
        if ($instProp) {
            try { $instObj = $instProp.GetValue($null, $null) } catch { }
        }
        if (-not $instObj) {
            $ctor0 = $t.GetConstructors($flags) | Where-Object { $_.GetParameters().Count -eq 0 } | Select-Object -First 1
            if ($ctor0) { try { $instObj = $ctor0.Invoke(@()) } catch { } }
        }
        if ($instObj) {
            Log "  [inst]   $($t.FullName).$($m.Name)()"
            $result = Try-InvokeReturn $instObj $m
        } else {
            Log "  [skip]   $($t.FullName).$($m.Name)()  (无法获得实例)"
        }
    }
    if ($null -ne $result) {
        try {
            $json = [Newtonsoft.Json.JsonConvert]::SerializeObject($result)
        } catch {
            try { $json = $result | ConvertTo-Json -Depth 6 -Compress } catch { $json = [string]$result }
        }
        if ($json.Length -gt 4000) { $json = $json.Substring(0, 4000) + ' ...(truncated)' }
        Log "     >>> 返回: $json"
    }
}

# ---------- B) COM 控件 ----------
Log "`n===== B) AuthorizeInfoCtrl COM 控件 ====="
try {
    $interop = Join-Path $dllDir 'Interop.AuthorizeInfoCtrl.dll'
    if (Test-Path $interop) {
        $ia = [System.Reflection.Assembly]::LoadFrom($interop)
        Log "  已加载 Interop.AuthorizeInfoCtrl.dll，公开类型："
        foreach ($t in $ia.GetTypes()) { Log "    $($t.FullName)" }
    } else { Log "  未找到 Interop.AuthorizeInfoCtrl.dll" }
} catch { Log "  COM 反射失败: $($_.Exception.Message)" }

# ---------- C) 7799 Socket ----------
Log "`n===== C) 127.0.0.1:7799 Socket 观察 ====="
try {
    $c = New-Object System.Net.Sockets.TcpClient
    $iar = $c.BeginConnect('127.0.0.1', 7799, $null, $null)
    if ($iar.AsyncWaitHandle.WaitOne(2000, $false) -and $c.Connected) {
        $c.EndConnect($iar)
        Log "  已连接 7799。尝试读取服务器是否主动推送（2秒）..."
        $c.ReceiveTimeout = 2000
        $ns = $c.GetStream()
        Start-Sleep -Milliseconds 300
        $buf = New-Object byte[] 4096
        try {
            if ($ns.DataAvailable) {
                $n = $ns.Read($buf, 0, $buf.Length)
                $hex = ($buf[0..([Math]::Min($n, 64) - 1) ] | ForEach-Object { $_.ToString('X2') }) -join ' '
                Log "  收到 $n 字节: $hex"
            } else { Log "  无主动推送（需要客户端先发消息，协议为二进制/自定义）" }
        } catch { Log "  读取异常: $($_.Exception.Message)" }
        $c.Close()
    } else { Log "  无法连接 7799（服务可能未监听回环或被占用）" }
} catch { Log "  7799 连接异常: $($_.Exception.Message)" }

Log "`n完成。报告文件: $out"
Log "请把该文件内容发回。重点看 A) 部分哪个方法成功返回了 JSON（含锁号/软件/节点数）。"
