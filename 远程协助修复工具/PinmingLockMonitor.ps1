<#
  PinmingLockMonitor.ps1
  品茗网络锁监控工具（第二版：授权 + 在线使用）

  在你自己的电脑上运行。两个页签：

  1) 软件授权（读锁明文）
     数据来自官方“通用读锁工具” ReadLock.exe 读锁后写入的明文日志 error.log。
     解析出：锁号、硬件号、每个软件的“授权节点数 + 到期日”。
     授权增减、改期后，只要用 ReadLock 重新读一次锁，这里刷新即可自动更新，绝不写死。

     ReadLock.exe 默认位置：
       F:\PinMing\PMSS\品茗盒子+\Tools\RockTool\ReadLock.exe
     其明文日志：同目录 error.log（本工具自动定位；也可手动选择）。

  2) 在线使用（服务日志）
     数据来自锁主机服务日志 log_YYYYMMDD.log（把当天日志复制到本机某目录）。
     解析出：连接了哪些节点（机器）、几个会话、在用哪些软件，并按“在线窗口”统计活跃数。

  运行：
    右键本文件 -> 使用 PowerShell 运行
    或： powershell -ExecutionPolicy Bypass -File .\PinmingLockMonitor.ps1
  可选参数：
    -ReadLockLog '路径'     ReadLock 的 error.log（默认自动定位）
    -LogPath '路径'         服务日志文件或所在文件夹（默认：本工程\锁主机文件）
    -OnlineMinutes 30       “在线窗口”分钟数（相对日志最后时间）
    -SelfTest               仅跑解析自测，不弹界面
#>

[CmdletBinding()]
param(
    [string]$ReadLockLog = '',
    [string]$LogPath = '',
    [int]$OnlineMinutes = 30,
    [switch]$SelfTest
)

Set-StrictMode -Off
$ErrorActionPreference = 'Stop'

# ---------------------------------------------------------------------------
# SoftId -> 中文名 映射表（来自锁主机 ServerConfig.ini [SoftId] 段）
# ---------------------------------------------------------------------------
$script:SoftIdMap = @{}
$mapPath = Join-Path $PSScriptRoot 'data\softid-map.json'
if (Test-Path $mapPath) {
    try {
        $raw = Get-Content -Path $mapPath -Raw -Encoding UTF8
        $obj = $raw | ConvertFrom-Json
        foreach ($p in $obj.PSObject.Properties) { $script:SoftIdMap[[string]$p.Name] = [string]$p.Value }
    } catch { }
}
function Get-SoftName([string]$id) {
    if ($script:SoftIdMap.ContainsKey($id)) { return $script:SoftIdMap[$id] }
    return "SoftId $id"
}

# ---------------------------------------------------------------------------
# 读锁明文（授权）解析
#   error.log 里每次读锁会追加一行，含：
#   ..."Item":"True||PMS-N00001|10000001|961,10,9999-12-31;...;1,10,9999-12-31|<明细段>","TotalCount":0...
#   竖线分段： True | (空) | 锁号 | 硬件号 | 授权段 | 明细段
#   授权段每项： softId,授权节点数,到期日     到期日 9999-12-31 视为“永久”
# ---------------------------------------------------------------------------
$script:AuthItemRegex = [regex]'"Item"\s*:\s*"(?<item>True\|\|[^"]*)"'

