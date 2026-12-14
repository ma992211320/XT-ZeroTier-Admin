param([string]$Path = 'D:\软件项目\远程协助修复工具\PinmingLockMonitor.ps1')
$ErrorActionPreference = 'Stop'
$code = [IO.File]::ReadAllText($Path, [Text.Encoding]::UTF8)
$tokens = $null; $errors = $null
[void][System.Management.Automation.Language.Parser]::ParseInput($code, [ref]$tokens, [ref]$errors)
if ($errors -and $errors.Count -gt 0) {
    Write-Host ("ERRORS: " + $errors.Count)
    foreach ($e in ($errors | Select-Object -First 20)) {
        $ln = $e.Extent.StartLineNumber
        $col = $e.Extent.StartColumnNumber
        Write-Host ("  line {0} col {1}: {2}" -f $ln, $col, $e.Message)
    }
} else {
    Write-Host "OK: no syntax errors"
}
