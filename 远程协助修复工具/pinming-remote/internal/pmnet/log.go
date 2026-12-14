package pmnet

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func logDir() string {
	if d := os.Getenv("APPDATA"); d != "" {
		return filepath.Join(d, "PinmingRemoteAssist", "logs")
	}
	return filepath.Join(os.TempDir(), "PinmingRemoteAssist", "logs")
}

func logRepair(r Report, exp Expected, bak string, before, after map[string]string, again Report) {
	_ = os.MkdirAll(logDir(), 0o755)
	p := filepath.Join(logDir(), "PmNetRepair-"+time.Now().Format("20060102")+".log")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	now := time.Now().Format("2006-01-02 15:04:05")
	fmt.Fprintf(f, "---- %s ----\n", now)
	fmt.Fprintf(f, "PmNet.exe: %s\n", r.ExePath)
	fmt.Fprintf(f, "版本: %s\n", r.FileVersion)
	fmt.Fprintf(f, "配置: %s\n", r.ConfigPath)
	fmt.Fprintf(f, "备份: %s\n", bak)
	fmt.Fprintf(f, "期望 LoadNetUrl: %s\n", exp.URL())
	fmt.Fprintf(f, "修复前: %v\n", before)
	fmt.Fprintf(f, "修复后: %v\n", after)
	fmt.Fprintf(f, "回读 TCP: %v  Ping: %v  NeedRepair: %v\n", again.TCPOK, again.PingOK, again.NeedRepair)
	fmt.Fprintf(f, "摘要: %s\n\n", again.Summary)
}
