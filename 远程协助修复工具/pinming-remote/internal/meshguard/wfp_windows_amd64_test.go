package meshguard

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsSDKLayouts(t *testing.T) {
	if unsafe.Sizeof(filter{}) != 200 || unsafe.Offsetof(filter{}.Conditions) != 120 || unsafe.Offsetof(filter{}.Action) != 128 || unsafe.Offsetof(filter{}.Context) != 152 || unsafe.Offsetof(filter{}.EffectiveWeight) != 184 {
		t.Fatal("FWPM_FILTER0 layout mismatch")
	}
	if unsafe.Sizeof(condition{}) != 40 || unsafe.Offsetof(condition{}.Value) != 24 || unsafe.Sizeof(sublayer{}) != 72 {
		t.Fatal("WFP condition/sublayer layout mismatch")
	}
	if unsafe.Sizeof(wfpSession{}) != 72 || unsafe.Offsetof(wfpSession{}.SID) != 48 || unsafe.Offsetof(wfpSession{}.KernelMode) != 64 {
		t.Fatal("FWPM_SESSION0 layout mismatch")
	}
}

func TestWFPStatusUsesWindowsDWORD(t *testing.T) {
	for _, status := range []uintptr{wfpFilterNotFound, 0xffffffff80320003} {
		if err := check("更新旧保护规则", status, wfpFilterNotFound); err != nil {
			t.Fatal(err)
		}
		if err := check("提交保护规则", status); err == nil || err.Error() != "提交保护规则: Windows WFP 0x80320003" {
			t.Fatalf("unexpected transaction error: %v", err)
		}
	}
	if err := check("建立保护层", 0xffffffff80320009, wfpAlreadyExists); err != nil {
		t.Fatal(err)
	}
	if err := check("更新旧保护规则", 0xffffffff80320009, wfpFilterNotFound); err == nil {
		t.Fatal("unexpected status was accepted while deleting old filters")
	}
}

func TestNativeIPv6GuardPreservesDNSEnforcement(t *testing.T) {
	if os.Getenv("XT_WFP_ISOLATED_VM_IPV6_TEST") != "1" {
		t.Skip("requires an isolated Windows VM with IPv6 and administrator rights")
	}
	const endpoint = "[2606:4700:4700::1111]:443"
	connect := func() error {
		conn, err := net.DialTimeout("tcp6", endpoint, 4*time.Second)
		if conn != nil {
			conn.Close()
		}
		return err
	}
	if err := connect(); err != nil {
		t.Fatalf("baseline IPv6 connection failed: %v", err)
	}
	assertUDPBlocked := nativeDNSDropObserver(t)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	closeGuard, err := StartIPv6Guard(path, filepath.Join(os.Getenv("SystemRoot"), "System32", "svchost.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeGuard != nil {
			closeGuard()
		}
	}()
	if err := connect(); !errors.Is(err, windows.WSAEACCES) {
		t.Fatalf("ZeroTier transport exception allowed native TCP: %v", err)
	}
	udpWrite := func(address string) error {
		conn, err := net.DialTimeout("udp6", address, time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.Write([]byte{0})
		return err
	}
	if err := udpWrite(endpoint); err != nil {
		t.Fatalf("ZeroTier transport UDP blocked: %v", err)
	}
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("restore DNS guard: %v", err)
		}
	})
	if err := Apply([]Rule{{DNS: true, IPv6: true}, {Port: 853, IPv6: true}}); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"[2606:4700:4700::1111]:53", "[2606:4700:4700::1111]:853"} {
		assertUDPBlocked("udp6", address)
	}
	closeGuard()
	closeGuard = nil
	if err := connect(); err != nil {
		t.Fatalf("closing the dynamic guard did not restore IPv6: %v", err)
	}
}

