package rprint

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPaidDriverPreparation(t *testing.T) {
	tests := []struct {
		name      string
		replies   []string
		scripts   []string
		wantError string
	}{
		{"already ready", []string{`{"ready":true}`}, []string{paidDriverProbeScript}, ""},
		{"staged driver without changing feature", []string{`{"ready":false}`, `{"ready":true}`}, []string{paidDriverProbeScript, paidDriverRegisterScript}, ""},
		{"missing feature automatically installed", []string{`{"ready":false}`, `{"ready":false,"detail":"driver not in driver store"}`, `{"ready":false}`, `{"ready":true}`}, []string{paidDriverProbeScript, paidDriverRegisterScript, paidDriverEnableScript, paidDriverRegisterScript}, ""},
		{"Windows requires restart", []string{`{"ready":false}`, `{"ready":false}`, `{"restartNeeded":true}`}, []string{paidDriverProbeScript, paidDriverRegisterScript, paidDriverEnableScript}, "重启"},
		{"staging requires restart", []string{`{"ready":false}`, `{"ready":false,"restartNeeded":true}`}, []string{paidDriverProbeScript, paidDriverRegisterScript}, "重启"},
		{"component payload removed and unreachable", []string{`{"ready":false}`, `{"ready":false}`, `{"failure":true,"code":"0x800F081F","message":"source missing"}`}, []string{paidDriverProbeScript, paidDriverRegisterScript, paidDriverEnableScript}, "无法取得打印组件文件"},
		{"driver still absent after feature enable", []string{`{"ready":false}`, `{"ready":false}`, `{"ready":false}`, `{"ready":false}`}, []string{paidDriverProbeScript, paidDriverRegisterScript, paidDriverEnableScript, paidDriverRegisterScript}, "驱动仍未就绪"},
		{"access denied", []string{`{"failure":true,"code":"0x80070005"}`}, []string{paidDriverProbeScript}, "拒绝安装"},
		{"invalid result stops setup", []string{"invalid JSON"}, []string{paidDriverProbeScript}, "未完成"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			notices := []string{}
			err := preparePaidDriver(func(timeout time.Duration, script string) (string, error) {
				if calls >= len(tc.scripts) {
					t.Fatal("unexpected command after terminal result")
				}
				if script != tc.scripts[calls] {
					t.Fatal("wrong setup order")
				}
				if script == paidDriverEnableScript && timeout < 10*time.Minute {
					t.Fatal("component download timeout too short")
				}
				out := tc.replies[calls]
				calls++
				return out, nil
			}, func(v string) { notices = append(notices, v) })
			if calls != len(tc.scripts) {
				t.Fatalf("commands %d, want %d", calls, len(tc.scripts))
			}
			if tc.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("error=%v, want %q", err, tc.wantError)
			}
			if len(notices) == 0 {
				t.Fatal("missing user progress")
			}
			if err != nil && strings.Contains(err.Error(), "请先在 Windows 可选功能") {
				t.Fatal("manual component installation must not be the default flow")
			}
		})
	}
}
func TestPaidDriverCommandFailureStops(t *testing.T) {
	calls := 0
	err := preparePaidDriver(func(time.Duration, string) (string, error) { calls++; return "", errors.New("timeout") }, nil)
	if err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
func TestPaidDriverWindowsCommands(t *testing.T) {
	for _, needed := range []string{"Printing-XPSServices-Features", "Enable-WindowsOptionalFeature -Online", "-All -NoRestart", "/All /NoRestart", "$enabled.RestartNeeded", "EnablePending", "$nativeCode -eq 3010"} {
		if !strings.Contains(paidDriverEnableScript, needed) {
			t.Fatalf("missing component servicing behavior: %s", needed)
		}
	}
	for _, needed := range []string{"-InfPath $inf.FullName", "DriverStore\\FileRepository", "System32\\pnputil.exe", "/add-driver", "if (DriverReady)"} {
		if !strings.Contains(paidDriverRegisterScript, needed) {
			t.Fatalf("missing driver staging or verification: %s", needed)
		}
	}
	for _, script := range []string{paidDriverEnableScript, paidDriverRegisterScript, paidDriverProbeScript} {
		for _, forbidden := range []string{"Restart-Computer", "Disable-WindowsOptionalFeature", "Remove-Printer", "Remove-PrinterDriver", "/reboot", "-LimitAccess"} {
			if strings.Contains(script, forbidden) {
				t.Fatalf("unexpected destructive or access-limiting step: %s", forbidden)
			}
		}
	}
}