function Find-ReadLockLog {
    # 已知优先位置（含中文目录，用通配解析）
    $known = @(
        'F:\PinMing\PMSS\*\Tools\RockTool\error.log',
        'D:\PinMing\PMSS\*\Tools\RockTool\error.log',
        'C:\PinMing\PMSS\*\Tools\RockTool\error.log'
    )
    foreach ($g in $known) {
        $hit = Get-ChildItem -Path $g -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime | Select-Object -Last 1
        if ($hit) { return $hit.FullName }
    }
    # 兜底：在常见根目录下找 ReadLock.exe，取同目录 error.log
    foreach ($root in @('F:\PinMing', 'D:\PinMing', 'C:\PinMing', 'F:\PinMing\PMSS')) {
        if (Test-Path -LiteralPath $root) {
            $exe = Get-ChildItem -LiteralPath $root -Recurse -File -Filter 'ReadLock.exe' -ErrorAction SilentlyContinue | Select-Object -First 1
            if ($exe) {
                $el = Join-Path $exe.Directory.FullName 'error.log'
                if (Test-Path -LiteralPath $el) { return $el }
            }
        }
    }
    return ''
}

function Parse-AuthText([string]$text) {
    # 返回最新一条读锁明文的解析结果，或 $null
    if (-not $text) { return $null }
    $matches = $script:AuthItemRegex.Matches($text)
    if ($matches.Count -eq 0) { return $null }
    $item = $matches[$matches.Count - 1].Groups['item'].Value
    $parts = $item.Split('|')

    $lockIdx = -1
    for ($i = 0; $i -lt $parts.Count; $i++) {
        if ($parts[$i] -match '^PMS-') { $lockIdx = $i; break }
    }
    if ($lockIdx -lt 0) { return $null }

    $lockCode = $parts[$lockIdx]
    $hardware = if ($lockIdx + 1 -lt $parts.Count) { $parts[$lockIdx + 1] } else { '' }
    $authSeg = if ($lockIdx + 2 -lt $parts.Count) { $parts[$lockIdx + 2] } else { '' }

    $softwares = New-Object System.Collections.Generic.List[object]
    foreach ($entry in ($authSeg -split ';')) {
        $e = $entry.Trim()
        if (-not $e) { continue }
        $f = $e.Split(',')
        if ($f.Count -lt 3) { continue }
        $sid = $f[0].Trim()
        $nodes = $f[1].Trim()
        $expire = $f[2].Trim()
        $isPerm = ($expire -like '9999-*')
        $softwares.Add([pscustomobject]@{
                SoftId  = $sid
                Name    = (Get-SoftName $sid)
                Nodes   = $nodes
                Expire  = $expire
                IsPerm  = $isPerm
            }) | Out-Null
    }

    return [pscustomobject]@{
        LockCode   = $lockCode
        Hardware   = $hardware
        Softwares  = $softwares
        Raw        = $item
    }
}

function Read-AuthInfo([string]$path) {
    if (-not $path -or -not (Test-Path -LiteralPath $path)) { return $null }
    $txt = $null
    try { $txt = [IO.File]::ReadAllText($path, [Text.Encoding]::Default) } catch { try { $txt = Get-Content -LiteralPath $path -Raw } catch { } }
    return (Parse-AuthText $txt)
}

# ---------------------------------------------------------------------------
# 服务日志解析（在线使用）
# 申请Token 行示例：
# 2026-08-26 08:49:11,021 [137] INFO  ...TokenController - 用户,DEMO-PC-01 申请Token：<hash>@softid@19@pss_101
# ---------------------------------------------------------------------------
$script:TokenRegex = [regex]'(?<ts>\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?TokenController\s*-\s*用户,(?<machine>[^,\s]+)\s*申请Token[:：]\s*(?<hash>[0-9a-fA-F]+)@softid@(?<softid>\d+)@(?<sess>\S*)'

function Get-LogFiles([string]$path) {
    if (-not $path) { return @() }
    if (Test-Path -LiteralPath $path -PathType Leaf) { return @((Get-Item -LiteralPath $path)) }
    if (Test-Path -LiteralPath $path -PathType Container) {
        return @(Get-ChildItem -LiteralPath $path -Filter 'log_*.log' -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime)
    }
    return @()
}

