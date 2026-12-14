# Generate a candidate in a new directory; never publish or reuse bin artifacts.
# Requires preinstalled Go, go-winres and Inno Setup. Does not install dependencies.
param([Parameter(Mandatory=$true)][string]$CandidateDirectory)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '../../scripts/windows-build.ps1')
$work = New-WindowsCandidate $PSScriptRoot $CandidateDirectory
Set-Location $work
$env:PATH = "$env:USERPROFILE\go\bin;C:\Program Files\Go\bin;$env:PATH"
if ($env:XT_BUILD_TOOL_PATH) { $env:PATH = "$env:XT_BUILD_TOOL_PATH;$env:PATH" }

# 版本一致性：cmd\assist\version.go 的 AppVersion 与 installer\setup.iss 的 MyAppVersion 必须相同
$appVer = (Select-String -Path 'cmd\assist\version.go' -Pattern 'AppVersion\s*=\s*"([\d.]+)"').Matches[0].Groups[1].Value
$issVer = (Select-String -Path 'installer\setup.iss' -Pattern '#define MyAppVersion "([\d.]+)"').Matches[0].Groups[1].Value
if ($appVer -ne $issVer) { throw "版本不一致：version.go=$appVer setup.iss=$issVer，两处改成一样再打包" }
# Inno 6 无 UTF-8 BOM 时按系统 ANSI 读脚本，Wine/英文环境会把中文打成乱码
foreach ($f in @('installer\setup.iss', 'installer\ChineseSimplified.isl')) {
    $b = [System.IO.File]::ReadAllBytes((Join-Path $work $f))
    if ($b.Length -lt 3 -or $b[0] -ne 0xEF -or $b[1] -ne 0xBB -or $b[2] -ne 0xBF) {
        throw "$f 缺少 UTF-8 BOM，用支持 BOM 的编辑器另存后再打包"
    }
}
Assert-WindowsResource "assist" $appVer
Assert-WindowsResource "agent" $appVer
Write-Host "=== 版本 $appVer ==="

Write-Host '=== 1/4 单元测试 ==='
go test ./internal/...
if ($LASTEXITCODE -ne 0) { throw 'tests failed' }

Write-Host '=== 2/4 生成资源（图标+清单+版本信息）==='
Push-Location cmd\assist; go-winres make --file-version "$appVer.0" --product-version "$appVer"; Assert-NativeExit "assist resources"; Pop-Location
Push-Location cmd\agent; go-winres make --file-version "$appVer.0" --product-version "$appVer"; Assert-NativeExit "agent resources"; Pop-Location

Write-Host '=== 3/4 编译 exe ==='
go build -ldflags="-w -s" -o bin\PinmingLockAgent.exe .\cmd\agent
Assert-NativeExit "agent build"
go build -tags desktop,production -ldflags="-w -s -H windowsgui" -o bin\PinmingRemoteAssist.exe .\cmd\assist
if ($LASTEXITCODE -ne 0) { throw 'build failed' }
# 内部程序不作为独立绿色版导出，但继续核验其实际 PE 版本。
$internalPrograms = @{ 'bin\PinmingRemoteAssist.exe'=$appVer; 'bin\PinmingLockAgent.exe'=$appVer }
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
& $iscc "/DMyFileVersion=$appVer.0" installer\setup.iss
if ($LASTEXITCODE -ne 0) { throw 'ISCC failed' }

Complete-WindowsCandidate $work @(
    "installer/Output/XT远程修复助手-Setup-$appVer.exe"
) -ExpectedVersions @{ "XT远程修复助手-Setup-$appVer.exe"=$appVer }
