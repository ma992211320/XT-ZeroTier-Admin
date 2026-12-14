# Run in an elevated 64-bit PowerShell in a clean, disposable Windows 10/11 guest.
# The test leaves the original beta installed and prints the directory containing both setup logs.
param(
    [Parameter(Mandatory=$true)][string]$PreviousInstaller,
    [Parameter(Mandatory=$true)][string]$Candidate
)
$ErrorActionPreference = 'Stop'
$previous = (Get-Item -LiteralPath $PreviousInstaller).FullName
$candidatePath = (Get-Item -LiteralPath $Candidate).FullName
if (![Environment]::Is64BitProcess) { throw 'Run in 64-bit PowerShell' }
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if (!$principal.IsInRole([Security.Principal.WindowsBuiltinRole]::Administrator)) { throw 'Administrator privileges required' }
$key = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{50D71CBD-3C22-4B81-B02D-A7BD5BF23C07}_is1'
$ruleName = 'XTBoxRelay-UDP-In-v1'
$serviceDir = Join-Path $env:ProgramFiles 'XTBoxRelay'
if ((Test-Path $key) -or (Test-Path $serviceDir) -or (Get-Service XTBoxRelay -ErrorAction SilentlyContinue) -or
    (Get-NetFirewallRule -PolicyStore PersistentStore -Name $ruleName -ErrorAction SilentlyContinue)) {
    throw 'This test needs a guest without an existing box installation, relay service or named firewall rule'
}
if ((Get-Item -LiteralPath $previous).VersionInfo.FileVersion -notmatch '^2\.2\.7(\.0)?$') { throw 'Supply the released beta 2.2.7 installer' }
if ((Get-FileHash -LiteralPath $previous -Algorithm SHA256).Hash -ne '00cd8dd22bb5a7e4a706a4434c3d4a649478d344afb137bc8a93fbf76f3f1b97') { throw 'Unrecognized beta 2.2.7 installer' }

$testId = [guid]::NewGuid().ToString('N')
$root = Join-Path $env:ProgramData "XTBoxRollbackTest-$testId"
$app = Join-Path $root 'installed'
$gui = Join-Path $app 'XTBox.exe'
$null = New-Item -ItemType Directory -Path $root
function Invoke-Setup([string]$Path, [string]$Log, [string[]]$Extra) {
    $argsList = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/NOICONS', "/DIR=`"$app`"", "/LOG=`"$Log`"") + $Extra
    $setup = Start-Process -FilePath $Path -ArgumentList $argsList -PassThru
    if (!$setup.WaitForExit(300000)) { throw "Installer timed out. Logs: $root" }
    return $setup.ExitCode
}

if ((Invoke-Setup $previous (Join-Path $root 'previous.log') @()) -ne 0) { throw "Failed to install beta 2.2.7. Logs: $root" }
$before = (Get-FileHash -LiteralPath $gui -Algorithm SHA256).Hash
if ($before -ne '7beb3852011c2142b4b91b34bc63570c4d5c49cd368ebe6fdb1358cb1904b5f1' -or (Get-ItemProperty $key).DisplayVersion -ne '2.2.7') { throw 'Unexpected baseline' }

# A disabled, foreign rule makes the relay's ownership check fail without allowing or blocking traffic.
$group = "XTBoxRollbackTest-$testId"
$null = New-NetFirewallRule -PolicyStore PersistentStore -Name $ruleName -DisplayName $group -Group $group -Direction Inbound -Action Block -Enabled False -Program "$env:SystemRoot\System32\notepad.exe"
try {
    $log = Join-Path $root 'failed-upgrade.log'
    $code = Invoke-Setup $candidatePath $log @('/XTUPDATE=1')
    if ($code -ne 7 -or !(Select-String -LiteralPath $log -SimpleMatch 'XTBoxRelay pre-installation failed:' -Quiet)) { throw "Expected an early installer failure, got $code" }
    if ((Get-ItemProperty $key).DisplayVersion -ne '2.2.7' -or (Get-FileHash -LiteralPath $gui -Algorithm SHA256).Hash -ne $before) { throw 'Existing installation changed' }
    if ((Get-Service XTBoxRelay -ErrorAction SilentlyContinue) -or (Test-Path $serviceDir)) { throw 'The failed install left relay files or a service' }
    if ((Get-NetFirewallRule -PolicyStore PersistentStore -Name $ruleName).Group -ne $group) { throw 'Other firewall rule changed' }
    Write-Output "PASS. Installation and foreign firewall rule preserved. Logs: $root"
} finally {
    $rule = Get-NetFirewallRule -PolicyStore PersistentStore -Name $ruleName -ErrorAction SilentlyContinue
    if ($rule -and $rule.Group -eq $group) { $rule | Remove-NetFirewallRule }
}
