package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

type mirrorProgress struct {
	State   string    `json:"state"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	Detail  string    `json:"detail,omitempty"`
	Updated time.Time `json:"updated"`
}
type mirrorProgressWriter struct {
	mu   sync.Mutex
	last map[string]mirrorProgress
}

func mirrorProgressPath(root, id string) string {
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(root, store.SysDir, "cloud", "mirror-progress", hex.EncodeToString(sum[:])+".json")
}
func readMirrorProgress(root, id string) (mirrorProgress, bool) {
	var p mirrorProgress
	err := readScanJSON(mirrorProgressPath(root, id), &p)
	if errors.Is(err, os.ErrNotExist) {
		return p, false
	}
	if err != nil {
		return mirrorProgress{State: "unavailable"}, true
	}
	return p, true
}

// The Windows service and the settings window run in separate processes.
func (rt *Runtime) mirrorReport(projectID string, p mirrorProgress) {
	if projectID == "" || rt.st == nil {
		return
	}
	writer := &rt.mirrorStatus
	writer.mu.Lock()
	defer writer.mu.Unlock()
	if writer.last == nil {
		writer.last = make(map[string]mirrorProgress)
	}
	p.Detail = mirrorSafeDetail(p.Detail)
	prev := writer.last[projectID]
	now := time.Now()
	if prev.State == p.State && prev.Detail == p.Detail && now.Sub(prev.Updated) < 3*time.Second {
		return
	}
	p.Updated = now
	if writeScanJSON(mirrorProgressPath(rt.st.Root(), projectID), p) == nil {
		writer.last[projectID] = p
	}
}

func mirrorSafeDetail(detail string) string {
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "://") || strings.Contains(lower, "token=") || strings.Contains(lower, "signature=") || strings.Contains(lower, "authorization") || strings.Contains(lower, "bearer ") {
		return "连接云端失败，请检查储存端的网络连接"
	}
	if utf8.RuneCountInString(detail) > 200 {
		return string([]rune(detail)[:200])
	}
	return detail
}
func mirrorProgressError(err error) string {
	if err == nil {
		return ""
	}
	var cloud *pmcloud.Error
	var fsErr *os.PathError
	var netErr net.Error
	switch {
	case errors.As(err, &cloud):
		return mirrorSafeDetail(cloud.Error())
	case errors.As(err, &fsErr):
		return "无法读取或写入本地文件，请检查磁盘和服务账号权限"
	case errors.Is(err, context.Canceled):
		return "任务已暂停"
	case errors.As(err, &netErr):
		return "连接云端失败，请检查储存端的网络连接"
	default:
		return mirrorSafeDetail(err.Error())
	}
}
