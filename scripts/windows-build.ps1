# Candidate helpers for the two native Windows build entry points.
function New-WindowsCandidate([string]$Source, [string]$Destination) {
    if (-not $Destination) { throw '必须用 -CandidateDirectory 指定新的独立候选目录' }
    $sourcePath = [IO.Path]::GetFullPath($Source).TrimEnd('\', '/')
    $candidatePath = [IO.Path]::GetFullPath($Destination).TrimEnd('\', '/')
    if ((Test-Path $candidatePath) -or $candidatePath.StartsWith($sourcePath + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or
        $sourcePath.StartsWith($candidatePath + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
        throw '候选目录必须不存在，并且独立于源码目录'
    }
    if ($candidatePath -match '[/\\]downloads([/\\]|$)') { throw '候选目录不能位于 downloads' }
    # Reject junctions/symlinks instead of copying mutable external trees.
    $files = @(Get-ChildItem -LiteralPath $sourcePath -Recurse -Force)
    if ($files | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint }) {
        throw '候选源码包含重解析点，请先明确外部输入'
    }
    $work = Join-Path $candidatePath 'source'
    New-Item -ItemType Directory -Path $work | Out-Null
    $sourceFiles = @()
    foreach ($file in $files) {
        $relative = $file.FullName.Substring($sourcePath.Length + 1)
        if ($relative -match '(^|[/\\])(bin|obj|publish|artifacts|node_modules|\.git|__pycache__|Output[^/\\]*)([/\\]|$)' -or $relative -match '\.syso$') { continue }
        $target = Join-Path $work $relative
        if ($file.PSIsContainer) {
            New-Item -ItemType Directory -Path $target -Force | Out-Null
        } else {
            New-Item -ItemType Directory -Path (Split-Path $target) -Force | Out-Null
            $hash = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash
            Copy-Item -LiteralPath $file.FullName -Destination $target
            if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw '复制期间源码变化' }
            $sourceFiles += [PSCustomObject]@{ file=$relative; sha256=$hash }
        }
    }
    $sourceFiles | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $candidatePath 'source-manifest.json') -Encoding UTF8
    New-Item -ItemType Directory -Path (Join-Path $work 'bin') -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $candidatePath 'packages') | Out-Null
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'
    $env:GOFLAGS = '-mod=readonly -buildvcs=false'
    $env:GOCACHE = Join-Path $candidatePath 'go-cache'
    return $work
}

function Assert-NativeExit([string]$Label) {
    if ($LASTEXITCODE -ne 0) { throw "$Label failed ($LASTEXITCODE)" }
}

function Assert-WindowsResource([string]$Command, [string]$Version) {
    $data = Get-Content -Raw -Encoding UTF8 "cmd/$Command/winres/winres.json" | ConvertFrom-Json
    $resource = $data.RT_VERSION.'#1'.'0000'
    if ($resource.fixed.file_version -ne "$Version.0" -or $resource.fixed.product_version -ne "$Version.0" -or
        $data.RT_MANIFEST.'#1'.'0409'.identity.version -ne "$Version.0") { throw "$Command 资源版本不一致" }
    foreach ($property in $resource.info.PSObject.Properties) {
        if ($property.Value.FileVersion -ne $Version -or $property.Value.ProductVersion -ne $Version) { throw "$Command 文件属性版本不一致" }
    }
}

function Complete-WindowsCandidate([string]$Work, [string[]]$Artifacts, [hashtable]$ExpectedVersions) {
    $candidate = Split-Path $Work
    $packages = Join-Path $candidate 'packages'
    $report = @()
    foreach ($relative in $Artifacts) {
        $file = Get-Item -LiteralPath (Join-Path $Work $relative)
        $expected = $ExpectedVersions[$file.Name]
        if (-not $expected -and $file.Name -match '-((?:CS)?\d+\.\d+\.\d+)\.exe$') { $expected = $Matches[1] }
        if ($expected) {
            $expected = $expected -replace '^CS', ''
            $info = $file.VersionInfo
            $actual = '{0}.{1}.{2}.{3}' -f $info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart, $info.FilePrivatePart
            if ($actual -ne "$expected.0") { throw "$($file.Name) 程序版本与候选版本不一致" }
        }
        $destination = Join-Path $packages $file.Name
        if (Test-Path $destination) { throw '候选文件已存在，拒绝覆盖' }
        Copy-Item -LiteralPath $file.FullName -Destination $destination
        $report += [PSCustomObject]@{ file=$file.Name; size=$file.Length; sha256=(Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash }
    }
    @{ artifacts=$report; source_manifest_sha256=(Get-FileHash (Join-Path $candidate 'source-manifest.json') -Algorithm SHA256).Hash;
       published=$false; windows_validation='pending' } | ConvertTo-Json -Depth 5 |
        Set-Content -LiteralPath (Join-Path $candidate 'candidate.json') -Encoding UTF8
    Write-Host "候选包：$packages；未发布，Windows 实机验证待完成。"
}
