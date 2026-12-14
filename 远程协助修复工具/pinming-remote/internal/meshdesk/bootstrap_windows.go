package meshdesk

// Only the application's own HTTPS control host uses these verified bootstrap
// addresses and a physical-interface-bound socket. Application DNS and traffic
// keep the selected exit policy; HTTP authorization is sent only after TLS
// hostname/certificate verification succeeds.
import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"net"
	"net/http"
	"net/url"
	"os"
	"pinming-remote/internal/meshcontrol"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

// Set XT_CONTROL_BOOTSTRAP_IPS to comma-separated IPv4 addresses when
// DNS is unavailable. TLS still verifies the configured service hostname.
func bootstrapSiteIPs(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var addresses []string
	if raw := strings.TrimSpace(os.Getenv("XT_CONTROL_BOOTSTRAP_IPS")); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			ip := net.ParseIP(strings.TrimSpace(item)).To4()
			if ip == nil {
				return nil, fmt.Errorf("XT_CONTROL_BOOTSTRAP_IPS contains an invalid IPv4 address")
			}
			addresses = append(addresses, ip.String())
		}
		return addresses, nil
	}
	site, err := url.Parse(apiBase)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", site.Hostname())
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		v4 := ip.To4()
		if v4 != nil && !(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) {
			addresses = append(addresses, v4.String())
		}
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("no bootstrap IPv4 address for %s", site.Hostname())
	}
	return addresses, nil
}

func controlBootstrapIPs() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, _ := bootstrapSiteIPs(ctx)
	return ips
}

func controlInterface() (int, error) {
	size := uint32(15000)
	var data []byte
	var head *windows.IpAdapterAddresses
	for i := 0; i < 4; i++ {
		if size == 0 || size > 16<<20 {
			return 0, fmt.Errorf("物理网卡列表无效")
		}
		data = make([]byte, size)
		head = (*windows.IpAdapterAddresses)(unsafe.Pointer(&data[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0, head, &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return 0, fmt.Errorf("无法读取物理网卡：%w", err)
		}
		if i == 3 {
			return 0, fmt.Errorf("物理网卡列表持续变化")
		}
	}
	defer runtime.KeepAlive(data)
	best, metric := 0, ^uint32(0)
	for a := head; a != nil; a = a.Next {
		if a.OperStatus != windows.IfOperStatusUp || a.IfIndex == 0 || (a.IfType != 6 && a.IfType != 71) {
			continue
		}
		description := strings.ToLower(windows.UTF16PtrToString(a.FriendlyName) + " " + windows.UTF16PtrToString(a.Description))
		virtual := false
		for _, term := range []string{"zerotier", "xtmesh", "mihomo", "clash", "wintun", "wireguard", "tailscale", "sing-box"} {
			if strings.Contains(description, term) {
				virtual = true
			}
		}
		if virtual {
			continue
		}
		gateway := false
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			ip := g.Address.IP()
			if ip != nil && ip.To4() != nil && !ip.IsUnspecified() {
				gateway = true
			}
		}
		if gateway && (best == 0 || a.Ipv4Metric < metric) {
			best, metric = int(a.IfIndex), a.Ipv4Metric
		}
	}
	if best == 0 {
		return 0, fmt.Errorf("未找到带 IPv4 网关的物理网卡，控制服务不回退代理")
	}
	return best, nil
}
func controlTransport() *http.Transport {
	site, _ := url.Parse(apiBase)
	return meshcontrol.Transport(site.Hostname(), controlBootstrapIPs(), dialBoundControl)
}

func dialBoundControl(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if net.ParseIP(host) == nil {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
	}
	index, err := controlInterface()
	if err != nil {
		return nil, err
	}
	dial := boundDialer(index)
	dial.Timeout = 5 * time.Second
	return dial.DialContext(ctx, "tcp4", address)
}

// ControlSiteTransport tries the normal Windows route to the known website IP
// before binding to a physical adapter. The selected adapter may lack a usable
// route on systems with multiple gateways.
func ControlSiteTransport() *http.Transport {
	site, _ := url.Parse(apiBase)
	system := &net.Dialer{Timeout: 2500 * time.Millisecond}
	return meshcontrol.Transport(site.Hostname(), controlBootstrapIPs(), func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := system.DialContext(ctx, network, address)
		if err == nil || ctx.Err() != nil {
			return conn, err
		}
		return dialBoundControl(ctx, network, address)
	})
}
