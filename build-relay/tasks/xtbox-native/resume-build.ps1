param([string]$OutputDirectory,[string]$Project)
. (Join-Path $PSScriptRoot 'common.ps1')
$plan=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'resume.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$receipt=[ordered]@{product='XTBox';version='2.1.0';status='resuming';source_job=$plan.job_id;error=$null}
try {
    if ($plan.job_id -notmatch '^job-[a-f0-9]+$') { throw 'Invalid source task ID' }
    $work=(Get-Item -LiteralPath $env:XT_BUILD_SOURCE).Parent.Parent.FullName
    $original=Join-Path $work $plan.job_id
    $assignment=Get-Content -LiteralPath (Join-Path $original 'assignment.json') -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($assignment.job.id -ne $plan.job_id -or $assignment.job.source_sha256 -ne $plan.source_sha256) { throw 'Original task assignment does not match the selected source' }
    if ((Get-FileHash -LiteralPath (Join-Path $original 'source.zip') -Algorithm SHA256).Hash -ne $plan.source_sha256) { throw 'Original source archive checksum mismatch' }
    $source=Join-Path $original 'source'
    foreach ($file in $plan.entry_files.PSObject.Properties) {
        if ($file.Name -notmatch '^[A-Za-z0-9._-]+$') { throw 'Invalid cached entry filename' }
        if ((Get-FileHash -LiteralPath (Join-Path $source $file.Name) -Algorithm SHA256).Hash -ne $file.Value) { throw ('Cached build entry checksum mismatch: '+$file.Name) }
    }
    $cache='C:\XTBuild\relay\installers'
    New-Item -ItemType Directory -Path $cache -Force | Out-Null
    foreach ($package in $plan.packages) {
        if ($package.file -notmatch '^[A-Za-z0-9._-]+$' -or $package.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'Invalid cached tool identity' }
        $bundled=Join-Path $PSScriptRoot ('downloads\'+$package.file)
        if ((Get-FileHash -LiteralPath $bundled -Algorithm SHA256).Hash -ne $package.sha256) { throw ('Tool checksum mismatch: '+$package.file) }
        $destination=Join-Path $cache $package.file
        Copy-Item -LiteralPath $bundled -Destination $destination -Force
        if ((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -ne $package.sha256) { throw 'Tool cache copy verification failed' }
    }
    if ($plan.PSObject.Properties.Name -contains 'assets') {
        $assets='C:\XTBuild\relay\vcpkg\9e593bb1\downloads'
        New-Item -ItemType Directory -Path $assets -Force | Out-Null
        foreach ($asset in $plan.assets) {
            if ($asset.file -notmatch '^[A-Za-z0-9._-]+$' -or $asset.sha512 -notmatch '^[a-f0-9]{128}$') { throw 'Invalid bundled compiler asset identity' }
            $bundled=Join-Path $PSScriptRoot ('downloads\'+$asset.file)
            if ((Get-FileHash -LiteralPath $bundled -Algorithm SHA512).Hash.ToLowerInvariant() -ne $asset.sha512) { throw 'Bundled compiler asset checksum mismatch' }
            Copy-Item -LiteralPath $bundled -Destination (Join-Path $assets $asset.file) -Force
        }
    }
    Publish-XTNativeProgress 'Verified server-cached CMake and LLVM tools; resuming the selected XTBox source build'
    & (Join-Path $PSScriptRoot 'build-product.ps1') -OutputDirectory $OutputDirectory -Project $Project -ProductDirectory (Join-Path $source 'product')
    $receipt.status='succeeded'
} catch {
    $receipt.status='failed'; $receipt.error=$_.Exception.Message
    Publish-XTNativeProgress ('XTBox build resume failed: '+$_.Exception.Message) 'failed' $_.Exception.Message
    throw
} finally {
    $receipt | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'resume-result.json') -Encoding UTF8
}
