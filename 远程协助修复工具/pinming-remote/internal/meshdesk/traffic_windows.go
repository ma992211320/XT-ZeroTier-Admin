package meshdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pinming-remote/internal/meshclash"
	"pinming-remote/internal/meshtraffic"
)

type programTrafficMonitor struct {
	mu   sync.Mutex
	view meshtraffic.View
}

func trafficRequestPath() string { return filepath.Join(dataDir(), "program-traffic-request") }
func trafficStatusPath() string  { return filepath.Join(dataDir(), "program-traffic.json") }

// The background watcher always samples in memory. Detailed snapshots are
// written only while the page requests them, keeping idle disk writes bounded.
func (a *App) ProgramTraffic() meshtraffic.View {
	now := time.Now()
	request, err := os.Stat(trafficRequestPath())
	if err != nil || now.Sub(request.ModTime()) >= 2*time.Second || now.Before(request.ModTime()) {
		_ = os.MkdirAll(dataDir(), 0700)
		_ = os.WriteFile(trafficRequestPath(), []byte(now.Format(time.RFC3339Nano)), 0600)
	}
	var view meshtraffic.View
	if raw, err := os.ReadFile(trafficStatusPath()); err == nil && json.Unmarshal(raw, &view) == nil {
		updated, err := time.Parse(time.RFC3339, view.UpdatedAt)
		if err == nil && now.Sub(updated) >= -time.Second && now.Sub(updated) < 5*time.Second {
			return view
		}
	}
	return meshtraffic.View{Message: "正在读取后台程序流量…", Programs: []meshtraffic.Program{}}
}

func (m *programTrafficMonitor) snapshot() meshtraffic.View {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view
}

func (m *programTrafficMonitor) run(ctx context.Context) {
	var tracker meshtraffic.Tracker
	var client *meshclash.Client
	var sourceID, sourceName, mode string
	var checked time.Time
	closeClient := func() {
		if client != nil {
			client.HTTP.CloseIdleConnections()
			client = nil
		}
	}
	defer closeClient()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		status := loadStatus()
		message := ""
		if !status.Active {
			closeClient()
			message = "连接出口后可查看程序流量。"
		} else if status.Mode == "global" {
			closeClient()
			message = "当前全局路由模式没有程序明细。切换智能分流，或开启 DNS 防护后可查看。"
		} else if client == nil || mode != status.Mode || time.Since(checked) >= 5*time.Second {
			closeClient()
			checked, mode = time.Now(), status.Mode
			var err error
			client, sourceID, sourceName, err = programTrafficClient(status)
			if err != nil {
				message = "暂时无法读取程序流量，正在重试。"
			}
		}
		view := meshtraffic.View{Message: message, UpdatedAt: time.Now().Format(time.RFC3339), Programs: []meshtraffic.Program{}}
		if client != nil {
			requestContext, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			snapshot, err := client.Connections(requestContext)
			cancel()
			if err == nil {
				view = tracker.Update(sourceID, sourceName, snapshot, time.Now())
			} else {
				closeClient()
				view.Message = "程序明细暂时不可用，正在重新连接。"
			}
		}
		m.mu.Lock()
		m.view = view
		m.mu.Unlock()
		if request, err := os.Stat(trafficRequestPath()); err == nil {
			age := time.Since(request.ModTime())
			if age >= 0 && age < 5*time.Second {
				writeJSON(trafficStatusPath(), view)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func programTrafficClient(status routeStatus) (*meshclash.Client, string, string, error) {
	if status.Mode == "clash" {
		process := clashRunningProcess()
		owner := (&App{}).ClashCoordinationStatus()
		if process.PID == 0 || owner.Owner != "clash" || owner.CorePID != process.PID || !freshStatus(owner.UpdatedAt) {
			return nil, "", "", fmt.Errorf("Clash 接管状态尚未确认")
		}
		journal, _ := meshclash.Load(clashJournalPath())
		local, _, err := discoverClashDetailed(process, journal)
		if err != nil || local == nil || local.client == nil {
			return nil, "", "", fmt.Errorf("Clash 管理接口不可用")
		}
		return local.client, fmt.Sprintf("clash/%d", process.PID), "Clash Verge", nil
	}
	return xtProgramTrafficClient(coreExe(), filepath.Join(coreHome(), "config.yaml"))
}

func xtProgramTrafficClient(executable, configPath string) (*meshclash.Client, string, string, error) {
	// Use only this installation's core and its fixed loopback controller.
	// The transport verifies the current owner before sending its secret.
	processes, err := runningProcesses()
	if err != nil {
		return nil, "", "", err
	}
	var pid uint32
	for _, process := range processes {
		if strings.EqualFold(filepath.Clean(process.Path), filepath.Clean(executable)) {
			ports, err := tcpListeners(process.PID)
			if err == nil && ports[19190] {
				pid = process.PID
				break
			}
		}
	}
	if pid == 0 {
		return nil, "", "", fmt.Errorf("XT 内核尚未运行")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, "", "", err
	}
	endpoints, err := meshclash.Endpoints(raw)
	if err != nil {
		return nil, "", "", err
	}
	for _, endpoint := range endpoints {
		if endpoint.Pipe == "" && endpoint.Address == coreController && endpoint.Secret != "" {
			return clashControlClient(endpoint, pid), fmt.Sprintf("xt/%d", pid), "XT", nil
		}
	}
	return nil, "", "", fmt.Errorf("XT 管理接口尚未就绪")
}
