package meshdesk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/meshclash"
	"pinming-remote/internal/meshtimezone"
	"pinming-remote/internal/meshwake"
)

type timeZoneStatus struct {
	Enabled         bool               `json:"enabled"`
	Current         meshtimezone.State `json:"current"`
	IP              string             `json:"ip,omitempty"`
	Owner           string             `json:"owner,omitempty"`
	Source          string             `json:"source,omitempty"`
	ObservedAt      string             `json:"observedAt,omitempty"`
	Country         string             `json:"country,omitempty"`
	IANA            string             `json:"iana,omitempty"`
	Gateway         string             `json:"gateway,omitempty"`
	State           string             `json:"state"`
	Detail          string             `json:"detail"`
	LanguageEnabled bool               `json:"languageEnabled"`
	LanguageDetail  string             `json:"languageDetail,omitempty"`
	BrowserLanguage string             `json:"browserLanguage,omitempty"`
	BrowserDetail   string             `json:"browserDetail,omitempty"`
	ReloginNotice   string             `json:"reloginNotice,omitempty"`
	UpdatedAt       string             `json:"updatedAt"`
}

func withLocaleLock(change func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	name, _ := windows.UTF16PtrFromString(`Global\XTMeshTimeZoneState`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	defer windows.CloseHandle(h)
	result, err := windows.WaitForSingleObject(h, 10000)
	if err != nil {
		return err
	}
	if result != windows.WAIT_OBJECT_0 && result != windows.WAIT_ABANDONED {
		return fmt.Errorf("等待 Windows 语言和时区设置超时")
	}
	defer windows.ReleaseMutex(h)
	return change()
}

func syncManagedTimeZone(target *meshtimezone.State) error {
	return withLocaleLock(func() error {
		m := meshtimezone.Manager{System: meshtimezone.WindowsSystem{}, Store: meshtimezone.FileStore{Path: filepath.Join(dataDir(), "timezone-recovery.json")}}
		if target == nil {
			return m.Restore()
		}
		return m.Ensure(*target)
	})
}

var exitLanguages = map[string]string{"US": "en-US", "KR": "ko-KR", "JP": "ja-JP", "SG": "en-GB"}

type displayLanguageChange struct {
	meshtimezone.WindowsDisplayLanguage
	changed bool
}

func (s *displayLanguageChange) Set(state meshtimezone.State) error {
	err := s.WindowsDisplayLanguage.Set(state)
	s.changed = err == nil
	return err
}

func syncManagedLanguage(tag string) (bool, error) {
	system := &displayLanguageChange{}
	err := withLocaleLock(func() error {
		manager := meshtimezone.Manager{System: system, Store: meshtimezone.FileStore{Path: filepath.Join(dataDir(), "language-recovery.json")},
			Allow: allowedExitLanguage}
		if tag == "" {
			return manager.Restore()
		}
		if err := system.Available(tag); err != nil {
			return err
		}
		return manager.Ensure(meshtimezone.State{ID: tag})
	})
	return system.changed, err
}

func restoreExitLocale() error {
	_, err := syncManagedLanguage("")
	return errors.Join(syncManagedTimeZone(nil), err)
}

func (a *App) SaveExitTimeZoneFollow(enabled, language bool, browser string) string {
	if browser != "" && browser != "chrome" && browser != "edge" {
		return "请选择 Chrome 或 Microsoft Edge"
	}
	st := loadRuleSettings()
	if raw, err := os.ReadFile(rulesPath()); err == nil {
		if err = json.Unmarshal(raw, &st); err != nil {
			return "设置文件损坏，未修改时区开关"
		}
	} else if !os.IsNotExist(err) {
		return err.Error()
	}
	st.FollowExitTimeZone = enabled
	st.FollowExitLanguage = enabled && language
	st.FollowBrowserLanguage = ""
	if enabled {
		st.FollowBrowserLanguage = browser
	}
	if err := saveRuleSettings(st); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}
func (a *App) ExitTimeZoneStatus() timeZoneStatus {
	var st timeZoneStatus
	if raw, err := os.ReadFile(filepath.Join(dataDir(), "timezone-status.json")); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

func (p *winPlatform) restoreWindowsLanguage() error {
	changed, err := syncManagedLanguage("")
	if err == nil {
		if changed {
			p.localeReloginNotice = "原 Windows 显示语言已恢复。请保存工作，注销 Windows 后重新登录。"
		} else if p.exitLanguageApplied != "" {
			p.localeReloginNotice = ""
		}
		p.exitLanguageApplied = ""
	}
	return err
}

func (p *winPlatform) syncExitTimeZone(request []byte) {
	settings := loadRuleSettings()
	result := timeZoneStatus{Enabled: settings.FollowExitTimeZone, State: "unknown", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	defer func() {
		result.ReloginNotice = p.localeReloginNotice
		result.BrowserDetail = p.browserLocaleStatus(result.BrowserDetail)
		if current, err := (meshtimezone.WindowsSystem{}).Current(); err == nil {
			result.Current = current
		}
		writeJSON(filepath.Join(dataDir(), "timezone-status.json"), result)
	}()
	if raw, err := os.ReadFile(rulesPath()); err == nil {
		if err = json.Unmarshal(raw, &settings); err != nil {
			result.State = "error"
			result.Detail = "设置文件损坏，保留当前时区和恢复记录"
			return
		}
	} else if !os.IsNotExist(err) {
		result.State = "error"
		result.Detail = "无法读取设置，保留当前时区：" + err.Error()
		return
	} else if _, err = os.Stat(filepath.Join(dataDir(), "timezone-recovery.json")); err == nil {
		result.State = "error"
		result.Detail = "设置文件缺失但存在时区恢复记录；请重新保存开关，未自动恢复或改写时区"
		return
	}
	result.Enabled = settings.FollowExitTimeZone
	result.LanguageEnabled = settings.FollowExitTimeZone && settings.FollowExitLanguage
	result.BrowserLanguage = settings.FollowBrowserLanguage
	if !settings.FollowExitTimeZone {
		result.BrowserLanguage = ""
		result.BrowserDetail = p.applyBrowserLanguage("", "")
		if err := errors.Join(syncManagedTimeZone(nil), p.restoreWindowsLanguage()); err != nil {
			result.State = "error"
			result.Detail = "恢复原时区失败，记录已保留：" + err.Error()
			return
		}
		result.State = "disabled"
		result.Detail = "原时区和显示语言设置已恢复"
		return
	}
	if !settings.FollowExitLanguage {
		if err := p.restoreWindowsLanguage(); err != nil {
			result.LanguageDetail = "显示语言恢复失败：" + err.Error()
		}
	}
	if settings.FollowBrowserLanguage == "" {
		result.BrowserDetail = p.applyBrowserLanguage("", "")
	}
	st := loadStatus()
	if st.Direct && freshStatus(st.UpdatedAt) && bytes.Equal(request, meshwake.Snapshot(kickPath())) {
		result.BrowserDetail = p.applyBrowserLanguage("", "")
		if err := errors.Join(syncManagedTimeZone(nil), p.restoreWindowsLanguage()); err != nil {
			result.State = "error"
			result.Detail = "直连恢复设置失败：" + err.Error()
			return
		}
		result.State = "direct"
		result.Detail = "直连已恢复原时区和 Windows 显示语言设置。"
		return
	}
	if !bytes.Equal(request, meshwake.Snapshot(kickPath())) || !st.Active || !freshStatus(st.UpdatedAt) || st.Mode == "handoff" {
		result.Detail = "当前联网出口尚未确认就绪，保留当前时区"
		return
	}
	result.Gateway = st.Gateway
	result.Owner = "xt"
	if st.Mode == "clash" {
		result.Owner = "clash"
	}
	// Check every round: Clash may change its upstream without changing the local
	// proxy port, gateway or process. Never reuse the previous node's country.
	client, connectionKey, err := p.timeZoneClient(st)
	if err != nil {
		result.Detail = err.Error()
		return
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	observed, err := meshtimezone.Observe(ctx, client)
	if err != nil {
		result.State = "locating"
		result.Detail = err.Error()
		return
	}
	if observed.Country == "US" {
		cached := p.exitTimeZoneGeo
		maxAge := 15 * time.Minute
		if p.exitTimeZoneGeoErr != nil {
			maxAge = time.Minute
		}
		if cached.IP == observed.IP && cached.Country == observed.Country && time.Since(p.exitTimeZoneGeoAt) < maxAge {
			observed.IANA, observed.Source = cached.IANA, cached.Source
			err = p.exitTimeZoneGeoErr
		} else {
			observed, err = meshtimezone.Locate(ctx, client, observed)
			p.exitTimeZoneGeo, p.exitTimeZoneGeoAt, p.exitTimeZoneGeoErr = observed, time.Now(), err
		}
	}
	after := loadStatus()
	if !sameTimeZoneRoute(st, after) || !bytes.Equal(request, meshwake.Snapshot(kickPath())) {
		result.Detail = "检测期间网络出口发生变化，结果已作废，等待重新检测"
		return
	}
	if st.Mode == "clash" {
		current := clashRunningProcess()
		if strconv.FormatUint(uint64(current.PID), 10) != connectionKey {
			result.Detail = "检测期间 Clash 实例发生变化，等待重新检测"
			return
		}
	}
	result.IP, result.Country, result.Source = observed.IP, observed.Country, observed.Source
	result.ObservedAt = observed.ObservedAt.Format(time.RFC3339)
	// Check the user's preference again: they may have disabled follow while the
	// IP request was in flight. Disabling must not be followed by a late rewrite.
	currentSettings, settingsErr := desiredProtectionSettings()
	if settingsErr != nil || !currentSettings.FollowExitTimeZone {
		result.Detail = "时区跟随设置已变化，未应用本次检测结果"
		return
	}
	if !bytes.Equal(request, meshwake.Snapshot(kickPath())) {
		result.Detail = "设置或出口已变化，等待重新检测"
		return
	}
	tag := exitLanguages[result.Country]
	if currentSettings.FollowBrowserLanguage != "" {
		if tag == "" {
			result.BrowserDetail = "该出口地区暂无浏览器语言映射，保留当前设置。"
		} else {
			result.BrowserDetail = p.applyBrowserLanguage(currentSettings.FollowBrowserLanguage, tag)
		}
	}
	if err != nil {
		result.State = "locating"
		result.Detail = err.Error()
		return
	}
	target, iana, err := observed.Target()
	if err != nil {
		result.State = "unsupported"
		result.Detail = err.Error()
		return
	}
	result.IANA = iana
	if err = syncManagedTimeZone(&target); err != nil {
		result.State = "error"
		result.Detail = err.Error()
		return
	}
	result.State = "managed"
	result.Detail = "按实际公网 IP " + result.IP + "（" + result.Country + "）切换到 " + iana + "。"
	if currentSettings.FollowExitLanguage && bytes.Equal(request, meshwake.Snapshot(kickPath())) {
		if p.exitLanguageApplied != tag {
			changed, err := syncManagedLanguage(tag)
			if err != nil {
				result.LanguageDetail = "显示语言跟随未完成：" + err.Error()
				return
			}
			p.exitLanguageApplied = tag
			if changed {
				p.localeReloginNotice = "Windows 显示语言已设为 " + tag + "。请保存工作，注销 Windows 后重新登录。"
			}
		}
		result.LanguageDetail = "Windows 显示语言设为 " + tag + "。"
	}
}

func sameTimeZoneRoute(before, after routeStatus) bool {
	return after.Active && freshStatus(after.UpdatedAt) && after.Mode == before.Mode && after.Gateway == before.Gateway && after.RegionalDNSAddress == before.RegionalDNSAddress && after.RegionalDNSPort == before.RegionalDNSPort && after.NetworkID == before.NetworkID && after.Since == before.Since
}

// A background Clash process is not proof of routing ownership. Only the fresh
// effective route decides which explicitly bound connection gets measured.
func (p *winPlatform) timeZoneClient(st routeStatus) (*http.Client, string, error) {
	if st.Mode != "clash" {
		_, index, _, err := exitIface(st.Gateway, p.zeroTierRoutes.ifaces[st.NetworkID])
		if err != nil {
			return nil, "", fmt.Errorf("找不到 XT 当前出口网卡，未回退直连定位")
		}
		return exitClient(index, st), "xt", nil
	}
	process := clashRunningProcess()
	owner := (&App{}).ClashCoordinationStatus()
	if process.PID == 0 || owner.Owner != "clash" || owner.CorePID != process.PID || !freshStatus(owner.UpdatedAt) {
		return nil, "", fmt.Errorf("Clash 当前接管实例尚未确认，保留当前时区")
	}
	journal, err := meshclash.Load(clashJournalPath())
	if err != nil {
		return nil, "", err
	}
	local, _, err := discoverClashDetailed(process, journal)
	if err != nil {
		local, err = observeClashOwner(process)
	}
	if err != nil {
		return nil, "", err
	}
	if local.client != nil {
		defer local.client.HTTP.CloseIdleConnections()
	}
	port := local.config.ProxyPort()
	listeners, err := tcpListeners(process.PID)
	if err != nil || port < 1 || !listeners[port] {
		return nil, "", fmt.Errorf("未确认 Clash 本机代理端口，未回退本地网络定位")
	}
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, TLSHandshakeTimeout: 4 * time.Second, DisableKeepAlives: true}
	return &http.Client{Transport: transport, Timeout: 8 * time.Second}, strconv.FormatUint(uint64(process.PID), 10), nil
}
