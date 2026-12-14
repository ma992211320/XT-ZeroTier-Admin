package main

// 一键恢复：把品茗盒子和各软件 jencli.ini 里的锁主机地址去掉（有改前备份就还原成备份里的值），
// 退出品茗网络锁网络，并卸载/删除本助手自己下载安装的东西（ZeroTier、品茗盒子、官方配置程序）。
// 本机原来就有的软件一律不卸载：只认 installed.json 里记过的。

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/inidoc"
	"pinming-remote/internal/pmnet"
	"pinming-remote/internal/pmpath"
	"pinming-remote/internal/prodlock"
	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

// TaskRestore 提权执行恢复（Program Files 里的配置、卸载软件都要管理员）。
const TaskRestore = "lock-restore"

// ---------------------------------------------------------------------------
// 本助手装过什么：%APPDATA%\XTLockHelper\installed.json
// ---------------------------------------------------------------------------

type installState struct {
	ZeroTier bool     `json:"zerotier"` // ZeroTier 是本助手下载安装的
	Box      bool     `json:"box"`      // 品茗盒子是本助手下载安装的
	Tools    []string `json:"tools"`    // 本助手复制到软件目录的官方配置程序
	Paused   bool     `json:"paused"`   // 恢复过：打开助手不再自动装 ZeroTier、自动改锁主机
	// LeaseUntil 最近一次查到的本机可用截止时间；"expired" 表示已到期或账号换到了别的电脑。
	// 后台检查连不上服务器时按它判断要不要恢复。
	LeaseUntil string `json:"leaseUntil"`
}

const leaseExpired = "expired"

// rememberLease 记下本机还能用到什么时候，供离线时判断。
func (a *App) rememberLease(ls lockLease) {
	a.editState(func(s *installState) {
		switch {
		case ls.Active:
			s.LeaseUntil = ls.ExpiryAt
		case ls.Bound == "other" || ls.Bound == "this":
			s.LeaseUntil = leaseExpired
		}
	})
}

func statePath() string { return filepath.Join(dataDir(), "installed.json") }