function Parse-LogText([string]$text) {
    $events = New-Object System.Collections.Generic.List[object]
    if (-not $text) { return $events }
    foreach ($m in $script:TokenRegex.Matches($text)) {
        $tsStr = $m.Groups['ts'].Value
        $ts = [datetime]::MinValue
        [void][datetime]::TryParseExact($tsStr, 'yyyy-MM-dd HH:mm:ss', [Globalization.CultureInfo]::InvariantCulture, [Globalization.DateTimeStyles]::None, [ref]$ts)
        $events.Add([pscustomobject]@{
                Time    = $ts
                Machine = $m.Groups['machine'].Value
                SoftId  = $m.Groups['softid'].Value
                Session = $m.Groups['sess'].Value
            }) | Out-Null
    }
    return $events
}

function Read-AllEvents([string]$path) {
    $files = Get-LogFiles $path
    $all = New-Object System.Collections.Generic.List[object]
    $names = @()
    foreach ($f in $files) {
        $names += $f.Name
        $txt = $null
        try { $txt = [IO.File]::ReadAllText($f.FullName, [Text.Encoding]::Default) } catch { try { $txt = Get-Content -LiteralPath $f.FullName -Raw } catch { } }
        foreach ($e in (Parse-LogText $txt)) { $all.Add($e) | Out-Null }
    }
    return [pscustomobject]@{ Events = $all; Files = $names }
}

# ---------------------------------------------------------------------------
# 自测
# ---------------------------------------------------------------------------
if ($SelfTest) {
    Write-Host '=== 授权解析自测 ==='
    $authSample = '2026.8.27 12:37:39...{"Msg":"ok","Success":true,"Code":0,"Items":null,"Item":"True||PMS-N00001|10000001|961,10,9999-12-31;261,10,2028-05-27;1,10,9999-12-31|1,51,1,4,10,3709,36135","TotalCount":0}'
    $a = Parse-AuthText $authSample
    if ($a) {
        Write-Host ("锁号: {0}  硬件号: {1}  软件数: {2}" -f $a.LockCode, $a.Hardware, $a.Softwares.Count)
        foreach ($s in $a.Softwares) {
            $exp = if ($s.IsPerm) { '永久' } else { $s.Expire }
            Write-Host ("  [{0}] {1}  授权 {2} 节点  到期 {3}" -f $s.SoftId, $s.Name, $s.Nodes, $exp)
        }
    } else { Write-Host '授权解析失败' }

    Write-Host ''
    Write-Host '=== 服务日志解析自测 ==='
    $sample = @'
2026-08-26 08:49:11,021 [137] INFO  PMSoft.NetServer.Bll.Controllers.TokenController - 用户,DEMO-PC-01 申请Token：aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@softid@19@pss_101
2026-08-26 13:24:10,912 [107] INFO  PMSoft.NetServer.Bll.Controllers.TokenController - 用户,DEMO-PC-02 申请Token：bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@261@
'@
    $ev = Parse-LogText $sample
    Write-Host ("解析到事件数: " + $ev.Count)
    foreach ($e in $ev) { Write-Host ("  " + $e.Machine + " -> softid " + $e.SoftId + " (" + (Get-SoftName $e.SoftId) + ")") }
    return
}

# ---------------------------------------------------------------------------
# 默认路径
# ---------------------------------------------------------------------------
if (-not $ReadLockLog) { $ReadLockLog = (Find-ReadLockLog) }
if (-not $LogPath) {
    $cand = Join-Path $PSScriptRoot '锁主机文件'
    if (Test-Path $cand) { $LogPath = $cand } else { $LogPath = $PSScriptRoot }
}

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing

# ---------------------------------------------------------------------------
# 界面
# ---------------------------------------------------------------------------
$form = New-Object System.Windows.Forms.Form
$form.Text = '品茗网络锁监控'
$form.Size = New-Object System.Drawing.Size(960, 680)
$form.StartPosition = 'CenterScreen'
$form.Font = New-Object System.Drawing.Font('Microsoft YaHei UI', 9)

