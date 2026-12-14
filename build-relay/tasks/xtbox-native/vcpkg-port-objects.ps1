function Initialize-XTVcpkgPortObjects {
    param([string]$Git,[string]$Vcpkg,[string]$Baseline)
    $manifest=Join-Path $PSScriptRoot 'vcpkg-port-objects.json'
    if (-not (Test-Path -LiteralPath $manifest)) { return }
    $package=Get-Content -LiteralPath $manifest -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($package.file -notmatch '^[A-Za-z0-9._-]+$' -or $package.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'Invalid vcpkg source object cache' }
    $archive=Join-Path $PSScriptRoot ('downloads\'+$package.file)
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $package.sha256) { throw 'vcpkg source object cache checksum mismatch' }
    foreach ($port in $package.ports) {
        if ($port.version_file -notmatch '^versions/[a-z0-9]-/[a-z0-9-]+\.json$' -or $port.tree -notmatch '^[a-f0-9]{40}$') { throw 'Invalid pinned port source identity' }
        $text=(& $Git -C $Vcpkg show ($Baseline+':'+$port.version_file) | Out-String)
        if ($LASTEXITCODE -ne 0) { throw 'Unable to verify the port version against the pinned baseline' }
        $versions=$text | ConvertFrom-Json
        if (-not ($versions.versions | Where-Object { $_.'git-tree' -eq $port.tree })) { throw 'Port source cache differs from the pinned version database' }
    }
    $temporary=Join-Path 'C:\XTBuild\relay' ('.port-objects-'+[guid]::NewGuid().ToString('N'))
    try {
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $zip=[IO.Compression.ZipFile]::OpenRead($archive)
        try { foreach ($entry in $zip.Entries) { if ($entry.FullName -notmatch '^objects/[a-f0-9]{2}/[a-f0-9]{38}$') { throw 'Unexpected Git source object path' } } } finally { $zip.Dispose() }
        [IO.Compression.ZipFile]::ExtractToDirectory($archive,$temporary)
        foreach ($file in Get-ChildItem -LiteralPath $temporary -File -Recurse) {
            $relative=$file.FullName.Substring($temporary.Length+1)
            $destination=Join-Path (Join-Path $Vcpkg '.git') $relative
            New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force | Out-Null
            Copy-Item -LiteralPath $file.FullName -Destination $destination -Force
        }
        foreach ($port in $package.ports) { Invoke-XTNativeCommand $Git @('-C',$Vcpkg,'cat-file','-t',$port.tree) ('Pinned port source '+$port.port) }
    } finally { if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Recurse -Force } }
}
