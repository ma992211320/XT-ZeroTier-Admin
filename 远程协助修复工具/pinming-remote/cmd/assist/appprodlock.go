package main

// 已安装业务软件的独立网络锁配置：检测、备份修复、按需下发官方配置程序。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/model"
	"pinming-remote/internal/prodlock"
	"pinming-remote/internal/update"
)

func (a *App) prodExpected() prodlock.Expected {
	cfg := a.GetConfig()
	return prodlock.Expected{Host: cfg.HostIP, Port: cfg.LockPort}
}

func (a *App) cachedAuth() prodlock.AuthContext {
	a.lastLockMu.Lock()
	info := a.lastLockInfo
	a.lastLockMu.Unlock()
	return authFromLockInfo(info)
}

func authFromLockInfo(info *model.LockInfo) prodlock.AuthContext {
	if info == nil {
		return prodlock.AuthContext{}
	}
	ctx := prodlock.AuthContext{Known: true}
	for _, s := range info.Softwares {
		ctx.Items = append(ctx.Items, prodlock.AuthItem{
			SoftID: s.SoftID, SoftName: s.SoftName, Total: s.Total, Expire: s.Expire,
		})
	}
	return ctx
}

func (a *App) lastProducts() []prodlock.Product {
	a.installMu.Lock()
	list := a.lastInstall.Products
	a.installMu.Unlock()
	out := make([]prodlock.Product, 0, len(list))
	for _, p := range list {
		out = append(out, prodlock.Product{
			ProductKey: p.ProductKey, Name: p.Name, ExePath: p.ExePath,
		})
	}
	return out
}

func (a *App) launchStamp(exe string) (time.Time, int64) {
	a.launchMu.Lock()
	defer a.launchMu.Unlock()
	k := strings.ToUpper(strings.TrimSpace(exe))
	t := a.launchAfter[k]
	off, ok := a.launchLogOff[k]
	if !ok {
		off = -1
	}
	return t, off
}

func (a *App) rememberLaunch(exe string, when time.Time, logOff int64) {
	a.launchMu.Lock()
	defer a.launchMu.Unlock()
	if a.launchAfter == nil {
		a.launchAfter = map[string]time.Time{}
	}
	if a.launchLogOff == nil {
		a.launchLogOff = map[string]int64{}
	}
	k := strings.ToUpper(strings.TrimSpace(exe))
	a.launchAfter[k] = when
	a.launchLogOff[k] = logOff
}

func (a *App) lockOptions(exePath, name, productKey string) prodlock.Options {
	after, off := a.launchStamp(exePath)
	return prodlock.Options{
		ExePath:       exePath,
		Name:          name,
		ProductKey:    productKey,
		Expected:      a.prodExpected(),
		Auth:          a.cachedAuth(),
		LaunchAfter:   after,
		LogSizeBefore: off,
	}
}

func (a *App) findProductMeta(exePath string) (name, key string) {
	want := strings.EqualFold
	a.installMu.Lock()
	defer a.installMu.Unlock()
	for _, p := range a.lastInstall.Products {
		if want(p.ExePath, exePath) {
			return p.Name, p.ProductKey
		}
	}
	return "", ""
}

// ProductLockReports 对最近一次已安装程序列表做独立锁检测。
func (a *App) ProductLockReports() []prodlock.Report {
	products := a.lastProducts()
	if len(products) == 0 {
		_ = a.InstalledSoftware()
		products = a.lastProducts()
	}
	reports := prodlock.InspectAll(products, a.prodExpected(), a.cachedAuth(), 3*time.Second)
	for i := range reports {
		after, off := a.launchStamp(reports[i].ExePath)
		if after.IsZero() {
			continue
		}
		opt := a.lockOptions(reports[i].ExePath, reports[i].Name, reports[i].ProductKey)
		opt.SkipTCP = true
		ok := reports[i].ServerReachable
		opt.CachedReachable = &ok
		opt.LaunchAfter = after
		opt.LogSizeBefore = off
		reports[i] = prodlock.Inspect(opt)
	}
	return reports
}

// ProductLockPreview 一键修复前的确认文案。
func (a *App) ProductLockPreview(exePath string) string {
	name, key := a.findProductMeta(exePath)
	return prodlock.Preview(a.lockOptions(exePath, name, key))
}

