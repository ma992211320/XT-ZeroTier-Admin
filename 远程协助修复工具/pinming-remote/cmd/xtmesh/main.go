// xtmesh —— XT组网助手 Linux 版（无桌面服务器用）。
//
// 一个程序两种用法：
//   - xtmesh daemon：systemd 服务（xtmesh.service），每 30 秒按网站上的选择切换出口，
//     判断逻辑与 Windows 版共用（internal/meshagent）；
//   - xtmesh status / use / mode / test / log ...：在服务器上查看和调整。
//
// 安装、登录都由网站网络详情里生成的一键命令完成（install-xtmesh.sh 调 xtmesh enroll）。
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	_ "pinming-remote/internal/legal" // 版权声明编进程序
	"strconv"
	"strings"
	"syscall"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/unlock"
)

// AppVersion 由 -ldflags "-X main.AppVersion=..." 注入。
var AppVersion = "dev"

const apiBase = "https://zero.kj1001.top"

const kickPath = "/run/xtmesh.kick"

func apiClient() *meshagent.Client {
	return &meshagent.Client{Base: apiBase, UserAgent: "xtmesh/" + AppVersion + " (linux)", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

const usage = `XT组网助手 Linux 版 %s

用法：
  xtmesh status              当前出口、分流方式、可选出口
  xtmesh use <出口编号>|off   选出口 / 不走出口（需要网络管理权限）
  xtmesh mode global|smart|list [网站...]
                             分流方式：全局 / 智能分流（和 Clash Verge 同一套规则）/ 只有列出的网站走出口
                             （网站上给这台设备设了分流方式时以网站为准）
  xtmesh test                解锁测试（ChatGPT、Netflix 等经出口能不能用）
  xtmesh log [行数]          查看日志
  xtmesh apply               让后台马上重新检查一次
  xtmesh update              检查并安装新版本
  xtmesh uninstall           卸载（恢复直连，ZeroTier 保留）
  xtmesh version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Printf(usage, AppVersion)
		return
	}
	cmd, args := os.Args[1], os.Args[2:]
	if cmd != "version" && cmd != "help" && os.Geteuid() != 0 {
		fail("请用 root 运行（sudo xtmesh %s）", cmd)
	}
	var err error
	switch cmd {
	case "daemon":
		runDaemon()
	case "status":
		err = cmdStatus()
	case "use":
		err = cmdUse(args)
	case "mode":
		err = cmdMode(args)
	case "test":
		err = cmdTest()
	case "log":
		err = cmdLog(args)
	case "apply":
		kick()
		fmt.Println("已通知后台重新检查")
	case "enroll":
		err = cmdEnroll(args)
	case "update":
		err = cmdUpdate()
	case "uninstall":
		err = cmdUninstall()
	case "version":
		fmt.Println(AppVersion)
	default:
		fmt.Printf(usage, AppVersion)
	}
	if err != nil {
		fail("%s", err.Error())
	}
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "失败："+format+"\n", a...)
	os.Exit(1)
}

// ---------------------------------------------------------------------------
// 后台
// ---------------------------------------------------------------------------

func runDaemon() {
	_ = os.MkdirAll(varDir, 0755)
	cleanupLeftovers("后台启动")
	logLine("后台已启动，版本 " + AppVersion)
	client := apiClient()
	latency := meshagent.NewLatencyReporter(probeLatency, client.ReportLatency)
	go latency.Run(context.Background())
	agent := &meshagent.Agent{P: newPlatform(), API: client, Latency: latency}
	lastUpdate := time.Time{}
	for {
		agent.Once()
		if time.Since(lastUpdate) > 6*time.Hour {
			lastUpdate = time.Now()
			if v, err := selfUpdate(); err == nil && v != "" {
				logLine("已更新到 " + v + "，重启后台")
				os.Exit(0) // systemd Restart=always 会用新程序拉起
			}
		}
		waitKick(meshagent.Interval)
	}
}

func waitKick(d time.Duration) {
	start := time.Now()
	for time.Since(start) < d {
		time.Sleep(2 * time.Second)
		if fi, err := os.Stat(kickPath); err == nil && fi.ModTime().After(start) {
			return
		}
	}
}

func kick() { _ = os.WriteFile(kickPath, []byte(time.Now().Format(time.RFC3339)), 0600) }

// ---------------------------------------------------------------------------
// 命令行
// ---------------------------------------------------------------------------

func needLogin() (token, node string, nets []string, err error) {
	token = loadToken()
	if token == "" {
		return "", "", nil, fmt.Errorf("这台还没登记，请在网站网络详情里点「添加 Linux 设备」生成命令安装")
	}
	node, nets = newPlatform().ZeroTier()
	if node == "" {
		return "", "", nil, fmt.Errorf("读不到 ZeroTier 节点，请确认 zerotier-one 服务在运行")
	}
	return token, node, nets, nil
}

func cmdStatus() error {
	st := loadStatus()
	fmt.Printf("XT组网助手 %s\n\n", AppVersion)
	switch {
	case st.Active:
		mode := map[string]string{"global": "全局", "smart": "智能分流", "list": "指定网站"}[st.Mode]
		fmt.Printf("本机出口：%s（%s，%s），从 %s 起\n", st.Label, st.Gateway, mode, st.Since)
		if st.Error != "" {
			fmt.Printf("提示：%s\n", st.Error)
		}
	case st.Error != "":
		fmt.Printf("本机出口：直连（%s）\n", st.Error)
	default:
		fmt.Println("本机出口：直连（没走出口）")
	}
	if st.UpdatedAt != "" {
		fmt.Printf("后台最近检查：%s\n", st.UpdatedAt)
	}
	if out, _ := exec.Command("systemctl", "is-active", "xtmesh").Output(); strings.TrimSpace(string(out)) != "active" {
		fmt.Println("注意：后台服务没在运行，执行 systemctl start xtmesh")
	}

	token, node, nets, err := needLogin()
	if err != nil {
		return err
	}
	cfg, err := apiClient().FetchConfig(token, node, nets, nil)
	if err != nil {
		return err
	}
	fmt.Printf("\n本机节点：%s\n", node)
	for _, n := range cfg.Networks {
		fmt.Printf("\n网络「%s」%s\n", n.Name, n.NetworkID)
		if n.IsExit {
			fmt.Println("  本机是这个网络的出口")
			continue
		}
		if len(n.Exits) == 0 {
			fmt.Println("  还没有出口")
			continue
		}
		for _, e := range n.Exits {
			mark := "  "
			if e.ID == n.ChosenExitID {
				mark = "→ "
			}
			ready := ""
			if !e.Ready {
				ready = "（未就绪）"
			}
			fmt.Printf("  %s[%d] %s %s%s\n", mark, e.ID, e.Label, e.Gateway, ready)
		}
		if n.Blocked != "" {
			fmt.Printf("  注意：%s\n", n.Blocked)
		}
	}
	if q := cfg.Quota; q != nil && !q.Unlimited {
		fmt.Printf("\n本月出口流量：已用 %.1f GB / %.0f GB\n", float64(q.Used)/1e9, float64(q.Quota)/1e9)
	}
	fmt.Println("\n换出口：xtmesh use <编号>　不走出口：xtmesh use off")
	return nil
}

func cmdUse(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法：xtmesh use <出口编号>|off")
	}
	token, node, nets, err := needLogin()
	if err != nil {
		return err
	}
	cfg, err := apiClient().FetchConfig(token, node, nets, nil)
	if err != nil {
		return err
	}
	if args[0] == "off" {
		for _, n := range cfg.Networks {
			if n.ChosenExitID > 0 {
				if err := apiClient().Choose(token, node, n.NetworkID, 0); err != nil {
					return err
				}
			}
		}
		kick()
		fmt.Println("已改为直连，后台约 30 秒内生效")
		return nil
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("出口编号应为数字，用 xtmesh status 查看")
	}
	for _, n := range cfg.Networks {
		for _, e := range n.Exits {
			if e.ID != id {
				continue
			}
			for _, o := range cfg.Networks { // 同一时间只走一个出口
				if o.NetworkID != n.NetworkID && o.ChosenExitID > 0 {
					_ = apiClient().Choose(token, node, o.NetworkID, 0)
				}
			}
			if err := apiClient().Choose(token, node, n.NetworkID, id); err != nil {
				return err
			}
			kick()
			fmt.Printf("已选择出口「%s」，后台约 30 秒内生效，用 xtmesh status 查看\n", e.Label)
			return nil
		}
	}
	return fmt.Errorf("没有编号为 %d 的出口，用 xtmesh status 查看", id)
}

func cmdMode(args []string) error {
	if len(args) == 0 {
		st := newPlatform().LocalRules()
		fmt.Printf("本机分流方式：%s %s\n", st.Mode, strings.Join(st.Items, " "))
		return nil
	}
	mode := args[0]
	if mode != meshrule.ModeGlobal && mode != meshrule.ModeSmart && mode != meshrule.ModeList {
		return fmt.Errorf("分流方式只能是 global、smart 或 list")
	}
	domains, cidrs, bad := meshrule.ParseItems(args[1:])
	if len(bad) > 0 {
		return fmt.Errorf("这些不是网址或 IP 段：%s", strings.Join(bad, " "))
	}
	if mode == meshrule.ModeList && len(domains)+len(cidrs) == 0 {
		return fmt.Errorf("list 模式请在后面写要走出口的网站，如：xtmesh mode list chatgpt.com github.com")
	}
	writeJSON(rulesPath(), meshrule.Settings{Mode: mode, Items: append(domains, cidrs...)})
	kick()
	fmt.Println("已保存，后台约 30 秒内切换（网站上给这台设备设了分流方式时以网站为准）")
	return nil
}

func cmdTest() error {
	fmt.Println("约 20 秒…")
	out, err := unlockReport()
	fmt.Print(out)
	return err
}

// unlockReport 解锁测试（命令行 xtmesh test 和网站后台「解锁测试」共用）：走出口时绑定出口网卡测。
func unlockReport() (string, error) {
	st := loadStatus()
	client := &http.Client{Timeout: 20 * time.Second}
	via := "当前直连，测的是本机网络"
	if st.Active {
		dev, _, err := ztDevFor(st.Gateway)
		if err != nil {
			return "", err
		}
		client = unlock.ExitClient(&net.Dialer{Timeout: 10 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, dev)
			}); err != nil {
				return err
			}
			return serr
		}})
		via = "经出口「" + st.Label + "」测试"
	}
	var b strings.Builder
	b.WriteString(via + "\n")
	text := map[string]string{"yes": "支持", "no": "不支持", "original": "仅自制剧", "failed": "测试失败"}
	for _, it := range unlock.Run(context.Background(), client, nil) {
		fmt.Fprintf(&b, "  %-16s %-8s %-5s 延迟 %d ms %s\n", it.Name, text[it.Status], it.Region, it.LatencyMS, it.Detail)
	}
	return b.String(), nil
}

// tailLog 日志最后 n 行。
func tailLog(n int) (string, error) {
	b, err := os.ReadFile(logPath)
	if err != nil {
		return "", fmt.Errorf("还没有日志")
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), nil
}

func cmdLog(args []string) error {
	n := 50
	if len(args) > 0 {
		if v, err := strconv.Atoi(args[0]); err == nil && v > 0 {
			n = v
		}
	}
	out, err := tailLog(n)
	if err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}

func cmdEnroll(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法：xtmesh enroll <网站生成的密钥>")
	}
	node, _ := newPlatform().ZeroTier()
	if node == "" {
		return fmt.Errorf("读不到 ZeroTier 节点，请确认 zerotier-one 服务在运行")
	}
	host, _ := os.Hostname()
	var r struct {
		Token     string `json:"token"`
		Name      string `json:"name"`
		NetworkID string `json:"network_id"`
	}
	if err := apiClient().Call("POST", "/api/mesh-enroll", "", map[string]string{"k": args[0], "node_id": node, "hostname": host}, &r); err != nil {
		return err
	}
	if err := os.MkdirAll(etcDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(tokenPath(), []byte(r.Token), 0600); err != nil {
		return err
	}
	fmt.Printf("已登记为「%s」，网络 %s\n", r.Name, r.NetworkID)
	return nil
}

func cmdUninstall() error {
	_ = exec.Command("systemctl", "disable", "--now", "xtmesh").Run()
	cleanupLeftovers("卸载")
	if token := loadToken(); token != "" {
		_ = apiClient().Call("POST", "/api/desktop/logout", token, nil, nil)
	}
	for _, p := range []string{unitPath, binPath, coreDir, etcDir, varDir} {
		_ = os.RemoveAll(p)
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	fmt.Println("已卸载 XT组网助手，本机恢复直连。ZeroTier 保留未动，日志在 " + logPath)
	return nil
}

func runSystemctl(args ...string) error { return exec.Command("systemctl", args...).Run() }
