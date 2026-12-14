package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type updateState struct {
	Current       string `json:"current"`
	HelperVersion string `json:"helperVersion"`
	Version       string `json:"version"`
	Available     bool   `json:"available"`
	Running       bool   `json:"running"`
	Phase         string `json:"phase"`
	Progress      int    `json:"progress"`
	Notes         string `json:"notes"`
	Error         string `json:"error"`
}
type updateManager struct {
	mu                     sync.Mutex
	state                  updateState
	restart                func(string, string) error
	retryExe, retryVersion string
}

func newUpdateManager(restart func(string, string) error) *updateManager {
	return &updateManager{state: updateState{Current: AppVersion, Phase: "idle"}, restart: restart}
}
func (m *updateManager) snapshot() updateState { m.mu.Lock(); defer m.mu.Unlock(); return m.state }
func (m *updateManager) set(phase string, progress int) {
	m.mu.Lock()
	m.state.Phase = phase
	m.state.Progress = progress
	m.mu.Unlock()
}
func (m *updateManager) fail(e error) {
	m.mu.Lock()
	m.state.Running = false
	m.state.Error = e.Error()
	m.mu.Unlock()
}

func latestRelease() (releaseManifest, error) {
	key, e := base64.StdEncoding.DecodeString(updatePublicKey)
	if e != nil {
		return releaseManifest{}, e
	}
	c := updateHTTPClient(updateBase)
	defer c.CloseIdleConnections()
	return checkRelease(context.Background(), c, updateBase, ed25519.PublicKey(key))
}

func (m *updateManager) check() (updateState, error) {
	if s := m.snapshot(); s.Running {
		return s, nil
	}
	r, e := latestRelease()
	if e != nil {
		return m.snapshot(), e
	}
	help := ""
	if b, e := helperCall("GET", "/state", nil); e == nil {
		var s macState
		if json.Unmarshal(b, &s) == nil {
			help = s.Version
		}
	}
	cmp, e := compareRelease(r.Version, AppVersion)
	if e != nil {
		return m.snapshot(), e
	}
	if help != "" {
		if hc, e := compareRelease(help, r.Version); e == nil && hc > 0 {
			return m.snapshot(), errors.New("已安装的后台比更新源更新，已阻止降级")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Running {
		return m.state, nil
	}
	m.state.HelperVersion = help
	m.state.Version = r.Version
	m.state.Available = cmp > 0
	m.state.Notes = r.Notes
	return m.state, nil
}

func (m *updateManager) start() error {
	m.mu.Lock()
	if m.state.Running {
		m.mu.Unlock()
		return errors.New("更新正在进行，请等待")
	}
	if m.restart == nil {
		m.mu.Unlock()
		return errors.New("此界面无法执行重启")
	}
	m.state.Running = true
	m.state.Error = ""
	m.state.Phase = "checking"
	m.state.Progress = 0
	retry, version := m.retryExe, m.retryVersion
	m.mu.Unlock()
	go func() {
		if retry != "" {
			m.set("restarting", 100)
			if e := m.restart(retry, version); e != nil {
				m.fail(e)
			}
			return
		}
		if e := m.perform(); e != nil {
			m.fail(e)
		}
	}()
	return nil
}

func (m *updateManager) perform() error {
	r, e := latestRelease()
	if e != nil {
		return e
	}
	if cmp, e := compareRelease(r.Version, AppVersion); e != nil || cmp <= 0 {
		return errors.New("当前界面已是最新版本")
	}
	if b, e := helperCall("GET", "/state", nil); e == nil {
		var s macState
		if json.Unmarshal(b, &s) == nil {
			if cmp, e := compareRelease(s.Version, r.Version); e == nil && cmp > 0 {
				return errors.New("后台版本较新，已阻止降级")
			}
		}
	}
	m.mu.Lock()
	m.state.Version = r.Version
	m.state.Notes = r.Notes
	m.mu.Unlock()
	cache, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp(cache, "xtmesh-download-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	m.set("downloading", 0)
	c := updateHTTPClient(updateBase)
	defer c.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if e = downloadRelease(ctx, c, r, filepath.Join(dir, "release.zip"), func(n, total int64) { m.set("downloading", int(n*80/total)) }); e != nil {
		return e
	}
	m.set("verifying", 82)
	app, e := extractRelease(filepath.Join(dir, "release.zip"), filepath.Join(dir, "unpacked"), r.Version)
	if e != nil {
		return e
	}
	if executable, e := updateExecutable(app, r.Version); e != nil || executable != "XTLauncher" {
		return errors.New("正式更新包缺少 XTLauncher")
	}
	apps, e := runningAppsDir()
	if e != nil {
		return e
	}
	m.set("installing", 88)
	swap, e := prepareUserApp(app, apps, r.Version)
	if e != nil {
		return e
	}
	if e = installHelperPrivileged(appExecutable(swap.target)); e != nil {
		if re := swap.rollback(); re != nil {
			return fmt.Errorf("后台更新失败：%v；应用回滚失败：%w", e, re)
		}
		return fmt.Errorf("后台更新失败，已恢复原应用：%w", e)
	}
	swap.commit()
	m.mu.Lock()
	m.retryExe, m.retryVersion = appExecutable(swap.target), r.Version
	m.mu.Unlock()
	m.set("restarting", 100)
	if e = m.restart(appExecutable(swap.target), r.Version); e != nil {
		return fmt.Errorf("应用和后台已更新，页面重启失败，可点击重试：%w", e)
	}
	return nil
}
