package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func installFixture(t *testing.T) (string, string, string) {
	t.Helper()
	oldHome, oldCommand, oldProbe, oldAwait := home, command, probeHelper, awaitHelper
	home = t.TempDir()
	t.Cleanup(func() { home, command, probeHelper, awaitHelper = oldHome, oldCommand, oldProbe, oldAwait })
	staging := filepath.Join(home, ".staging")
	if err := os.Mkdir(staging, 0700); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(staging, "XTMeshHelperMac")
	plistPath := filepath.Join(home, "service.plist")
	for path, body := range map[string]string{staged: "new helper", filepath.Join(home, "XTMeshHelperMac"): "working helper", plistPath: "original plist", filepath.Join(home, "owner.json"): `{"uid":501}`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return staged, plistPath, filepath.Join(home, "XTMeshHelperMac")
}

func TestInstallerDoesNotReplaceWorkingHelperWhenSigningOrExecutionFails(t *testing.T) {
	for _, failed := range []string{"--remove-signature", "--force", "--verify", "--version"} {
		t.Run(failed, func(t *testing.T) {
			staged, plistPath, live := installFixture(t)
			probeHelper = func(string, string, io.Reader) ([]byte, error) {
				t.Fatal("existing service touched before staged copy was validated")
				return nil, nil
			}
			command = func(_ time.Duration, bin string, args ...string) (string, error) {
				if bin == "/bin/launchctl" {
					t.Fatal("existing job stopped before signature/execution check")
				}
				if len(args) > 0 && args[0] == failed {
					return "", errors.New("simulated signing/execution rejection")
				}
				return "", nil
			}
			if err := installStagedHelper(staged, 501, plistPath); err == nil {
				t.Fatal("rejection must fail installation")
			}
			if b, _ := os.ReadFile(live); string(b) != "working helper" {
				t.Fatal("working helper overwritten")
			}
			if b, _ := os.ReadFile(plistPath); string(b) != "original plist" {
				t.Fatal("existing service configuration changed")
			}
		})
	}
}

func TestStandaloneSigningAndActivationOrder(t *testing.T) {
	staged, plistPath, live := installFixture(t)
	var events []string
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if bin == "/usr/bin/codesign" {
			if args[len(args)-1] != staged {
				t.Fatal("UI bundle must not be re-signed")
			}
			events = append(events, args[0])
			if args[0] == "--force" && !strings.Contains(strings.Join(args, " "), "--identifier com.xt.meshmac.helper") {
				t.Fatal("missing standalone identity")
			}
		} else if bin == staged {
			events = append(events, "execute")
		} else if bin == "/bin/launchctl" {
			events = append(events, args[0])
		}
		return "", nil
	}
	probeHelper = func(method, path string, _ io.Reader) ([]byte, error) {
		events = append(events, method+" "+path)
		return []byte(`{}`), nil
	}
	awaitHelper = func() error { events = append(events, "ready"); return nil }
	if err := installStagedHelper(staged, 501, plistPath); err != nil {
		t.Fatal(err)
	}
	want := []string{"--display", "--remove-signature", "--force", "--verify", "execute", "GET /state", "POST /shutdown", "bootout", "bootstrap", "ready"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("unsafe order: %v", events)
	}
	if b, _ := os.ReadFile(live); string(b) != "new helper" {
		t.Fatal("new helper not activated")
	}
}

func TestInstallerDoesNotDowngradeANewerRunningHelper(t *testing.T) {
	staged, plistPath, live := installFixture(t)
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if bin == "/bin/launchctl" {
			t.Fatal("newer helper was stopped")
		}
		return "", nil
	}
	probeHelper = func(method, path string, _ io.Reader) ([]byte, error) {
		if method != "GET" {
			t.Fatal("newer helper was changed")
		}
		return []byte(`{"version":"999.0.0"}`), nil
	}
	if e := installStagedHelper(staged, 501, plistPath); e == nil {
		t.Fatal("downgrade accepted")
	}
	if b, _ := os.ReadFile(live); string(b) != "working helper" {
		t.Fatal("newer helper replaced")
	}
}

func TestInstallerSerializesUpgradeAndUninstall(t *testing.T) {
	old := home
	home = t.TempDir()
	defer func() { home = old }()
	unlock, e := acquireInstallLock()
	if e != nil {
		t.Fatal(e)
	}
	if second, e := acquireInstallLock(); e == nil {
		second()
		unlock()
		t.Fatal("concurrent privileged operation accepted")
	}
	unlock()
	unlock, e = acquireInstallLock()
	if e != nil {
		t.Fatal("lock not released", e)
	}
	unlock()
}

func TestInstallerRestoresOldBinaryAndConfigurationWhenNewServiceFails(t *testing.T) {
	for _, failure := range []string{"bootstrap", "readiness"} {
		t.Run(failure, func(t *testing.T) {
			staged, plistPath, live := installFixture(t)
			probeHelper = func(string, string, io.Reader) ([]byte, error) { return nil, errors.New("service was unavailable") }
			var bootstrappedOld bool
			command = func(_ time.Duration, bin string, args ...string) (string, error) {
				if bin == "/bin/launchctl" && args[0] == "bootstrap" {
					b, _ := os.ReadFile(live)
					if string(b) == "working helper" {
						bootstrappedOld = true
						return "", nil
					}
					if failure == "bootstrap" {
						return "", errors.New("simulated launch failure")
					}
				}
				return "", nil
			}
			awaitHelper = func() error { return errors.New("new socket did not become ready") }
			if err := installStagedHelper(staged, 501, plistPath); err == nil {
				t.Fatal("failed service reported success")
			}
			for p, want := range map[string]string{live: "working helper", plistPath: "original plist", filepath.Join(home, "owner.json"): `{"uid":501}`} {
				b, _ := os.ReadFile(p)
				if string(b) != want {
					t.Fatalf("rollback lost %s", p)
				}
			}
			if !bootstrappedOld {
				t.Fatal("old job was not restarted")
			}
		})
	}
}