func loadState() installState {
	var s installState
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveState(s installState) {
	if err := os.MkdirAll(dataDir(), 0700); err != nil {
		return
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	_ = os.WriteFile(statePath(), b, 0600)
}

func (a *App) editState(fn func(*installState)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := loadState()
	fn(&s)
	saveState(s)
}

// resume 用户主动做了开通/修复类操作，恢复自动配置。
func (a *App) resume() { a.editState(func(s *installState) { s.Paused = false }) }

// AutoPaused 恢复过之后为 true：前端打开时不自动装 ZeroTier、不自动改锁主机。
func (a *App) AutoPaused() bool { return loadState().Paused }

// ---------------------------------------------------------------------------
// 恢复清单
// ---------------------------------------------------------------------------

const (
	itemBoxConfig  = "box-config"
	itemProdConfig = "prod-config"
	itemTool       = "tool"
	itemLeave      = "zt-leave"
	itemZtRemove   = "zt-uninstall"
	itemBoxRemove  = "box-uninstall"
)

type restoreItem struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Detail  string `json:"detail"`
	Running bool   `json:"running"` // 对应软件正在运行（后台检查跳过，下次再试）
}

// RestorePlan 给前端确认用：要做的事和挡着的原因（有软件在运行时不动手）。
type RestorePlan struct {
	Items    []restoreItem `json:"items"`
	Blockers []string      `json:"blockers"`
}

func (a *App) RestorePlan() RestorePlan {
	var p RestorePlan
	st := loadState()
	seen := map[string]bool{}
	addConfig := func(kind, path, name string, running bool) {
		k := strings.ToLower(filepath.Clean(path))
		if seen[k] {
			return
		}
		seen[k] = true
		p.Items = append(p.Items, restoreItem{Kind: kind, Path: path, Detail: name + "：去掉锁主机地址 " + lockHost, Running: running})
	}

	box := pmnet.Inspect("", expected(), 0)
	if box.ConfigPath != "" && pointsToLock(box.LoadNetURL) {
		addConfig(itemBoxConfig, box.ConfigPath, "品茗盒子", box.Running)
	}
	boxInstalled := pmpath.InstalledBox() != nil
	if box.Running && (box.ConfigPath != "" && pointsToLock(box.LoadNetURL) || st.Box && boxInstalled) {
		p.Blockers = append(p.Blockers, "品茗盒子正在运行，请先退出品茗盒子（右下角托盘图标右键退出）")
	}

	for _, r := range a.Products() {
		if r.Mode == prodlock.ModeSharedBox || r.ConfigPath == "" || !pointsToLock(r.LoadNetURL) {
			continue
		}
		addConfig(itemProdConfig, r.ConfigPath, r.Name, r.Running)
		if r.Running {
			p.Blockers = append(p.Blockers, r.Name+" 正在运行，请先关闭")
		}
	}

	for _, t := range st.Tools {
		if fileExistsPlain(t) {
			p.Items = append(p.Items, restoreItem{Kind: itemTool, Path: t, Detail: "删除助手下载的配置程序：" + t})
		}
	}

	zt := ztsetup.Query(lockNetwork)
	if zt.Joined {
		p.Items = append(p.Items, restoreItem{Kind: itemLeave, Detail: "退出品茗网络锁网络 " + lockNetwork})
	}
	if st.ZeroTier && zt.Installed {
		p.Items = append(p.Items, restoreItem{Kind: itemZtRemove, Detail: "卸载 ZeroTier（由本助手安装）"})
	}
	if st.Box && boxInstalled {
		p.Items = append(p.Items, restoreItem{Kind: itemBoxRemove, Detail: "卸载品茗盒子（由本助手安装）"})
	}
	return p
}

// Restore 按清单执行（一次 UAC），完成后不再自动配置。返回空串表示全部成功。
func (a *App) Restore() string {
	plan := a.RestorePlan()
	if len(plan.Blockers) > 0 {
		return strings.Join(plan.Blockers, "；")
	}
	if len(plan.Items) == 0 {
		a.editState(func(s *installState) { s.Paused = true })
		return ""
	}
	b, _ := json.Marshal(plan.Items)
	f, err := os.CreateTemp("", "xtlock-restore-*.json")
	if err != nil {
		return "准备恢复清单失败：" + err.Error()
	}
	_, _ = f.Write(b)
	f.Close()
	defer os.Remove(f.Name())

	var msg string
	if elevate.IsElevated() {
		if _, err := doRestore(f.Name()); err != nil {
			msg = err.Error()
		}
	} else {
		res, err := elevate.Run(TaskRestore, []string{f.Name()}, 20*time.Minute)
		switch {
		case err != nil:
			msg = err.Error()
		case !res.Ok:
			msg = res.Message
		}
	}

	// 以现场结果为准更新记录：卸掉的、删掉的就不再记
	zt := ztsetup.Query("")
	boxLeft := pmpath.InstalledBox() != nil
	a.editState(func(s *installState) {
		s.Paused = true
		if !zt.Installed {
			s.ZeroTier = false
		}
		if !boxLeft {
			s.Box = false
		}
		var keep []string
		for _, t := range s.Tools {
			if fileExistsPlain(t) {
				keep = append(keep, t)
			}
		}
		s.Tools = keep
	})
	_ = os.RemoveAll(filepath.Join(dataDir(), "tools"))
	return msg
}

// handleRestoreElevated 管理员身份的子进程入口。
func handleRestoreElevated(t *elevate.Task) bool {
	if t.Name != TaskRestore {
		return false
	}
	if len(t.Args) < 1 {
		_ = elevate.WriteResult(t.ResultPath, false, "恢复任务参数不全")
		return true
	}
	msg, err := doRestore(t.Args[0])
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
		return true
	}
	_ = elevate.WriteResult(t.ResultPath, true, msg)
	return true
}