$status = New-Object System.Windows.Forms.StatusStrip
$statusLabel = New-Object System.Windows.Forms.ToolStripStatusLabel
$statusLabel.Text = '就绪'
[void]$status.Items.Add($statusLabel)
$form.Controls.Add($status)

$tabs = New-Object System.Windows.Forms.TabControl
$tabs.Dock = 'Fill'
$form.Controls.Add($tabs)
$tabs.BringToFront()

# ===========================================================================
# 页签 1：软件授权（读锁明文）
# ===========================================================================
$tabAuth = New-Object System.Windows.Forms.TabPage
$tabAuth.Text = '软件授权（读锁）'
$tabs.TabPages.Add($tabAuth)

$lblAuthPath = New-Object System.Windows.Forms.Label
$lblAuthPath.Text = '读锁日志:'
$lblAuthPath.Location = New-Object System.Drawing.Point(12, 15)
$lblAuthPath.AutoSize = $true
$tabAuth.Controls.Add($lblAuthPath)

$txtAuthPath = New-Object System.Windows.Forms.TextBox
$txtAuthPath.Location = New-Object System.Drawing.Point(78, 12)
$txtAuthPath.Size = New-Object System.Drawing.Size(500, 25)
$txtAuthPath.Text = $ReadLockLog
$txtAuthPath.Anchor = 'Top,Left,Right'
$tabAuth.Controls.Add($txtAuthPath)

$btnAuthBrowse = New-Object System.Windows.Forms.Button
$btnAuthBrowse.Text = '选文件'
$btnAuthBrowse.Location = New-Object System.Drawing.Point(586, 11)
$btnAuthBrowse.Size = New-Object System.Drawing.Size(66, 26)
$btnAuthBrowse.Anchor = 'Top,Right'
$tabAuth.Controls.Add($btnAuthBrowse)

$btnAuthRefresh = New-Object System.Windows.Forms.Button
$btnAuthRefresh.Text = '刷新'
$btnAuthRefresh.Location = New-Object System.Drawing.Point(656, 11)
$btnAuthRefresh.Size = New-Object System.Drawing.Size(66, 26)
$btnAuthRefresh.Anchor = 'Top,Right'
$tabAuth.Controls.Add($btnAuthRefresh)

$btnRunReadLock = New-Object System.Windows.Forms.Button
$btnRunReadLock.Text = '运行读锁工具'
$btnRunReadLock.Location = New-Object System.Drawing.Point(726, 11)
$btnRunReadLock.Size = New-Object System.Drawing.Size(112, 26)
$btnRunReadLock.Anchor = 'Top,Right'
$tabAuth.Controls.Add($btnRunReadLock)

$lblLock = New-Object System.Windows.Forms.Label
$lblLock.Location = New-Object System.Drawing.Point(12, 46)
$lblLock.Size = New-Object System.Drawing.Size(900, 24)
$lblLock.Anchor = 'Top,Left,Right'
$lblLock.Font = New-Object System.Drawing.Font('Microsoft YaHei UI', 11, [System.Drawing.FontStyle]::Bold)
$lblLock.Text = '锁号: —    硬件号: —'
$tabAuth.Controls.Add($lblLock)

$treeAuth = New-Object System.Windows.Forms.TreeView
$treeAuth.Location = New-Object System.Drawing.Point(12, 76)
$treeAuth.Size = New-Object System.Drawing.Size(912, 512)
$treeAuth.Anchor = 'Top,Bottom,Left,Right'
$treeAuth.HideSelection = $false
$tabAuth.Controls.Add($treeAuth)

# ===========================================================================
# 页签 2：在线使用（服务日志）
# ===========================================================================
$tabUse = New-Object System.Windows.Forms.TabPage
$tabUse.Text = '在线使用（服务日志）'
$tabs.TabPages.Add($tabUse)

