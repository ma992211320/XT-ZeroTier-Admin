package meshdesk

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"net/netip"
	"path/filepath"
	"runtime"

	"pinming-remote/internal/meshdns"
)

func dnsManager() meshdns.Manager {
	return meshdns.Manager{System: meshdns.WindowsSystem{}, Store: meshdns.FileStore{Path: filepath.Join(dataDir(), "dns-recovery.json")}}
}

// Serialize the watcher and explicit uninstall/recovery operations so a second
// process cannot delete recovery data during an in-flight adapter update.
func syncDNSProtection(enabled bool) error { return syncDNSProtectionAt(enabled, "") }
func syncDNSProtectionAt(enabled bool, resolver string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	name, _ := windows.UTF16PtrFromString(`Global\XTMeshDNSState`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	defer windows.CloseHandle(h)
	result, err := windows.WaitForSingleObject(h, 60000)
	if err != nil {
		return err
	}
	if result != windows.WAIT_OBJECT_0 && result != windows.WAIT_ABANDONED {
		return fmt.Errorf("等待 DNS 配置操作完成超时")
	}
	defer windows.ReleaseMutex(h)
	if enabled {
		manager := dnsManager()
		manager.Resolver = resolver
		return manager.Ensure()
	}
	err = dnsManager().Restore()
	var pending *meshdns.PendingRecoveryError
	if errors.As(err, &pending) {
		watchLog(pending.Error())
		return nil
	}
	return err
}

type dnsDiagnostics struct {
	ProbeOK  bool                  `json:"probeOK"`
	Adapters []meshdns.Adapter     `json:"adapters"`
	Policies []dnsPolicyDiagnostic `json:"policies"`
	Status   protectionStatus      `json:"status"`
	Error    string                `json:"error"`
}
type dnsPolicyDiagnostic struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Applied bool   `json:"applied"`
}

func (a *App) DNSProtectionDiagnostics() dnsDiagnostics {
	result := dnsDiagnostics{Status: a.ApplicationProtectionStatus()}
	system := meshdns.WindowsSystem{}
	adapters, err := system.Adapters()
	result.Adapters = adapters
	if err != nil {
		result.Error = err.Error()
		return result
	}
	for _, p := range meshdns.BrowserPolicies() {
		actual, e := system.ReadPolicy(p)
		if e != nil {
			result.Error = e.Error()
			return result
		}
		result.Policies = append(result.Policies, dnsPolicyDiagnostic{Key: p.Key, Name: p.Name, Applied: actual == p.Target})
	}
	if e := system.CheckBrowserOverrides(); e != nil {
		result.Error = fmt.Sprint(e)
	}
	if result.Status.DNSManaged && result.Error == "" {
		if result.Status.DNSServer == "" {
			result.Error = "后台缺少本次 DNS 入口地址，请等待状态刷新"
			return result
		}
		if e := meshdns.Probe(result.Status.DNSServer+":53", meshdns.ProbeTimeout); e != nil {
			result.Error = e.Error()
		} else {
			result.ProbeOK = true
		}
	}
	return result
}

func (p *winPlatform) markDNSOffline() {
	p.dnsCoreReady = false
	p.dnsMode, p.dnsGateway, p.dnsRegional = "", "", netip.AddrPort{}
	st := new(App).ApplicationProtectionStatus()
	st.DNSReady = false
	st.Mode, st.Gateway, st.RegionalDNSAddress, st.RegionalDNSPort = "", "", "", 0
	saveProtectionStatus(st)
}
