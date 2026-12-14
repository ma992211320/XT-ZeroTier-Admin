# Build only an explicit meshhelper beta in an isolated Windows candidate.
param(
    [Parameter(Mandatory=$true)][string]$CandidateDirectory,
    [Parameter(Mandatory=$true)][ValidatePattern('^CS\d+\.\d+\.\d+$')][string]$Version
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '../../scripts/windows-build.ps1')
$work = New-WindowsCandidate $PSScriptRoot $CandidateDirectory
Set-Location $work
if ($env:XT_BUILD_TOOL_PATH) { $env:PATH = "$env:XT_BUILD_TOOL_PATH;$env:PATH" }
$numeric = $Version.Substring(2)
$resourcePath = Join-Path $work 'cmd/meshhelper/winres/winres.json'
$resource = Get-Content -Raw -Encoding UTF8 $resourcePath | ConvertFrom-Json
$resource.RT_MANIFEST.'#1'.'0409'.identity.version = "$numeric.0"
$versionResource = $resource.RT_VERSION.'#1'.'0000'
$versionResource.fixed.file_version = "$numeric.0"
$versionResource.fixed.product_version = "$numeric.0"
foreach ($language in $versionResource.info.PSObject.Properties) {
    $language.Value.FileVersion = $numeric
    $language.Value.ProductVersion = $numeric
    $language.Value.ProductName = 'XT组网助手（测试版）'
    $language.Value.FileDescription = "XT组网助手 $Version 测试版"
}
[IO.File]::WriteAllText($resourcePath, ($resource | ConvertTo-Json -Depth 30), (New-Object Text.UTF8Encoding($false)))
Write-Host "Building XT MeshHelper beta $Version"
$env:XT_WFP_ISOLATED_VM_TEST = ''
$env:XT_DNS_NATIVE_READ_TEST = ''
$env:XT_POLICY_CORE_VALIDATOR = Join-Path $work 'installer/redist/meshcore/XTMeshCore.exe'
go test ./internal/meshapps ./internal/meshwake ./internal/meshagent ./internal/update ./internal/meshroute ./internal/meshtransport ./internal/meshguard ./internal/meshdns ./internal/meshaudit ./internal/unlock ./internal/meshpreflight ./internal/meshbrowsercheck ./internal/meshcorecheck ./internal/meshtunaddr ./internal/meshtimezone ./internal/meshclash ./internal/meshcontrol ./internal/meshtraffic
Assert-NativeExit 'Windows native regression tests'
go test -v ./internal/meshrule
Assert-NativeExit 'Windows bundled-core DNS regression tests'
go test -v -tags desktop,production ./internal/meshdesk
Assert-NativeExit 'Windows meshhelper state tests'
Push-Location cmd/meshhelper
go-winres make --arch amd64 --product-version $numeric --file-version "$numeric.0"
Assert-NativeExit 'meshhelper resources'
Pop-Location
go build -tags desktop,production -ldflags "-w -s -H windowsgui -X pinming-remote/internal/meshdesk.AppVersion=$Version" -o bin/XTMeshHelper.exe ./cmd/meshhelper
Assert-NativeExit 'meshhelper build'
$pe = (Get-Item bin/XTMeshHelper.exe).VersionInfo
if ($pe.FileVersion -ne "$numeric.0" -and $pe.FileVersion -ne $numeric) { throw "Main PE version mismatch: $($pe.FileVersion)" }
$iscc = @($env:XT_BUILD_ISCC, "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe", 'C:\Program Files (x86)\Inno Setup 6\ISCC.exe') | Where-Object { $_ -and (Test-Path -LiteralPath $_) } | Select-Object -First 1
if (-not $iscc) { throw 'ISCC.exe is unavailable' }
foreach ($relative in @('installer/meshhelper.iss', 'installer/ChineseSimplified.isl')) {
    $path = Join-Path $work $relative
    $text = Get-Content -Raw -Encoding UTF8 -LiteralPath $path
    [IO.File]::WriteAllText($path, $text, (New-Object Text.UTF8Encoding($true)))
}
& $iscc /Q "/DMyAppVersion=$Version" "/DMyFileVersion=$numeric.0" /DMeshBeta=1 installer/meshhelper.iss
Assert-NativeExit 'meshhelper beta installer'
$package = "测试版-XT组网助手-Setup-$Version.exe"
Complete-WindowsCandidate $work @("installer/OutputMeshHelper/$package") -ExpectedVersions @{ $package=$numeric }
