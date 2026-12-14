param(
    [Parameter(Mandatory=$true)][string]$OutputDirectory,
    [Parameter(Mandatory=$true)][string]$AgentConfig
)
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
$OutputEncoding = [Console]::OutputEncoding
Write-Host '[startup] Checking whether this Windows computer can compile programs and installers'
. (Join-Path $PSScriptRoot 'examples/windows-environment.ps1')
$project = Join-Path (Split-Path $OutputDirectory -Parent) 'startup-project'
New-Item -ItemType Directory -Path $project -Force | Out-Null
"module xt.local/compilercheck`n`ngo 1.27.0`n" | Set-Content -LiteralPath (Join-Path $project 'go.mod') -Encoding ASCII
$env:XT_BUILD_AGENT_CONFIG = $AgentConfig
try {
    $environment = Initialize-XTWindowsEnvironment -ProjectDirectory $project -OutputDirectory $OutputDirectory -LockPath (Join-Path $PSScriptRoot 'windows-tools.lock.json') -BundledDirectory (Join-Path $PSScriptRoot 'downloads')
    Test-XTWindowsBuildEnvironment -Environment $environment -OutputDirectory $OutputDirectory
    Write-Host '[startup] PASSED: Windows compiler and installer builder are ready'
} catch {
    Write-Host ('[startup] FAILED: ' + $_.Exception.Message)
    if ($script:XTEnvironmentReport) {
        $script:XTEnvironmentReport.status = 'failed'
        $script:XTEnvironmentReport.error = $_.Exception.Message
        Write-XTEnvironmentReport
    }
    exit 1
}
