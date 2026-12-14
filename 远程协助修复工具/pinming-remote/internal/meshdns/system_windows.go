package meshdns

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pinming-remote/internal/winsys"
)

type WindowsSystem struct{}

// Native enumeration avoids PowerShell/CIM dependencies and locale-sensitive output.
func (WindowsSystem) Adapters() ([]Adapter, error) {
	var storage []byte
	size := uint32(15000)
	var head *windows.IpAdapterAddresses
	for attempts := 0; attempts < 5; attempts++ {
		if size == 0 || size > 16*1024*1024 {
			return nil, fmt.Errorf("Windows 网卡信息缓冲区大小异常：%d", size)
		}
		storage = make([]byte, size)
		head = (*windows.IpAdapterAddresses)(unsafe.Pointer(&storage[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_ALL_INTERFACES, 0, head, &size)
		if err == nil {
			break
		}
		if errors.Is(err, windows.ERROR_NO_DATA) {
			return nil, nil
		}
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) && attempts < 4 {
			continue
		}
		return nil, fmt.Errorf("读取 Windows 原生网卡信息 GetAdaptersAddresses 失败：%w", err)
	}
	defer runtime.KeepAlive(storage)
	var adapters []Adapter
	for item := head; item != nil; item = item.Next {
		name := windows.UTF16PtrToString(item.FriendlyName)
		// IPv4-disabled and loopback interfaces have no IPv4 settings to take over.
		if item.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK || strings.EqualFold(name, "XTMesh") || item.IfIndex == 0 || item.Flags&0x80 == 0 {
			continue
		}
		rawID := windows.BytePtrToString(item.AdapterName)
		id, err := windows.GUIDFromString(rawID)
		if err != nil {
			return nil, fmt.Errorf("网卡 %q 的 GUID 无效：%q：%w", name, rawID, err)
		}
		adapter := Adapter{ID: strings.ToLower(id.String()), Index: int(item.IfIndex), Name: name, SkipManage: ForeignTunnel(name), Active: item.OperStatus == windows.IfOperStatusUp}
		raw, exists, err := readStaticDNS(adapter.ID)
		if err != nil {
			return nil, fmt.Errorf("读取网卡 %q (%s) 的 DNS 配置失败：%w", name, adapter.ID, err)
		}
		if !exists {
			// Hidden/disconnected pseudo-adapters can be enumerated without IPv4 settings.
			// Never ignore an active IPv4 interface whose original state cannot be saved.
			if !adapter.Active {
				continue
			}
			return nil, fmt.Errorf("活动网卡 %q (%s) 缺少 IPv4 DNS 配置，未修改设置", name, adapter.ID)
		}
		adapter.DHCP = strings.TrimSpace(raw) == ""
		var addresses []string
		for server := item.FirstDnsServerAddress; server != nil; server = server.Next {
			if server.Address.Sockaddr == nil {
				continue
			}
			if ip := server.Address.IP(); ip != nil {
				addresses = append(addresses, ip.String())
			}
		}
		adapter.Servers, adapter.IPv6Servers, err = splitDNSAddresses(addresses)
		if err != nil {
			return nil, fmt.Errorf("网卡 %q 的 DNS 地址无效：%w", name, err)
		}
		if !adapter.DHCP {
			// Static settings must be saved in their configured order, even when an
			// inactive adapter's effective DNS list is empty or not yet refreshed.
			adapter.Servers, err = parseStaticDNS(raw)
			if err != nil {
				return nil, fmt.Errorf("网卡 %q 的静态 DNS 配置无效：%w", name, err)
			}
		}
		adapters = append(adapters, adapter)
	}
	return adapters, nil
}

func readStaticDNS(id string) (string, bool, error) {
	path := `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\` + id
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer key.Close()
	value, _, err := key.GetStringValue("NameServer")
	if errors.Is(err, registry.ErrNotExist) {
		return "", true, nil
	}
	return value, true, err
}

func (s WindowsSystem) SetDNS(adapter Adapter, servers []string, dhcp bool) error {
	adapters, err := s.Adapters()
	if err != nil {
		return err
	}
	found := false
	for _, a := range adapters {
		if a.ID == adapter.ID {
			adapter = a
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("网卡 %s 不存在，恢复记录保留", adapter.Name)
	}
	prefix := []string{"interface", "ipv4", "set", "dnsservers", fmt.Sprintf("name=%d", adapter.Index)}
	if dhcp {
		prefix = append(prefix, "source=dhcp")
	} else {
		if len(servers) == 0 {
			return fmt.Errorf("静态 DNS 列表为空，拒绝覆盖网卡设置")
		}
		for _, ip := range servers {
			if net.ParseIP(ip).To4() == nil {
				return fmt.Errorf("无效 DNS 地址：%s", ip)
			}
		}
		prefix = append(prefix, "source=static", "address="+servers[0], "validate=no")
	}
	if out, e := winsys.RunHidden(15*time.Second, "netsh", prefix...); e != nil {
		return fmt.Errorf("设置网卡 %s DNS 失败：%w；%s", adapter.Name, e, out)
	}
	if !dhcp {
		for i, ip := range servers[1:] {
			if out, e := winsys.RunHidden(15*time.Second, "netsh", "interface", "ipv4", "add", "dnsservers", fmt.Sprintf("name=%d", adapter.Index), "address="+ip, fmt.Sprintf("index=%d", i+2), "validate=no"); e != nil {
				return fmt.Errorf("添加网卡 %s DNS %s 失败：%w；%s", adapter.Name, ip, e, out)
			}
		}
	}
	actual, err := s.Adapters()
	if err != nil {
		return err
	}
	for _, a := range actual {
		if a.ID == adapter.ID {
			if a.DHCP != dhcp || (!dhcp && !reflect.DeepEqual(a.Servers, servers)) {
				return fmt.Errorf("网卡 %s DNS 设置校验失败：期望 DHCP=%v DNS=%v，实际 DHCP=%v DNS=%v", a.Name, dhcp, servers, a.DHCP, a.Servers)
			}
			return nil
		}
	}
	return fmt.Errorf("网卡 %s 在设置期间消失，恢复记录保留", adapter.Name)
}

func readPolicy(root registry.Key, p Policy) (Value, error) {
	k, err := registry.OpenKey(root, p.Key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return Value{}, nil
	}
	if err != nil {
		return Value{}, err
	}
	defer k.Close()
	_, kind, err := k.GetValue(p.Name, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return Value{}, nil
	}
	if err != nil {
		return Value{}, err
	}
	v := Value{Exists: true, Kind: kind}
	switch kind {
	case registry.SZ:
		v.Text, _, err = k.GetStringValue(p.Name)
	case registry.DWORD:
		var n uint64
		n, _, err = k.GetIntegerValue(p.Name)
		v.Number = uint32(n)
	case registry.MULTI_SZ:
		var parts []string
		parts, _, err = k.GetStringsValue(p.Name)
		if err == nil {
			var raw []byte
			raw, err = json.Marshal(parts)
			v.Text = string(raw)
		}
	default:
		return v, fmt.Errorf("浏览器策略 %s 类型不支持，保留原值", p.Key)
	}
	return v, err
}
func (WindowsSystem) ReadPolicy(p Policy) (Value, error) {
	return readPolicy(registry.LOCAL_MACHINE, p)
}
func (WindowsSystem) CheckBrowserOverrides() error {
	// Per-origin WebRTC exceptions and alternate Firefox preference policies
	// can take precedence over the settings we journal. Never silently overwrite.
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, path := range []string{`SOFTWARE\Policies\Google\Chrome\WebRtcIPHandlingUrl`, `SOFTWARE\Policies\Microsoft\Edge\WebRtcIPHandlingUrl`, `SOFTWARE\Policies\Mozilla\Firefox\Preferences`} {
			key, err := registry.OpenKey(root, path, registry.READ|registry.WOW64_64KEY)
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			info, err := key.Stat()
			key.Close()
			if err != nil {
				return err
			}
			if info.ValueCount > 0 || info.SubKeyCount > 0 {
				return fmt.Errorf("存在优先级冲突的浏览器策略：%s；请由原管理员处理", path)
			}
		}
		v, err := readPolicy(root, Policy{Key: `SOFTWARE\Policies\Mozilla\Firefox`, Name: "PreferencesOneLine"})
		if err != nil {
			return err
		}
		if v.Exists {
			return fmt.Errorf("Firefox 已有 PreferencesOneLine 组织策略，未覆盖")
		}
	}
	for _, p := range BrowserPolicies() {
		v, err := readPolicy(registry.CURRENT_USER, p)
		if err != nil {
			return err
		}
		if v.Exists && v != p.Target {
			return fmt.Errorf("当前用户存在冲突的浏览器 DNS/WebRTC 策略：%s/%s", p.Key, p.Name)
		}
	}
	return nil
}
func (WindowsSystem) WritePolicy(p Policy, v Value) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, p.Key, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	if !v.Exists {
		err = k.DeleteValue(p.Name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	switch v.Kind {
	case registry.SZ:
		return k.SetStringValue(p.Name, v.Text)
	case registry.DWORD:
		return k.SetDWordValue(p.Name, v.Number)
	case registry.MULTI_SZ:
		var parts []string
		if err := json.Unmarshal([]byte(v.Text), &parts); err != nil {
			return err
		}
		return k.SetStringsValue(p.Name, parts)
	}
	return fmt.Errorf("不支持的浏览器策略类型")
}
func (WindowsSystem) Flush() error {
	result, _, err := windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache").Call()
	if result == 0 {
		return fmt.Errorf("清除 Windows DNS 缓存失败：%v", err)
	}
	return nil
}

// ForeignTunnel is deliberately narrow: never write DNS to another product's
// disposable TUN. Its port 53/853 traffic is governed by XT filters separately.
func ForeignTunnel(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "mihomo" || n == "meta" || n == "clash" || n == "clash verge" || n == "wintun" || strings.HasPrefix(n, "sing-box") || strings.HasPrefix(n, "tailscale") || strings.HasPrefix(n, "zerotier")
}

// Restore only XT's exact persisted NameServer value on a disconnected adapter.
// This does not recreate an adapter or touch IP addresses/routes. If Windows has
// deleted its registry key, keep the snapshot for a later reconnect.
func (WindowsSystem) RestoreMissing(saved Adapter, targets []string) (bool, error) {
	id, err := windows.GUIDFromString(saved.ID)
	if err != nil {
		return false, fmt.Errorf("无效恢复网卡 GUID")
	}
	path := `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\` + id.String()
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	raw, _, err := k.GetStringValue("NameServer")
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	values, err := parseStaticDNS(raw)
	if strings.TrimSpace(raw) == "" {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	isOwned := len(values) == 1 && values[0] == LocalResolver
	for _, target := range targets {
		if len(values) == 1 && values[0] == target {
			isOwned = true
		}
	}
	if !isOwned {
		return true, nil
	}
	target := ""
	if !saved.DHCP {
		target = strings.Join(saved.Servers, ",")
	}
	if err = k.SetStringValue("NameServer", target); err != nil {
		return false, err
	}
	check, _, err := k.GetStringValue("NameServer")
	if err != nil {
		return false, err
	}
	if check != target {
		return false, fmt.Errorf("断开网卡 DNS 恢复校验失败")
	}
	return true, nil
}
