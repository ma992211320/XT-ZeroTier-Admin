package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/relayjournal"
)

// Script text and rule identity are compiled constants. Adapter aliases and
// application path are read inside PowerShell; no remote input is interpreted.
const firewallCommon = `
$ErrorActionPreference = 'Stop'
$modules = [IO.Path]::Combine($PSHOME, 'Modules')
$env:PSModulePath = $modules
Import-Module ([IO.Path]::Combine($modules, 'NetSecurity','NetSecurity.psd1')) -ErrorAction Stop
$name = 'XTBoxRelay-UDP-In-v1'
$group = 'XTBoxRelayManaged'
$program = [IO.Path]::Combine([Environment]::GetFolderPath('ProgramFiles'), 'XTBoxRelay', 'XTBoxRelay.exe')
$rule = Get-NetFirewallRule -PolicyStore PersistentStore -Name $name -ErrorAction SilentlyContinue
if ($rule) {
    $app = @($rule | Get-NetFirewallApplicationFilter)
    if (@($rule).Count -ne 1 -or $rule.Group -ne $group -or $app.Count -ne 1 -or [Environment]::ExpandEnvironmentVariables($app[0].Program) -ne $program) {
        if ($removeOnly) { exit 0 }
        throw 'Conflicting firewall rule'
    }
}
`

const firewallSync = `
Import-Module ([IO.Path]::Combine($modules, 'NetAdapter','NetAdapter.psd1')) -ErrorAction Stop
Import-Module ([IO.Path]::Combine($modules, 'Microsoft.PowerShell.Utility','Microsoft.PowerShell.Utility.psd1')) -ErrorAction Stop
$adapters = @(Get-NetAdapter -IncludeHidden | Where-Object { $_.InterfaceDescription -like 'ZeroTier*' -and $_.Status -ne 'Disabled' })
if ($adapters.Count -eq 0) {
    if ($rule) { $rule | Remove-NetFirewallRule }
    Write-Output 'XTBOX_RELAY_NO_ADAPTER'
    exit 0
}

# NetSecurity takes interface aliases. Verify that the provider saved exactly
# the requested names, including the brackets in the default ZeroTier alias.
$names = @($adapters | ForEach-Object { $_.Name } | Sort-Object -Unique)
function IsScoped($candidate) {
    if (@($candidate).Count -ne 1 -or $candidate.Group -ne $group) { return $false }
    $app = @($candidate | Get-NetFirewallApplicationFilter)
    $ports = @($candidate | Get-NetFirewallPortFilter)
    $aliases = @($candidate | Get-NetFirewallInterfaceFilter | ForEach-Object { $_.InterfaceAlias } | Sort-Object -Unique)
    return ($app.Count -eq 1 -and [Environment]::ExpandEnvironmentVariables($app[0].Program) -eq $program -and
        $ports.Count -eq 1 -and $ports[0].Protocol -eq 'UDP' -and @($ports[0].LocalPort).Count -eq 1 -and $ports[0].LocalPort -eq '41537' -and
        $candidate.Direction -eq 'Inbound' -and $candidate.Action -eq 'Allow' -and $candidate.EdgeTraversalPolicy -eq 'Block' -and
        $aliases.Count -eq $names.Count -and ($aliases -join [char]0) -eq ($names -join [char]0))
}
if (-not (IsScoped $rule)) {
    if ($rule) { $rule | Remove-NetFirewallRule }
    $params = @{
        PolicyStore = 'PersistentStore'; Name = $name; DisplayName = 'XTBox relay (ZeroTier UDP)';
        Group = $group; Direction = 'Inbound'; Action = 'Allow'; Enabled = 'False';
        Profile = 'Any'; Protocol = 'UDP'; LocalPort = '41537'; Program = $program; EdgeTraversalPolicy = 'Block'
    }
    try {
        $rule = New-NetFirewallRule @params -InterfaceAlias $names
        if (-not (IsScoped $rule)) { throw 'Interface scope mismatch' }
    } catch {
        $rule = Get-NetFirewallRule -PolicyStore PersistentStore -Name $name -ErrorAction SilentlyContinue
        if ($rule) { $rule | Remove-NetFirewallRule }
        $literal = @($names | ForEach-Object { [System.Management.Automation.WildcardPattern]::Escape($_) })
        $rule = New-NetFirewallRule @params -InterfaceAlias $literal
        if (-not (IsScoped $rule)) {
            $rule | Remove-NetFirewallRule
            throw 'ZeroTier interface scope could not be confirmed'
        }
    }
}
if ($rule.Enabled -ne 'True') { $rule | Enable-NetFirewallRule }
$active = Get-NetFirewallRule -PolicyStore ActiveStore -Name $name -ErrorAction SilentlyContinue
if (-not (IsScoped $active) -or $active.Enabled -ne 'True') { throw 'ZeroTier rule is not active' }
Write-Output 'XTBOX_RELAY_READY'
`

// firewall returns false, nil when there is no usable ZeroTier adapter. A
// successful command without a verified rule is never permission to relay.
func firewall(ctx context.Context, enable bool) (bool, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return false, err
	}
	script := "$removeOnly = $true\n" + firewallCommon
	if enable {
		script = "$removeOnly = $false\n" + firewallCommon + firewallSync
	} else {
		script += "if ($rule) { $rule | Remove-NetFirewallRule }"
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	ps := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = sys
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("XTBoxRelay firewall policy: %w", err)
	}
	if !enable {
		return false, nil
	}
	switch strings.TrimSpace(string(out)) {
	case "XTBOX_RELAY_READY":
		return true, nil
	case "XTBOX_RELAY_NO_ADAPTER":
		return false, nil
	default:
		return false, fmt.Errorf("XTBoxRelay firewall policy did not confirm the interface scope")
	}
}

// The inbound rule gates member UDP; a server-dial stream opens only outbound TLS.
func runRelayWithFirewall(ctx context.Context, j *relayjournal.Journal, refresh, refreshFirewall <-chan struct{}) error {
	child, cancel := context.WithCancel(ctx)
	var memberReady atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for child.Err() == nil {
			ready, err := firewall(child, true)
			if child.Err() != nil {
				return
			}
			memberReady.Store(ready && err == nil)
			j.SetFirewallState(ready, err != nil)
			wait := 20 * time.Second
			if ready {
				wait = 2 * time.Minute
			}
			timer := time.NewTimer(wait)
			manual := refreshFirewall
		waitForCheck:
			for {
				select {
				case <-child.Done():
					timer.Stop()
					return
				case <-timer.C:
					break waitForCheck
				case <-manual:
					if !ready {
						timer.Reset(3 * time.Second)
						manual = nil
					}
				}
			}
		}
	}()
	err := runRelay(child, j, refresh, &memberReady)
	cancel()
	<-done
	return err
}
