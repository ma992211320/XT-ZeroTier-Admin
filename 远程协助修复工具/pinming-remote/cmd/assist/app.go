package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/ipname"
	"pinming-remote/internal/model"
	"pinming-remote/internal/pminstall"
	"pinming-remote/internal/probe"
	"pinming-remote/internal/readlock"
	"pinming-remote/internal/softmap"
)

// App 绑定给前端的方法集合。
type App struct {
	ctx           context.Context
	connectMu     sync.Mutex
	accessMu      sync.Mutex
	remoteMu      sync.Mutex
	installMu     sync.Mutex
	installCancel context.CancelFunc
	extraEXEs     []string
	lastInstall   pminstall.Report
	lastLockMu    sync.Mutex
	lastLockInfo  *model.LockInfo
	launchMu      sync.Mutex
	launchAfter   map[string]time.Time
	launchLogOff  map[string]int64
}

func NewApp() *App {
	return &App{
		launchAfter:  map[string]time.Time{},
		launchLogOff: map[string]int64{},
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go cleanupOldExe()
}

// ---------------------------------------------------------------------------
// 配置（沿用 PS 版路径 %APPDATA%\PinmingRemoteAssist\config.json）
// ---------------------------------------------------------------------------

// Config 顶部输入行的持久化配置。
// ApiBase/ApiToken/NetworkID 用于从管理面板拉「IP → 人员名称」，手工填在 config.json 里：
// apiBase 面板地址（如 http://x.x.x.x:8816），apiToken 面板「协助端令牌」页发的令牌，networkId 16 位网络 ID。
type Config struct {
	HostIP    string `json:"hostIp"`
	LockPort  int    `json:"lockPort"`
	AgentPort int    `json:"agentPort"`
	ApiBase   string `json:"apiBase"`
	ApiToken  string `json:"apiToken"`
	NetworkID string `json:"networkId"`
	// ReadLockPath 手动定位过的 LockTool.exe / ReadLock.exe（或其明文 error.log/所在目录）。
	// 自动查找失败弹窗选择后记住；品茗盒子装在常规路径时留空即可。
	ReadLockPath string `json:"readLockPath"`
	// PMBoxPath 手动定位过的 PMBox.exe（或其所在目录 / soft_dic.cache）。
	PMBoxPath string `json:"pmBoxPath"`
}

func configPath() string {
	name := "PinmingRemoteAssist"
	if ReleaseChannel == "beta" {
		name += "Beta"
	}
	return filepath.Join(os.Getenv("APPDATA"), name, "config.json")
}

func ipNamesCachePath() string {
	return filepath.Join(filepath.Dir(configPath()), "ip-names.json")
}

// GetConfig 读取保存的配置，没有则返回默认值。
var configMu sync.Mutex

func (a *App) GetConfig() Config {
	configMu.Lock()
	defer configMu.Unlock()
	cfg := Config{HostIP: "192.168.42.41", LockPort: 7800, AgentPort: 7810}
	b, err := os.ReadFile(configPath())
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.HostIP == "" {
		cfg.HostIP = "192.168.42.41"
	}
	if cfg.LockPort == 0 {
		cfg.LockPort = 7800
	}
	if cfg.AgentPort == 0 {
		cfg.AgentPort = 7810
	}
	// 面板地址沿用默认值，访问令牌与网络 ID 仅从本机配置读取。
	if cfg.ApiBase == "" {
		cfg.ApiBase = defaultApiBase
	}
	return cfg
}

// SaveConfig 保存配置（检测成功后与窗口关闭前都会调用）。
func (a *App) SaveConfig(cfg Config) {
	configMu.Lock()
	defer configMu.Unlock()
	p := configPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(p, b, 0o644)
}

// ---------------------------------------------------------------------------
// 诊断
// ---------------------------------------------------------------------------

// Diagnose 执行一次完整诊断并返回结果（阻塞，前端用 Promise 等待）。
func (a *App) Diagnose(ip string, lockPort, agentPort int) *probe.Result {
	cfg := a.GetConfig()

	// 人员名称：面板接口（3 秒超时）→ 本地缓存 → exe 同目录手工文件；失败不阻断检测。
	loaded := ipname.Load(cfg.ApiBase, cfg.ApiToken, cfg.NetworkID, ipNamesCachePath(), 3*time.Second)

	r := probe.Diagnose(ip, lockPort, agentPort, probe.PersonNames{
		Map:  loaded.Names,
		Note: loaded.Note,
		Warn: loaded.Warn,
	}, cfg.ReadLockPath)
	// 授权明细树用：补齐空的软件名（Agent 的 ini 里可能没有该 ID）
	if r.LockInfo != nil {
		for i := range r.LockInfo.Softwares {
			if r.LockInfo.Softwares[i].SoftName == "" {
				r.LockInfo.Softwares[i].SoftName = softmap.Name(r.LockInfo.Softwares[i].SoftID)
			}
		}
	}
	a.lastLockMu.Lock()
	a.lastLockInfo = r.LockInfo
	a.lastLockMu.Unlock()
	// 只更新输入行字段，保留 apiBase/apiToken/networkId 等手工配置
	cfg.HostIP, cfg.LockPort, cfg.AgentPort = ip, lockPort, agentPort
	a.SaveConfig(cfg)
	return r
}

// ---------------------------------------------------------------------------
// 其它动作
// ---------------------------------------------------------------------------

// RunReadLock 仅在用户点「重新读取网络锁」时启动 LockTool.exe（找不到再 ReadLock.exe）。
// Agent / 定时检测只读日志，不会自动跑这个 exe。
func (a *App) RunReadLock() string {
	cfg := a.GetConfig()
	logPath := readlock.FindLog(cfg.ReadLockPath)
	exe := readlock.FindReadLockExe(cfg.ReadLockPath, logPath)
	addr := fmt.Sprintf("%s:%d", cfg.HostIP, cfg.LockPort)
	if exe == "" {
		f, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
			Title: fmt.Sprintf("未自动找到 LockTool.exe，请手动定位（品茗盒子\\Tools\\LockTool\\LockTool.exe）。读锁时填锁主机 %s", addr),
			Filters: []runtime.FileFilter{
				{DisplayName: "LockTool.exe", Pattern: "LockTool.exe"},
				{DisplayName: "ReadLock.exe", Pattern: "ReadLock.exe"},
				{DisplayName: "可执行文件 (*.exe)", Pattern: "*.exe"},
			},
		})
		if err != nil || f == "" {
			return "未找到 LockTool.exe（官方网络锁读取工具）。请确认已安装品茗盒子，或重试并手动选中它。"
		}
		exe = f
		cfg.ReadLockPath = f
		a.SaveConfig(cfg)
	}
	readlock.MarkBeforeRefresh(cfg.ReadLockPath)
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return "启动网络锁读取工具失败: " + err.Error()
	}
	return fmt.Sprintf("已启动网络锁读取工具。请在其中读锁（锁主机 %s），完成后点「开始检测」刷新。", addr)
}

// Version 当前版本号，供自绘标题栏显示。
func (a *App) Version() string { return AppVersion }

// CopyText 复制文本到剪贴板，返回状态提示。
func (a *App) CopyText(text string) string {
	if text == "" {
		return ""
	}
	if err := runtime.ClipboardSetText(a.ctx, text); err != nil {
		return "复制失败: " + err.Error()
	}
	return "检测日志已复制到剪贴板"
}
