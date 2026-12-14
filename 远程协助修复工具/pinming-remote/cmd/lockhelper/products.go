package main

// 本机品茗软件：检测是否已装、网络锁配置是否指向锁主机；可一键修复、下载官方配置程序、打开软件。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/boxsetup"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pminstall"
	"pinming-remote/internal/pmpath"
	"pinming-remote/internal/prodlock"
	"pinming-remote/internal/update"
)

func prodExpected() prodlock.Expected { return prodlock.Expected{Host: lockHost, Port: lockPort} }

// BoxInstall 一键下载安装品茗盒子+（安装包较大，进度走 box:progress；会弹一次 UAC）。
func (a *App) BoxInstall() string {
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "box:progress", map[string]int64{"done": done, "total": total})
	}
	before := boxsetup.Query("")
	_, err := boxsetup.Install(apiBase, "", progress)
	// 原来没装盒子、现在装上了，才算本助手装的（一键恢复时才卸载）
	if !before.Installed && before.BoxProduct == "" && pmpath.InstalledBox() != nil {
		a.editState(func(s *installState) { s.Box = true })
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// lockSoftIDs 品茗网络锁（PMS-N00001）授权里有的软件编号，见 internal/softmap/softid-map.json：
// 算量、钢筋、结算计价、总承包计价、算量平台、验工计价、我材助手新版、精算审核、钢筋-老、算量-老、胜算概算、胜算预算浙江。
var lockSoftIDs = map[int]bool{960: true, 961: true, 772: true, 706: true, 363: true, 357: true, 261: true, 19: true, 4: true, 3: true, 2: true, 1: true}

// 读不到软件编号时按名称判断，对应上面的授权模块。
var lockNameWords = []string{"算量", "钢筋", "计价", "土建", "计量", "我材", "精算", "胜算", "概算"}

// lockCovered 该软件在网络锁授权里，开通后自动修复；不在的只列出，不自动改。
func lockCovered(r prodlock.Report) bool {
	if r.SoftwareID > 0 {
		return lockSoftIDs[r.SoftwareID]
	}
	for _, w := range lockNameWords {
		if strings.Contains(r.Name, w) {
			return true
		}
	}
	return false
}

// productItem 给前端的检测结果，多一个是否在锁授权内。
type productItem struct {
	prodlock.Report
	LockCovered bool `json:"lockCovered"`
}

// Products 检测已安装的品茗软件，并逐个检查其网络锁配置。
func (a *App) Products() []productItem {
	r := pminstall.Inspect(context.Background(), pminstall.Options{ScanTimeout: 12 * time.Second})
	a.mu.Lock()
	a.products = r.Products
	a.mu.Unlock()
	list := make([]prodlock.Product, 0, len(r.Products))
	for _, p := range r.Products {
		if pminstall.CanLaunch(p.Status) {
			list = append(list, prodlock.Product{ProductKey: p.ProductKey, Name: p.Name, ExePath: p.ExePath})
		}
	}
	reports := prodlock.InspectAll(list, prodExpected(), prodlock.AuthContext{}, 3*time.Second)
	items := make([]productItem, 0, len(reports))
	for _, r := range reports {
		items = append(items, productItem{Report: r, LockCovered: lockCovered(r)})
	}
	return items
}

// known 只接受最近一次检测到的主程序路径，前端传别的路径一律拒绝。
func (a *App) known(exe string) (pminstall.InstalledPMSoftware, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.products {
		if strings.EqualFold(p.ExePath, exe) && pminstall.CanLaunch(p.Status) {
			return p, true
		}
	}
	return pminstall.InstalledPMSoftware{}, false
}

func (a *App) lockOptions(p pminstall.InstalledPMSoftware) prodlock.Options {
	return prodlock.Options{ExePath: p.ExePath, Name: p.Name, ProductKey: p.ProductKey, Expected: prodExpected()}
}

// ProductRepair 备份后只改该软件目录 jencli.ini 的锁主机相关键；权限不足时弹 UAC。
func (a *App) ProductRepair(exe string) string {
	p, ok := a.known(exe)
	if !ok {
		return "请先重新检测软件"
	}
	_, err := prodlock.Repair(a.lockOptions(p))
	if err != nil && isDenied(err) && !elevate.IsElevated() {
		res, e2 := elevate.Run(prodlock.TaskRepair, []string{p.ExePath, lockHost, strconv.Itoa(lockPort)}, 2*time.Minute)
		if e2 != nil {
			return e2.Error()
		}
		if !res.Ok {
			return res.Message
		}
		return ""
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// ProductConfigTool 该软件目录缺官方配置程序时从本站下载、复制过去再启动。
func (a *App) ProductConfigTool(exe string) string {
	p, ok := a.known(exe)
	if !ok {
		return "请先重新检测软件"
	}
	dir := prodlock.ProductDir(p.ExePath)
	if dir == "" {
		return "主程序路径无效"
	}
	if t := prodlock.ExistingConfigTool(p.ExePath); t != "" {
		if _, err := prodlock.LaunchableConfigTool(dir, t); err != nil {
			return err.Error()
		}
		return startExe(t)
	}
	info, err := update.CheckLockConfigTool(apiBase, 8*time.Second)
	if err != nil {
		return "查询配置程序失败：" + err.Error()
	}
	if info == nil {
		return "服务器暂未提供「" + prodlock.ConfigToolName + "」"
	}
	cacheDir := filepath.Join(dataDir(), "tools")
	src := filepath.Join(cacheDir, prodlock.ConfigToolName)
	if !fileHashOK(src, info.SHA256) {
		progress := func(done, total int64) {
			runtime.EventsEmit(a.ctx, "tool:progress", map[string]int64{"done": done, "total": total})
		}
		got, derr := update.Download(info, cacheDir, 5*time.Minute, progress)
		if derr != nil {
			return "下载配置程序失败：" + derr.Error()
		}
		if !strings.EqualFold(filepath.Base(got), prodlock.ConfigToolName) {
			_ = os.Remove(src)
			if err := os.Rename(got, src); err != nil {
				return "保存配置程序失败：" + err.Error()
			}
		}
	}
	dest, err := prodlock.PlaceConfigTool(dir, src)
	if err != nil {
		return "复制配置程序失败：" + err.Error()
	}
	// 软件目录原来没有、是本助手放进去的，一键恢复时删掉
	a.editState(func(s *installState) {
		for _, t := range s.Tools {
			if strings.EqualFold(t, dest) {
				return
			}
		}
		s.Tools = append(s.Tools, dest)
	})
	if _, err := prodlock.LaunchableConfigTool(dir, dest); err != nil {
		return err.Error()
	}
	return startExe(dest)
}

// Launch 打开已检测到的品茗软件。
func (a *App) Launch(exe string) string {
	p, ok := a.known(exe)
	if !ok {
		return "请先重新检测软件"
	}
	return startExe(p.ExePath)
}

func fileHashOK(path, want string) bool {
	if want == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want)
}
