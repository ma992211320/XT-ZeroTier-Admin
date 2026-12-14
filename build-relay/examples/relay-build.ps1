param(
    [Parameter(Mandatory=$true)][string]$OutputDirectory,
    [ValidateSet('pinming-remote', 'pinming-projects')][string]$Project = 'pinming-remote'
)
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
$OutputEncoding = [Console]::OutputEncoding
# This file is copied to the root of a prepared source snapshot.
. (Join-Path $PSScriptRoot 'windows-environment.ps1')
$projectDirectory = Join-Path $PSScriptRoot ("远程协助修复工具/{0}" -f $Project)
$environment = Initialize-XTWindowsEnvironment -ProjectDirectory $projectDirectory -OutputDirectory $OutputDirectory -LockPath (Join-Path $PSScriptRoot 'windows-tools.lock.json')
if (Test-Path -LiteralPath (Join-Path $PSScriptRoot 'environment-only.json')) {
    $mode = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot 'environment-only.json') | ConvertFrom-Json
    if ($mode.mode -ne 'prepare-and-test' -or $mode.project -ne $Project) { throw 'Invalid environment preparation request' }
    Test-XTWindowsBuildEnvironment -Environment $environment -OutputDirectory $OutputDirectory
    return
}
$candidate = Join-Path (Split-Path $OutputDirectory -Parent) 'native-candidate'
$entry = Join-Path $projectDirectory 'build.ps1'
$meshRequest = Join-Path $PSScriptRoot 'meshhelper-build.json'
if (Test-Path -LiteralPath $meshRequest) {
    $request = Get-Content -Raw -Encoding UTF8 $meshRequest | ConvertFrom-Json
    if ($Project -ne 'pinming-remote' -or $request.version -notmatch '^CS\d+\.\d+\.\d+$') { throw 'Invalid meshhelper beta request' }
    # Workers may be unpacked in the user's Downloads folder. Keep candidates
    # in a separate local work area, outside any directory named downloads.
    $jobName = Split-Path (Split-Path $OutputDirectory -Parent) -Leaf
    $candidate = Join-Path $env:LOCALAPPDATA ("XTBuildRelay/candidates/meshhelper-" + $jobName)
    & (Join-Path $projectDirectory 'build-meshhelper.ps1') -CandidateDirectory $candidate -Version $request.version
} else {
    & $entry -CandidateDirectory $candidate
}
Copy-Item -LiteralPath (Join-Path $candidate 'candidate.json') -Destination $OutputDirectory
Copy-Item -LiteralPath (Join-Path $candidate 'source-manifest.json') -Destination $OutputDirectory
Get-ChildItem -LiteralPath (Join-Path $candidate 'packages') -File | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination $OutputDirectory
}
