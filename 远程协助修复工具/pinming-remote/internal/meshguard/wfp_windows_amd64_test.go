package meshguard

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"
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
	t.Cleanup(func() {
		if err := Apply(nil); err != nil {
			t.Errorf("restore filters: %v", err)
		}
	})
	if err := Apply([]Rule{{DNS: true}, {DNS: true, IPv6: true}, {Port: 853}, {Port: 853, IPv6: true}}); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"192.168.1.1:53", "114.114.114.114:53", "1.1.1.1:853"} {
		for _, protocol := range []string{"tcp4", "udp4"} {
			c, err := net.DialTimeout(protocol, address, time.Second)
			if c != nil {
				c.SetDeadline(time.Now().Add(time.Second))
				_, err = c.Write([]byte{0, 0})
				c.Close()
			}
			if !errors.Is(err, windows.WSAEACCES) {
				t.Errorf("%s %s bypassed port guard: %v", protocol, address, err)
			}
		}
	}
}
