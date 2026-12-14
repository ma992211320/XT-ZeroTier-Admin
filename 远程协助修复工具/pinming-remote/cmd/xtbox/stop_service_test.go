package main

import "testing"

func TestServiceStopAllowlist(t *testing.T) {
	for _, key := range []string{"zerotier", "xtbox", "UsbBridgeHost", "", "usbbridge-host --anything"} {
		if _, ok := boxServiceSpec(key); ok {
			t.Fatalf("unexpected service access: %s", key)
		}
	}
	host, ok := boxServiceSpec("usbbridge-host")
	if !ok || host.name != "UsbBridgeHost" || host.exe != "UsbBridge-HOST.exe" {
		t.Fatal(host)
	}
	client, ok := boxServiceSpec("usbbridge-client")
	if !ok || client.name == host.name || client.regKey == host.regKey {
		t.Fatal(client)
	}
}

func TestPrintServiceMappings(t *testing.T) {
	seen := map[string]bool{}
	for _, key := range []string{"printer", "printer-paid", "printer-paid-client"} {
		s, ok := boxServiceSpec(key)
		if !ok || s.name == "" || s.exe != s.name+".exe" || s.argument != "-service" || seen[s.name] {
			t.Fatalf("bad mapping for %s: %+v", key, s)
		}
		seen[s.name] = true
		if !serviceArgumentMatches(s, []string{`C:\Program Files\Print\` + s.exe, "-service"}) {
			t.Fatal("print service rejected")
		}
		for _, args := range [][]string{nil, {}, {"x"}, {"x", "--service"}, {"x", "-service", "extra"}, {"", "-service"}} {
			if serviceArgumentMatches(s, args) {
				t.Fatalf("accepted unexpected args: %v", args)
			}
		}
	}
	usb, _ := boxServiceSpec("usbbridge-host")
	if serviceArgumentMatches(usb, []string{"x", "-service"}) {
		t.Fatal("USB accepted print flag")
	}
	if !serviceArgumentMatches(usb, []string{"x", "--service"}) {
		t.Fatal("USB service rejected")
	}
}
func TestElevatedStopTargetIdentity(t *testing.T) {
	id := stopIdentity{123, 456}
	args := []string{"force", stopIdentityArg(id)}
	targets, err := parseServiceStopTargets(args)
	if err != nil || !targets[id] || len(targets) != 1 {
		t.Fatal(targets, err)
	}
	for _, invalid := range [][]string{nil, {"force"}, {"kill", "123:456"}, {"force", "0:456"}, {"force", "123:0"}, {"force", "4294967296:456"}, {"force", "123:456", "123:456"}, {"force", "123:456:789"}, {"force", "x:456"}} {
		if _, err := parseServiceStopTargets(invalid); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	if targets[stopIdentity{123, 457}] {
		t.Fatal("PID reuse accepted")
	}
}
