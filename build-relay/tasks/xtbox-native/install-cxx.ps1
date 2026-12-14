param([string]$OutputDirectory,[string]$Project)
. (Join-Path $PSScriptRoot 'common.ps1')
$result = [ordered]@{stage='Visual Studio C++'; status='preparing'; restarted=$false; reboot_required=$false}
try {
    Publish-XTNativeProgress 'Preparing Visual Studio C++ x64 and Windows SDK'
    $installation = Get-XTVisualStudio
    if (-not $installation) {
        $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
        if (-not (New-Object Security.Principal.WindowsPrincipal($identity)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            throw 'Installing Visual Studio C++ requires an elevated build client. Restart this client as administrator and retry.'
        }
        $lock = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'vs-tool.json') -Raw -Encoding UTF8 | ConvertFrom-Json
        $installer = Join-Path $PSScriptRoot 'vs_BuildTools.exe'
        if ((Get-FileHash -LiteralPath $installer -Algorithm SHA256).Hash -ne $lock.sha256) { throw 'Microsoft installer checksum mismatch' }
        $signature = Get-AuthenticodeSignature -LiteralPath $installer
        if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch 'Microsoft Corporation') { throw 'Microsoft build tools signature verification failed' }
        Publish-XTNativeProgress 'Installing Microsoft C++ build tools and Windows SDK; first installation can take several minutes'
        $arguments = @('--quiet','--wait','--norestart','--nocache','--add','Microsoft.VisualStudio.Workload.VCTools','--add','Microsoft.VisualStudio.Component.VC.Tools.x86.x64','--add','Microsoft.VisualStudio.Component.Windows11SDK.26100','--add','Microsoft.VisualStudio.Component.VC.CMake.Project')
        $process = Start-Process -FilePath $installer -ArgumentList $arguments -PassThru
        $lastUpdate = Get-Date
        while (-not $process.WaitForExit(1000)) {
            if (((Get-Date)-$lastUpdate).TotalSeconds -ge 30) {
                Publish-XTNativeProgress 'Microsoft C++ and Windows SDK installation is still running'
                $lastUpdate=Get-Date
            }
        }
        $code = $process.ExitCode
        $result.installer_exit_code=$code
        if ($code -eq 3010) { $result.reboot_required=$true }
        elseif ($code -ne 0) { throw "Visual Studio installer failed with exit code $code" }
        $installation=Get-XTVisualStudio
        if (-not $installation) { throw 'Visual Studio C++ tools were not detected after installation' }
    }
    Import-XTDeveloperEnvironment $installation
    $testRoot=Join-Path (Split-Path $OutputDirectory -Parent) 'cxx-test'
    New-Item -ItemType Directory -Path $testRoot | Out-Null
    $source=Join-Path $testRoot 'test.cpp'
    "#include <windows.h>`n#include <iostream>`nint main(){std::cout<<`"XTBox MSVC and Windows SDK OK`";return 0;}`n" | Set-Content -LiteralPath $source -Encoding ASCII
    Push-Location $testRoot
    try {
        Invoke-XTNativeCommand 'cl.exe' @('/nologo','/EHsc',$source,('/Fe:'+(Join-Path $testRoot 'test.exe')),'/link','user32.lib') 'C++/Windows SDK smoke compilation'
        Invoke-XTNativeCommand (Join-Path $testRoot 'test.exe') @() 'C++ smoke execution'
    } finally { Pop-Location }
    $result.status='verified'; $result.installation=$installation
    $result.compiler=(Get-Command cl.exe).Source
    $result.resource_compiler=(Get-Command rc.exe).Source
    Publish-XTNativeProgress 'C++ x64 and Windows SDK verified; preparing the remaining XTBox native dependencies'
} catch {
    $result.status='failed'; $result.error=$_.Exception.Message
    Publish-XTNativeProgress 'Visual Studio C++ preparation failed' 'failed' $_.Exception.Message
    throw
} finally {
    $result | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'cxx-environment.json') -Encoding UTF8
}
