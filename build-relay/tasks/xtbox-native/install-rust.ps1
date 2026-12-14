function Initialize-XTNativeRust {
    param([string]$Version,[string]$Installer,[string]$OutputDirectory)
    if ($Version -ne '1.75.0') { throw 'Verify the fixed Rust release manifest before selecting another toolchain' }
    $env:RUSTUP_DIST_SERVER='https://rsproxy.cn'
    $curl=Get-Command curl.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1
    $manifest=Join-Path $OutputDirectory 'rust-release-manifest.toml'
    Invoke-XTNativeCommand $curl.Source @('--fail','--silent','--show-error','--location','--connect-timeout','5','--max-time','20','--output',$manifest,($env:RUSTUP_DIST_SERVER+'/dist/channel-rust-'+$Version+'.toml')) 'Rust mirror manifest verification'
    if ((Get-FileHash -LiteralPath $manifest -Algorithm SHA256).Hash -ne '49746d02e3b822a34e42afa72dbaec0c56d593edda540f0d369499b0a9551fff') { throw 'Rust mirror release manifest differs from the verified official release' }
    $rustup=Join-Path $env:CARGO_HOME 'bin\rustup.exe'
    if (-not (Test-Path -LiteralPath $rustup)) {
        if (-not $Installer) { throw 'A verified Rustup installer is required for a new machine' }
        $exe=$Installer
        $arguments=@('-v','-y','--no-modify-path','--default-host','x86_64-pc-windows-msvc','--default-toolchain',$Version,'--profile','minimal')
    } else {
        $exe=$rustup
        $arguments=@('-v','toolchain','install',$Version,'--profile','minimal')
    }
    $stdout=Join-Path $OutputDirectory 'rust-install-stdout.log'
    $stderr=Join-Path $OutputDirectory 'rust-install-stderr.log'
    Publish-XTNativeProgress ('Installing verified Rust '+$Version+' using the reachable mirror; progress is reported every 10 seconds')
    $process=Start-Process -FilePath $exe -ArgumentList $arguments -NoNewWindow -RedirectStandardOutput $stdout -RedirectStandardError $stderr -PassThru
    $null=$process.Handle
    $timer=[Diagnostics.Stopwatch]::StartNew()
    $lastReport=0
    while (-not $process.WaitForExit(1000)) {
        if ($timer.Elapsed.TotalSeconds -ge 600) {
            & taskkill.exe /PID $process.Id /T /F | Out-Null
            throw 'Rust preparation exceeded 10 minutes; component downloads were preserved and detailed logs will be returned'
        }
        if ($timer.Elapsed.TotalSeconds-$lastReport -ge 10) {
            $lastReport=$timer.Elapsed.TotalSeconds
            $tail=(@(Get-Content -LiteralPath $stderr -Tail 2 -ErrorAction SilentlyContinue) -join ' | ')
            if ($tail.Length -gt 400) { $tail=$tail.Substring($tail.Length-400) }
            $bytes=(Get-ChildItem -LiteralPath (Join-Path $env:RUSTUP_HOME 'downloads') -Filter '*.partial' -ErrorAction SilentlyContinue | Measure-Object -Property Length -Sum).Sum
            Publish-XTNativeProgress ('Rust '+$Version+': '+[int]$timer.Elapsed.TotalSeconds+'s, partial downloads '+[Math]::Round($bytes/1MB,1)+' MB; '+$tail)
        }
    }
    $process.WaitForExit()
    $process.Refresh()
    foreach ($log in @($stdout,$stderr)) { Get-Content -LiteralPath $log | ForEach-Object { Write-Host $_ } }
    if ($null -eq $process.ExitCode -or $process.ExitCode -ne 0) { throw ('Rust installation failed with exit code '+$process.ExitCode+'; see rust-install-stderr.log') }
    $env:PATH=(Join-Path $env:CARGO_HOME 'bin')+';'+$env:PATH
    Invoke-XTNativeCommand $rustup @('target','add','--toolchain',$Version,'x86_64-pc-windows-msvc') 'Windows Rust target validation'
    Invoke-XTNativeCommand (Join-Path $env:CARGO_HOME 'bin\rustc.exe') @('--version') 'Rust compiler validation'
}
