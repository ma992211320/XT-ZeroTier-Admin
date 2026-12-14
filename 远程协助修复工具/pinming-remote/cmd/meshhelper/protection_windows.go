package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshguard"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/meshtunaddr"
)

type protectionStatus struct {
	Owner           string                       `json:"owner,omitempty"`
	Version         string                       `json:"version,omitempty"`
	WatchPID        int                          `json:"watchPID,omitempty"`
	Executable      string                       `json:"executable,omitempty"`
	DNSServer       string                       `json:"dnsServer,omitempty"`
	DNSBlocked      bool                         `json:"dnsBlocked"`
	DNSRequested    bool                         `json:"dnsRequested"`
	DNSReady        bool                         `json:"dnsReady"`
	DNSManaged      bool                         `json:"dnsManaged"`
	BrowserPolicies bool                         `json:"browserPolicies"`
	Applications    []meshrule.ApplicationPolicy `json:"applications,omitempty"`
	Enabled         bool                         `json:"enabled"`
	Armed           bool                         `json:"armed"`
	Error           string                       `json:"error"`
	UpdatedAt       string                       `json:"updatedAt"`
}

func desiredProtectionSettings() (meshrule.Settings, error) {
	settings := loadRuleSettings()
	raw, readErr := os.ReadFile(rulesPath())
	if readErr == nil {
		if e := json.Unmarshal(raw, &settings); e != nil {
			return settings, fmt.Errorf("应用策略文件损坏，保留现有阻断：%w", e)
		}
	} else if !os.IsNotExist(readErr) {
		return settings, readErr
	} else {
		var old protectionStatus
		if b, e := os.ReadFile(filepath.Join(dataDir(), "protection-status.json")); e == nil {
			_ = json.Unmarshal(b, &old)
		}
		_, recoveryErr := os.Stat(filepath.Join(dataDir(), "dns-recovery.json"))
		if old.Enabled || old.DNSManaged || old.DNSRequested || recoveryErr == nil {
			return settings, fmt.Errorf("应用策略文件缺失，保留现有阻断；请在界面重新保存策略")
		}
	}

	if err := meshrule.ValidateApplications(settings.Applications); err != nil {
		return settings, err
	}
	return settings, nil
}

func (p *winPlatform) syncProtection() error {
	settings, err := desiredProtectionSettings()
	if err != nil {
		return err
	}
	desiredApps, _ := json.Marshal(settings.Applications)
	manageDNS := dnsProtectionEnabled(settings)
	var tun uint64
	var tunErr error
	if p.core.running() && bytes.Equal(desiredApps, p.guardApplications) {
		tun, tunErr = readyTUN(p.core.fakeIPRange)
	}
	if !p.core.running() {
		p.dnsCoreReady = false
	}
	if !manageDNS {
		if err := syncDNSProtection(false); err != nil {
			return err
		}
	}
	rules, err := meshguard.PlanWithDNS(settings.Applications, tun, manageDNS)
	rules = meshguard.WithDNSBypass(rules, p.clashBypassPath)
	if err == nil {
		signature, _ := json.Marshal(rules)
		// Reapply periodically: external removal must not leave a stale "armed" state.
		if !bytes.Equal(signature, p.guardSignature) || time.Since(p.guardChecked) >= 30*time.Second {
			err = meshguard.Apply(rules)
		}
		if err == nil {
			p.guardSignature, p.guardChecked = signature, time.Now()
		}
	}
	configured := false
	resolver := ""
	if err == nil && manageDNS && p.dnsCoreReady && p.core.running() && tun != 0 && tunErr == nil {
		resolver, err = meshtunaddr.DNSPeer(p.core.fakeIPRange)
		if err == nil {
			err = syncDNSProtectionAt(true, resolver)
			configured = err == nil
		}
	}
	if err == nil && tunErr != nil && manageDNS {
		err = fmt.Errorf("%w；已重新安装全阻断规则", tunErr)
	}
	st := protectionStatus{Owner: "xt", DNSServer: resolver, DNSBlocked: manageDNS && err == nil, DNSRequested: manageDNS, DNSReady: configured && p.dnsCoreReady && p.core.running() && err == nil, DNSManaged: configured, BrowserPolicies: configured, Applications: settings.Applications, Enabled: len(settings.Applications) > 0, Armed: err == nil && len(settings.Applications) > 0, UpdatedAt: time.Now().Format(time.RFC3339)}
	if err != nil {
		st.Error = err.Error()
	}
	saveProtectionStatus(st)
	return err
}

