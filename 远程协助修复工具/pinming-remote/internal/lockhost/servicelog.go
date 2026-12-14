package lockhost

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"pinming-remote/internal/gbk"
	"pinming-remote/internal/session"
)

// LogPack 服务日志解析结果。
type LogPack struct {
	Events     []session.Event
	Files      []string // 解析到申请Token记录的文件名
	LogDir     string
	LockCode   string
	LockSerial string
}

var (
	rxToken   = regexp.MustCompile(`(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?TokenController\s*-\s*用户,(.+?)\s*申请Token[:：]\s*([0-9a-fA-F]+)@softid@(\d+)@(\S*)`)
	rxLogin   = regexp.MustCompile(`(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?SessionManager\s*-\s*用户首次登录[:：]\s*([0-9a-fA-F]+)@softid@(\d+)@(\S*)`)
	rxOffline = regexp.MustCompile(`(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+.*?SessionManager\s*-\s*用户不在线\(Session不存在\)[:：]\s*([0-9a-fA-F]+)@softid@(\d+)@(\S*)`)
	rxLock    = regexp.MustCompile(`LockCode:\s*(\S+)`)
	rxSerial  = regexp.MustCompile(`LockSerial:\s*(\S+)`)
)

func parseLogTime(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ParseServiceLogText 解析一段服务日志文本，返回事件与是否命中 token 行。
func ParseServiceLogText(text string) (events []session.Event, tokenHits int, lockCode, lockSerial string) {
	for _, m := range rxToken.FindAllStringSubmatch(text, -1) {
		events = append(events, session.Event{
			Time: parseLogTime(m[1]), Type: session.EventToken,
			Machine: m[2], Hwid: m[3], SoftID: m[4], Pss: m[5],
		})
		tokenHits++
	}
	for _, m := range rxLogin.FindAllStringSubmatch(text, -1) {
		events = append(events, session.Event{
			Time: parseLogTime(m[1]), Type: session.EventLogin,
			Hwid: m[2], SoftID: m[3], Pss: m[4],
		})
	}
	for _, m := range rxOffline.FindAllStringSubmatch(text, -1) {
		events = append(events, session.Event{
			Time: parseLogTime(m[1]), Type: session.EventOffline,
			Hwid: m[2], SoftID: m[3], Pss: m[4],
		})
	}
	for _, m := range rxLock.FindAllStringSubmatch(text, -1) {
		lockCode = m[1]
	}
	for _, m := range rxSerial.FindAllStringSubmatch(text, -1) {
		lockSerial = m[1]
	}
	return
}

// ReadLogOccupancy 读锁主机服务日志目录（InstallDir\log），取最新 2 个
// log_*.log 解析事件。当天日志被服务持写锁，Go 的 os.Open 自带共享读。
func ReadLogOccupancy(installDir string) LogPack {
	logDir := filepath.Join(installDir, "log")
	pack := LogPack{LogDir: logDir}

	entries, err := os.ReadDir(logDir)
	if err != nil {
		return pack
	}
	type ff struct {
		name string
		mod  time.Time
	}
	var files []ff
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if ok, _ := filepath.Match("log_*.log", e.Name()); !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, ff{e.Name(), info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	if len(files) > 2 {
		files = files[:2]
	}

	for _, f := range files {
		text, err := gbk.ReadFile(filepath.Join(logDir, f.name))
		if err != nil || text == "" {
			continue
		}
		events, hits, lock, serial := ParseServiceLogText(text)
		pack.Events = append(pack.Events, events...)
		if hits > 0 {
			pack.Files = append(pack.Files, f.name)
		}
		if lock != "" {
			pack.LockCode = lock
		}
		if serial != "" {
			pack.LockSerial = serial
		}
	}
	return pack
}
