package prodlock

import (
	"os"
	"strings"
	"time"
	"unicode"
)

const learningMark = "学习版"

// findLogPath 主程序同目录或 Logs\error.log。
func findLogPath(dir string) string {
	cands := []string{
		joinInstall(dir, "error.log"),
		joinInstall(dir, "Error.log"),
		joinInstall(joinInstall(dir, "Logs"), "error.log"),
		joinInstall(joinInstall(dir, "logs"), "error.log"),
	}
	for _, p := range cands {
		if fileExists(p) {
			return p
		}
	}
	return joinInstall(dir, "error.log")
}

// learningAfter 只认本次启动之后的「学习版」。
// LaunchAfter 为零则一律 false（禁止扫历史日志）。
// sizeBefore>=0 时只读新增字节；否则只认带时间戳且不早于 LaunchAfter 的行。
func learningAfter(logPath string, after time.Time, sizeBefore int64) bool {
	if after.IsZero() || logPath == "" {
		return false
	}
	st, err := os.Stat(logPath)
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		return false
	}
	var chunk []byte
	if sizeBefore >= 0 {
		if int64(len(raw)) <= sizeBefore {
			return false
		}
		chunk = raw[sizeBefore:]
		return strings.Contains(string(chunk), learningMark)
	}
	if st.ModTime().Before(after) {
		return false
	}
	for _, ln := range strings.Split(string(raw), "\n") {
		ts, ok := lineTime(ln)
		if !ok || ts.Before(after) {
			continue
		}
		if strings.Contains(ln, learningMark) {
			return true
		}
	}
	return false
}

func lineTime(ln string) (time.Time, bool) {
	s := strings.TrimSpace(ln)
	s = strings.TrimLeft(s, "[(")
	if len(s) < 19 {
		return time.Time{}, false
	}
	head := s[:19]
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006/01/02 15:04:05",
		"2006-01-02-15:04:05",
	} {
		if t, err := time.ParseInLocation(layout, head, time.Local); err == nil {
			return t, true
		}
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsDigit(r) || r == '-' || r == '/' || r == ':' || r == ' ' {
			b.WriteRune(r)
			n++
			if n >= 19 {
				break
			}
			continue
		}
		if n > 0 {
			break
		}
	}
	head = strings.TrimSpace(b.String())
	if len(head) < 19 {
		return time.Time{}, false
	}
	head = head[:19]
	for _, layout := range []string{"2006-01-02 15:04:05", "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, head, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func logSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}
