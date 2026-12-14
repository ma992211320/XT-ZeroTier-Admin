param([Parameter(Mandatory=$true)][string]$OutputDirectory, [string]$Project)
$ErrorActionPreference = 'Stop'
$checks = @()
foreach ($name in @('windows-environment.ps1', 'relay-template.ps1', 'project-build.ps1', 'candidate-helper.ps1')) {
    $tokens = $null
    $parseErrors = $null
    [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot $name), [ref]$tokens, [ref]$parseErrors) | Out-Null
    if ($parseErrors.Count -gt 0) { throw ($parseErrors | Out-String) }
    $checks += "PowerShell parsed: $name"
}
. (Join-Path $PSScriptRoot 'windows-environment.ps1')
$fixture = Join-Path (Split-Path $OutputDirectory -Parent) 'environment-fixtures'
$cache = Join-Path $fixture 'cache'
$bundle = Join-Path $fixture 'bundle'
New-Item -ItemType Directory -Path $cache, $bundle -Force | Out-Null
$file = Join-Path $bundle 'test-installer.zip'
[IO.File]::WriteAllText($file, 'verified local fixture')
$package = [pscustomobject]@{ file = 'test-installer.zip'; url = 'https://example.invalid/never-download'; sha256 = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash }
$got = Get-XTInstaller $package $cache $bundle
if ((Get-FileHash -LiteralPath $got -Algorithm SHA256).Hash -ne $package.sha256) { throw 'Verified bundle was not copied correctly' }
$checks += 'Installer bundle SHA-256 checked'
Remove-Item -LiteralPath $file
$gotAgain = Get-XTInstaller $package $cache $bundle
if ($got -ne $gotAgain) { throw 'Verified cache was not reused' }
$checks += 'Verified cache reused without a network request'
[IO.File]::WriteAllText($file, 'corrupted fixture')
Remove-Item -LiteralPath $got
$rejected = $false
try { Get-XTInstaller $package $cache $bundle | Out-Null } catch { $rejected = $_.Exception.Message -like '*SHA-256 mismatch*' }
if (-not $rejected) { throw 'Corrupted installer was accepted' }
$checks += 'Corrupted installer rejected before execution'
$rejected = $false
try { Invoke-XTNative $env:ComSpec @('/d', '/c', 'exit 7') 'expected fixture failure' } catch { $rejected = $_.Exception.Message -like '*exit code 7*' }
if (-not $rejected) { throw 'Native command failure was not propagated' }
$checks += 'Native nonzero exit propagated'
Invoke-XTNative $env:ComSpec @('/d', '/c', 'echo progress 1>&2 & exit 0') 'expected fixture success'
$checks += 'Native progress on stderr does not cause false failure'
$compilerFixture = Join-Path $fixture 'iscc.cmd'
[IO.File]::WriteAllText($compilerFixture, "@echo off`r`necho Compiler engine version: Inno Setup 6.7.4`r`nexit /b 2`r`n", [Text.Encoding]::ASCII)
if ((Get-XTInnoVersion $compilerFixture) -ne [version]'6.7.4') { throw 'Inno engine without PE version resources was not recognized' }
$checks += 'Inno engine version recognized without PE version resources'
$lock = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'windows-tools.lock.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if ($lock.go.sha256 -notmatch '^[a-f0-9]{64}$' -or $lock.inno.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'Pinned installer checksums are invalid' }
$checks += 'Pinned tool lock checked'
@{ status = 'passed'; powershell = $PSVersionTable.PSVersion.ToString(); checks = $checks } |
    ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'environment-script-tests.json') -Encoding UTF8
Write-Host "[environment tests] $($checks.Count) checks passed"
