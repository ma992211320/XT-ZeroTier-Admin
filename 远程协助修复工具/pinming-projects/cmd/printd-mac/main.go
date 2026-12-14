// XTRemotePrint（Mac 版）—— XT远程打印 Mac 使用端。
//
// Mac 上不用装办公室那台打印机的驱动：本机打印队列直接输出 PDF，
// 后台服务把 PDF 和打印选项发给办公室 Windows 电脑（共享端），由它用自己的驱动打印。
//   - 后台服务（-daemon，LaunchDaemon 以 root 运行，开机自启）：
//     每台远程打印机一个本机转发端口；另在 127.0.0.1:9641 提供设置网页；
//   - 双击「XT远程打印.app」：用浏览器打开设置网页。
//
// 编译和打包见 mac/build-mac.sh（要在 Mac 上执行）。
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	_ "pinming-projects/internal/legal" // 版权声明编进程序
	"strconv"
	"strings"
	"syscall"
	"time"

	"pinming-projects/internal/macprint"
	"pinming-projects/internal/rprint"
)

const uiPort = 9641

var (
	daemon  = flag.Bool("daemon", false, "以后台服务运行（LaunchDaemon 调用）")
	showVer = flag.Bool("version", false, "显示版本号")
	rmQueue = flag.Bool("remove-queues", false, "删除本机所有 XT远程打印 的打印队列（卸载脚本调用，要 root）")
)

func main() {
	flag.Parse()
	switch {
	case *showVer:
		fmt.Println(AppVersion)
	case *daemon:
		runDaemon()
	case *rmQueue:
		removeQueues()
	default:
		openUI()
	}
}

// computerName 「系统设置 → 通用 → 关于本机」里的电脑名，共享端打印记录里显示「来自谁」。
func computerName() string {
	if out, err := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return strings.TrimSuffix(h, ".local")
	}
	return "Mac"
}

func runDaemon() {
	log.SetFlags(log.LstdFlags)
	if os.Geteuid() != 0 {
		log.Printf("提示：后台服务没有以 root 运行，添加 / 删除打印机会失败")
	}
	if err := os.MkdirAll(rprint.DataDir(), 0o755); err != nil {
		log.Fatalf("建数据目录失败: %v", err)
	}
	log.Printf("XT远程打印 Mac 版 %s 启动", AppVersion)

	if cfg, err := rprint.LoadConfig(rprint.ConfigPath()); err == nil {
		macprint.RestoreQueues(cfg.Remotes)
	}
	sp := macprint.NewSpooler()
	rt := &rprint.Runtime{
		CfgPath:    rprint.ConfigPath(),
		Spool:      sp,
		Log:        rprint.NewJobLog(rprint.JobLogPath()),
		Name:       computerName(),
		Version:    AppVersion,
		JobOptions: sp.JobOptions,
	}
	rt.Start()

	stop := make(chan struct{})
	go serveUI(rt, stop)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	<-sig
	log.Printf("收到退出信号，停止服务")
	close(stop)
	rt.Stop()
}

// removeQueues 卸载前删掉设置文件里记着的所有本机打印队列，办公室电脑不受影响。
func removeQueues() {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return
	}
	for _, r := range cfg.Remotes {
		if err := macprint.RemoveQueue(r.QueueName()); err != nil {
			fmt.Fprintf(os.Stderr, "删除打印队列 %s 失败: %v\n", r.QueueName(), err)
		} else {
			fmt.Printf("已删除打印队列 %s（%s）\n", r.QueueName(), r.LocalName)
		}
	}
}

func uiAlive() bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(uiPort), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// openUI 双击 App 时：服务在跑就打开设置网页，不在就提示重新安装。
func openUI() {
	for i := 0; i < 10 && !uiAlive(); i++ {
		time.Sleep(500 * time.Millisecond) // 刚装好时服务可能还在启动
	}
	if uiAlive() {
		_ = exec.Command("/usr/bin/open", "http://127.0.0.1:"+strconv.Itoa(uiPort)+"/").Run()
		return
	}
	msg := `XT远程打印的后台服务没有运行。\n\n请重新运行安装包；如果还不行，重启电脑后再试。`
	_ = exec.Command("/usr/bin/osascript", "-e",
		`display dialog "`+msg+`" with title "XT远程打印" buttons {"好"} default button 1 with icon caution`).Run()
}
