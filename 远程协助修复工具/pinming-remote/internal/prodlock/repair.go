package prodlock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pinming-remote/internal/inidoc"
)

var processRunningFn = processRunning

// Preview 修复前确认文案。不创建、不覆盖整份盒子配置。
func Preview(opt Options) string {
	opt.SkipTCP = true
	r := Inspect(opt)
	return PreviewFrom(r, opt.Expected)
}

// PreviewFrom 用已有报告生成确认文案。
func PreviewFrom(r Report, exp Expected) string {
	if exp.Host == "" {
		exp.Host = "192.168.42.41"
	}
	if exp.Port == 0 {
		exp.Port = 7800
	}
	switch r.Mode {
	case ModeSharedBox:
		return r.Name + " 共用盒子网络锁，请到「网络锁设置」页修复 PmNet，不会在本目录新建 jencli.ini。"
	case ModeIndependentMissingINI:
		return r.Summary
	}
	if r.ConfigPath == "" || isForbiddenConfig(r.ConfigPath) {
		return "没有可修复的独立 jencli.ini"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s有独立网络锁配置。\n\n", r.Name)
	fmt.Fprintf(&b, "当前：\nLoadNetUrl=%s\nOnline=%s\n\n", dashEmpty(r.LoadNetURL), dashEmpty(r.Online))
	fmt.Fprintf(&b, "目标：\nLoadNetUrl=%s\nOnline=%s\n\n", exp.URL(), wantOnline)
	b.WriteString("仅改这两项，保留 CheckNetLockWhenLocalLockEnabled 及其余字段。\n")
	b.WriteString("不改 Tools\\PmConfig.ini，不覆盖盒子整份 jencli.ini。\n")
	if r.AuthText != "" {
		if r.Authorized != nil && *r.Authorized {
			fmt.Fprintf(&b, "\n网络锁中已确认存在授权：\n%s。\n", r.AuthText)
		} else {
			fmt.Fprintf(&b, "\n授权：%s\n", r.AuthText)
		}
	}
	bak := backupName(r.ConfigPath, time.Now())
	b.WriteString("\n原配置将备份为：\n")
	b.WriteString(bak)
	if r.Running {
		b.WriteString("\n\n主程序正在运行，请先关闭后再修复。")
	}
	return b.String()
}

// Repair 备份后只改 LoadNetUrl 与 Online。主程序在跑则拒绝。不新建 ini。
func Repair(opt Options) (string, error) {
	exp := opt.Expected
	if exp.Host == "" {
		exp.Host = "192.168.42.41"
	}
	if exp.Port == 0 {
		exp.Port = 7800
	}
	opt.Expected = exp
	opt.SkipTCP = true
	r := Inspect(opt)
	if r.Mode == ModeSharedBox {
		return "", errors.New(r.Summary)
	}
	if r.Mode == ModeIndependentMissingINI {
		return "", errors.New("同目录没有 jencli.ini，不会凭空新建。请先打开官方配置程序保存一次")
	}
	if r.ConfigPath == "" || !fileExists(r.ConfigPath) {
		return "", errors.New("独立配置文件不存在")
	}
	if isForbiddenConfig(r.ConfigPath) {
		return "", errors.New("拒绝修改 Tools\\PmConfig.ini 或辅助工具目录里的配置")
	}
	if processRunningFn(opt.ExePath) {
		return "", errors.New("主程序正在运行，请先关闭后再修复（不会强制结束）")
	}
	if !r.NeedRepair {
		return "配置已是目标值，无需修改。", nil
	}

	bak := backupName(r.ConfigPath, time.Now())
	if err := copyFile(r.ConfigPath, bak); err != nil {
		return "", fmt.Errorf("备份失败: %w", err)
	}

	doc, err := inidoc.Load(r.ConfigPath)
	if err != nil {
		return "", err
	}
	before := snapshot(doc)
	wantURL := exp.URL()
	doc.Set(secURL, keyURL, wantURL)
	doc.Set(secEnc, keyOnline, wantOnline)

	tmp := r.ConfigPath + ".tmp"
	if err := doc.WriteFile(tmp); err != nil {
		return "", fmt.Errorf("写临时文件失败: %w", err)
	}
	chk, err := inidoc.Load(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("校验临时文件失败: %w", err)
	}
	if v, _ := chk.Get(secURL, keyURL); v != wantURL {
		_ = os.Remove(tmp)
		return "", errors.New("临时文件校验未通过，原文件未改")
	}
	if v, _ := chk.Get(secOnline, keyCheck); before[secOnline+"."+keyCheck] != "" && v != before[secOnline+"."+keyCheck] {
		_ = os.Remove(tmp)
		return "", errors.New("校验发现 Check 模式被改动，已中止")
	}
	if err := replaceFile(tmp, r.ConfigPath); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("替换配置失败（原文件应仍在，备份在 %s）: %w", bak, err)
	}

	afterDoc, err := inidoc.Load(r.ConfigPath)
	if err != nil {
		return "", fmt.Errorf("修复后回读失败: %w", err)
	}
	after := snapshot(afterDoc)
	opt.SkipTCP = false
	opt.TCPTimeout = 3 * time.Second
	again := Inspect(opt)
	logRepair(r, exp, bak, before, after, again)

	msg := "配置已修复并回读验证。"
	if !again.ServerReachable {
		msg = fmt.Sprintf("配置修复成功，但服务器 %s:%d 暂时无法连接。请检查服务器服务状态和防火墙。", exp.Host, exp.Port)
	}
	msg += " 备份：" + bak
	return msg, nil
}

func snapshot(doc *inidoc.Document) map[string]string {
	keys := [][2]string{{secURL, keyURL}, {secEnc, keyOnline}, {secEnc, keyZjLock}, {secOnline, keyCheck}, {secOnline, keySearch}}
	m := map[string]string{}
	for _, k := range keys {
		v, _ := doc.Get(k[0], k[1])
		m[k[0]+"."+k[1]] = v
	}
	return m
}

func backupName(path string, t time.Time) string {
	return path + "." + t.Format("20060102_150405") + ".bak"
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func replaceFile(tmp, dest string) error {
	if err := os.Rename(tmp, dest); err == nil {
		return nil
	}
	if err := os.Remove(dest); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func dashEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(空)"
	}
	return s
}

func logDir() string {
	if d := os.Getenv("APPDATA"); d != "" {
		return filepath.Join(d, "PinmingRemoteAssist", "logs")
	}
	return filepath.Join(os.TempDir(), "PinmingRemoteAssist", "logs")
}

func logRepair(r Report, exp Expected, bak string, before, after map[string]string, again Report) {
	_ = os.MkdirAll(logDir(), 0o755)
	p := filepath.Join(logDir(), "ProdLockRepair-"+time.Now().Format("20060102")+".log")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	now := time.Now().Format("2006-01-02 15:04:05")
	fmt.Fprintf(f, "---- %s ----\n", now)
	fmt.Fprintf(f, "软件: %s\n", r.Name)
	fmt.Fprintf(f, "主程序: %s\n", r.ExePath)
	fmt.Fprintf(f, "配置: %s\n", r.ConfigPath)
	fmt.Fprintf(f, "备份: %s\n", bak)
	fmt.Fprintf(f, "期望 LoadNetUrl: %s\n", exp.URL())
	fmt.Fprintf(f, "修复前: %v\n", before)
	fmt.Fprintf(f, "修复后: %v\n", after)
	fmt.Fprintf(f, "回读 TCP: %v NeedRepair: %v\n", again.ServerReachable, again.NeedRepair)
	fmt.Fprintf(f, "摘要: %s\n\n", again.Summary)
}
