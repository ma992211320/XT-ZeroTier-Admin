package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func appExecutable(app string) string {
	return filepath.Join(app, "Contents", "MacOS", "XTMeshHelperMac")
}

func copyApplication(src, dst string) error {
	var total int64
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("应用目录包含符号链接")
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return errors.New("应用目录包含特殊文件")
		}
		total += info.Size()
		if total > 250<<20 {
			return errors.New("应用体积异常")
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		defer in.Close()
		mode := appFileMode(filepath.ToSlash(rel))
		out, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		ce := out.Close()
		if e == nil {
			e = ce
		}
		return e
	})
}

type appSwap struct {
	target, stage, backup string
	hadOld                bool
}

func prepareUserApp(source, appsDir, version string) (*appSwap, error) {
	if e := verifyApp(source, version); e != nil {
		return nil, e
	}
	if e := os.MkdirAll(appsDir, 0755); e != nil {
		return nil, e
	}
	stage, e := os.MkdirTemp(appsDir, ".xtmesh-upgrade-")
	if e != nil {
		return nil, e
	}
	a := &appSwap{target: filepath.Join(appsDir, updateAppName), stage: stage, backup: filepath.Join(stage, "previous.app")}
	good := false
	defer func() {
		if !good {
			_ = os.RemoveAll(stage)
		}
	}()
	newApp := filepath.Join(stage, updateAppName)
	if e = copyApplication(source, newApp); e != nil {
		return nil, e
	}
	exe, e := updateExecutable(newApp, version)
	if e != nil {
		return nil, e
	}
	if exe == "XTLauncher" {
		const developerID = `=anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "66V43K97HH"`
		if _, e = command(20*time.Second, "/usr/bin/codesign", "--verify", "--strict", "-R", developerID+` and identifier "com.xt.meshmac.ui"`, newApp); e != nil {
			return nil, fmt.Errorf("正式应用的 Developer ID 签名校验失败：%w", e)
		}
		if _, e = command(10*time.Second, "/usr/bin/codesign", "--verify", "--strict", "-R", developerID+` and identifier "com.xt.meshmac.helper"`, appExecutable(newApp)); e != nil {
			return nil, fmt.Errorf("正式后台程序的 Developer ID 签名校验失败：%w", e)
		}
	} else if _, e = command(10*time.Second, "/usr/bin/codesign", "--verify", "--strict", newApp); e != nil {
		// Legacy test packages can still use a local ad-hoc signature.
		if _, e = command(30*time.Second, "/usr/bin/codesign", "--force", "--sign", "-", "--identifier", "com.xt.meshmac.ui", newApp); e != nil {
			return nil, e
		}
		if _, e = command(10*time.Second, "/usr/bin/codesign", "--verify", "--strict", newApp); e != nil {
			return nil, e
		}
	}
	output, e := command(8*time.Second, appExecutable(newApp), "--version")
	if e != nil {
		return nil, e
	}
	if strings.TrimSpace(output) != "XTMeshHelper Mac "+version+" darwin/arm64" {
		return nil, errors.New("新应用试运行返回的版本不符")
	}
	if info, e := os.Lstat(a.target); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("目标应用不是普通应用目录，未替换")
		}
		b, e := os.ReadFile(filepath.Join(a.target, "Contents", "Info.plist"))
		if e != nil {
			return nil, e
		}
		meta, e := plistStrings(b)
		if e != nil || meta["CFBundleIdentifier"] != "com.xt.meshmac.ui" {
			return nil, errors.New("目标目录不是 XT组网助手，未替换")
		}
		if e = os.Rename(a.target, a.backup); e != nil {
			return nil, e
		}
		a.hadOld = true
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if e = os.Rename(newApp, a.target); e != nil {
		if a.hadOld {
			if re := os.Rename(a.backup, a.target); re != nil {
				good = true
				return nil, fmt.Errorf("%w；旧应用保留在 %s：%v", e, a.backup, re)
			}
		}
		return nil, e
	}
	good = true
	return a, nil
}

func (a *appSwap) rollback() error {
	// Keep both copies if restoring the original fails; never discard the backup.
	failed := filepath.Join(a.stage, "failed.app")
	if e := os.Rename(a.target, failed); e != nil {
		return e
	}
	if a.hadOld {
		if e := os.Rename(a.backup, a.target); e != nil {
			return fmt.Errorf("旧应用保留在 %s：%w", a.backup, e)
		}
	}
	return os.RemoveAll(a.stage)
}
func (a *appSwap) commit() { _ = os.RemoveAll(a.stage) }

func installHelperPrivileged(exe string) error {
	cmd := shellQuote(exe) + " --install-helper --uid " + strconv.Itoa(os.Getuid())
	_, e := command(5*time.Minute, "/usr/bin/osascript", "-e", "do shell script "+appleString(cmd)+" with administrator privileges")
	return e
}

func currentApp() (string, error) {
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if !strings.HasSuffix(app, ".app") || filepath.Base(exe) != "XTMeshHelperMac" {
		return "", errors.New("请从完整的 XT组网助手.app 启动")
	}
	return app, nil
}

func runningAppsDir() (string, error) {
	app, e := currentApp()
	if e != nil {
		return "", e
	}
	user, e := userAppsDir()
	if e != nil {
		return "", e
	}
	if app == filepath.Join("/Applications", updateAppName) {
		return "/Applications", nil
	}
	if app == filepath.Join(user, updateAppName) {
		return user, nil
	}
	return "", errors.New("请从应用程序目录打开 XT组网助手，再执行在线更新")
}

func userAppsDir() (string, error) {
	h, e := os.UserHomeDir()
	return filepath.Join(h, "Applications"), e
}