$lblPath = New-Object System.Windows.Forms.Label
$lblPath.Text = '日志路径:'
$lblPath.Location = New-Object System.Drawing.Point(12, 15)
$lblPath.AutoSize = $true
$tabUse.Controls.Add($lblPath)

$txtPath = New-Object System.Windows.Forms.TextBox
$txtPath.Location = New-Object System.Drawing.Point(78, 12)
$txtPath.Size = New-Object System.Drawing.Size(560, 25)
$txtPath.Text = $LogPath
$txtPath.Anchor = 'Top,Left,Right'
$tabUse.Controls.Add($txtPath)

$btnBrowseFile = New-Object System.Windows.Forms.Button
$btnBrowseFile.Text = '选文件'
$btnBrowseFile.Location = New-Object System.Drawing.Point(646, 11)
$btnBrowseFile.Size = New-Object System.Drawing.Size(66, 26)
$btnBrowseFile.Anchor = 'Top,Right'
$tabUse.Controls.Add($btnBrowseFile)

$btnBrowseDir = New-Object System.Windows.Forms.Button
$btnBrowseDir.Text = '选目录'
$btnBrowseDir.Location = New-Object System.Drawing.Point(716, 11)
$btnBrowseDir.Size = New-Object System.Drawing.Size(66, 26)
$btnBrowseDir.Anchor = 'Top,Right'
$tabUse.Controls.Add($btnBrowseDir)

$btnRefresh = New-Object System.Windows.Forms.Button
$btnRefresh.Text = '刷新'
$btnRefresh.Location = New-Object System.Drawing.Point(786, 11)
$btnRefresh.Size = New-Object System.Drawing.Size(112, 26)
$btnRefresh.Anchor = 'Top,Right'
$tabUse.Controls.Add($btnRefresh)

$grpBy = New-Object System.Windows.Forms.GroupBox
$grpBy.Text = '视图'
$grpBy.Location = New-Object System.Drawing.Point(12, 46)
$grpBy.Size = New-Object System.Drawing.Size(220, 52)
$tabUse.Controls.Add($grpBy)

$rbSoft = New-Object System.Windows.Forms.RadioButton
$rbSoft.Text = '按软件'
$rbSoft.Location = New-Object System.Drawing.Point(12, 20)
$rbSoft.AutoSize = $true
$rbSoft.Checked = $true
$grpBy.Controls.Add($rbSoft)

$rbMachine = New-Object System.Windows.Forms.RadioButton
$rbMachine.Text = '按机器'
$rbMachine.Location = New-Object System.Drawing.Point(110, 20)
$rbMachine.AutoSize = $true
$grpBy.Controls.Add($rbMachine)

$lblWin = New-Object System.Windows.Forms.Label
$lblWin.Text = '在线窗口(分钟):'
$lblWin.Location = New-Object System.Drawing.Point(246, 62)
$lblWin.AutoSize = $true
$tabUse.Controls.Add($lblWin)

$numWin = New-Object System.Windows.Forms.NumericUpDown
$numWin.Location = New-Object System.Drawing.Point(346, 60)
$numWin.Size = New-Object System.Drawing.Size(60, 25)
$numWin.Minimum = 1
$numWin.Maximum = 1440
$numWin.Value = [Math]::Min(1440, [Math]::Max(1, $OnlineMinutes))
$tabUse.Controls.Add($numWin)

$chkOnlineOnly = New-Object System.Windows.Forms.CheckBox
$chkOnlineOnly.Text = '只看在线窗口内'
$chkOnlineOnly.Location = New-Object System.Drawing.Point(420, 62)
$chkOnlineOnly.AutoSize = $true
$chkOnlineOnly.Checked = $false
$tabUse.Controls.Add($chkOnlineOnly)

$chkAuto = New-Object System.Windows.Forms.CheckBox
$chkAuto.Text = '自动刷新(5秒)'
$chkAuto.Location = New-Object System.Drawing.Point(560, 62)
$chkAuto.AutoSize = $true
$tabUse.Controls.Add($chkAuto)

