// XTRemotePrint7 —— XT远程打印 Win7 版（只有共享端）。
//
// 打印机接在 Win7 电脑上时用：新版 Go 和 WebView2 都不支持 Win7，
// 这个版本用 Go 1.20 编译（见 build-print7.sh），设置界面换成本机浏览器里的网页。
//   - 服务（SYSTEM，开机自启）：收打印数据交给打印机、自动更新，
//     另在 127.0.0.1:9641 提供设置网页；
//   - 双击运行：确保服务在跑，然后用浏览器打开设置网页。
//
// 外面要打印的电脑装普通版（Win10 及以上）。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	_ "pinming-projects/internal/legal" // 版权声明编进程序
	"syscall"
	"time"

	"pinming-projects/internal/printsvc"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
)

const uiPort = 9641

var (
	asService = flag.Bool("service", false, "以 Windows 服务身份运行（服务管理器调用）")
	install   = flag.Bool("install", false, "安装为开机自启服务")
	uninstall = flag.Bool("uninstall", false, "卸载服务")
	console   = flag.Bool("console", false, "在控制台前台运行（排障用）")
)

func spec() printsvc.Spec {
	return printsvc.Spec{
		Name:      "XTRemotePrint",
		Display:   "XT远程打印",
		Desc:      "XT远程打印（Win7 版）：把本机打印机共享到 ZeroTier 网络",
		Channel:   update.ChannelPrinter,
		Version:   AppVersion,
		SetupBase: "print-setup-",
		SetupOnly: true,
	}
}

func main() {
	if printsvc.IsWindowsService() {
		if err := printsvc.Run(spec(), serveUI); err != nil {
			log.Println("服务运行失败:", err)
		}
		return
	}
	flag.Parse()
	if *install || *uninstall || *console || *asService {
		printsvc.AttachParentConsole()
	}
	switch {
	case *install:
		if err := printsvc.Install(spec()); err != nil {
			exit("安装服务失败: %v", err)
		}
		fmt.Println("服务已安装并启动:", printsvc.State(spec()))
	case *uninstall:
		removeFirewall()
		if err := printsvc.Uninstall(spec()); err != nil {
			exit("卸载服务失败: %v", err)
		}
		fmt.Println("服务已卸载")
	case *asService:
		if err := printsvc.Run(spec(), serveUI); err != nil {
			log.Println("服务运行失败:", err)
		}
	case *console:
		rt := printsvc.NewRuntime(printsvc.Hostname(), AppVersion)
		rt.Start()
		stop := make(chan struct{})
		go serveUI(rt, stop)
		fmt.Printf("设置网页 http://127.0.0.1:%d/ ，按 Ctrl+C 停止。\n", uiPort)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		close(stop)
		rt.Stop()
	default:
		openUI()
	}
}

// openUI 双击运行：服务没装就装上，等设置网页起来后用浏览器打开。
func openUI() {
	if printsvc.State(spec()) != "运行中" {
		if err := printsvc.Install(spec()); err != nil {
			showError("启动后台服务失败：" + err.Error() + "\n\n请右键本程序 →「以管理员身份运行」。")
			return
		}
	}
	for i := 0; i < 40 && !uiAlive(); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if err := openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", uiPort)); err != nil {
		showError(fmt.Sprintf("打不开浏览器，请手动在浏览器里打开 http://127.0.0.1:%d/", uiPort))
	}
}

// dataDir 供页面提示日志位置。
func dataDir() string { return rprint.DataDir() }

func exit(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
	os.Exit(1)
}
