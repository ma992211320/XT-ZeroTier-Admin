package drivesync

import (
	"path/filepath"
	"strings"

	"pinming-projects/internal/store"
)

// IsOffice 是否为打开加锁的 Office 类型。
func IsOffice(name string) bool {
	return store.IsOfficeName(name)
}

// MatchOfficeLock ~$ 锁文件对应的正文文件名。
// Word 通常把文件名前两个字符换成 ~$。
func MatchOfficeLock(lockName, fileName string) bool {
	if !strings.HasPrefix(lockName, "~$") || fileName == "" {
		return false
	}
	if !strings.EqualFold(filepath.Ext(lockName), filepath.Ext(fileName)) {
		return false
	}
	if IsJunk(fileName) || !IsOffice(fileName) {
		return false
	}
	l := strings.TrimSuffix(lockName[2:], filepath.Ext(lockName))
	f := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	if f == l || strings.HasSuffix(f, l) {
		return true
	}
	rs := []rune(f)
	if len(rs) >= 2 && string(rs[2:]) == l {
		return true
	}
	return false
}