$tree = New-Object System.Windows.Forms.TreeView
$tree.Location = New-Object System.Drawing.Point(12, 108)
$tree.Size = New-Object System.Drawing.Size(912, 480)
$tree.Anchor = 'Top,Bottom,Left,Right'
$tree.HideSelection = $false
$tabUse.Controls.Add($tree)

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 5000

# ---------------------------------------------------------------------------
# 在线占用统计（供授权页合并显示：每个 softid 当前在线机器数）
# ---------------------------------------------------------------------------
function Get-OnlineCountBySoft {
    $map = @{}
    try {
        $res = Read-AllEvents $txtPath.Text.Trim()
        $events = $res.Events
        if (-not $events -or $events.Count -eq 0) { return $map }
        $latest = ($events | Measure-Object -Property Time -Maximum).Maximum
        $winMin = [int]$numWin.Value
        $threshold = $latest.AddMinutes(-$winMin)
        $online = @($events | Where-Object { $_.Time -ge $threshold })
        foreach ($g in ($online | Group-Object SoftId)) {
            $machines = @($g.Group | Select-Object -ExpandProperty Machine -Unique)
            $map[[string]$g.Name] = $machines.Count
        }
    } catch { }
    return $map
}

# ---------------------------------------------------------------------------
# 授权页渲染
# ---------------------------------------------------------------------------
function Invoke-AuthRefresh {
    try {
        $path = $txtAuthPath.Text.Trim()
        $info = Read-AuthInfo $path
        $treeAuth.BeginUpdate()
        $treeAuth.Nodes.Clear()

        if (-not $info) {
            $lblLock.Text = '锁号: —    硬件号: —'
            $statusLabel.Text = "未在读锁日志中找到明文。请先点[运行读锁工具]读一次锁，或手动选择 RockTool 目录下的 error.log。当前路径: $path"
            $treeAuth.EndUpdate()
            return
        }

        $lblLock.Text = ("锁号: {0}     硬件号: {1}     授权软件: {2} 个" -f $info.LockCode, $info.Hardware, $info.Softwares.Count)

        $online = Get-OnlineCountBySoft
        foreach ($s in ($info.Softwares | Sort-Object { [int]$_.SoftId })) {
            $exp = if ($s.IsPerm) { '永久' } else { $s.Expire }
            $usedTxt = if ($online.ContainsKey($s.SoftId)) { "当前在线 $($online[$s.SoftId]) 台" } else { '当前在线 —' }
            $node = New-Object System.Windows.Forms.TreeNode(("[{0}] {1}   —   授权 {2} 节点   到期 {3}   {4}" -f $s.SoftId, $s.Name, $s.Nodes, $exp, $usedTxt))
            [void]$treeAuth.Nodes.Add($node)
        }

        $treeAuth.EndUpdate()
        $lastWrite = try { (Get-Item -LiteralPath $path).LastWriteTime.ToString('yyyy-MM-dd HH:mm:ss') } catch { '未知' }
        $statusLabel.Text = ("授权读取成功  |  锁号 {0}  |  授权软件 {1} 个  |  日志更新时间 {2}" -f $info.LockCode, $info.Softwares.Count, $lastWrite)
    } catch {
        $treeAuth.EndUpdate()
        $statusLabel.Text = "授权读取失败: " + $_.Exception.Message
    }
}

