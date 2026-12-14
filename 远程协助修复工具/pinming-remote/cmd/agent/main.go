// PinmingLockAgent —— 品茗锁主机只读助手（Go 版）。
//
// 运行位置：锁主机（插锁、装了品茗网络锁服务的那台）。
// 作用：常驻后台，从服务日志/读锁明文/实时 TCP 连接采集锁信息，
// 通过只读 HTTP 端口（默认 7810）以 JSON 暴露，协议与 PS Agent v1.4.11 兼容。
// 只读：不修改品茗任何文件、配置或服务；不碰加密狗、不需要 32 位 CLR。
//
// 相比 PS 版的改进：Go 直接绑 socket，不再需要 netsh http add urlacl；
// 管理员权限只用于注册服务和放行防火墙。
//
// 2.2.0：只允许本机与 ZeroTier 网段访问（access.go）；可注册为开机自启的
// Windows 服务（service.go），清单改为 as invoker，平时双击不再弹 UAC。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	_ "pinming-remote/internal/legal" // 版权声明编进程序
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"

	"pinming-remote/internal/lockhost"
	"pinming-remote/internal/model"
	"pinming-remote/internal/session"
	"pinming-remote/internal/winsys"
)

const agentVer = "2.2.1"

// resolveInstallDir 核对品茗网络锁安装目录：传入的目录存在就用；
// 不存在（装在非默认路径又没传 -installdir）时读 PMNetService 服务
// 注册表的 ImagePath 自动定位——服务装在哪都必然注册，命中率最高。
func resolveInstallDir(dir string) string {
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir
	}
	if auto := serviceImageDir("PMNetService"); auto != "" {
		fmt.Printf("安装目录 %s 不存在，已按 PMNetService 服务注册表自动定位: %s\n", dir, auto)
		return auto
	}
	return dir
}

// serviceImageDir 读服务注册表 ImagePath，返回服务 exe 所在目录（即安装目录）。
func serviceImageDir(name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\`+name, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	img, _, err := k.GetStringValue("ImagePath")
	k.Close()
	if err != nil || img == "" {
		return ""
	}
	// ImagePath 形如 `"D:\品茗软件\品茗网络锁V2.2\PMNetService.exe" -args` 或不带引号
	img = strings.TrimSpace(img)
	if strings.HasPrefix(img, `"`) {
		if end := strings.Index(img[1:], `"`); end >= 0 {
			img = img[1 : 1+end]
		}
	} else if i := strings.LastIndex(strings.ToLower(img), ".exe"); i >= 0 {
		img = img[:i+4]
	}
	dir := filepath.Dir(img)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir
	}
	return ""
}

var (
	installDir = flag.String("installdir", `D:\品茗软件\品茗网络锁V2.2`, "品茗网络锁安装目录")
	port       = flag.Int("port", 7810, "只读 HTTP 端口")
	bindHost   = flag.String("bind", "", "绑定地址（默认全部网卡；可填 ZeroTier IP）")
	window     = flag.Int("window", 30, "在线窗口分钟数（会话模型）")
	allowFlag  = flag.String("allow", "", "除本机和 ZeroTier 网段外额外放行的 IP/网段，逗号分隔；any=不限制")
	testLog    = flag.Bool("testlog", false, "只解析一次日志并打印 /lockinfo JSON，不启动 HTTP 服务")
	doInstall  = flag.Bool("install", false, "注册为 Windows 服务并启动（管理员；其余参数一并写入服务）")
	doRemove   = flag.Bool("uninstall", false, "停止并删除 Windows 服务，清理防火墙规则（管理员）")
	autoUpdate = flag.Bool("autoupdate", true, "服务模式下每天检查一次面板新版本并自动静默升级")
	apiBase    = flag.String("apibase", "https://zero.kj1001.top", "自动更新的面板地址")
	checkOnce  = flag.Bool("checkupdate", false, "只检查一次更新并打印结果，不安装")
)

func main() {
	flag.Parse()
	asService, _ := svc.IsWindowsService()
	if asService {
		redirectToLogFile()
	} else {
		enableUTF8Console()
	}

	if *doInstall || *doRemove {
		run := installService
		if *doRemove {
			run = uninstallService
		}
		if err := run(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}

	if *checkOnce {
		checkUpdateOnce()
		return
	}

	*installDir = resolveInstallDir(*installDir)

	if *testLog {
		fmt.Printf("TestLog 模式  Agent %s (Go)\n", agentVer)
		b, _ := json.MarshalIndent(lockhost.BuildLockInfo(*installDir, *window), "", "  ")
		fmt.Println(string(b))
		return
	}

	if asService {
		if err := svc.Run(serviceName, agentService{}); err != nil {
			fmt.Println("服务运行失败:", err)
		}
		return
	}

	// 控制台模式：服务已在跑就只显示状态，不再报端口占用
	if serviceRunning() {
		showServiceStatus()
		waitExit(0)
	}
	if _, err := startServer(); err != nil {
		fmt.Println(err)
		waitExit(1)
	}
	fmt.Println("（当前是窗口模式，关掉窗口即停止。用安装包安装或 -install 可改为开机自动运行的后台服务。）")
	select {}
}

// startServer 监听端口并在后台提供 HTTP 服务；服务模式和窗口模式共用。
func startServer() (*http.Server, error) {
	al, err := parseAllow(*allowFlag)
	if err != nil {
		return nil, err
	}

	addr := fmt.Sprintf("%s:%d", *bindHost, *port)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/status", handleStatus)
	mux.HandleFunc("/lockinfo", handleLockInfo)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			handleLockInfo(w, r)
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})

	srv := &http.Server{Addr: addr, Handler: al.wrap(mux), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("无法在 %s 启动监听: %v\n端口可能被占用（旧 Agent 没关？），请先停止占用 %d 的程序再启动。", addr, err, *port)
	}

	fmt.Printf("品茗只读 Agent %s (Go) 已启动: http://+:%d/\n", agentVer, *port)
	fmt.Printf("  锁信息: http://<本机ZeroTierIP>:%d/lockinfo  （读锁明文error.log+服务日志，不碰加密狗）\n", *port)
	fmt.Printf("  状态:   http://<本机ZeroTierIP>:%d/status\n", *port)
	fmt.Printf("  健康:   http://<本机ZeroTierIP>:%d/health\n", *port)
	fmt.Printf("  允许访问: %s\n", al.describe())

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Println("HTTP 服务退出:", err)
			os.Exit(1)
		}
	}()
	go keepFirewall(*port, al)

	go func() {
		// 等监听起来再做回环自检
		time.Sleep(500 * time.Millisecond)
		if winsys.TestTCP("127.0.0.1", fmt.Sprint(*port), 800*time.Millisecond) {
			fmt.Printf("本机回环 127.0.0.1:%d 已通。若协助端仍显示 Agent 未开，请确认防火墙规则已生效。\n", *port)
		} else {
			fmt.Printf("本机回环 127.0.0.1:%d 不通，监听可能没真正起来。\n", *port)
		}
		selfCheck()
	}()
	return srv, nil
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, model.Health{
		Status:    "ok",
		AgentVer:  agentVer,
		Time:      time.Now().Format("2006-01-02T15:04:05"),
		Endpoints: []string{"/health", "/lockinfo", "/status"},
	})
}

func handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, lockhost.CollectStatus())
}

func handleLockInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, lockhost.BuildLockInfo(*installDir, *window))
}

// 不发 CORS 头：两端协助程序都从进程内请求，不需要浏览器跨域；
// 发 * 等于允许任意网页借浏览器读走锁信息。
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// ---------------------------------------------------------------------------
// 启动自检：立即读一次数据，现场就能看出 /lockinfo 有没有数据。
// ---------------------------------------------------------------------------

func selfCheck() {
	logDir := filepath.Join(*installDir, "log")
	if _, err := os.Stat(logDir); err != nil {
		fmt.Printf("日志自检: 目录不存在 %s （请核对 -installdir 参数）\n", logDir)
		return
	}
	entries, _ := os.ReadDir(logDir)
	logCount := 0
	for _, e := range entries {
		if ok, _ := filepath.Match("log_*.log", e.Name()); ok && !e.IsDir() {
			logCount++
		}
	}
	fmt.Printf("日志自检: 目录 %s  共 %d 个 log_*.log 文件\n", logDir, logCount)

	if auth := lockhost.ReadAuthFromErrorLog(*installDir); auth != nil && len(auth.Auth) > 0 {
		src := auth.Source
		if src == "" {
			src = "error.log"
		}
		fmt.Printf("授权自检: %s 明文 %s  锁号 %s  硬件号 %s  授权软件 %d 个（schemaVersion=2）\n",
			src, auth.SourcePath, auth.LockCode, auth.Hardware, len(auth.Auth))
	} else {
		fmt.Println("授权自检: LockTool / RockTool / CommonDll 明文都没读到授权，")
		fmt.Println("          总数/到期日将为空。可在本机装品茗盒子后用 LockTool.exe 读一次锁再重启 Agent。")
	}

	pack := lockhost.ReadLogOccupancy(*installDir)
	if pack.LockCode != "" || pack.LockSerial != "" {
		fmt.Printf("日志自检: 日志锁号 %s  硬件号 %s\n", pack.LockCode, pack.LockSerial)
	}
	tokens := 0
	for _, e := range pack.Events {
		if e.Type == session.EventToken {
			tokens++
		}
	}
	if len(pack.Events) > 0 {
		live := lockhost.LiveConnectionsCached()
		groups := session.OnlineGroups(pack.Events, *window, live, time.Now())
		online := 0
		for _, g := range groups {
			online += len(g)
		}
		fmt.Printf("日志自检: 从 %s 解析到 %d 条登录记录；会话模型(窗口%d分钟)当前在线 %d 台(跨%d个软件)。\n",
			strings.Join(pack.Files, ", "), tokens, *window, online, len(groups))
	} else if logCount == 0 {
		fmt.Println("日志自检: 目录里没有 log_*.log 文件。若日志文件名不同，请把文件名发给协助方。")
	} else {
		fmt.Println("日志自检: 最新日志里没有解析到申请Token记录。让一台客户端打开一次品茗软件后，/lockinfo 才会有占用数据。")
	}

	live := lockhost.LiveConnectionsCached()
	if len(live.Clients) > 0 {
		fmt.Printf("实时自检: 锁服务端口当前有 %d 个客户端IP保持连接:\n", len(live.Clients))
		for _, c := range live.Clients {
			fmt.Printf("    %s  %s  连接数%d  端口%s\n", c.IP, c.Machine, c.Conns, strings.Join(c.Ports, "/"))
		}
	} else {
		fmt.Println("实时自检: 当前没有客户端与锁服务(4000/7800)保持TCP连接。客户端开品茗软件后这里会出现其局域网IP。")
	}
}

// ---------------------------------------------------------------------------
// 杂项
// ---------------------------------------------------------------------------

// enableUTF8Console 让中文控制台正确显示 UTF-8 输出。
func enableUTF8Console() {
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	_, _, _ = k32.NewProc("SetConsoleOutputCP").Call(65001)
	_, _, _ = k32.NewProc("SetConsoleCP").Call(65001)
}

// waitExit 双击运行时报错后不闪退。
func waitExit(code int) {
	fmt.Println("按回车键退出...")
	_, _ = fmt.Scanln()
	os.Exit(code)
}
