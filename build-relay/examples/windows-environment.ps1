# PowerShell 5.1 compatible. Dot-source this file before invoking the project build.
Set-StrictMode -Version 2.0

function Write-XTEnvironmentReport {
    if ($script:XTEnvironmentReportPath) {
        $script:XTEnvironmentReport | ConvertTo-Json -Depth 8 |
            Set-Content -LiteralPath $script:XTEnvironmentReportPath -Encoding UTF8
    }
}

function Invoke-XTNative {
    param([string]$Executable, [string[]]$Arguments, [string]$Label)
    $previousPreference = $ErrorActionPreference
    try {
        # Windows PowerShell wraps native stderr in ErrorRecords. Evaluate the
        # actual native exit code rather than treating progress on stderr as failure.
        $ErrorActionPreference = 'Continue'
        & $Executable @Arguments 2>&1 | ForEach-Object { Write-Host $_ }
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previousPreference
    }
    if ($code -ne 0) { throw "$Label failed with exit code $code" }
}

function Get-XTGoVersion {
    param([string]$Executable)
    if (-not $Executable -or -not (Test-Path -LiteralPath $Executable -PathType Leaf)) { return $null }
    try {
        $text = (& $Executable version 2>$null | Out-String).Trim()
        if ($LASTEXITCODE -eq 0 -and $text -match '^go version go(\d+\.\d+(?:\.\d+)?) windows/amd64$') {
            return [version]$Matches[1]
        }
    } catch { }
    return $null
}

function Get-XTInstaller {
    param($Package, [string]$Cache, [string]$Bundled)
    if ($Package.file -notmatch '^[A-Za-z0-9._-]+$' -or $Package.sha256 -notmatch '^[a-fA-F0-9]{64}$') {
        throw 'Invalid installer lock metadata'
    }
    if (-not ([uri]$Package.url).IsAbsoluteUri -or ([uri]$Package.url).Scheme -ne 'https') {
        throw 'Installer downloads require HTTPS'
    }
    $target = Join-Path $Cache $Package.file
    if (Test-Path -LiteralPath $target) {
        if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -eq $Package.sha256) {
            Write-Host "[environment] Reusing verified installer $($Package.file)"
            return $target
        }
        Remove-Item -LiteralPath $target -Force
    }
    $partial = "$target.partial"
    try {
        $bundle = Join-Path $Bundled $Package.file
        if (Test-Path -LiteralPath $bundle -PathType Leaf) {
            Write-Host "[environment] Reading bundled installer $($Package.file)"
            Copy-Item -LiteralPath $bundle -Destination $partial -Force
        } else {
            $downloaded = $false
            if ($env:XT_BUILD_AGENT_CONFIG -and (Test-Path -LiteralPath $env:XT_BUILD_AGENT_CONFIG -PathType Leaf)) {
                try {
                    $connection = Get-Content -LiteralPath $env:XT_BUILD_AGENT_CONFIG -Raw -Encoding UTF8 | ConvertFrom-Json
                    $relayUrl = ([string]$connection.server).TrimEnd('/') + '/v1/tools/' + $Package.file
                    if (([uri]$relayUrl).Scheme -ne 'https') { throw 'Relay tool downloads require HTTPS' }
                    Write-Host "[environment] Downloading verified tool from build server: $($Package.file)"
                    Invoke-WebRequest -Uri $relayUrl -Headers @{ Authorization = ('Bearer ' + $connection.token) } -OutFile $partial -UseBasicParsing -TimeoutSec 180
                    $downloaded = $true
                } catch {
                    Write-Host '[environment] Build-server tool cache unavailable; trying official download'
                }
            }
            for ($attempt = 1; $attempt -le 3; $attempt++) {
                if ($downloaded) { break }
                try {
                    Write-Host "[environment] Downloading $($Package.file), attempt $attempt/3"
                    Invoke-WebRequest -Uri $Package.url -OutFile $partial -UseBasicParsing -TimeoutSec 180
                    $downloaded = $true
                    break
                } catch {
                    if ($attempt -eq 3) { throw }
                    Start-Sleep -Seconds 2
                }
            }
            if (-not $downloaded) { throw "Download failed: $($Package.file)" }
        }
        if ((Get-FileHash -LiteralPath $partial -Algorithm SHA256).Hash -ne $Package.sha256) {
            throw "Installer SHA-256 mismatch: $($Package.file)"
        }
        Move-Item -LiteralPath $partial -Destination $target
        return $target
    } finally {
        if (Test-Path -LiteralPath $partial) { Remove-Item -LiteralPath $partial -Force }
    }
}