// ProductLockRepair 备份后只改该软件目录 jencli.ini 的 LoadNetUrl 与 Online。
func (a *App) ProductLockRepair(exePath string) string {
	name, key := a.findProductMeta(exePath)
	opt := a.lockOptions(exePath, name, key)
	msg, err := prodlock.Repair(opt)
	if err != nil && isDenied(err) && !elevate.IsElevated() {
		exp := opt.Expected
		res, e2 := elevate.Run(prodlock.TaskRepair, []string{exePath, exp.Host, strconv.Itoa(exp.Port)}, 2*time.Minute)
		if e2 != nil {
			return "失败：" + e2.Error()
		}
		if !res.Ok {
			return "失败：" + res.Message
		}
		return res.Message
	}
	if err != nil {
		return "失败：" + err.Error()
	}
	return msg
}

// OpenLockConfigTool 在该软件目录启动官方配置程序；没有则从面板下载后原名复制过去。
func (a *App) OpenLockConfigTool(exePath string) string {
	if runtime.GOOS != "windows" {
		return "仅 Windows 可打开官方配置程序"
	}
	dir := prodlock.ProductDir(exePath)
	if dir == "" || !fileIsExe(exePath) {
		return "主程序路径无效"
	}
	if p := prodlock.ExistingConfigTool(exePath); p != "" {
		if _, err := prodlock.LaunchableConfigTool(dir, p); err != nil {
			return err.Error()
		}
		msg := startExe(p)
		return msg + "（已在该软件目录启动，会改同目录 jencli.ini）"
	}

	cfg := a.GetConfig()
	info, err := update.CheckLockConfigTool(cfg.ApiBase, 8*time.Second)
	if err != nil {
		return "查询配置程序失败：" + err.Error()
	}
	if info == nil {
		return "面板未发布「" + prodlock.ConfigToolName + "」。请把它放到 downloads/（不要改名），或先手动拷到该软件目录。"
	}
	cacheDir := filepath.Join(os.Getenv("APPDATA"), "PinmingRemoteAssist", "tools")
	src := filepath.Join(cacheDir, prodlock.ConfigToolName)
	if !fileHashOK(src, info.SHA256) {
		progress := func(done, total int64) {
			wailsrt.EventsEmit(a.ctx, "lockcfg:progress", map[string]int64{"done": done, "total": total})
		}
		got, derr := update.Download(info, cacheDir, 5*time.Minute, progress)
		if derr != nil {
			return "下载配置程序失败：" + derr.Error()
		}
		src = got
		if strings.ToLower(filepath.Base(src)) != strings.ToLower(prodlock.ConfigToolName) {
			renamed := filepath.Join(cacheDir, prodlock.ConfigToolName)
			_ = os.Remove(renamed)
			if err := os.Rename(src, renamed); err != nil {
				return "下载后文件名不是 " + prodlock.ConfigToolName
			}
			src = renamed
		}
	}
	if prodlock.MustNotLaunchFrom(src, cacheDir) {
		// 必须复制到产品目录再启动
	}
	dest, err := prodlock.PlaceConfigTool(dir, src)
	if err != nil {
		return "复制配置程序失败：" + err.Error()
	}
	if _, err := prodlock.LaunchableConfigTool(dir, dest); err != nil {
		return err.Error()
	}
	if prodlock.MustNotLaunchFrom(dest, cacheDir) {
		return "拒绝从缓存目录启动配置程序"
	}
	msg := startExe(dest)
	return msg + "（已复制到 " + dir + " 再启动，会改该软件目录的 jencli.ini）"
}

// LaunchAndRecheckLock 启动该软件并只根据本次启动后的日志判断学习版。
func (a *App) LaunchAndRecheckLock(exePath string) string {
	if runtime.GOOS != "windows" {
		return "仅 Windows 可启动并复查"
	}
	if !fileIsExe(exePath) {
		return "主程序不存在"
	}
	name, key := a.findProductMeta(exePath)
	opt := a.lockOptions(exePath, name, key)
	pre := prodlock.Inspect(opt)
	off := int64(0)
	if pre.LogPath != "" {
		if st, err := os.Stat(pre.LogPath); err == nil {
			off = st.Size()
		}
	}
	when := time.Now()
	msg := startExe(exePath)
	if !strings.HasPrefix(msg, "已启动") {
		return msg
	}
	a.rememberLaunch(exePath, when, off)
	time.Sleep(3 * time.Second)
	opt.LaunchAfter = when
	opt.LogSizeBefore = off
	opt.SkipTCP = true
	again := prodlock.Inspect(opt)
	if again.LearningVersionDetected {
		return msg + "。本次启动日志仍出现学习版。" + again.Diagnostic
	}
	if again.NeedRepair {
		return msg + "。已启动，配置仍需修复：" + again.Diagnostic
	}
	return msg + "。本次启动后未发现学习版。"
}

func fileHashOK(path, want string) bool {
	if want == "" || !fileIsExe(path) {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(b)
	return strings.EqualFold(hex.EncodeToString(sum[:]), want)
}
