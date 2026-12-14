$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
$OutputEncoding = [Console]::OutputEncoding
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$script:XTNativeConnection = $null
$script:XTNativeStage = 'initializing'
if ($env:XT_BUILD_SOURCE) {
    $clientRoot = (Get-Item -LiteralPath $env:XT_BUILD_SOURCE).Parent.Parent.Parent.FullName
    $clientConfig = Join-Path $clientRoot 'agent.json'
    if (Test-Path -LiteralPath $clientConfig) {
        $script:XTNativeConnection = Get-Content -LiteralPath $clientConfig -Raw -Encoding UTF8 | ConvertFrom-Json
    }
}
function Publish-XTNativeProgress {
    param([string]$Stage, [string]$Status = 'checking', [string]$Failure = '')
    $script:XTNativeStage = $Stage
    Write-Host "[XTBox native] $Stage"
    if ($script:XTNativeConnection) {
        $report = @{ platform='windows'; arch='amd64'; hostname=$env:COMPUTERNAME; status=$Status; log=$Stage; error=$Failure;
                     environment=@{status=$Status; product='XTBox'; version='2.1.0'; stage=$Stage} }
        try {
            $url = ([string]$script:XTNativeConnection.server).TrimEnd('/') + '/v1/health'
            $body = [Text.Encoding]::UTF8.GetBytes(($report | ConvertTo-Json -Depth 6))
            Invoke-WebRequest -Uri $url -Method Post -Headers @{Authorization=('Bearer '+$script:XTNativeConnection.token)} -Body $body -ContentType 'application/json' -UseBasicParsing -TimeoutSec 15 | Out-Null
        } catch { Write-Host '[XTBox native] Progress upload failed; the build log will still be returned with the task' }
    }
}
function Invoke-XTNativeCommand {
    param([string]$Executable, [string[]]$Arguments, [string]$Label)
    $before = $ErrorActionPreference
    try {
        $ErrorActionPreference = 'Continue'
        $lineCount=0
        $lastProgress=Get-Date
        & $Executable @Arguments 2>&1 | ForEach-Object {
            $line=[string]$_
            Write-Host $line
            $lineCount++
            $now=Get-Date
            if ($lineCount -le 8 -or ($now-$lastProgress).TotalSeconds -ge 20) {
                $lastProgress=$now
                $brief=([regex]::Replace($line,'[\x00-\x1f\x7f]',' ')).Trim()
                if ($brief.Length -gt 350) { $brief=$brief.Substring(0,350) }
                if ($brief) { Publish-XTNativeProgress ($Label+': '+$brief) }
            }
        }
        $code = $LASTEXITCODE
    } finally { $ErrorActionPreference = $before }
    if ($code -ne 0) { throw "$Label failed with exit code $code" }
}
function Import-XTDeveloperEnvironment {
    param([string]$Installation)
    $developer = Join-Path $Installation 'Common7\Tools\VsDevCmd.bat'
    if (-not (Test-Path -LiteralPath $developer)) { throw 'Visual Studio developer shell was not installed' }
    $start = New-Object Diagnostics.ProcessStartInfo
    $start.FileName = $env:ComSpec
    $start.Arguments = '/d /c call "' + $developer + '" -no_logo -arch=x64 -host_arch=x64 >nul && set'
    $start.UseShellExecute = $false
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = [Text.Encoding]::UTF8
    $process = [Diagnostics.Process]::Start($start)
    $output = $process.StandardOutput.ReadToEndAsync()
    $errors = $process.StandardError.ReadToEndAsync()
    $process.WaitForExit()
    if ($process.ExitCode -ne 0) { throw ('Unable to initialize the Visual Studio x64 environment: ' + $errors.Result) }
    $lines = [regex]::Split($output.Result, '\r?\n')
    foreach ($line in $lines) {
        if ($line -match '^([^=]+)=(.*)$') {
            $name=$Matches[1]; $value=$Matches[2]
            if ($name -match '^(PATH|INCLUDE|LIB|LIBPATH|VS.*|VC.*|Windows.*|UniversalCRT.*|UCRT.*|Framework.*|Platform|PreferredToolArchitecture)$') {
                [Environment]::SetEnvironmentVariable($name,$value,'Process')
            }
        }
    }
    foreach ($tool in @('cl.exe','link.exe','lib.exe','rc.exe')) { Get-Command $tool -CommandType Application -ErrorAction Stop | Out-Null }
}
function Get-XTVisualStudio {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    if (-not (Test-Path -LiteralPath $vswhere)) { return $null }
    $path = (& $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath | Out-String).Trim()
    if ($LASTEXITCODE -eq 0 -and $path) { return $path }
    return $null
}
