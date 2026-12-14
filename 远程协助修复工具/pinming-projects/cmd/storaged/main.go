// PinmingProjectsStorage —— XT项目管理 储存端。
//
// 一个 exe 两种身份：
//   - 被服务管理器拉起（或 -service）时以 Windows 服务身份常驻，
//     以 SYSTEM 运行，开机自启，对外提供项目文件存取；
//   - 双击运行时打开设置界面，通过 127.0.0.1 + 管理员令牌操作上面那个服务。
//
// 服务必须以 SYSTEM 身份运行：只有身份高于登录用户，_系统 目录（版本库、
// 回收站）的 ACL 隔离才有意义——用户态的勒索进程改不动它。
package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	_ "pinming-projects/internal/legal" // 版权声明编进程序
	"strings"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailswin "github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-projects/internal/license"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/winui"
)

//go:embed all:frontend/dist
var assets embed.FS

var (
	asService = flag.Bool("service", false, "以 Windows 服务身份运行（服务管理器调用）")
	install   = flag.Bool("install", false, "安装为开机自启服务")
	uninstall = flag.Bool("uninstall", false, "卸载服务并清理防火墙规则")
	// 只在真正卸载时和 -uninstall 一起用。安装/升级也会先跑 -uninstall 清旧服务登记，那时绝不能删配置。
	purge     = flag.Bool("purge", false, "和 -uninstall 一起用：删掉 ProgramData 里的配置和日志（项目库保留）")
	console   = flag.Bool("console", false, "在控制台前台运行（排障用）")
	setRoot   = flag.String("root", "", "设置项目库目录后退出")
	startTray = flag.Bool("tray", false, "打开设置界面后缩到托盘")
	waitPID   = flag.Int("wait-pid", 0, "更新后等待旧界面进程退出再开窗口")
)

func main() {
	// 服务管理器拉起时不会带参数，靠这个判断身份
	if isWindowsService() {
		if err := runService(); err != nil {
			log.Println("服务运行失败:", err)
		}
		return
	}
	flag.Parse()

	// 除了界面模式，其余都是命令行用法，把输出接回调用方的窗口
	if *setRoot != "" || *install || *uninstall || *console || *asService {
		attachParentConsole()
	}

	switch {
	case *setRoot != "":
		runSetRoot(*setRoot)
	case *install:
		runInstall()
	case *uninstall:
		runUninstall()
	case *asService:
		if err := runService(); err != nil {
			log.Println("服务运行失败:", err)
		}
	case *console:
		runConsole()
	default:
		runUI()
	}
}

func runSetRoot(dir string) {
	bs, err := loadBootstrap()
	if err != nil {
		exit("读引导配置失败: %v", err)
	}
	app := NewApp(bs)
	root, err := app.SetRoot(dir)
	if err != nil {
		exit("设置项目库目录失败: %v", err)
	}
	fmt.Println("项目库目录已设为:", root)
}

func runInstall() {
	bs, err := loadBootstrap()
	if err != nil {
		exit("读引导配置失败: %v", err)
	}
	if bs.Root == "" {
		exit("请先设置项目库目录：storaged.exe -root D:\\项目库")
	}
	if _, err := license.Check(bs.Root, time.Now()); err != nil {
		exit("请先打开设置界面登录本站并激活储存端授权")
	}
	if err := installService(); err != nil {
		exit("安装服务失败: %v", err)
	}
	fmt.Println("服务已安装并启动:", serviceState())
}

func runUninstall() {
	if err := uninstallService(); err != nil {
		exit("卸载服务失败: %v", err)
	}
	if *purge {
		removeOwnData()
	}
	fmt.Println("服务已卸载（项目库数据保留）")
}

// removeOwnData 卸载时删掉 ProgramData\PinmingProjects（引导配置、管理员令牌、日志、更新包、许可备份）。
// 项目库永远保留：项目库目录要是放在这里面，就只删日志和更新包。许可在项目库的 _系统 里还有一份，重装后安装 ID 不变。
func removeOwnData() {
	dir := filepath.Dir(bootstrapPath())
	if filepath.Base(dir) != "PinmingProjects" {
		return
	}
	if bs, err := loadBootstrap(); err == nil && bs.Root != "" {
		if rel, err := filepath.Rel(dir, bs.Root); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			_ = os.Remove(filepath.Join(dir, "storaged.log"))
			_ = os.RemoveAll(filepath.Join(dir, "update"))
			return
		}
	}
	_ = os.RemoveAll(dir)
}

