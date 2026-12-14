param(
    [Parameter(Mandatory=$true)][ValidateSet('Provision','VerifyInstalled','FencePermit','FenceDeny','ControlFence','ControlDeny','CleanupRules','VirtualTarget','EnvironmentInventory')][string]$Operation,
    [string]$DataDirectory, [string]$AllowedSid, [string]$Binary, [string]$HostIp, [string]$ClientIp
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
function Remove-Group([string]$group) {
    Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue | Remove-NetFirewallRule
}
function Add-Rule([string]$group,[string]$name,[int]$port,[string]$action,[string[]]$remote,[string[]]$local=@('Any')) {
    New-NetFirewallRule -Name ($group+'-'+$name) -DisplayName ($group+' '+$name) -Group $group -Direction Inbound -Action $action -Enabled True -Profile Any -Protocol TCP -LocalPort $port -RemoteAddress $remote -LocalAddress $local -PolicyStore PersistentStore | Out-Null
}
function Gate([string]$group,[int]$port) {
    if (-not (Get-NetFirewallRule -Name ($group+'-Gate') -ErrorAction SilentlyContinue)) { Add-Rule $group 'Gate' $port 'Block' @('Any') }
}
function To-IPv4([uint64]$n) { $p=[BitConverter]::GetBytes([uint32]$n); [array]::Reverse($p); return ([Net.IPAddress]::new($p)).ToString() }
# Every IPv4 address except the given ones, as ranges.
function Other-IPv4([string[]]$values) {
    $nums=@($values | ForEach-Object {
        $ip=[Net.IPAddress]::Parse($_)
        if ($ip.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetwork) { throw 'IPv4 required' }
        [byte[]]$b=$ip.GetAddressBytes(); [array]::Reverse($b); [uint64][BitConverter]::ToUInt32($b,0)
    } | Sort-Object -Unique)
    if ($nums.Count -eq 0) { throw 'IPv4 required' }
    $parts=@(); [uint64]$start=0
    foreach ($n in $nums) {
        if ($n -gt $start) { $parts+=((To-IPv4 $start)+'-'+(To-IPv4 ($n-1))) }
        $start=$n+1
    }
    if ($start -le [uint32]::MaxValue) { $parts+=((To-IPv4 $start)+'-255.255.255.255') }
    return $parts
}
function Permit([string]$group,[int]$port) {
    foreach ($profile in (Get-NetFirewallProfile -PolicyStore ActiveStore)) {
        if (-not $profile.Enabled -or $profile.AllowLocalFirewallRules -eq 'False') { throw 'Windows firewall must be enabled and permit local policy rules' }
    }
    Gate $group $port
    Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue | Where-Object Name -ne ($group+'-Gate') | Remove-NetFirewallRule
    # Explicit complement blocks override unrelated broad allow rules. Never create a blanket block plus a narrower allow.
    $clients=@($ClientIp.Split(',') | Where-Object { $_ -ne '' })
    Add-Rule $group 'DenyOtherIPv4' $port 'Block' (Other-IPv4 $clients)
    Add-Rule $group 'DenyIPv6' $port 'Block' @('::/0')
    Add-Rule $group 'DenyOtherLocalIPv4' $port 'Block' @('Any') (Other-IPv4 $HostIp)
    Add-Rule $group 'AllowPeer' $port 'Allow' $clients @($HostIp)
    $active=@(Get-NetFirewallRule -PolicyStore ActiveStore -Group $group | Where-Object Enabled -eq 'True')
    if ($active.Count -ne 5) { throw 'Firewall rules are not effective; USB export remains blocked' }
    Remove-NetFirewallRule -Name ($group+'-Gate')
}
switch ($Operation) {
    'Provision' {
        $acl=New-Object Security.AccessControl.DirectorySecurity
        $acl.SetAccessRuleProtection($true,$false)
        foreach ($sid in @('S-1-5-18','S-1-5-32-544')) {
            $rule=[Security.AccessControl.FileSystemAccessRule]::new([Security.Principal.SecurityIdentifier]::new($sid),'FullControl','ContainerInherit,ObjectInherit','None','Allow'); $acl.AddAccessRule($rule)
        }
        $rule=[Security.AccessControl.FileSystemAccessRule]::new([Security.Principal.SecurityIdentifier]::new($AllowedSid),'ReadAndExecute','ContainerInherit,ObjectInherit','None','Allow'); $acl.AddAccessRule($rule)
        Set-Acl -LiteralPath $DataDirectory -AclObject $acl
    }
    'VerifyInstalled' {
        $s=Get-AuthenticodeSignature -LiteralPath $Binary
        if ($s.Status -ne 'Valid') { throw 'Installed dependency signature is not valid; operation blocked' }
    }
    'EnvironmentInventory' {
        $secureBoot='Unknown'; try { $secureBoot=[string](Confirm-SecureBootUEFI) } catch { }
        $hvci='Unknown'; try { $guard=Get-CimInstance -Namespace root\Microsoft\Windows\DeviceGuard -ClassName Win32_DeviceGuard; $hvci=[string]($guard.SecurityServicesRunning -contains 2) } catch { }
        $drivers=@(Get-CimInstance Win32_SystemDriver | Where-Object { $_.Name -match '^(usbip2_|VBoxUSB)' } | ForEach-Object {
            $path=([string]$_.PathName).Trim('"').Replace('\SystemRoot',$env:windir)
            $signature='Unknown'; if (Test-Path -LiteralPath $path) { $signature=[string](Get-AuthenticodeSignature -LiteralPath $path).Status }
            [pscustomobject]@{name=$_.Name;state=$_.State;fileSignature=$signature}
        })
        $signed=@(Get-CimInstance Win32_PnPSignedDriver | Where-Object { $_.DriverName -match '(usbip2_|VBoxUSB)' } | Select-Object DeviceName,DriverVersion,IsSigned,Signer)
        [pscustomobject]@{secureBoot=$secureBoot;memoryIntegrityRunning=$hvci;systemDrivers=$drivers;pnpSignedDrivers=$signed;note='Catalog signing and actual kernel load must be checked on Windows; file signature alone is not compatibility proof'} | ConvertTo-Json -Depth 6 -Compress
    }
    'FenceDeny' { Gate 'UsbBridgeHost-Data' 3240 }
    'FencePermit' { Permit 'UsbBridgeHost-Data' 3240 }
    'ControlFence' { Permit 'UsbBridgeHost-Control' 3241 }
    'ControlDeny' { Gate 'UsbBridgeHost-Control' 3241 }
    'CleanupRules' { Remove-Group 'UsbBridgeHost-Data'; Remove-Group 'UsbBridgeHost-Control' }
    'VirtualTarget' {
        $found=$false
        foreach ($device in @(Get-PnpDevice -PresentOnly | Where-Object InstanceId -like '*VID_5448&PID_0003*')) {
            $id=$device.InstanceId
            for ($i=0;$i -lt 12;$i++) {
                $p=Get-PnpDeviceProperty -InstanceId $id -KeyName 'DEVPKEY_Device_Parent' -ErrorAction SilentlyContinue
                if (-not $p -or -not $p.Data) { break }
                $id=[string]$p.Data
                if ($id -like 'ROOT\USBIP_WIN2\UDE*') { $found=$true; break }
            }
        }
        Write-Output $found
    }
}
