# Generate a candidate in a new directory; never publish or reuse bin artifacts.
# Requires preinstalled Go, go-winres and Inno Setup. Does not install dependencies.
param([Parameter(Mandatory=$true)][string]$CandidateDirectory)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '../../scripts/windows-build.ps1')
$work = New-WindowsCandidate $PSScriptRoot $CandidateDirectory
Set-Location $work
$env:PATH = "$env:USERPROFILE\go\bin;C:\Program Files\Go\bin;$env:PATH"
if ($env:XT_BUILD_TOOL_PATH) { $env:PATH = "$env:XT_BUILD_TOOL_PATH;$env:PATH" }

# 版本号有三处：version.go（程序自报，自动更新拿它比对）、setup.iss（安装包文件名，
# 面板按文件名解析版本）、winres.json（exe 属性）。任一处漏改都会让自动更新行为古怪，
# 所以打包前先卡死一致性。
function Get-Match($path, $pattern) {
    $m = Select-String -Path $path -Pattern $pattern
    if (-not $m) { throw "在 $path 里没找到版本号（正则：$pattern）" }
    return $m.Matches[0].Groups[1].Value
}

function Assert-Version($label, $goFile, $issFile, $winresFile) {
    $appVer = Get-Match $goFile      'AppVersion\s*=\s*"([\d.]+)"'
    $issVer = Get-Match $issFile     '#define MyAppVersion "([\d.]+)"'
    $resVer = Get-Match $winresFile  '"FileVersion":\s*"([\d.]+)"'
    if ($appVer -ne $issVer) { throw "$label 版本不一致：$goFile=$appVer  $issFile=$issVer" }
    if ($appVer -ne $resVer) { throw "$label 版本不一致：$goFile=$appVer  $winresFile=$resVer" }
    return $appVer
}

$storageVer = Assert-Version '储存端' 'cmd\storaged\version.go' 'installer\storage-setup.iss' 'cmd\storaged\winres\winres.json'
$clientVer  = Assert-Version '用户端' 'cmd\client\version.go'   'installer\client-setup.iss'  'cmd\client\winres\winres.json'
Assert-WindowsResource "storaged" $storageVer
Assert-WindowsResource "client" $clientVer
Write-Host "=== 储存端 $storageVer / 用户端 $clientVer ==="

Write-Host '=== 1/4 单元测试 ==='
go test ./internal/...
if ($LASTEXITCODE -ne 0) { throw 'tests failed' }

Write-Host '=== 2/4 生成资源（图标+清单+版本信息）==='
Push-Location cmd\storaged; go-winres make; Assert-NativeExit "storaged resources"; Pop-Location
Push-Location cmd\client; go-winres make; Assert-NativeExit "client resources"; Pop-Location

Write-Host '=== 3/4 编译 exe ==='
# 两端都是 Wails 界面程序，windowsgui 去掉控制台窗口；
# 储存端带 -service/-console 参数时仍能当服务和排障用。
go build -tags desktop,production -ldflags="-w -s -H windowsgui" -o bin\PinmingProjectsStorage.exe .\cmd\storaged
if ($LASTEXITCODE -ne 0) { throw 'build storaged failed' }
go build -tags desktop,production -ldflags="-w -s -H windowsgui" -o bin\PinmingProjectsClient.exe .\cmd\client
if ($LASTEXITCODE -ne 0) { throw 'build client failed' }
# 内部程序仍核验实际 PE 版本，但不再复制到最终候选目录作为绿色版。
$internalPrograms = @{ 'bin\PinmingProjectsStorage.exe'=$storageVer; 'bin\PinmingProjectsClient.exe'=$clientVer }
foreach ($program in $internalPrograms.GetEnumerator()) {
    $info = (Get-Item -LiteralPath $program.Key).VersionInfo
    $actual = '{0}.{1}.{2}.{3}' -f $info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart, $info.FilePrivatePart
    if ($actual -ne "$($program.Value).0") { throw "$($program.Key) 内部程序版本与安装候选版本不一致" }
}

Write-Host '=== 4/4 打安装包 ==='
$iscc = @(
    $env:XT_BUILD_ISCC,
    "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe",
    'C:\Program Files (x86)\Inno Setup 6\ISCC.exe'
) | Where-Object { $_ -and (Test-Path -LiteralPath $_) } | Select-Object -First 1
if (-not $iscc) { throw '未找到 ISCC.exe，请安装 Inno Setup 6' }
& $iscc "/DMyFileVersion=$storageVer.0" installer\storage-setup.iss
if ($LASTEXITCODE -ne 0) { throw 'ISCC storage failed' }
& $iscc "/DMyFileVersion=$clientVer.0" installer\client-setup.iss
if ($LASTEXITCODE -ne 0) { throw 'ISCC client failed' }

Complete-WindowsCandidate $work @(
    "installer/Output/XT项目管理-储存端-Setup-$storageVer.exe",
    "installer/Output/XT项目管理-用户端-Setup-$clientVer.exe"
) -ExpectedVersions @{
    "XT项目管理-储存端-Setup-$storageVer.exe"=$storageVer
    "XT项目管理-用户端-Setup-$clientVer.exe"=$clientVer
}