# ---------------------------------------------------------------------------
# 在线使用页渲染
# ---------------------------------------------------------------------------
function Invoke-Refresh {
    try {
        $path = $txtPath.Text.Trim()
        $res = Read-AllEvents $path
        $events = $res.Events
        $tree.BeginUpdate()
        $tree.Nodes.Clear()

        if (-not $events -or $events.Count -eq 0) {
            $statusLabel.Text = "未解析到任何 申请Token 记录。请确认日志路径正确（文件 log_YYYYMMDD.log 或其所在目录）。已扫描: " + (($res.Files -join ', '))
            $tree.EndUpdate()
            return
        }

        $latest = ($events | Measure-Object -Property Time -Maximum).Maximum
        $earliest = ($events | Measure-Object -Property Time -Minimum).Minimum
        $winMin = [int]$numWin.Value
        $threshold = $latest.AddMinutes(-$winMin)
        $useEvents = if ($chkOnlineOnly.Checked) { @($events | Where-Object { $_.Time -ge $threshold }) } else { @($events) }

        $onlineEvents = @($events | Where-Object { $_.Time -ge $threshold })
        $onlineMachines = @($onlineEvents | Select-Object -ExpandProperty Machine -Unique)
        $onlineSofts = @($onlineEvents | Select-Object -ExpandProperty SoftId -Unique)

        if ($rbSoft.Checked) {
            $bySoft = $useEvents | Group-Object SoftId | Sort-Object { [int]$_.Name }
            foreach ($g in $bySoft) {
                $sid = $g.Name
                $machines = @($g.Group | Select-Object -ExpandProperty Machine -Unique)
                $isOnline = $onlineSofts -contains $sid
                $mark = if ($isOnline) { '●' } else { '○' }
                $root = New-Object System.Windows.Forms.TreeNode("$mark [$sid] $(Get-SoftName $sid)  — 节点数 $($machines.Count)，记录 $($g.Count)")
                $byMachine = $g.Group | Group-Object Machine | Sort-Object Name
                foreach ($mg in $byMachine) {
                    $last = ($mg.Group | Measure-Object -Property Time -Maximum).Maximum
                    $onFlag = if ($last -ge $threshold) { '在线' } else { '离线' }
                    $sessions = @($mg.Group | Select-Object -ExpandProperty Session -Unique | Where-Object { $_ })
                    $child = New-Object System.Windows.Forms.TreeNode("$($mg.Name)   最后活跃 $($last.ToString('MM-dd HH:mm:ss'))  [$onFlag]  会话数 $($sessions.Count)  记录 $($mg.Count)")
                    [void]$root.Nodes.Add($child)
                }
                [void]$tree.Nodes.Add($root)
            }
        } else {
            $byMachine = $useEvents | Group-Object Machine | Sort-Object Name
            foreach ($g in $byMachine) {
                $last = ($g.Group | Measure-Object -Property Time -Maximum).Maximum
                $onFlag = if ($last -ge $threshold) { '在线' } else { '离线' }
                $mark = if ($last -ge $threshold) { '●' } else { '○' }
                $softs = @($g.Group | Select-Object -ExpandProperty SoftId -Unique)
                $root = New-Object System.Windows.Forms.TreeNode("$mark $($g.Name)   [$onFlag]  软件数 $($softs.Count)  记录 $($g.Count)  最后活跃 $($last.ToString('MM-dd HH:mm:ss'))")
                $bySoft = $g.Group | Group-Object SoftId | Sort-Object { [int]$_.Name }
                foreach ($sg in $bySoft) {
                    $slast = ($sg.Group | Measure-Object -Property Time -Maximum).Maximum
                    $child = New-Object System.Windows.Forms.TreeNode("[$($sg.Name)] $(Get-SoftName $sg.Name)   最后 $($slast.ToString('MM-dd HH:mm:ss'))  记录 $($sg.Count)")
                    [void]$root.Nodes.Add($child)
                }
                [void]$tree.Nodes.Add($root)
            }
        }

        $tree.ExpandAll()
        if ($tree.Nodes.Count -gt 0) { $tree.Nodes[0].EnsureVisible() }
        $tree.EndUpdate()

        $allMachines = @($events | Select-Object -ExpandProperty Machine -Unique)
        $allSofts = @($events | Select-Object -ExpandProperty SoftId -Unique)
        $statusLabel.Text = ("日志范围 {0} ~ {1}  |  在线窗口 {2} 分钟内: 节点 {3} 台 / 软件 {4} 个  |  全天累计: 节点 {5} 台 / 软件 {6} 个 / 记录 {7} 条" -f `
                $earliest.ToString('MM-dd HH:mm'), $latest.ToString('MM-dd HH:mm'), $winMin, `
                $onlineMachines.Count, $onlineSofts.Count, $allMachines.Count, $allSofts.Count, $events.Count)
    } catch {
        $tree.EndUpdate()
        $statusLabel.Text = "读取失败: " + $_.Exception.Message
    }
}