// SaveApplicationPolicies only writes desired configuration. The privileged
// watcher reports successful WFP installation separately; save != protection.
func (a *App) SaveApplicationPolicies(raw string) string {
	var apps []meshrule.ApplicationPolicy
	if err := json.Unmarshal([]byte(raw), &apps); err != nil {
		return "应用策略格式错误"
	}
	if err := meshrule.ValidateApplications(apps); err != nil {
		return err.Error()
	}
	for appIndex, app := range apps {
		for pathIndex, path := range app.Paths {
			info, err := os.Stat(path)
			if err != nil || info.IsDir() {
				return "程序位置已变化或不可读取，请重新检测程序：" + path
			}
			canonical, e := filepath.EvalSymlinks(path)
			if e != nil {
				return "无法确认程序实际路径：" + e.Error()
			}
			apps[appIndex].Paths[pathIndex] = canonical
		}
	}
	if err := meshrule.ValidateApplications(apps); err != nil {
		return err.Error()
	}
	st := loadRuleSettings()
	st.Applications = apps
	if len(apps) > 0 {
		if st.Mode != meshrule.ModeApps {
			st.AppPreviousMode = st.Mode
		}
		st.Mode = meshrule.ModeApps
	} else if st.Mode == meshrule.ModeApps {
		st.Mode = st.AppPreviousMode
		if st.Mode != meshrule.ModeGlobal && st.Mode != meshrule.ModeSmart && st.Mode != meshrule.ModeList {
			st.Mode = meshrule.ModeGlobal
		}
	}
	if err := saveRuleSettings(st); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}

func saveRuleSettings(st meshrule.Settings) error {
	if err := os.MkdirAll(dataDir(), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := rulesPath() + ".new"
	if err = os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, rulesPath())
}

func (a *App) ApplicationProtectionStatus() protectionStatus {
	var st protectionStatus
	if b, err := os.ReadFile(filepath.Join(dataDir(), "protection-status.json")); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveProtectionStatus(st protectionStatus) {
	st.Version, st.WatchPID = AppVersion, os.Getpid()
	st.Executable, _ = os.Executable()
	writeJSON(filepath.Join(dataDir(), "protection-status.json"), st)
}

// Routing records are emitted by mihomo for each connection at info level,
// including short-lived connections missed by periodic /connections polling.
func (a *App) ApplicationRuleHits() string {
	f, err := os.Open(filepath.Join(coreHome(), "core.log"))
	if err != nil {
		return "暂无连接记录"
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err.Error()
	}
	offset := info.Size() - 128*1024
	if offset < 0 {
		offset = 0
	}
	_, _ = f.Seek(offset, 0)
	b := make([]byte, 128*1024)
	n, _ := f.Read(b)
	lines := strings.Split(string(b[:n]), "\n")
	if offset > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	var hits []string
	for _, line := range lines {
		if strings.Contains(line, "[TCP]") || strings.Contains(line, "[UDP]") || strings.Contains(line, "XT_POLICY ") {
			hits = append(hits, line)
		}
	}
	if len(hits) > 100 {
		hits = hits[len(hits)-100:]
	}
	return strings.Join(hits, "\n")
}

func (p *winPlatform) protectionFailure(err error) {
	p.StopCore()
	_, _ = p.SetGlobal(nil, time.Now().Format("2006-01-02 15:04:05"))
	p.WriteStatus(meshagent.Status{Protected: len(loadRuleSettings().Applications) > 0, Error: fmt.Sprintf("网络保护未就绪，未启动出口：%v", err), UpdatedAt: time.Now().Format(time.RFC3339)})
	var st protectionStatus
	if b, e := os.ReadFile(filepath.Join(dataDir(), "protection-status.json")); e == nil {
		_ = json.Unmarshal(b, &st)
	}
	st.Error, st.Armed, st.UpdatedAt = err.Error(), false, time.Now().Format(time.RFC3339)
	saveProtectionStatus(st)
	p.Log("应用保护失败：" + err.Error())
}
