param([string]$OutputDirectory,[string]$Project,[string]$ProductDirectory)
. (Join-Path $PSScriptRoot 'common.ps1')
. (Join-Path $PSScriptRoot 'progress-monitor.ps1')
$configurationPath='C:\XTBuild\relay\xtbox-2.1.0-environment.json'
$receipt=[ordered]@{product='XTBox';version='2.1.0';status='building';error=$null;published=$false}
$progressMonitor=$null
try {
    $progressMonitor=Start-XTNativeProgressMonitor -OutputDirectory $OutputDirectory
    if (-not $ProductDirectory) { $ProductDirectory=Join-Path $PSScriptRoot 'product' }
    $product=(Resolve-Path -LiteralPath $ProductDirectory).Path
    if (-not (Test-Path -LiteralPath $configurationPath)) {
        Publish-XTNativeProgress 'Completing native environment preparation using verified cached tools before building XTBox'
        & (Join-Path $PSScriptRoot 'prepare-native.ps1') -OutputDirectory $OutputDirectory -Project $Project -ProductDirectory $product
        if (-not (Test-Path -LiteralPath $configurationPath)) { throw 'Native environment preparation did not produce a verified configuration' }
    }
    $config=Get-Content -LiteralPath $configurationPath -Raw -Encoding UTF8 | ConvertFrom-Json
    Import-XTDeveloperEnvironment $config.visual_studio
    $env:CARGO_HOME=$config.cargo_home
    $env:RUSTUP_HOME=$config.rustup_home
    $env:RUSTUP_TOOLCHAIN=$config.rust_version
    $env:CARGO_NET_OFFLINE='true'
    $env:CARGO_NET_GIT_FETCH_WITH_CLI='true'
    $env:CARGO_BUILD_JOBS=[string][Math]::Min(8,[Environment]::ProcessorCount)
    $env:RUSTFLAGS='-Ctarget-feature=+crt-static'
    $env:VCPKG_ROOT=$config.vcpkg
    $env:VCPKG_INSTALLED_ROOT=$config.vcpkg_installed
    $env:VCPKG_BINARY_SOURCES='clear'
    $env:LIBCLANG_PATH=Split-Path $config.libclang -Parent
    $env:GOMODCACHE=$config.go_module_cache
    $env:GOCACHE=$config.go_cache
    $env:GOROOT=Split-Path (Split-Path $config.go -Parent) -Parent
    $env:GOTOOLCHAIN='local'
    $env:CGO_ENABLED='0'
    $env:XT_NATIVE_REAL_GIT=$config.git
    if ($config.PSObject.Properties.Name -contains 'git_source_cache_map') { $env:XT_NATIVE_GIT_SOURCE_CACHE=$config.git_source_cache_map }
    $paths=@((Join-Path $env:CARGO_HOME 'bin'),(Split-Path $config.node -Parent),(Split-Path $config.git -Parent),(Split-Path $config.cmake -Parent),(Split-Path $config.go -Parent),(Split-Path $config.winres -Parent),$env:LIBCLANG_PATH)
    $env:PATH=($paths -join ';')+';'+$env:PATH
    $shortId=$env:XT_BUILD_JOB
    if (-not $shortId) { $shortId=[guid]::NewGuid().ToString('N') }
    $candidate=Join-Path 'C:\XTBuild\relay\candidates' ('XTBox-2.1.0-'+$shortId)
    New-Item -ItemType Directory -Path (Split-Path $candidate -Parent) -Force | Out-Null
    Publish-XTNativeProgress 'Compiling XTBox 2.1.0 native Rust core/service from source; mandatory Rust, Go, ABI and UI tests follow'
    $entry=Join-Path $product 'scripts\build-native-windows.ps1'
    & $entry -Version '2.1.0' -OutputDirectory $candidate -InnoCompiler $config.inno -WebViewBootstrapper (Join-Path $product 'box\installer\redist\MicrosoftEdgeWebview2Setup.exe') -JsdomModule $config.jsdom -Python $config.python -Go $config.go -Winres $config.winres
    $setup=Join-Path $candidate 'XT盒子-Setup-2.1.0.exe'
    if (-not (Test-Path -LiteralPath $setup)) { throw 'Candidate build returned without an installer' }
    foreach($name in @('XT盒子-Setup-2.1.0.exe','candidate.json','source-manifest.json','xt-native-manifest.json','build.log')) {
        Copy-Item -LiteralPath (Join-Path $candidate $name) -Destination $OutputDirectory
    }
    $receipt.status='succeeded'; $receipt.candidate=$candidate
} catch {
    $receipt.status='failed'; $receipt.error=$_.Exception.Message
    if ($candidate -and (Test-Path -LiteralPath (Join-Path $candidate 'build.log'))) {
        Copy-Item -LiteralPath (Join-Path $candidate 'build.log') -Destination (Join-Path $OutputDirectory 'native-build.log')
    }
    throw
} finally {
    Stop-XTNativeProgressMonitor $progressMonitor
    $receipt | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'relay-build-result.json') -Encoding UTF8
    if ($receipt.status -eq 'succeeded') {
        Publish-XTNativeProgress 'XTBox 2.1.0 candidate compiled and mandatory build checks passed; installation and two-computer acceptance are pending' 'ready'
    } else { Publish-XTNativeProgress ('XTBox native build failed: '+$receipt.error) 'failed' $receipt.error }
}