// doRestore 读清单文件执行（提权子进程用）。
func doRestore(planFile string) (string, error) {
	b, err := os.ReadFile(planFile)
	if err != nil {
		return "", errors.New("读取恢复清单失败：" + err.Error())
	}
	var items []restoreItem
	if err := json.Unmarshal(b, &items); err != nil {
		return "", errors.New("恢复清单格式错误")
	}
	return restoreItems(items)
}

// restoreItems 依次执行；某一项失败不影响其他项，最后汇总失败原因。
func restoreItems(items []restoreItem) (string, error) {
	// 先还原配置、删工具，再退网、卸载
	order := map[string]int{itemBoxConfig: 0, itemProdConfig: 0, itemTool: 1, itemLeave: 2, itemZtRemove: 3, itemBoxRemove: 4}
	sort.SliceStable(items, func(i, j int) bool { return order[items[i].Kind] < order[items[j].Kind] })

	var fails []string
	for _, it := range items {
		var e error
		switch it.Kind {
		case itemBoxConfig:
			e = restoreConfig(it.Path, true)
		case itemProdConfig:
			e = restoreConfig(it.Path, false)
		case itemTool:
			e = removeTool(it.Path)
		case itemLeave:
			out := winsys.RunZeroTierCli("leave", lockNetwork)
			if !strings.Contains(strings.ToLower(out), "ok") {
				e = errors.New("退出网络失败：" + strings.TrimSpace(out))
			}
		case itemZtRemove:
			e = uninstallZeroTier()
		case itemBoxRemove:
			e = uninstallBox()
		default:
			continue
		}
		if e != nil {
			fails = append(fails, e.Error())
		}
	}
	if len(fails) > 0 {
		return "", errors.New("部分项目未恢复：" + strings.Join(fails, "；"))
	}
	return "已恢复", nil
}

// ---------------------------------------------------------------------------
// 还原 jencli.ini
// ---------------------------------------------------------------------------

type iniKey struct{ sec, key string }

var (
	keyLoadNet = iniKey{"ComponentUrl", "LoadNetUrl"}
	// 盒子修复改了 5 项，软件修复只改了前 2 项
	boxKeys  = []iniKey{keyLoadNet, {"EncryptTypeSet", "Online"}, {"EncryptTypeSet", "ZjLock"}, {"OnlineParamSet", "CheckNetLockWhenLocalLockEnabled"}, {"OnlineParamSet", "AutoSearch"}}
	prodKeys = []iniKey{keyLoadNet, {"EncryptTypeSet", "Online"}}
)

// restoreConfig 只处理仍指向锁主机的 jencli.ini：先备份当前文件，
// 再从最早一份「不指向锁主机」的 .bak 取回原值；找不到这样的备份就只清空 LoadNetUrl。
func restoreConfig(path string, box bool) error {
	if !strings.EqualFold(filepath.Base(path), "jencli.ini") {
		return fmt.Errorf("%s 不是 jencli.ini，已跳过", path)
	}
	doc, err := inidoc.Load(path)
	if err != nil {
		return fmt.Errorf("读取 %s 失败：%v", path, err)
	}
	if cur, _ := doc.Get(keyLoadNet.sec, keyLoadNet.key); !pointsToLock(cur) {
		return nil
	}
	keys := prodKeys
	if box {
		keys = boxKeys
	}
	orig := originalBackup(path)
	if orig != nil {
		for _, k := range keys {
			if v, ok := orig.Get(k.sec, k.key); ok {
				doc.Set(k.sec, k.key, v)
			} else if k == keyLoadNet {
				doc.Set(k.sec, k.key, "")
			}
		}
	} else {
		doc.Set(keyLoadNet.sec, keyLoadNet.key, "")
	}

	bak := path + "." + time.Now().Format("20060102_150405") + ".bak"
	if raw, err := os.ReadFile(path); err != nil {
		return fmt.Errorf("备份 %s 失败：%v", path, err)
	} else if err := os.WriteFile(bak, raw, 0o644); err != nil {
		return fmt.Errorf("备份 %s 失败：%v", path, err)
	}
	tmp := path + ".tmp"
	if err := doc.WriteFile(tmp); err != nil {
		return fmt.Errorf("写 %s 失败：%v", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		if err2 := os.Remove(path); err2 != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("替换 %s 失败：%v", path, err2)
		}
		if err := os.Rename(tmp, path); err != nil {
			return fmt.Errorf("替换 %s 失败（原文件备份在 %s）：%v", path, bak, err)
		}
	}
	return nil
}

