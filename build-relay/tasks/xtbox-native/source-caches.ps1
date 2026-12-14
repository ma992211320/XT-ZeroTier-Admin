function Initialize-XTNativeSourceCaches {
    param([string]$Git,[string]$ToolRoot)
    $manifest=Join-Path $PSScriptRoot 'git-source-caches.json'
    if (-not (Test-Path -LiteralPath $manifest)) { return $null }
    $items=Get-Content -LiteralPath $manifest -Raw -Encoding UTF8 | ConvertFrom-Json
    $map=[ordered]@{}
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    foreach ($item in $items) {
        if ($item.url -notmatch '^https://(github.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+|chromium.googlesource.com/webm/libwebm)$' -or $item.commit -notmatch '^[a-f0-9]{40}$' -or $item.tree -notmatch '^[a-f0-9]{40}$' -or $item.sha256 -notmatch '^[a-f0-9]{64}$' -or $item.file -notmatch '^[A-Za-z0-9._-]+$') { throw 'Invalid fixed Git source cache identity' }
        $destination=Join-Path $ToolRoot ('git-source-cache\'+$item.commit)
        Publish-XTNativeProgress ('Verifying local dependency source '+$item.url+' at '+$item.commit)
        if (-not (Test-Path -LiteralPath $destination)) {
            $archive=Join-Path $PSScriptRoot ('downloads\'+$item.file)
            if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $item.sha256) { throw 'Git source cache archive checksum mismatch' }
            New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force | Out-Null
            [IO.Compression.ZipFile]::ExtractToDirectory($archive,$destination)
        }
        $actual=(& $Git -C $destination rev-parse ($item.commit+'^{tree}') | Out-String).Trim()
        if ($LASTEXITCODE -ne 0 -or $actual -ne $item.tree) { throw 'Cached dependency Git commit/tree verification failed' }
        Invoke-XTNativeCommand $Git @('-C',$destination,'fsck','--full') 'Dependency source integrity validation'
        $key=$item.url.ToLowerInvariant().TrimEnd('/') -replace '\.git$',''
        $map[$key]=$destination
    }
    $path=Join-Path $ToolRoot 'git-source-cache-map.json'
    [IO.File]::WriteAllText($path,($map | ConvertTo-Json -Depth 4),(New-Object Text.UTF8Encoding($false)))
    $env:XT_NATIVE_GIT_SOURCE_CACHE=$path
    return $path
}