# ---------------------------------------------------------------------------
# 事件
# ---------------------------------------------------------------------------
$btnAuthRefresh.Add_Click({ Invoke-AuthRefresh })
$btnAuthBrowse.Add_Click({
        $dlg = New-Object System.Windows.Forms.OpenFileDialog
        $dlg.Filter = '读锁日志 (error.log)|error.log|日志文件 (*.log)|*.log|所有文件 (*.*)|*.*'
        if (Test-Path $txtAuthPath.Text) { try { $dlg.InitialDirectory = (Split-Path -Parent $txtAuthPath.Text) } catch { } }
        if ($dlg.ShowDialog() -eq 'OK') { $txtAuthPath.Text = $dlg.FileName; Invoke-AuthRefresh }
    })
$btnRunReadLock.Add_Click({
        try {
            $log = $txtAuthPath.Text.Trim()
            $exe = ''
            if ($log) { $cand = Join-Path (Split-Path -Parent $log) 'ReadLock.exe'; if (Test-Path -LiteralPath $cand) { $exe = $cand } }
            if (-not $exe) {
                $found = Get-ChildItem -Path 'F:\PinMing\PMSS\*\Tools\RockTool\ReadLock.exe' -File -ErrorAction SilentlyContinue | Select-Object -First 1
                if ($found) { $exe = $found.FullName }
            }
            if (-not $exe) { $statusLabel.Text = '未找到 ReadLock.exe，请手动选择 error.log 所在目录后重试。'; return }
            Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
            $statusLabel.Text = '已启动读锁工具。请在其中读锁（可指定锁主机 IP:7800），完成后点“刷新”。'
        } catch {
            $statusLabel.Text = '启动读锁工具失败: ' + $_.Exception.Message
        }
    })

$btnRefresh.Add_Click({ Invoke-Refresh })
$rbSoft.Add_CheckedChanged({ if ($rbSoft.Checked) { Invoke-Refresh } })
$rbMachine.Add_CheckedChanged({ if ($rbMachine.Checked) { Invoke-Refresh } })
$chkOnlineOnly.Add_CheckedChanged({ Invoke-Refresh })
$numWin.Add_ValueChanged({ Invoke-Refresh })

$btnBrowseFile.Add_Click({
        $dlg = New-Object System.Windows.Forms.OpenFileDialog
        $dlg.Filter = '日志文件 (*.log)|*.log|所有文件 (*.*)|*.*'
        if (Test-Path $txtPath.Text) { try { $dlg.InitialDirectory = (Split-Path -Parent $txtPath.Text) } catch { } }
        if ($dlg.ShowDialog() -eq 'OK') { $txtPath.Text = $dlg.FileName; Invoke-Refresh }
    })
$btnBrowseDir.Add_Click({
        $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
        if ($dlg.ShowDialog() -eq 'OK') { $txtPath.Text = $dlg.SelectedPath; Invoke-Refresh }
    })

$chkAuto.Add_CheckedChanged({ if ($chkAuto.Checked) { $timer.Start() } else { $timer.Stop() } })
$timer.Add_Tick({ Invoke-Refresh })

$form.Add_Shown({ Invoke-AuthRefresh; Invoke-Refresh })
[void]$form.ShowDialog()
$timer.Stop()
$timer.Dispose()