function Get-XTInnoVersion {
    param([string]$Executable)
    if (-not $Executable -or -not (Test-Path -LiteralPath $Executable -PathType Leaf)) { return $null }
    $info = [Diagnostics.FileVersionInfo]::GetVersionInfo($Executable)
    if ($info.FileMajorPart -eq 6) {
        return [version]("{0}.{1}.{2}" -f $info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart)
    }
    # Some official Inno releases leave all PE version resources at 0.0.0.0.
    # Ask the real compiler engine using an empty script with output disabled.
    # The empty script intentionally fails after printing the engine version.
    $probe = [IO.Path]::GetTempFileName()
    $previousPreference = $ErrorActionPreference
    try {
        $ErrorActionPreference = 'Continue'
        $banner = (& $Executable '/O-' $probe 2>&1 | Out-String)
        if ($banner -match '(?im)^Compiler engine version:.*?\b(6\.\d+\.\d+)\b') {
            return [version]$Matches[1]
        }
    } finally {
        $ErrorActionPreference = $previousPreference
        Remove-Item -LiteralPath $probe -Force
    }
    return $null
}

function Initialize-XTWindowsEnvironment {
    param(
        [Parameter(Mandatory=$true)][string]$ProjectDirectory,
        [Parameter(Mandatory=$true)][string]$OutputDirectory,
        [Parameter(Mandatory=$true)][string]$LockPath,
        [string]$BundledDirectory = (Join-Path $PSScriptRoot 'downloads')
    )
    $script:XTEnvironmentReportPath = Join-Path $OutputDirectory 'environment.json'
    $script:XTEnvironmentReport = [ordered]@{
        status = 'preparing'; platform = 'windows'; architecture = 'amd64'
        powershell = $PSVersionTable.PSVersion.ToString(); steps = @(); tools = [ordered]@{}
        project_dependencies = 'pending'; error = $null
    }
    Write-XTEnvironmentReport
    $lockHandle = $null
    try {
        if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -eq 'ARM64') {
            throw 'This environment package targets Intel/AMD 64-bit Windows'
        }
        if (-not $env:LOCALAPPDATA) { throw 'LOCALAPPDATA is unavailable for this Windows account' }
        $lock = Get-Content -LiteralPath $LockPath -Raw -Encoding UTF8 | ConvertFrom-Json
        if ($lock.schema -ne 1) { throw 'Unsupported tool lock schema' }
        $root = Join-Path $env:LOCALAPPDATA 'XTBuildRelay'
        $tools = Join-Path $root 'tools'
        $cache = Join-Path $root 'installers'
        foreach ($directory in @($root, $tools, $cache)) {
            New-Item -ItemType Directory -Path $directory -Force | Out-Null
        }
        for ($attempt = 0; $attempt -lt 60; $attempt++) {
            try {
                $lockHandle = [IO.File]::Open((Join-Path $root 'environment.lock'), [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
                break
            } catch [IO.IOException] {
                if ($attempt -eq 59) { throw 'Another environment preparation is still running' }
                Start-Sleep -Seconds 1
            }
        }
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        $env:GOTOOLCHAIN = 'local'
        $minimum = [version]$lock.go.minimum
        $goMod = Join-Path $ProjectDirectory 'go.mod'
        if (-not (Test-Path -LiteralPath $goMod -PathType Leaf)) { throw "Project go.mod not found: $goMod" }
        foreach ($line in Get-Content -LiteralPath $goMod -Encoding UTF8) {
            if ($line -match '^\s*(?:go\s+|toolchain\s+go)(\d+\.\d+(?:\.\d+)?)\s*$') {
                $required = [version]$Matches[1]
                if ($required -gt $minimum) { $minimum = $required }
            }
        }
        if ($minimum -gt [version]$lock.go.version) { throw "Project requires Go $minimum; update windows-tools.lock.json first" }
        $managedGo = Join-Path $tools ("go\{0}\bin\go.exe" -f $lock.go.version)
        $goCommand = Get-Command go.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        $goCandidates = @($managedGo)
        if ($goCommand) { $goCandidates += $goCommand.Source }
        $goCandidates += 'C:\Program Files\Go\bin\go.exe'
        $goExe = $null
        foreach ($candidate in $goCandidates) {
            $version = Get-XTGoVersion $candidate
            if ($null -ne $version -and $version -ge $minimum) { $goExe = $candidate; break }
        }
        if (-not $goExe) {
            $installer = Get-XTInstaller $lock.go $cache $BundledDirectory
            $goParent = Join-Path $tools 'go'
            New-Item -ItemType Directory -Path $goParent -Force | Out-Null
            $temporary = Join-Path $goParent ('.install-' + [guid]::NewGuid().ToString('N'))
            try {
                Write-Host "[environment] Installing portable Go $($lock.go.version)"
                Expand-Archive -LiteralPath $installer -DestinationPath $temporary
                $extracted = Join-Path $temporary 'go'
                if ((Get-XTGoVersion (Join-Path $extracted 'bin\go.exe')) -ne [version]$lock.go.version) {
                    throw 'Extracted Go toolchain did not pass its version check'
                }
                $final = Join-Path $goParent $lock.go.version
                if (Test-Path -LiteralPath $final) { throw "Existing managed Go installation is incomplete; inspect $final" }
                Move-Item -LiteralPath $extracted -Destination $final
            } finally {
                if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Recurse -Force }
            }
            $goExe = $managedGo
        }
        $goBin = Split-Path $goExe -Parent
        $env:GOROOT = Split-Path $goBin -Parent
        $env:GOTOOLCHAIN = 'local'
        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        $env:GOFLAGS = '-mod=readonly -buildvcs=false'
        $env:GOPROXY = 'https://goproxy.cn|https://proxy.golang.org'
        $env:GOSUMDB = 'sum.golang.org'
        $env:GOMODCACHE = Join-Path $root 'go-pkg\mod'
        $env:GOCACHE = Join-Path $root 'go-cache'
        $winresRoot = Join-Path $tools ("go-winres\{0}" -f $lock.winres.version)
        New-Item -ItemType Directory -Path $winresRoot -Force | Out-Null
        $env:GOBIN = $winresRoot
        $env:PATH = "$goBin;$winresRoot;$env:PATH"
        $script:XTEnvironmentReport.tools.go = @{ path = $goExe; version = (Get-XTGoVersion $goExe).ToString() }
        $script:XTEnvironmentReport.steps += 'Go ready'
        Write-XTEnvironmentReport

        $winres = Join-Path $winresRoot 'go-winres.exe'
        $validWinres = $false
        if (Test-Path -LiteralPath $winres -PathType Leaf) {
            $metadata = (& $goExe version -m $winres | Out-String)
            $validWinres = $LASTEXITCODE -eq 0 -and $metadata -match ('(?m)^\s+mod\s+' + [regex]::Escape($lock.winres.module) + '\s+' + [regex]::Escape($lock.winres.version) + '\s')
        }
        if (-not $validWinres) {
            Write-Host "[environment] Installing go-winres $($lock.winres.version)"
            Invoke-XTNative $goExe @('install', ($lock.winres.module + '@' + $lock.winres.version)) 'go-winres installation'
        }
        if (-not (Test-Path -LiteralPath $winres -PathType Leaf)) { throw 'go-winres was not installed' }
        $script:XTEnvironmentReport.tools.winres = @{ path = $winres; version = $lock.winres.version }
        $script:XTEnvironmentReport.steps += 'go-winres ready'
        Write-XTEnvironmentReport

        $innoRoot = Join-Path $tools ("inno\{0}" -f $lock.inno.version)
        $isccCandidates = @(
            (Join-Path $innoRoot 'ISCC.exe'),
            (Join-Path $env:LOCALAPPDATA 'Programs\Inno Setup 6\ISCC.exe'),
            'C:\Program Files (x86)\Inno Setup 6\ISCC.exe',
            'C:\Program Files\Inno Setup 6\ISCC.exe'
        )
        $iscc = $null
        foreach ($candidate in $isccCandidates) {
            $version = Get-XTInnoVersion $candidate
            if ($null -ne $version -and $version -ge [version]$lock.inno.minimum) { $iscc = $candidate; break }
        }
        if (-not $iscc) {
            $installer = Get-XTInstaller $lock.inno $cache $BundledDirectory
            $installLog = Join-Path $OutputDirectory 'inno-install.log'
            Write-Host "[environment] Installing portable Inno Setup $($lock.inno.version)"
            $arguments = @('/CURRENTUSER', '/PORTABLE=1', '/VERYSILENT', '/SUPPRESSMSGBOXES', '/SP-', '/NORESTART', '/RESTARTEXITCODE=3010', '/NOICONS', '/TASKS=""', ('/DIR="' + $innoRoot + '"'), ('/LOG="' + $installLog + '"'))
            $process = Start-Process -FilePath $installer -ArgumentList $arguments -PassThru -Wait
            if ($process.ExitCode -eq 3010) { throw 'Inno Setup installation requires a Windows restart; restart and retry the task' }
            if ($process.ExitCode -ne 0) { throw "Inno Setup installation failed with exit code $($process.ExitCode); see inno-install.log" }
            $iscc = Join-Path $innoRoot 'ISCC.exe'
        }
        $innoVersion = Get-XTInnoVersion $iscc
        if ($null -eq $innoVersion -or $innoVersion -lt [version]$lock.inno.minimum) { throw 'Inno Setup did not pass its version check' }
        $script:XTEnvironmentReport.tools.inno = @{ path = $iscc; version = $innoVersion.ToString() }
        $script:XTEnvironmentReport.steps += 'Inno Setup ready'
        Write-XTEnvironmentReport

        Write-Host '[environment] Preparing verified project dependencies'
        $beforeMod = (Get-FileHash -LiteralPath $goMod -Algorithm SHA256).Hash
        $goSum = Join-Path $ProjectDirectory 'go.sum'
        $beforeSum = $null
        if (Test-Path -LiteralPath $goSum) { $beforeSum = (Get-FileHash -LiteralPath $goSum -Algorithm SHA256).Hash }
        Push-Location -LiteralPath $ProjectDirectory
        try {
            Invoke-XTNative $goExe @('mod', 'download') 'project dependency download'
        } finally { Pop-Location }
        if ((Get-FileHash -LiteralPath $goMod -Algorithm SHA256).Hash -ne $beforeMod) { throw 'Dependency preparation modified go.mod; update the source lock files first' }
        if ($beforeSum -and (Get-FileHash -LiteralPath $goSum -Algorithm SHA256).Hash -ne $beforeSum) { throw 'Dependency preparation modified go.sum; update the source lock files first' }
        $env:XT_BUILD_GO_EXE = $goExe
        $env:XT_BUILD_WINRES = $winres
        $env:XT_BUILD_ISCC = $iscc
        $env:XT_BUILD_TOOL_PATH = "$goBin;$winresRoot;$(Split-Path $iscc -Parent)"
        $env:PATH = "$env:XT_BUILD_TOOL_PATH;$env:PATH"
        $script:XTEnvironmentReport.project_dependencies = 'ready'
        $script:XTEnvironmentReport.steps += 'Project dependencies ready'
        $script:XTEnvironmentReport.status = 'ready'
        Write-XTEnvironmentReport
        Write-Host '[environment] Windows build environment is ready'
        return [pscustomobject]@{ Go = $goExe; Winres = $winres; ISCC = $iscc; Root = $root }
    } catch {
        $script:XTEnvironmentReport.status = 'failed'
        $script:XTEnvironmentReport.error = $_.Exception.Message
        Write-XTEnvironmentReport
        throw
    } finally {
        if ($lockHandle) { $lockHandle.Dispose() }
    }
}

