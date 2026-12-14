package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func acquireInstallLock() (func(), error) {
	f, e := os.OpenFile(filepath.Join(home, "install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		_ = f.Close()
		return nil, errors.New("另一次安装、升级或卸载正在进行，请等待完成")
	}
	return func() { _ = f.Close() }, nil
}

func signStandaloneHelper(path string) error {
	const codesign = "/usr/bin/codesign"
	// Developer ID（或已经能独立校验的签名）复制出应用包后仍然有效，原样安装。
	// 只有未签名、或绑在 .app 上脱离后无法校验的副本，才改签为本机临时签名。
	if _, err := command(10*time.Second, codesign, "--verify", "--strict", path); err == nil {
		if _, err = command(8*time.Second, path, "--version"); err != nil {
			return fmt.Errorf("macOS 拒绝执行后台副本，原后台未替换：%w", err)
		}
		return nil
	}
	if _, err := command(5*time.Second, codesign, "--display", path); err == nil {
		if _, err = command(10*time.Second, codesign, "--remove-signature", path); err != nil {
			return fmt.Errorf("移除后台副本的旧签名失败，原后台未替换：%w", err)
		}
	}
	if _, err := command(30*time.Second, codesign, "--force", "--sign", "-", "--identifier", "com.xt.meshmac.helper", path); err != nil {
		return fmt.Errorf("后台独立签名失败，原后台未替换：%w", err)
	}
	if _, err := command(10*time.Second, codesign, "--verify", "--strict", path); err != nil {
		return fmt.Errorf("后台签名校验失败，原后台未替换：%w", err)
	}
	// Signature verification alone does not prove macOS will execute the file.
	// --version has no networking or filesystem side effects.
	if _, err := command(8*time.Second, path, "--version"); err != nil {
		return fmt.Errorf("macOS 拒绝执行后台副本，原后台未替换：%w", err)
	}
	return nil
}

func helperPlist(path string, uid int) string {
	return `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Label</key><string>` + label + `</string><key>ProgramArguments</key><array><string>` + path + `</string><string>--daemon</string><string>--uid</string><string>` + strconv.Itoa(uid) + `</string></array><key>RunAtLoad</key><true/><key>KeepAlive</key><true/><key>ThrottleInterval</key><integer>10</integer><key>AbandonProcessGroup</key><false/><key>StandardOutPath</key><string>` + home + `/daemon.log</string><key>StandardErrorPath</key><string>` + home + `/daemon.log</string></dict></plist>`
}

var probeHelper = helperCall
var awaitHelper = waitForHelper

func stopHelperJob() error {
	const job = "system/" + label
	_, bootoutErr := command(20*time.Second, "/bin/launchctl", "bootout", job)
	// bootout can return while launchd is still removing the old job.
	deadline := time.Now().Add(15 * time.Second)
	for {
		output, err := command(2*time.Second, "/bin/launchctl", "print", job)
		if err != nil {
			if strings.Contains(output, "Could not find service") {
				return nil
			}
			return fmt.Errorf("无法确认后台已从 launchd 注销：%w", err)
		}
		if bootoutErr != nil {
			return bootoutErr
		}
		if time.Now().After(deadline) {
			return errors.New("等待原后台从 launchd 注销超时")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func installStagedHelper(staged string, uid int, plistPath string) error {
	if err := signStandaloneHelper(staged); err != nil {
		return err
	}
	return activateHelper(staged, uid, plistPath)
}

func waitForHelper() error {
	until := time.Now().Add(15 * time.Second)
	for time.Now().Before(until) {
		hc := helperClient()
		hc.Timeout = time.Second
		res, err := hc.Get("http://localhost/state")
		if err == nil {
			var state struct {
				Version string `json:"version"`
			}
			err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&state)
			_ = res.Body.Close()
			hc.Transport.(*http.Transport).CloseIdleConnections()
			if err == nil && res.StatusCode == http.StatusOK && state.Version == AppVersion {
				return nil
			}
		} else {
			hc.Transport.(*http.Transport).CloseIdleConnections()
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("后台未在 15 秒内就绪，请查看 daemon.log；安装将恢复原后台")
}

// activateHelper is only called after the standalone signature and execution
// checks. Keep the old executable and configuration until the new socket works.
func activateHelper(staged string, uid int, plistPath string) (resultErr error) {
	path := filepath.Join(home, "XTMeshHelperMac")
	ownerPath := filepath.Join(home, "owner.json")
	oldPlist, pe := os.ReadFile(plistPath)
	if pe != nil && !os.IsNotExist(pe) {
		return pe
	}
	oldOwner, oe := os.ReadFile(ownerPath)
	if oe != nil && !os.IsNotExist(oe) {
		return oe
	}
	backup := filepath.Join(filepath.Dir(staged), "previous-helper")
	oldBinary, replaced := false, false
	_, oldBinaryErr := os.Lstat(path)
	if oldBinaryErr != nil && !os.IsNotExist(oldBinaryErr) {
		return oldBinaryErr
	}
	if b, err := probeHelper("GET", "/state", nil); err == nil {
		var current struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &current) == nil {
			if cmp, e := compareRelease(current.Version, AppVersion); e == nil && cmp > 0 {
				return errors.New("后台版本比此安装程序更新，已阻止降级")
			}
		}
		if _, err = probeHelper("POST", "/shutdown", strings.NewReader("{}")); err != nil {
			return fmt.Errorf("原后台无法恢复网络，已取消安装：%w", err)
		}
	}
	if err := stopHelperJob(); err != nil {
		return err
	}
	defer func() {
		if resultErr == nil {
			return
		}
		if err := stopHelperJob(); err != nil {
			resultErr = fmt.Errorf("%w；无法停止新版后台以恢复旧版：%v", resultErr, err)
			return
		}
		var rollback []error
		if oldBinary {
			if err := os.Rename(backup, path); err != nil {
				rollback = append(rollback, err)
			}
		} else if replaced {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				rollback = append(rollback, err)
			}
		}
		for _, item := range []struct {
			path    string
			data    []byte
			existed bool
		}{
			{plistPath, oldPlist, pe == nil}, {ownerPath, oldOwner, oe == nil},
		} {
			var err error
			if item.existed {
				err = os.WriteFile(item.path, item.data, 0600)
			} else {
				err = os.Remove(item.path)
			}
			if err != nil && !os.IsNotExist(err) {
				rollback = append(rollback, err)
			}
		}
		if oldBinaryErr == nil && pe == nil && len(rollback) == 0 {
			if _, err := command(20*time.Second, "/bin/launchctl", "bootstrap", "system", plistPath); err != nil {
				rollback = append(rollback, err)
			}
		}
		if len(rollback) > 0 {
			resultErr = fmt.Errorf("%w；恢复原后台时发生错误：%v", resultErr, errors.Join(rollback...))
		}
	}()
	if _, err := os.Lstat(path); err == nil {
		if err = os.Rename(path, backup); err != nil {
			return err
		}
		oldBinary = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		return err
	}
	replaced = true
	if err := writeJSON(ownerPath, struct {
		UID int `json:"uid"`
	}{uid}); err != nil {
		return err
	}
	if err := os.WriteFile(plistPath, []byte(helperPlist(path, uid)), 0644); err != nil {
		return err
	}
	if _, err := command(20*time.Second, "/bin/launchctl", "bootstrap", "system", plistPath); err != nil {
		return err
	}
	return awaitHelper()
}
