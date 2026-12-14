param([string]$OutputDirectory,[string]$Project,[string]$ProductDirectory)
. (Join-Path $PSScriptRoot 'common.ps1')
. (Join-Path $PSScriptRoot 'windows-environment.ps1')
. (Join-Path $PSScriptRoot 'install-rust.ps1')
. (Join-Path $PSScriptRoot 'source-caches.ps1')
. (Join-Path $PSScriptRoot 'vcpkg-port-objects.ps1')
$native = [ordered]@{ product='XTBox'; version='2.1.0'; status='preparing'; stages=@(); error=$null; tools=[ordered]@{} }
$root = 'C:\XTBuild\relay'
$toolRoot = Join-Path $root 'tools'
$cache = Join-Path $root 'installers'
$lock = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'native-tools.lock.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if (-not $ProductDirectory) { $ProductDirectory=Join-Path $PSScriptRoot 'product' }
$product=(Resolve-Path -LiteralPath $ProductDirectory).Path
function Save-NativeReport {
    $native | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'native-environment.json') -Encoding UTF8
}
function Verified-NativeInstaller {
    param($Package)
    if ($Package.file -notmatch '^[A-Za-z0-9._-]+$' -or $Package.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'Invalid native tool lock' }
    $destination=Join-Path $cache $Package.file
    if ((Test-Path -LiteralPath $destination) -and (Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -eq $Package.sha256) { return $destination }
    $bundled=Join-Path $PSScriptRoot ('downloads\'+$Package.file)
    if (Test-Path -LiteralPath $bundled) {
        if ((Get-FileHash -LiteralPath $bundled -Algorithm SHA256).Hash -ne $Package.sha256) { throw "Native compiler tool hash mismatch: $($Package.file)" }
        Copy-Item -LiteralPath $bundled -Destination $destination -Force
    } else {
        if (([uri]$Package.url).Scheme -ne 'https') { throw 'Native tools require HTTPS' }
        Publish-XTNativeProgress ('Downloading pinned native tool '+$Package.file)
        $partial=$destination+'.partial'
        try {
            Invoke-WebRequest -Uri $Package.url -OutFile $partial -UseBasicParsing -TimeoutSec 600
            if ((Get-FileHash -LiteralPath $partial -Algorithm SHA256).Hash -ne $Package.sha256) { throw "Native compiler tool download hash mismatch: $($Package.file)" }
            Move-Item -LiteralPath $partial -Destination $destination -Force
        } finally { if (Test-Path -LiteralPath $partial) { Remove-Item -LiteralPath $partial -Force } }
    }
    return $destination
}
function Install-NativeZip {
    param([string]$Name,$Package,[string]$RelativeExe)
    $destination=Join-Path $toolRoot ($Name+'-'+$Package.version)
    $exe=Join-Path $destination $RelativeExe
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
        Publish-XTNativeProgress "Preparing $Name $($Package.version)"
        $archive=Verified-NativeInstaller $Package
        $temporary=Join-Path $toolRoot ('.unpack-'+$Name+'-'+[guid]::NewGuid().ToString('N'))
        try {
            Add-Type -AssemblyName System.IO.Compression.FileSystem
            [IO.Compression.ZipFile]::ExtractToDirectory($archive,$temporary)
            if (-not (Test-Path -LiteralPath (Join-Path $temporary $RelativeExe) -PathType Leaf)) { throw "Unexpected $Name archive layout" }
            if (Test-Path -LiteralPath $destination) { throw "Incomplete managed $Name tool directory; inspect $destination" }
            Move-Item -LiteralPath $temporary -Destination $destination
        } finally { if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Recurse -Force } }
    }
    return $exe
}
try {
    foreach($directory in @($root,$toolRoot,$cache)) { New-Item -ItemType Directory -Path $directory -Force | Out-Null }
    Save-NativeReport
    $installation=Get-XTVisualStudio
    if (-not $installation) { throw 'Microsoft C++ build tools must finish installation before preparing native dependencies' }
    Import-XTDeveloperEnvironment $installation
    $box=Join-Path $product 'box'
    $engine=Join-Path $product 'engine'
    Publish-XTNativeProgress 'Preparing Go compiler and XTBox Go dependencies'
    $goEnvironment=Initialize-XTWindowsEnvironment -ProjectDirectory $box -OutputDirectory $OutputDirectory -LockPath (Join-Path $PSScriptRoot 'windows-tools.lock.json')
    $native.tools.go=$goEnvironment.Go; $native.tools.winres=$goEnvironment.Winres; $native.tools.inno=$goEnvironment.ISCC
    $node=Install-NativeZip 'node' $lock.tools.node ('node-'+$lock.tools.node.version+'-win-x64\node.exe')
    $git=Install-NativeZip 'git' $lock.tools.git 'cmd\git.exe'
    $cmake=Install-NativeZip 'cmake' $lock.tools.cmake 'cmake\data\bin\cmake.exe'
    $libclang=Install-NativeZip 'libclang' $lock.tools.llvm ('libclang-'+$lock.tools.llvm.version+'.data\platlib\clang\native\libclang.dll')
    $env:LIBCLANG_PATH=Split-Path $libclang -Parent
    $native.tools.node=$node; $native.tools.git=$git; $native.tools.cmake=$cmake; $native.tools.libclang=$libclang
    $paths=@((Split-Path $node -Parent),(Split-Path $git -Parent),(Split-Path $cmake -Parent),$env:LIBCLANG_PATH)
    $env:PATH=($paths -join ';')+';'+$env:XT_BUILD_TOOL_PATH+';'+$env:PATH
    Invoke-XTNativeCommand $node @('--version') 'Node validation'
    Invoke-XTNativeCommand $git @('--version') 'Git validation'
    Invoke-XTNativeCommand $cmake @('--version') 'CMake validation'
    $python=Get-Command python.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1
    if ($python.Source -like '*\WindowsApps\*') { throw 'Install a real Python x64 runtime instead of a Microsoft Store alias' }
    Invoke-XTNativeCommand $python.Source @((Join-Path $product 'scripts\check-build-python.py')) 'Python x64 validation'
    Invoke-XTNativeCommand $python.Source @((Join-Path $PSScriptRoot 'check-libclang.py'),$libclang) 'LLVM libclang runtime validation'
    $native.tools.python=$python.Source
    $shim=Join-Path $toolRoot 'git-fetch-shim'
    New-Item -ItemType Directory -Path $shim -Force | Out-Null
    Invoke-XTNativeCommand $goEnvironment.Go @('build','-trimpath','-o',(Join-Path $shim 'git.exe'),(Join-Path $PSScriptRoot 'git-fetch-shim.go')) 'Dependency Git helper compilation'
    $env:XT_NATIVE_REAL_GIT=$git
    $sourceCacheMap=Initialize-XTNativeSourceCaches -Git $git -ToolRoot $toolRoot
    $env:GIT_TERMINAL_PROMPT='0'
    $env:GCM_INTERACTIVE='Never'
    $env:PATH=$shim+';'+$env:PATH
    $native.stages+='C++/Go/Node/Git/CMake/LLVM/Python ready'
    Save-NativeReport

    $env:CARGO_HOME=Join-Path $root 'cargo'
    $env:RUSTUP_HOME=Join-Path $root 'rustup'
    $env:RUSTUP_TOOLCHAIN=$lock.rust_version
    $env:CARGO_NET_OFFLINE='false'
    $env:CARGO_REGISTRIES_CRATES_IO_PROTOCOL='sparse'
    $env:CARGO_HTTP_TIMEOUT='30'
    $env:CARGO_NET_RETRY='2'
    $env:CARGO_HTTP_MULTIPLEXING='false'
    $rustup=Join-Path $env:CARGO_HOME 'bin\rustup.exe'
    Publish-XTNativeProgress ('Preparing Rust '+$lock.rust_version+' for Windows MSVC')
    $installer=$null
    if (-not (Test-Path -LiteralPath $rustup)) { $installer=Verified-NativeInstaller $lock.tools.rustup }
    Initialize-XTNativeRust -Version $lock.rust_version -Installer $installer -OutputDirectory $OutputDirectory
    $native.tools.rust=$lock.rust_version
    $native.stages+='Rust target ready'; Save-NativeReport

    Publish-XTNativeProgress 'Preparing locked Rust source dependencies'
    $cargoConfig=Join-Path $env:CARGO_HOME 'config.toml'
    if (-not (Test-Path -LiteralPath $cargoConfig)) {
        $content="[source.crates-io]`nreplace-with = `"xt-rsproxy`"`n[source.xt-rsproxy]`nregistry = `"sparse+https://rsproxy.cn/index/`"`n"
        [IO.File]::WriteAllText($cargoConfig,$content,(New-Object Text.UTF8Encoding($false)))
    }
    $cargoLock=Join-Path $engine 'Cargo.lock'
    $cargoHash=(Get-FileHash -LiteralPath $cargoLock -Algorithm SHA256).Hash
    $env:GIT_CONFIG_COUNT='4'
    $env:GIT_CONFIG_KEY_0='http.version'; $env:GIT_CONFIG_VALUE_0='HTTP/1.1'
    $env:GIT_CONFIG_KEY_1='core.longpaths'; $env:GIT_CONFIG_VALUE_1='true'
    $env:GIT_CONFIG_KEY_2='http.lowSpeedLimit'; $env:GIT_CONFIG_VALUE_2='1024'
    $env:GIT_CONFIG_KEY_3='http.lowSpeedTime'; $env:GIT_CONFIG_VALUE_3='30'
    $env:CARGO_NET_GIT_FETCH_WITH_CLI='true'
    try {
        Invoke-XTNativeCommand (Join-Path $env:CARGO_HOME 'bin\cargo.exe') @('fetch','--locked','--offline','--manifest-path',(Join-Path $engine 'Cargo.toml'),'--target','x86_64-pc-windows-msvc') 'Locked Cargo cache verification'
    } catch {
        Invoke-XTNativeCommand (Join-Path $env:CARGO_HOME 'bin\cargo.exe') @('fetch','--locked','--manifest-path',(Join-Path $engine 'Cargo.toml'),'--target','x86_64-pc-windows-msvc') 'Locked Cargo dependency preparation'
    }
    if ((Get-FileHash -LiteralPath $cargoLock -Algorithm SHA256).Hash -ne $cargoHash) { throw 'Cargo.lock changed while preparing dependencies' }
    $native.stages+='Cargo dependencies cached'; Save-NativeReport
    $env:PATH=(Split-Path $git -Parent)+';'+$env:PATH

    Publish-XTNativeProgress 'Preparing jsdom UI regression dependencies'
    $js=Join-Path $root 'js-tests'
    New-Item -ItemType Directory -Path $js -Force | Out-Null
    if (-not (Test-Path -LiteralPath (Join-Path $js 'package.json'))) {
        '{"name":"xtbox-native-ui-tests","private":true,"dependencies":{"jsdom":"24.1.3"}}' | Set-Content -LiteralPath (Join-Path $js 'package.json') -Encoding ASCII
    }
    Push-Location $js
    try {
        $npm=Join-Path (Split-Path $node -Parent) 'npm.cmd'
        if (-not (Test-Path -LiteralPath (Join-Path $js 'node_modules\jsdom'))) {
            Invoke-XTNativeCommand $npm @('install','--ignore-scripts','--no-audit','--no-fund') 'JS test dependency preparation'
        }
    } finally { Pop-Location }
    $jsdom=Join-Path $js 'node_modules\jsdom'
    Invoke-XTNativeCommand $node @((Join-Path $product 'scripts\check-jsdom.cjs'),$jsdom) 'jsdom validation'
    Copy-Item -LiteralPath (Join-Path $js 'package-lock.json') -Destination (Join-Path $OutputDirectory 'js-tests-package-lock.json')
    $native.stages+='UI test dependencies ready'; Save-NativeReport

    $vcpkg=Join-Path $root ('vcpkg\'+$lock.vcpkg_baseline.Substring(0,8))
    $env:VCPKG_ROOT=$vcpkg
    $env:VCPKG_INSTALLED_ROOT=Join-Path $root ('vcpkg-installed\'+$lock.vcpkg_baseline.Substring(0,8))
    $env:VCPKG_BINARY_SOURCES='clear'
    $env:VCPKG_MAX_CONCURRENCY=[string][Math]::Min(8,[Environment]::ProcessorCount)
    Publish-XTNativeProgress 'Preparing pinned vcpkg source checkout'
    if (-not (Test-Path -LiteralPath (Join-Path $vcpkg '.git'))) {
        New-Item -ItemType Directory -Path (Split-Path $vcpkg -Parent) -Force | Out-Null
        Invoke-XTNativeCommand $git @('init',$vcpkg) 'vcpkg source initialization'
        Invoke-XTNativeCommand $git @('-C',$vcpkg,'remote','add','origin','https://github.com/microsoft/vcpkg.git') 'vcpkg source remote'
    }
    $head=(& $git -C $vcpkg rev-parse HEAD 2>$null | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $head -ne $lock.vcpkg_baseline) {
        Invoke-XTNativeCommand $git @('-C',$vcpkg,'fetch','--depth=1','origin',$lock.vcpkg_baseline) 'vcpkg pinned source fetch'
    }
    Invoke-XTNativeCommand $git @('-C',$vcpkg,'checkout','--detach',$lock.vcpkg_baseline) 'vcpkg baseline selection'
    Initialize-XTVcpkgPortObjects -Git $git -Vcpkg $vcpkg -Baseline $lock.vcpkg_baseline
    if (-not (Test-Path -LiteralPath (Join-Path $vcpkg 'vcpkg.exe'))) {
        Invoke-XTNativeCommand (Join-Path $vcpkg 'bootstrap-vcpkg.bat') @('-disableMetrics') 'vcpkg bootstrap'
    }
    $assetDirectory=Join-Path $toolRoot 'asset-fetch'
    New-Item -ItemType Directory -Path $assetDirectory -Force | Out-Null
    $assetExe=Join-Path $assetDirectory 'asset-fetch.exe'
    Invoke-XTNativeCommand $goEnvironment.Go @('build','-trimpath','-o',$assetExe,(Join-Path $PSScriptRoot 'asset-fetch.go'),(Join-Path $PSScriptRoot 'asset-ranges.go')) 'Verified public asset downloader compilation'
    $env:X_VCPKG_ASSET_SOURCES='clear;x-script,"'+$assetExe+'" "{url}" "{sha512}" "{dst}"'
    Publish-XTNativeProgress 'Compiling pinned video/audio codec dependencies from source; this is the longest preparation step'
    Push-Location $engine
    try {
        Invoke-XTNativeCommand (Join-Path $vcpkg 'vcpkg.exe') @('install','--triplet','x64-windows-static','--host-triplet','x64-windows-static',('--x-install-root='+$env:VCPKG_INSTALLED_ROOT)) 'Native codec dependency compilation'
    } finally { Pop-Location }
    foreach($file in @('aom.lib','vpx.lib','yuv.lib','opus.lib','jpeg.lib')) {
        if (-not (Test-Path -LiteralPath (Join-Path $env:VCPKG_INSTALLED_ROOT ('x64-windows-static\lib\'+$file)))) { throw "Missing native codec library: $file" }
    }
    $native.stages+='Native codec libraries ready'
    $configuration=[ordered]@{
        schema=1; visual_studio=$installation; python=$python.Source; node=$node; git=$git; git_shim=$shim; git_source_cache_map=$sourceCacheMap; cmake=$cmake; libclang=$libclang;
        rust_version=$lock.rust_version; cargo_home=$env:CARGO_HOME; rustup_home=$env:RUSTUP_HOME;
        vcpkg=$vcpkg; vcpkg_installed=$env:VCPKG_INSTALLED_ROOT; jsdom=$jsdom;
        go=$goEnvironment.Go; winres=$goEnvironment.Winres; inno=$goEnvironment.ISCC;
        go_module_cache=$env:GOMODCACHE; go_cache=$env:GOCACHE
    }
    $configurationPath=Join-Path $root 'xtbox-2.1.0-environment.json'
    $configuration | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $configurationPath -Encoding UTF8
    Copy-Item -LiteralPath $configurationPath -Destination $OutputDirectory
    $native.status='verified'; Save-NativeReport
    Publish-XTNativeProgress 'XTBox native dependencies are prepared; full product compilation is next'
} catch {
    $native.status='failed'; $native.error=$_.Exception.Message; Save-NativeReport
    Publish-XTNativeProgress ('Native preparation failed at '+$script:XTNativeStage) 'failed' $_.Exception.Message
    throw
}