function Test-XTWindowsBuildEnvironment {
    param($Environment, [string]$OutputDirectory)
    $testRoot = Join-Path (Split-Path $OutputDirectory -Parent) 'environment-build-test'
    New-Item -ItemType Directory -Path $testRoot | Out-Null
    $source = Join-Path $testRoot 'main.go'
    'package main; import "fmt"; func main(){ fmt.Println("XT Windows build environment OK") }' |
        Set-Content -LiteralPath $source -Encoding ASCII
    $program = Join-Path $OutputDirectory 'environment-test.exe'
    Write-Host '[environment] Compiling and running a native Windows smoke test'
    Invoke-XTNative $Environment.Go @('build', '-trimpath', '-o', $program, $source) 'Windows smoke compilation'
    Invoke-XTNative $program @() 'Windows smoke execution'
    $iss = Join-Path $testRoot 'test.iss'
    @"
[Setup]
AppName=XT Build Environment Test
AppVersion=1.0.0
DefaultDirName={localappdata}\XTBuildEnvironmentTest
PrivilegesRequired=lowest
Uninstallable=no
CreateAppDir=no
OutputDir=$OutputDirectory
OutputBaseFilename=environment-test-setup
Compression=lzma2
[Files]
Source: "$program"; DestDir: "{tmp}"
"@ | Set-Content -LiteralPath $iss -Encoding UTF8
    Write-Host '[environment] Compiling an installer smoke test; it will not be installed'
    Invoke-XTNative $Environment.ISCC @($iss) 'Windows installer smoke compilation'
    $script:XTEnvironmentReport.steps += 'Native program and installer smoke tests passed'
    $script:XTEnvironmentReport.status = 'verified'
    Write-XTEnvironmentReport
}
