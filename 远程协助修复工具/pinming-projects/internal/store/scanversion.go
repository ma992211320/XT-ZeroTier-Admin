package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 扫描共享是绑定的原始资料目录，没有项目共享那套旁路版本。以前覆盖同名文件是
// 「先删旧文件再复制新文件」：复制中途失败原件就没了，被覆盖的内容也找不回来。
// 现在旧文件先复制进 _系统\版本库\扫描\<共享ID>\<相对路径>\，再用临时文件原子替换。
// _系统 只有 SYSTEM/管理员可写，用户态勒索改不到这些存档。

// ScanVersionDir 扫描共享存档在版本库下的子目录。
const ScanVersionDir = "扫描"

const scanTmpSuffix = ".xtupload"

// scanArchiveDir 某个扫描文件的存档目录：按相对路径逐级建目录，文件名本身也是一级。
func (s *Store) scanArchiveDir(ref *FileRef) string {
	parts := []string{VersionsDir, ScanVersionDir, ref.Share.ID}
	for _, p := range strings.Split(ref.ScanRel, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return s.SysPath(parts...)
}

// archiveScanFile 把即将被覆盖的扫描文件复制进存档，每个文件保留 keep 份（至少 2 份）。
// 扫描目录常在别的盘上，只能复制，不能改名。
func (s *Store) archiveScanFile(ref *FileRef, keep int) error {
	if keep < 2 {
		keep = 2
	}
	dir := s.scanArchiveDir(ref)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	stamp := time.Now().Format("20060102-150405.000")
	if err := copyFile(ref.Path, filepath.Join(dir, stamp+"_"+ref.Name)); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	// 时间戳开头，字典序即时间序：新的在前，超出的删掉
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, n := range names[min(keep, len(names)):] {
		_ = os.Remove(filepath.Join(dir, n))
	}
	return nil
}

// replaceScanFile 覆盖扫描共享里的同名文件：新内容先落临时文件，旧文件存档成功后再替换。
// 任何一步失败原文件都还在原位。返回 true 表示旧文件已存档。
func (s *Store) replaceScanFile(assembled string, ref *FileRef, keep int) (bool, error) {
	tmp := ref.Path + scanTmpSuffix
	_ = os.Remove(tmp)
	if err := copyAssembledTo(assembled, tmp); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	if err := s.archiveScanFile(ref, keep); err != nil {
		_ = os.Remove(tmp)
		return false, fmt.Errorf("旧文件存档失败，未覆盖原文件: %w", err)
	}
	// Windows 上 os.Rename 用 MOVEFILE_REPLACE_EXISTING，直接顶替旧文件
	if err := os.Rename(tmp, ref.Path); err != nil {
		_ = os.Remove(tmp)
		return true, fmt.Errorf("替换原文件失败（旧文件已存档，原文件未改动）: %w", err)
	}
	return true, nil
}

// IsScanTempName 扫描目录里正在替换的临时文件，列表里不显示。
func IsScanTempName(name string) bool {
	return strings.HasSuffix(name, scanTmpSuffix)
}