// IPv6 loopback is available on the isolated runner even when it has no public
// IPv6 route. Neither exempt process path belongs to this test executable.
func TestNativeIPv6GuardPreservesLocalTCPAndUDP(t *testing.T) {
	if os.Getenv("XT_WFP_ISOLATED_VM_TEST") != "1" {
		t.Skip("requires an isolated Windows VM and administrator rights")
	}
	tcpListener, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Fatal(err)
	}
	defer tcpListener.Close()
	udpListener, err := net.ListenPacket("udp6", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpListener.Close()
	checkLoopback := func(stage string) {
		t.Helper()
		client, err := net.DialTimeout("tcp6", tcpListener.Addr().String(), time.Second)
		if err != nil {
			t.Fatalf("%s: IPv6 loopback TCP blocked: %v", stage, err)
		}
		client.Close()
		tcpListener.SetDeadline(time.Now().Add(time.Second))
		accepted, err := tcpListener.Accept()
		if err != nil {
			t.Fatalf("%s: IPv6 loopback TCP not received: %v", stage, err)
		}
		accepted.Close()

		client, err = net.DialTimeout("udp6", udpListener.LocalAddr().String(), time.Second)
		if err != nil {
			t.Fatalf("%s: IPv6 loopback UDP blocked: %v", stage, err)
		}
		_, err = client.Write([]byte{42})
		client.Close()
		if err != nil {
			t.Fatalf("%s: IPv6 loopback UDP write blocked: %v", stage, err)
		}
		udpListener.SetReadDeadline(time.Now().Add(time.Second))
		var packet [1]byte
		n, _, err := udpListener.ReadFrom(packet[:])
		if err != nil || n != 1 || packet[0] != 42 {
			t.Fatalf("%s: IPv6 loopback UDP not delivered: %d %v", stage, n, err)
		}
	}
	checkLoopback("before protection")
	system32 := filepath.Join(os.Getenv("SystemRoot"), "System32")
	closeGuard, err := StartIPv6Guard(filepath.Join(system32, "notepad.exe"), filepath.Join(system32, "cmd.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeGuard != nil {
			closeGuard()
		}
	}()
	checkLoopback("IPv6 guard active")
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("restore DNS filters: %v", err)
		}
	})
	rules, err := BuildProtectionPlan(ProtectionOptions{DNSProtection: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(rules); err != nil {
		t.Fatal(err)
	}
	checkLoopback("IPv6 and DNS guards active")
	closeGuard()
	closeGuard = nil
	checkLoopback("IPv6 guard closed")
}

// Upgrade must remove the old persistent all-port filter when DNS protection
// remains enabled, including when the saved overlay interface is unavailable.
func TestNativeDNSUpgradeRemovesOverlayBlock(t *testing.T) {
	if os.Getenv("XT_WFP_ISOLATED_VM_TEST") != "1" {
		t.Skip("requires an isolated Windows VM and administrator rights")
	}
	assertUDPBlocked := nativeDNSDropObserver(t)
	const endpoint = "1.1.1.1:443"
	connect := func() error {
		connection, err := net.DialTimeout("tcp4", endpoint, 3*time.Second)
		if connection != nil {
			connection.Close()
		}
		return err
	}
	if err := connect(); err != nil {
		t.Fatalf("baseline IPv4 connection failed: %v", err)
	}
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("restore filters: %v", err)
		}
	})
	prefix := netip.MustParsePrefix("1.1.1.1/32")
	if err := Apply([]Rule{{Destination: prefix, Overlay: true}}); err != nil {
		t.Fatal(err)
	}
	if err := connect(); !errors.Is(err, windows.WSAEACCES) {
		t.Fatalf("legacy overlay block was not installed: %v", err)
	}
	rules, err := BuildProtectionPlan(ProtectionOptions{
		DNSProtection: true,
		OverlayRoutes: []OverlayRoute{{Prefix: prefix}},
		OverlayReady:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(rules); err != nil {
		t.Fatal(err)
	}
	if err := connect(); err != nil {
		t.Fatalf("DNS upgrade left a persistent ordinary-traffic block: %v", err)
	}
	for _, address := range []string{"1.1.1.1:53", "1.1.1.1:853"} {
		connection, err := net.DialTimeout("tcp4", address, time.Second)
		if connection != nil {
			connection.Close()
		}
		if !errors.Is(err, windows.WSAEACCES) {
			t.Errorf("DNS upgrade lost TCP %s protection: %v", address, err)
		}
		assertUDPBlocked("udp4", address)
	}
}

// Run only elevated in an isolated Windows VM. Uses this executable as the
// protected program and replaces XT's filter slots. Never enable on a live XT PC.
func TestNativeWFPPersistentBlockingAndRollback(t *testing.T) {
	if os.Getenv("XT_WFP_ISOLATED_VM_TEST") != "1" {
		t.Skip("requires an isolated Windows VM and administrator rights")
	}
	connect := func() error {
		c, e := net.DialTimeout("tcp4", "1.1.1.1:443", 3*time.Second)
		if c != nil {
			c.Close()
		}
		return e
	}
	if err := connect(); err != nil {
		t.Fatalf("baseline must have working IPv4 connectivity: %v", err)
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("cleanup failed; run XTMeshHelper.exe --clear elevated: %v", err)
		}
	})
	if err = Apply([]Rule{{Path: path}, {Path: path, IPv6: true}}); err != nil {
		t.Fatal(err)
	}
	if err = connect(); !errors.Is(err, windows.WSAEACCES) {
		t.Fatalf("expected native access-denied after WFP engine closed, got %v", err)
	}
	// Invalid replacement must roll back without removing the previous guard.
	if err = Apply([]Rule{{Path: "invalid\x00path"}}); err == nil {
		t.Fatal("invalid replacement unexpectedly succeeded")
	}
	if err = connect(); !errors.Is(err, windows.WSAEACCES) {
		t.Fatalf("rollback lost block: %v", err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	c, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("loopback blocked: %v", err)
	}
	c.Close()
	if err = Apply(nil); err != nil {
		t.Fatal(err)
	}
	if err = connect(); err != nil {
		t.Fatalf("explicit disable did not restore connectivity: %v", err)
	}
}