// originalBackup 同目录 jencli.ini.<时间>.bak 里最早一份不指向锁主机的，即助手改之前的原样。
func originalBackup(path string) *inidoc.Document {
	baks, _ := filepath.Glob(path + ".*.bak")
	sort.Strings(baks) // 文件名带 20060102_150405，按名排序即按时间
	for _, b := range baks {
		d, err := inidoc.Load(b)
		if err != nil {
			continue
		}
		if v, _ := d.Get(keyLoadNet.sec, keyLoadNet.key); !pointsToLock(v) {
			return d
		}
	}
	return nil
}

func pointsToLock(loadNetURL string) bool {
	u, err := url.Parse(strings.TrimSpace(loadNetURL))
	return err == nil && strings.EqualFold(u.Hostname(), lockHost)
}

// ---------------------------------------------------------------------------
// 删除与卸载
// ---------------------------------------------------------------------------

func removeTool(path string) error {
	if !strings.EqualFold(filepath.Base(path), prodlock.ConfigToolName) {
		return fmt.Errorf("%s 不是配置程序，已跳过", path)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除 %s 失败：%v", path, err)
	}
	return nil
}

type uninstallEntry struct {
	keyPath string
	subKey  string
	command string
}

// findUninstall 在卸载表里按显示名找一项。
func findUninstall(match func(name string) bool) *uninstallEntry {
	for _, root := range []string{
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
	} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, root, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, sub := range subs {
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, root+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			name, _, _ := sk.GetStringValue("DisplayName")
			cmd, _, _ := sk.GetStringValue("UninstallString")
			sk.Close()
			if match(name) {
				return &uninstallEntry{keyPath: root + `\` + sub, subKey: sub, command: cmd}
			}
		}
	}
	return nil
}

func uninstallGone(e *uninstallEntry) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, e.keyPath, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	k.Close()
	return false
}

func uninstallZeroTier() error {
	e := findUninstall(func(n string) bool { return strings.HasPrefix(strings.ToLower(n), "zerotier one") })
	if e == nil {
		return nil
	}
	if !strings.HasPrefix(e.subKey, "{") {
		return errors.New("找不到 ZeroTier 的卸载信息，请在「设置-应用」里手动卸载")
	}
	out, err := winsys.RunHidden(8*time.Minute, "msiexec", "/x", e.subKey, "/qn", "/norestart")
	if !uninstallGone(e) {
		return fmt.Errorf("卸载 ZeroTier 失败：%s", firstNonEmptyStr(out, errString(err)))
	}
	return nil
}

func uninstallBox() error {
	e := findUninstall(func(n string) bool { return (pmpath.Product{Name: n}).IsBox() })
	if e == nil {
		return nil
	}
	exe := strings.Trim(strings.TrimSpace(e.command), `"`)
	if i := strings.Index(strings.ToLower(exe), ".exe"); i >= 0 {
		exe = strings.Trim(exe[:i+4], `"`)
	}
	if !fileExistsPlain(exe) {
		return errors.New("找不到品茗盒子的卸载程序，请在「设置-应用」里手动卸载")
	}
	_, _ = winsys.RunHidden(10*time.Minute, exe, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
	// Inno 卸载程序会把自己复制到临时目录再跑，主进程很快退出，等卸载表这项消失
	deadline := time.Now().Add(10 * time.Minute)
	for !uninstallGone(e) {
		if time.Now().After(deadline) {
			return errors.New("卸载品茗盒子超时，请在「设置-应用」里确认")
		}
		time.Sleep(3 * time.Second)
	}
	return nil
}

func fileExistsPlain(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func firstNonEmptyStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return b
}

func errString(err error) string {
	if err == nil {
		return "未知原因"
	}
	return err.Error()
}
