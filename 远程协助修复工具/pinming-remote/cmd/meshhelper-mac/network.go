package main

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshmac"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
)

func randomToken() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func workDir() string   { return filepath.Join(home, "work") }
func leasePath() string { return filepath.Join(home, "network.json") }
func corePath() string  { return filepath.Join(home, "resources", "mihomo") }

type assetManifest struct {
	Files map[string]string `json:"files"`
}

func prepareAssets() error {
	var m assetManifest
	b, e := resources.ReadFile("assets/manifest.json")
	if e != nil {
		return errors.New("安装包缺少分流内核，请使用完整 Mac 测试版安装包")
	}
	if e = json.Unmarshal(b, &m); e != nil {
		return e
	}
	for _, dir := range []string{filepath.Join(home, "resources"), workDir(), filepath.Join(workDir(), "ruleset")} {
		if e = os.MkdirAll(dir, 0700); e != nil {
			return e
		}
	}
	for name, digest := range m.Files {
		if strings.Contains(name, "..") || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) {
			return errors.New("安装资源路径无效")
		}
		data, e := resources.ReadFile("assets/" + name)
		if e != nil {
			return e
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != digest {
			return fmt.Errorf("安装资源校验失败：%s", name)
		}
		target := filepath.Join(workDir(), name)
		mode := os.FileMode(0600)
		if name == "mihomo.gz" {
			z, e := gzip.NewReader(bytes.NewReader(data))
			if e != nil {
				return e
			}
			data, e = io.ReadAll(io.LimitReader(z, 150<<20))
			_ = z.Close()
			if e != nil {
				return e
			}
			target, mode = corePath(), 0755
		}
		if e = os.WriteFile(target, data, mode); e != nil {
			return e
		}
	}
	return nil
}

type ztNetwork struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Device    string   `json:"portDeviceName"`
	Addresses []string `json:"assignedAddresses"`
}
type ztSnapshot struct {
	Node     string      `json:"node"`
	Online   bool        `json:"online"`
	Networks []ztNetwork `json:"networks"`
	Error    string      `json:"error"`
}

func ztCall(method, path string, body any, out any) error {
	ztHome := "/Library/Application Support/ZeroTier/One"
	t, e := os.ReadFile(filepath.Join(ztHome, "authtoken.secret"))
	if e != nil {
		return errors.New("未检测到可用的 ZeroTier 服务，请先安装并启动官方 ZeroTier")
	}
	port := "9993"
	if p, e := os.ReadFile(filepath.Join(ztHome, "zerotier-one.port")); e == nil {
		port = strings.TrimSpace(string(p))
	}
	if _, e = net.LookupPort("tcp", port); e != nil {
		return errors.New("ZeroTier 本机端口不正确")
	}
	var rd io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		rd = bytes.NewReader(b)
	}
	r, e := http.NewRequest(method, "http://127.0.0.1:"+port+path, rd)
	if e != nil {
		return e
	}
	r.Header.Set("X-ZT1-Auth", strings.TrimSpace(string(t)))
	r.Header.Set("Content-Type", "application/json")
	hc := &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer hc.Transport.(*http.Transport).CloseIdleConnections()
	res, e := hc.Do(r)
	if e != nil {
		return errors.New("ZeroTier 后台没有响应，请确认服务已启动")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("ZeroTier 返回 HTTP %d", res.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
	}
	return nil
}

func queryZT() ztSnapshot {
	var s ztSnapshot
	var info struct {
		Address string `json:"address"`
		Online  bool   `json:"online"`
	}
	if e := ztCall("GET", "/status", nil, &info); e != nil {
		s.Error = e.Error()
		return s
	}
	s.Node, s.Online = info.Address, info.Online
	if e := ztCall("GET", "/network", nil, &s.Networks); e != nil {
		s.Error = e.Error()
	}
	return s
}

func pingMS(ip string) int {
	if net.ParseIP(ip).To4() == nil {
		return -1
	}
	out, _ := command(7*time.Second, "/sbin/ping", "-n", "-c", "3", "-i", "0.2", "-W", "1500", ip)
	return meshagent.ParsePingLatency(out)
}

type networkLease struct {
	Service       string   `json:"service"`
	DNS           []string `json:"dns"`
	DNSChanged    bool     `json:"dnsChanged"`
	ExitInterface string   `json:"exitInterface"`
	Gateway       string   `json:"gateway"`
	ScopedAdded   bool     `json:"scopedAdded"`
	PID           int      `json:"pid"`
}