// Exercises the router-DNS path directly. No system adapter or browser settings
// are modified, but these global port filters still require an isolated VM.
func TestNativeDNSRouterAndEncryptedPortBlocks(t *testing.T) {
	if os.Getenv("XT_WFP_ISOLATED_VM_TEST") != "1" {
		t.Skip("requires isolated Windows VM")
	}
	assertUDPBlocked := nativeDNSDropObserver(t)
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("restore filters: %v", err)
		}
	})
	if err := Apply([]Rule{{DNS: true}, {DNS: true, IPv6: true}, {Port: 853}, {Port: 853, IPv6: true}}); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"192.168.1.1:53", "114.114.114.114:53", "1.1.1.1:853"} {
		c, err := net.DialTimeout("tcp4", address, time.Second)
		if c != nil {
			c.Close()
		}
		if !errors.Is(err, windows.WSAEACCES) {
			t.Errorf("TCP %s bypassed port guard: %v", address, err)
		}
		assertUDPBlocked("udp4", address)
	}
}

// Winsock may complete WSASend before ALE drops a UDP datagram. Neither a nil
// Write error nor a receive timeout proves delivery or blocking. Require the
// actual classify-drop event for this socket, attributed to a live XT DNS
// filter, instead. This observer only runs in the explicitly isolated VM tests.
func nativeDNSDropObserver(t *testing.T) func(string, string) {
	t.Helper()
	var engine windows.Handle
	code, _, _ := engineOpen.Call(0, 10, 0, 0, uintptr(unsafe.Pointer(&engine)))
	if err := check("open native drop observer", code); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { engineClose.Call(uintptr(engine)) })
	getOption := dll.NewProc("FwpmEngineGetOption0")
	setOption := dll.NewProc("FwpmEngineSetOption0")
	var previous *value
	code, _, _ = getOption.Call(uintptr(engine), 0 /* COLLECT_NET_EVENTS */, uintptr(unsafe.Pointer(&previous)))
	if err := check("read net-event collection setting", code); err != nil {
		t.Fatal(err)
	}
	saved := *previous
	free.Call(uintptr(unsafe.Pointer(&previous)))
	if saved.Type != 3 {
		t.Fatalf("unexpected net-event collection value type: %d", saved.Type)
	}
	t.Cleanup(func() {
		code, _, _ := setOption.Call(uintptr(engine), 0, uintptr(unsafe.Pointer(&saved)))
		if err := check("restore net-event collection setting", code); err != nil {
			t.Error(err)
		}
	})
	enabled := value{Type: 3, Data: 1}
	code, _, _ = setOption.Call(uintptr(engine), 0, uintptr(unsafe.Pointer(&enabled)))
	if err := check("enable net-event collection", code); err != nil {
		t.Fatal(err)
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if diagnostics := os.Getenv("XT_WFP_DIAG_DIR"); diagnostics != "" {
		if !filepath.IsAbs(diagnostics) {
			t.Fatal("XT_WFP_DIAG_DIR must be an absolute artifact directory")
		}
		if err := os.MkdirAll(diagnostics, 0755); err != nil {
			t.Fatal(err)
		}
		directory = diagnostics
	}
	return func(network, address string) {
		t.Helper()
		remote := netip.MustParseAddrPort(address)
		connection, err := net.DialTimeout(network, address, time.Second)
		if err != nil {
			t.Fatalf("open observed UDP socket %s: %v", address, err)
		}
		defer connection.Close() // Keep the local port reserved until observation.
		localPort := connection.LocalAddr().(*net.UDPAddr).Port
		connection.SetWriteDeadline(time.Now().Add(time.Second))
		_, sendErr := connection.Write([]byte{0, 0})
		if sendErr != nil && !errors.Is(sendErr, windows.WSAEACCES) {
			t.Fatalf("UDP write failed before a policy decision: %v", sendErr)
		}
		file := filepath.Join(directory, fmt.Sprintf("%s-udp-%d.xml", strings.ReplaceAll(t.Name(), "/", "-"), localPort))
		var lastXML []byte
		deadline := time.Now().Add(8 * time.Second)
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			output, err := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "netsh.exe"),
				"wfp", "show", "netevents", "file="+file, "protocol=17",
				"remoteaddr="+remote.Addr().String(), "remoteport="+strconv.Itoa(int(remote.Port())),
				"localport="+strconv.Itoa(localPort), "appid="+path).CombinedOutput()
			cancel()
			if err != nil {
				t.Fatalf("read WFP drop evidence: %v\n%s", err, output)
			}
			lastXML, err = os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			ids, err := nativeDropFilterIDs(lastXML, remote, localPort)
			if err != nil {
				t.Fatalf("decode WFP drop evidence: %v\n%s", err, lastXML)
			}
			for _, id := range ids {
				if nativeIsDNSBlock(t, engine, id, remote) {
					t.Logf("verified XT UDP drop: localPort=%d remote=%s filterId=%d WSASend=%v", localPort, remote, id, sendErr)
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("no XT DNS classify-drop for UDP localPort=%d remote=%s; WSASend=%v; matching filters=%v\n%s", localPort, remote, sendErr, ids, lastXML)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

func nativeIsDNSBlock(t *testing.T, engine windows.Handle, id uint64, remote netip.AddrPort) bool {
	t.Helper()
	var found *filter
	code, _, _ := dll.NewProc("FwpmFilterGetById0").Call(uintptr(engine), uintptr(id), uintptr(unsafe.Pointer(&found)))
	if uint32(code) == wfpFilterNotFound { // Stale event.
		return false
	}
	if err := check("resolve classify-drop filter", code); err != nil {
		t.Fatal(err)
	}
	defer free.Call(uintptr(unsafe.Pointer(&found)))
	layer := layer4
	if remote.Addr().Is6() {
		layer = layer6
	}
	if found.SubLayer != subkey || found.Layer != layer || found.Action.Type != 0x1001 {
		return false
	}
	owned := false
	for i := 0; i < filterSlots; i++ {
		owned = owned || found.Key == key(i)
	}
	if !owned {
		return false
	}
	for _, condition := range unsafe.Slice(found.Conditions, found.Count) {
		if condition.Key == fieldPort && condition.Match == 0 && condition.Value.Type == 2 && condition.Value.Data == uintptr(remote.Port()) {
			return true
		}
	}
	return false
}

// netsh uses item containers for enumerated events and netEvent containers in
// diagnostic exports. Read either form and verify the tuple independently of
// netsh's command-line filters; unrelated firewall drops must not pass.
func nativeDropFilterIDs(data []byte, remote netip.AddrPort, localPort int) ([]uint64, error) {
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe {
		words := make([]uint16, (len(data)-2)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(data[2+i*2:])
		}
		data = []byte(string(utf16.Decode(words)))
	}
	type event struct {
		Type   string `xml:"type"`
		Header struct {
			Protocol  int    `xml:"ipProtocol"`
			LocalPort int    `xml:"localPort"`
			Port      uint16 `xml:"remotePort"`
			IPv4      string `xml:"remoteAddrV4"`
			IPv6      string `xml:"remoteAddrV6.byteArray16"`
		} `xml:"header"`
		Drop struct {
			ID uint64 `xml:"filterId"`
		} `xml:"classifyDrop"`
		Children []event `xml:",any"`
	}
	var root event
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		if strings.EqualFold(charset, "utf-16") {
			return input, nil // The BOM-prefixed UTF-16 export was decoded above.
		}
		return nil, fmt.Errorf("unsupported netevents XML encoding %q", charset)
	}
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	var ids []uint64
	var visit func(event)
	visit = func(item event) {
		ip := item.Header.IPv4
		if remote.Addr().Is6() {
			ip = item.Header.IPv6
		}
		parsed, err := netip.ParseAddr(strings.TrimSpace(ip))
		isDrop := item.Type == "FWPM_NET_EVENT_TYPE_CLASSIFY_DROP" || item.Type == "FWPM_NET_EVENT_TYPE_PUBLIC_CLASSIFY_DROP"
		if isDrop && item.Header.Protocol == 17 &&
			item.Header.LocalPort == localPort && item.Header.Port == remote.Port() &&
			err == nil && parsed == remote.Addr() && item.Drop.ID != 0 {
			ids = append(ids, item.Drop.ID)
		}
		for _, child := range item.Children {
			visit(child)
		}
	}
	visit(root)
	return ids, nil
}

func TestNativeDropEvidenceParsing(t *testing.T) {
	const fixture = `<netEvents><item><header><ipProtocol>17</ipProtocol><remoteAddrV4>192.168.1.1</remoteAddrV4><localPort>49152</localPort><remotePort>53</remotePort></header><type>FWPM_NET_EVENT_TYPE_CLASSIFY_DROP</type><classifyDrop><filterId>12345</filterId></classifyDrop></item></netEvents>`
	remote := netip.MustParseAddrPort("192.168.1.1:53")
	for _, test := range []struct {
		name string
		xml  string
		want bool
	}{
		{"exact datagram", fixture, true},
		{"public drop", strings.Replace(fixture, "TYPE_CLASSIFY_DROP", "TYPE_PUBLIC_CLASSIFY_DROP", 1), true},
		{"unknown drop suffix", strings.Replace(fixture, "TYPE_CLASSIFY_DROP", "TYPE_PUBLIC_CLASSIFY_DROP_UNKNOWN", 1), false},
		{"TCP drop is not UDP evidence", strings.Replace(fixture, ">17<", ">6<", 1), false},
		{"another socket", strings.Replace(fixture, ">49152<", ">49153<", 1), false},
		{"another port", strings.Replace(fixture, ">53<", ">853<", 1), false},
		{"another destination", strings.Replace(fixture, "192.168.1.1", "192.168.1.2", 1), false},
		{"allow event", strings.Replace(fixture, "TYPE_CLASSIFY_DROP", "TYPE_CLASSIFY_ALLOW", 1), false},
		{"public allow event", strings.Replace(fixture, "TYPE_CLASSIFY_DROP", "TYPE_PUBLIC_CLASSIFY_ALLOW", 1), false},
		{"missing attribution", strings.Replace(fixture, "<filterId>12345</filterId>", "", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ids, err := nativeDropFilterIDs([]byte(test.xml), remote, 49152)
			if err != nil || (len(ids) == 1 && ids[0] == 12345) != test.want {
				t.Fatalf("matching filters = %v, error = %v, want match = %t", ids, err, test.want)
			}
		})
	}
	// Relevant fields from the actual Windows 2022 RC4 netsh export. Its public
	// event type differs from the older SDK name, while the drop payload matches.
	const publicFixture = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<netEvents numItems="1"><item><header>
<timeStamp>2026-11-12T05:56:21.284Z</timeStamp>
<ipVersion>FWP_IP_VERSION_V4</ipVersion><ipProtocol>17</ipProtocol>
<localAddrV4>10.1.0.17</localAddrV4><remoteAddrV4>1.1.1.1</remoteAddrV4>
<localPort>57674</localPort><remotePort>53</remotePort>
</header><type>FWPM_NET_EVENT_TYPE_PUBLIC_CLASSIFY_DROP</type>
<classifyDrop><filterId>81294</filterId><layerId>48</layerId>
<msFwpDirection>MS_FWP_DIRECTION_OUT</msFwpDirection><isLoopback>false</isLoopback>
</classifyDrop><internalFields><terminatingFiltersInfo numItems="2">
<item><filterId>81294</filterId><subLayer>65534</subLayer><actionType>FWP_ACTION_BLOCK</actionType></item>
<item><filterId>80671</filterId><subLayer>FWPP_SUBLAYER_INTERNAL_FIREWALL_WF</subLayer><actionType>FWP_ACTION_PERMIT</actionType></item>
</terminatingFiltersInfo></internalFields></item></netEvents>`
	publicIDs, err := nativeDropFilterIDs([]byte("\ufeff"+publicFixture), netip.MustParseAddrPort("1.1.1.1:53"), 57674)
	if err != nil || len(publicIDs) != 1 || publicIDs[0] != 81294 {
		t.Fatalf("captured RC4 public drop evidence: filters = %v, error = %v", publicIDs, err)
	}
	// Windows netsh exports can use UTF-16LE. IPv6 is written as an address in
	// the remoteAddrV6.byteArray16 element, not sixteen numeric array entries.
	v6 := strings.Replace(fixture, "<remoteAddrV4>192.168.1.1</remoteAddrV4>", "<remoteAddrV6.byteArray16>2606:4700:4700::1111</remoteAddrV6.byteArray16>", 1)
	v6 = `<?xml version="1.0" encoding="utf-16"?>` + v6
	data := []byte{0xff, 0xfe}
	for _, word := range utf16.Encode([]rune(v6)) {
		data = binary.LittleEndian.AppendUint16(data, word)
	}
	ids, err := nativeDropFilterIDs(data, netip.MustParseAddrPort("[2606:4700:4700::1111]:53"), 49152)
	if err != nil || len(ids) != 1 || ids[0] != 12345 {
		t.Fatalf("UTF-16 IPv6 evidence: filters = %v, error = %v", ids, err)
	}
}
