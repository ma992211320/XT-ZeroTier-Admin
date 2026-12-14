package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClashStandDownFollowsVergeConnection(t *testing.T) {
	if yield, _ := decideClashStandDown(clashFacts{}); yield {
		t.Fatal("没有 Clash 时不应让路")
	}
	if yield, detail := decideClashStandDown(clashFacts{Core: true, TunKnown: true, Tun: true}); !yield || detail != clashTunDetail {
		t.Fatalf("TUN 已连接应让路，得到 %v %q", yield, detail)
	}
	if yield, detail := decideClashStandDown(clashFacts{Core: true, TunKnown: true, Proxy: true}); !yield || detail != clashProxyDetail {
		t.Fatalf("系统代理已连接应让路，得到 %v %q", yield, detail)
	}
	if yield, _ := decideClashStandDown(clashFacts{Core: true, TunKnown: true}); yield {
		t.Fatal("Clash 已打开但未连接时，组网助手应继续工作")
	}
	if yield, _ := decideClashStandDown(clashFacts{Core: true, TunKnown: true, ForeignTun: true}); yield {
		t.Fatal("已确认 Clash TUN 关闭时，不能把其他虚拟网卡当成 Clash")
	}
	if yield, detail := decideClashStandDown(clashFacts{Core: true, ForeignTun: true}); !yield || detail != clashRouteDetail {
		t.Fatalf("读不到配置但 Clash 已接管默认路由时应让路，得到 %v %q", yield, detail)
	}
	if yield, _ := decideClashStandDown(clashFacts{ForeignTun: true}); yield {
		t.Fatal("不是 Clash 的虚拟网卡不能走让路")
	}
}

func TestClashRuntimeIgnoresOwnCoreAndPrefersLiveConfig(t *testing.T) {
	text := "/Library/Application Support/XTMeshMac/resources/mihomo -d /Library/Application Support/XTMeshMac/work\n" +
		`"/Applications/Clash Verge.app/Contents/MacOS/verge-mihomo" -d /tmp/verge -f /tmp/verge/config.yaml` + "\n" +
		"/Users/me/Library/Application Support/clash-verge/mihomo -d /tmp/other\n"
	cores := clashCoresFromPS(text)
	if len(cores) != 2 {
		t.Fatalf("应识别两个 Clash 内核，得到 %d", len(cores))
	}
	if !strings.Contains(cores[0].Line, "verge-mihomo") || cores[0].File != "/tmp/verge/config.yaml" {
		t.Fatalf("命令行解析错误：%+v", cores[0])
	}
	st := parseClashRuntime([]byte("mixed-port: 7897\nenable_tun_mode: true\ntun:\n  enable: false\n"))
	if !st.HasTun || st.Tun || st.Port != 7897 {
		t.Fatalf("运行中的 tun.enable 应覆盖偏好设置，得到 %+v", st)
	}
	if !proxyPointsAt("Enabled: Yes\nServer: 127.0.0.1\nPort: 7897\n", 7897) {
		t.Fatal("应认出指向 Clash 的系统代理")
	}
	if proxyPointsAt("Enabled: Yes\nServer: 127.0.0.1\nPort: 7890\n", 7897) {
		t.Fatal("端口不一致不能算 Clash 代理")
	}
}

func TestClashStandDownReadsRunningConfig(t *testing.T) {
	oldHome, oldCommand, oldHomes := home, command, clashHomes
	t.Cleanup(func() { home, command, clashHomes = oldHome, oldCommand, oldHomes })
	dir := t.TempDir()
	home = dir
	cfgDir := filepath.Join(dir, "Library", "Application Support", "io.github.clash-verge-rev.clash-verge-rev")
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "clash-verge.yaml"), []byte("mixed-port: 7897\ntun:\n  enable: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	clashHomes = func() []string { return []string{dir} }
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		switch bin {
		case "/bin/ps":
			return "/Applications/Clash Verge.app/Contents/MacOS/verge-mihomo", nil
		case "/sbin/route":
			return "interface: en0\ngateway: 192.168.1.1\n", nil
		default:
			t.Fatalf("不应查询 %s %v", bin, args)
			return "", nil
		}
	}
	yield, detail := clashStandDown()
	if !yield || detail != clashTunDetail {
		t.Fatalf("应按运行配置让路，得到 %v %q", yield, detail)
	}
}
