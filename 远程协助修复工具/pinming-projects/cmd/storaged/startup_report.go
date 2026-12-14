package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/panel"
)

var startupReportsMu sync.Mutex

type pendingStartupReport struct {
	Root      string `json:"root"`
	PanelBase string `json:"panelBase"`
	panel.StoragedStartupStatus
}

func startupReportsPath() string {
	return filepath.Join(filepath.Dir(bootstrapPath()), "startup-status-pending.json")
}

func readStartupReports() ([]pendingStartupReport, error) {
	b, err := os.ReadFile(startupReportsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var reports []pendingStartupReport
	if err := json.Unmarshal(b, &reports); err != nil {
		return nil, err
	}
	return reports, nil
}

func saveStartupReports(reports []pendingStartupReport) error {
	path := startupReportsPath()
	if len(reports) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(reports)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// reportStartupStatus 在 SCM 启动过程中调用，不依赖已启动的 Runtime
// 或 meta.db。断网时保留到 ProgramData，SCM 下次自动启动时继续发送。
func reportStartupStatus(bs *Bootstrap, state, stage, reason string) {
	startupReportsMu.Lock()
	defer startupReportsMu.Unlock()
	if bs == nil {
		bs = &Bootstrap{}
	}
	if bs.AdminToken != "" {
		reason = strings.ReplaceAll(reason, bs.AdminToken, "[redacted]")
	}
	if f, err := license.Load(bs.Root); err == nil && f.RefreshToken != "" {
		reason = strings.ReplaceAll(reason, f.RefreshToken, "[redacted]")
	}
	runes := []rune(reason)
	if len(runes) > 2000 {
		reason = string(runes[:2000])
	}
	event := pendingStartupReport{Root: bs.Root, PanelBase: bs.PanelBase, StoragedStartupStatus: panel.StoragedStartupStatus{
		Version: AppVersion, State: state, Stage: stage, Reason: reason,
	}}
	reports, err := readStartupReports()
	if err != nil {
		log.Printf("读取待上报启动状态失败: %v", err)
	}
	if len(reports) == 0 || reports[len(reports)-1] != event {
		reports = append(reports, event)
	}
	// 连续离线失败只保留最近 8 个状态，避免无限增长。
	if len(reports) > 8 {
		reports = reports[len(reports)-8:]
	}
	if err := saveStartupReports(reports); err != nil {
		log.Printf("保存待上报启动状态失败（仍尝试立即上报）: %v", err)
	}
	flushStartupReportsLocked(reports)
}

func flushStartupReports() {
	if !startupReportsMu.TryLock() {
		return
	}
	defer startupReportsMu.Unlock()
	reports, err := readStartupReports()
	if err != nil {
		log.Printf("读取待上报启动状态失败: %v", err)
		return
	}
	flushStartupReportsLocked(reports)
}

func flushStartupReportsLocked(reports []pendingStartupReport) {
	for len(reports) > 0 {
		event := reports[0]
		f, err := license.Load(event.Root)
		if err == nil && (f.InstallID == "" || f.RefreshToken == "") {
			err = fmt.Errorf("缺少本机授权的安装 ID 或续票令牌")
		}
		if err == nil {
			c := panel.New(event.PanelBase)
			c.Timeout = 4 * time.Second
			err = c.ReportStoragedStartup(f.InstallID, f.RefreshToken, event.StoragedStartupStatus)
		}
		if err != nil {
			log.Printf("启动状态上报失败，已留待自动重报: %v", err)
			return
		}
		log.Printf("已向服务器上报启动状态: %s/%s", event.State, event.Stage)
		reports = reports[1:]
		if err := saveStartupReports(reports); err != nil {
			log.Printf("更新待上报状态失败: %v", err)
			return
		}
	}
}