func recoverNetwork() error {
	var lease networkLease
	if e := readJSON(leasePath(), &lease); e != nil {
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	if lease.PID > 1 {
		out, _ := command(4*time.Second, "/bin/ps", "-p", fmt.Sprint(lease.PID), "-o", "comm=")
		// Never signal a PID reused by an unrelated process.
		if strings.TrimSpace(out) == corePath() {
			_ = syscall.Kill(lease.PID, syscall.SIGTERM)
			time.Sleep(300 * time.Millisecond)
		}
	}
	if lease.DNSChanged && lease.Service != "" {
		current, e := command(8*time.Second, "/usr/sbin/networksetup", "-getdnsservers", lease.Service)
		if e != nil {
			return e
		}
		if meshmac.OwnsDNS(meshmac.ParseDNS(current)) {
			args := []string{"-setdnsservers", lease.Service}
			if len(lease.DNS) == 0 {
				args = append(args, "Empty")
			} else {
				args = append(args, lease.DNS...)
			}
			if _, e = command(15*time.Second, "/usr/sbin/networksetup", args...); e != nil {
				return e
			}
		}
	}
	if lease.ScopedAdded && meshmac.ValidInterface(lease.ExitInterface) && net.ParseIP(lease.Gateway).To4() != nil {
		out, e := command(5*time.Second, "/sbin/route", "-n", "get", "-inet", "-ifscope", lease.ExitInterface, "default")
		r := meshmac.ParseRoute(out)
		if e == nil && r.Gateway == lease.Gateway && r.Interface == lease.ExitInterface {
			if _, e = command(6*time.Second, "/sbin/route", "-n", "delete", "-inet", "-ifscope", lease.ExitInterface, "default", lease.Gateway); e != nil {
				return e
			}
		}
	}
	if e := os.Remove(leasePath()); e != nil && !os.IsNotExist(e) {
		return e
	}
	_, _ = command(5*time.Second, "/usr/bin/dscacheutil", "-flushcache")
	return nil
}

type coreProcess struct {
	cmd       *exec.Cmd
	done      chan error
	signature string
	since     string
}

func (p *coreProcess) running() bool {
	if p == nil || p.cmd == nil {
		return false
	}
	select {
	case <-p.done:
		p.cmd = nil
		return false
	default:
		return true
	}
}
func (p *coreProcess) stop() error {
	if p.running() {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(4 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	}
	p.cmd = nil
	p.signature = ""
	return recoverNetwork()
}

func activeService() (meshmac.Route, string, error) {
	out, e := command(5*time.Second, "/sbin/route", "-n", "get", "default")
	if e != nil {
		return meshmac.Route{}, "", e
	}
	r := meshmac.ParseRoute(out)
	if net.ParseIP(r.Gateway).To4() == nil || !meshmac.ValidInterface(r.Interface) || strings.HasPrefix(r.Interface, "utun") {
		return r, "", errors.New("找不到本机物理网络默认网关，请先连接 Wi-Fi 或以太网")
	}
	out, e = command(6*time.Second, "/usr/sbin/networksetup", "-listnetworkserviceorder")
	if e != nil {
		return r, "", e
	}
	service := meshmac.ServiceForDevice(out, r.Interface)
	if service == "" {
		return r, "", errors.New("找不到当前网卡对应的网络服务，尚未修改 DNS")
	}
	return r, service, nil
}

func exitDevice(route meshagent.Route, nets []ztNetwork) (string, []string, error) {
	ip := net.ParseIP(route.Gateway).To4()
	if ip == nil {
		return "", nil, errors.New("出口 IPv4 地址不正确")
	}
	var dev string
	var excluded []string
	for _, n := range nets {
		for _, a := range n.Addresses {
			_, block, e := net.ParseCIDR(a)
			if e != nil {
				continue
			}
			excluded = append(excluded, block.String())
			if n.ID == route.NetworkID && n.Status == "OK" && block.Contains(ip) {
				dev = n.Device
			}
		}
	}
	if !meshmac.ValidInterface(dev) {
		return "", nil, errors.New("出口所在的 ZeroTier 网络尚未分配有效网卡或 IPv4 地址")
	}
	return dev, excluded, nil
}

func coreConfig(route meshagent.Route, st meshrule.Settings, nets []ztNetwork, secret string) ([]byte, string, string, error) {
	dev, exclude, e := exitDevice(route, nets)
	if e != nil {
		return nil, "", "", e
	}
	orig, service, e := activeService()
	if e != nil {
		return nil, "", "", e
	}
	exclude = append(exclude, "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16")
	var peers json.RawMessage
	if e = ztCall("GET", "/peer", nil, &peers); e != nil {
		return nil, "", "", e
	}
	for _, ip := range meshagentPeerIPs(peers) {
		exclude = append(exclude, ip+"/32")
	}
	var ips []string
	if addrs, e := net.LookupIP("zero.kj1001.top"); e == nil {
		for _, ip := range addrs {
			if p := ip.To4(); p != nil {
				ips = append(ips, p.String())
			}
		}
	}
	if len(ips) == 0 {
		return nil, "", "", errors.New("网站域名解析失败，尚未启用出口")
	}
	b, e := meshmac.Config(meshmac.Options{Settings: st, ExitInterface: dev, DirectInterface: orig.Interface, Controller: "127.0.0.1:19192", Secret: secret, Exclude: exclude, PanelIPs: ips})
	return b, dev, service, e
}

func meshagentPeerIPs(raw []byte) []string { return meshroute.ParsePeers(string(raw)) }

func coreSignature(cfg []byte, route meshagent.Route) string {
	b := append(append([]byte(nil), cfg...), []byte("\n"+route.Gateway+"\n"+route.NetworkID)...)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (p *coreProcess) ensure(route meshagent.Route, st meshrule.Settings, nets []ztNetwork) (resultErr error) {
	if !p.running() {
		// A dead core must not leave the system resolver pointing at port 53
		// while we try to resolve the website for the next configuration.
		if e := recoverNetwork(); e != nil {
			return e
		}
	}
	secret := ""
	if p.running() {
		var c map[string]any
		if readJSON(filepath.Join(workDir(), "config.json"), &c) == nil {
			secret, _ = c["secret"].(string)
		}
	}
	if secret == "" {
		secret = randomToken()
	}
	cfg, dev, service, e := coreConfig(route, st, nets, secret)
	if e != nil {
		return e
	}
	signature := coreSignature(cfg, route)
	if p.running() && p.signature == signature {
		// ZeroTier can re-add its address and remove the scoped default.
		// Do not report success merely because the core process is still alive.
		out, checkErr := command(5*time.Second, "/sbin/route", "-n", "get", "-inet", "-ifscope", dev, "default")
		live := meshmac.ParseRoute(out)
		if checkErr == nil && live.Gateway == route.Gateway && live.Interface == dev {
			return nil
		}
	}
	if e = p.stop(); e != nil {
		return e
	}
	current, e := command(5*time.Second, "/sbin/route", "-n", "get", "1.1.1.1")
	if e != nil {
		return e
	}
	if r := meshmac.ParseRoute(current); strings.HasPrefix(r.Interface, "utun") {
		return errors.New("检测到其他 VPN/TUN 正在接管流量，请先关闭它的增强模式再连接")
	}
	if _, e = net.InterfaceByName(meshmac.Tunnel); e == nil {
		return errors.New("utun98 已被其他程序使用，尚未改动网络")
	}
	// Test both DNS socket types before starting; never take over another DNS server.
	tcp, e := net.Listen("tcp4", "127.0.0.1:53")
	if e != nil {
		return errors.New("本机 53 端口已被占用，请先关闭其他 DNS/代理软件")
	}
	_ = tcp.Close()
	udp, e := net.ListenPacket("udp4", "127.0.0.1:53")
	if e != nil {
		return errors.New("本机 UDP 53 端口已被占用")
	}
	_ = udp.Close()
	dns, e := command(6*time.Second, "/usr/sbin/networksetup", "-getdnsservers", service)
	if e != nil {
		return e
	}
	lease := networkLease{Service: service, DNS: meshmac.ParseDNS(dns), ExitInterface: dev, Gateway: route.Gateway}
	if e = writeJSON(leasePath(), lease); e != nil {
		return e
	}
	defer func() {
		if resultErr != nil {
			_ = p.stop()
		}
	}()
	scoped, se := command(5*time.Second, "/sbin/route", "-n", "get", "-inet", "-ifscope", dev, "default")
	r := meshmac.ParseRoute(scoped)
	if se != nil || r.Interface != dev || r.Gateway != route.Gateway {
		if se == nil && r.Interface == dev {
			return errors.New("ZeroTier 网卡已有其他默认出口，尚未覆盖")
		}
		// Journal intent before mutation so interruption can be recovered.
		lease.ScopedAdded = true
		if e = writeJSON(leasePath(), lease); e != nil {
			return e
		}
		if _, e = command(6*time.Second, "/sbin/route", "-n", "add", "-inet", "-ifscope", dev, "default", route.Gateway); e != nil {
			return e
		}
	}
	if e = os.WriteFile(filepath.Join(workDir(), "config.json"), cfg, 0600); e != nil {
		return e
	}
	logFile, le := os.OpenFile(filepath.Join(home, "core.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if le != nil {
		e = le
		return e
	}
	cmd := exec.Command(corePath(), "-d", workDir(), "-f", filepath.Join(workDir(), "config.json"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if e = cmd.Start(); e != nil {
		_ = logFile.Close()
		return e
	}
	p.cmd, p.done = cmd, make(chan error, 1)
	go func(done chan error) { done <- cmd.Wait(); _ = logFile.Close() }(p.done)
	lease.PID = cmd.Process.Pid
	if e = writeJSON(leasePath(), lease); e != nil {
		return e
	}
	healthy := false
	for i := 0; i < 24 && p.running(); i++ {
		time.Sleep(250 * time.Millisecond)
		req, _ := http.NewRequest("GET", "http://127.0.0.1:19192/version", nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		hc := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
		res, ce := hc.Do(req)
		if ce == nil {
			healthy = res.StatusCode == 200
			_ = res.Body.Close()
		}
		hc.Transport.(*http.Transport).CloseIdleConnections()
		if healthy {
			break
		}
	}
	if !healthy {
		e = errors.New("分流内核未就绪；可在诊断中查看内核日志")
		return e
	}
	lease.DNSChanged = true
	if e = writeJSON(leasePath(), lease); e != nil {
		return e
	}
	if _, e = command(15*time.Second, "/usr/sbin/networksetup", "-setdnsservers", service, "127.0.0.1"); e != nil {
		return e
	}
	_, _ = command(5*time.Second, "/usr/bin/dscacheutil", "-flushcache")
	p.signature, p.since = signature, time.Now().Format("2006-01-02 15:04:05")
	return nil
}
