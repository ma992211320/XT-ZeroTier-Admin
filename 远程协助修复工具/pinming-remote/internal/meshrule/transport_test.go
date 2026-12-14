package meshrule

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTransportBypassesTunWithoutChangingExitPolicies(t *testing.T) {
	for _, mode := range []string{ModeSmart, ModeList, ModeApps, ModeGlobalDNS} {
		t.Run(mode, func(t *testing.T) {
			o := opts(mode, "example.com")
			o.WindowsDNS = true
			if mode == ModeApps {
				o.Applications = []ApplicationPolicy{{ID: "codex", Paths: []string{`C:\Tools\codex.exe`}}}
			}
			original, err := Config(o)
			if err != nil {
				t.Fatal(err)
			}
			o.TransportIPs = []string{"8.8.4.4", "1.0.0.1", "8.8.4.4", "192.168.110.125", "192.168.42.151", "100.64.0.1", "198.19.16.1", "127.0.0.1", "::1", "0.0.0.0/0", "bad\nMATCH,DIRECT"}
			changed, err := Config(o)
			if err != nil {
				t.Fatal(err)
			}
			var before, after map[string]any
			if err = json.Unmarshal(original, &before); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(changed, &after); err != nil {
				t.Fatal(err)
			}
			added := map[string]bool{"1.0.0.1/32": true, "8.8.4.4/32": true}
			tun := after["tun"].(map[string]any)
			var kept []any
			seen := map[string]bool{}
			for _, value := range tun["route-exclude-address"].([]any) {
				prefix := value.(string)
				if added[prefix] {
					if seen[prefix] {
						t.Fatalf("duplicate transport exclusion: %s", prefix)
					}
					seen[prefix] = true
				} else {
					kept = append(kept, value)
				}
			}
			if len(seen) != 2 {
				t.Fatalf("missing OS-route exclusions: %v", seen)
			}
			tun["route-exclude-address"] = kept
			kept = nil
			seen = map[string]bool{}
			for _, value := range after["rules"].([]any) {
				rule := value.(string)
				parts := strings.Split(rule, ",")
				if len(parts) == 4 && parts[0] == "IP-CIDR" && added[parts[1]] && parts[2] == "DIRECT" {
					seen[parts[1]] = true
				} else {
					kept = append(kept, value)
				}
			}
			if len(seen) != 2 {
				t.Fatal("missing fallback direct rules")
			}
			after["rules"] = kept
			if !reflect.DeepEqual(before, after) {
				t.Fatal("transport protection altered DNS, application rules, exit or LAN routing")
			}
		})
	}
}

// Validate the actual generated exclusion configuration with the bundled
// version's parser. This does not substitute for Windows route acceptance.
func TestTransportConfigWithInstalledCore(t *testing.T) {
	validator := os.Getenv("XT_POLICY_CORE_VALIDATOR")
	if validator == "" {
		t.Skip("bundled core validator not configured")
	}
	o := opts(ModeList, "example.com")
	o.TransportIPs = []string{"1.0.0.1", "8.8.4.4"}
	o.WindowsDNS = true
	raw, err := Config(o)
	if err != nil {
		t.Fatal(err)
	}
	dir := installedCoreHome(t)
	path := filepath.Join(dir, "config.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(validator, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("transport configuration rejected: %v\n%s", err, out)
	}
}