// runConsole 前台运行，日志直接打在控制台，排障时最省事。
func runConsole() {
	bs, err := loadBootstrap()
	if err != nil {
		exit("读引导配置失败: %v", err)
	}
	rt, err := NewRuntime(bs)
	if err != nil {
		exit("初始化失败: %v", err)
	}
	if err := rt.Start(); err != nil {
		exit("启动失败: %v", err)
	}
	fmt.Println("按 Ctrl+C 停止。")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	rt.Stop()
}

func runUI() {
	logPath := winui.StorageLogPath()
	title := "XT项目管理 · 储存端"
	update.SetLogger(func(msg string) { winui.AppendLog(logPath, msg) })
	if *waitPID > 0 {
		winui.AppendLog(logPath, fmt.Sprintf("更新重启：等待旧进程 %d", *waitPID))
		update.WaitForPredecessor(*waitPID, update.MutexStorage)
	}
	winui.AppendLog(logPath, "界面启动 v"+AppVersion)
	update.CleanupOldExe()

	if !winui.EnsureWebView2(title, logPath) {
		return
	}

	bs, err := loadBootstrapForUI(title, logPath)
	if err != nil {
		return
	}
	if winsys.IsAdmin() {
		restrictToAdmins(filepath.Dir(bootstrapPath()))
	}
	app := NewApp(bs)
	app.initWindow(*startTray)
	err = wails.Run(&options.App{
		Title:            "XT项目管理 · 储存端 v" + AppVersion,
		Width:            defaultWinW,
		Height:           defaultWinH,
		MinWidth:         960,
		MinHeight:        640,
		Frameless:        true,
		StartHidden:      *startTray,
		CSSDragProperty:  "--wails-draggable",
		CSSDragValue:     "drag",
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 31, G: 31, B: 31, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		Windows:          &wailswin.Options{Theme: wailswin.Light},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "XT-PinmingProjects-StorageUI",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowFromTray()
			},
		},
	})
	if err != nil {
		winui.ReportError(title, logPath, fmt.Sprintf("界面启动失败: %v", err))
	}
}

// loadBootstrapForUI 读引导配置。拒绝访问时：未提权则弹 UAC 再开；
// 已提权则用 SID 修复目录 ACL（中文系统上英文组名授权常失败，只剩 SYSTEM）。
func loadBootstrapForUI(title, logPath string) (*Bootstrap, error) {
	bs, err := loadBootstrap()
	if err == nil {
		return bs, nil
	}
	if !winui.IsAccessDenied(err) {
		winui.ReportError(title, logPath, "读引导配置失败: "+err.Error())
		return nil, err
	}
	if !winsys.IsAdmin() {
		winui.AppendLog(logPath, "引导配置无权限，尝试提权重启: "+err.Error())
		if rerr := winui.RelaunchElevated(); rerr != nil {
			winui.ReportError(title, logPath,
				"没有权限读写引导配置（C:\\ProgramData\\PinmingProjects\\storaged.json）。\n\n"+
					"请右键本程序 → 「以管理员身份运行」，并在弹出的窗口点「是」。")
		}
		return nil, err
	}
	winui.AppendLog(logPath, "引导配置 ACL 异常，尝试修复: "+err.Error())
	if rerr := repairBootstrapACL(); rerr != nil {
		winui.ReportError(title, logPath,
			"引导配置目录权限损坏，自动修复失败。\n\n"+rerr.Error()+
				"\n\n可在管理员 cmd 执行：\n"+
				"takeown /F \"%ProgramData%\\PinmingProjects\" /R /A\n"+
				"icacls \"%ProgramData%\\PinmingProjects\" /grant *S-1-5-32-544:(OI)(CI)F /T")
		return nil, rerr
	}
	bs, err = loadBootstrap()
	if err == nil {
		return bs, nil
	}
	winui.AppendLog(logPath, "修复后仍失败，尝试重建引导配置: "+err.Error())
	if derr := discardUnreadableBootstrap(); derr != nil {
		winui.ReportError(title, logPath, "修复权限后仍无法读取引导配置: "+err.Error()+"\n\n"+derr.Error())
		return nil, err
	}
	bs, err = loadBootstrap()
	if err != nil {
		winui.ReportError(title, logPath, "重建引导配置失败: "+err.Error())
		return nil, err
	}
	winui.ShowError(title, "原引导配置 storaged.json 权限损坏，已改名为 .broken 并重建。\n请重新选择项目库目录，并安装或重启服务。")
	return bs, nil
}

func exit(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
	os.Exit(1)
}
