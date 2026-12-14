// Package pmpath 定位品茗盒子的 LockTool / RockTool 目录
// （LockTool.exe、ReadLock.exe 与其读锁明文 error.log）。
// 不做全盘递归搜索，按代价从低到高四级：
//  1. hint —— 用户手动配置/选择过的路径（config.json 记住）
//  2. 注册表 Uninstall 表里品茗软件的 InstallLocation
//  3. 枚举所有本地盘符，探测几个已知相对路径（每盘只有几次 stat，毫秒级）
//  4. 都找不到返回空，由上层引导用户手动选择
//
// 协助端与锁主机 Agent 共用本包。LockTool 优先，RockTool 保留兼容。
package pmpath

import (
	"os"
	"path/filepath"
	"strings"
)

// Product 卸载表里的一个品茗产品。
// 用来区分「本机压根没装盒子」（该一键安装）和「装了但 RockTool 不在已知路径」
// （该引导手动定位，不必再下 150 MB 安装包）。
type Product struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Location string `json:"location"`
}

// PinmingProducts 本机已安装的品茗产品（读注册表卸载表；非 Windows 返回空）。
func PinmingProducts() []Product { return pinmingProducts() }

// LogicalDrives 本机本地盘根路径（如 C:\）。非 Windows 返回空。
func LogicalDrives() []string { return logicalDrives() }

// IsBox 该产品是否是品茗盒子本体。只有盒子带 Tools\LockTool / Tools\RockTool，
// 「品茗施工安全计算软件」等其它品茗产品装了也读不了锁。
func (p Product) IsBox() bool {
	l := strings.ToLower(p.Name)
	return strings.Contains(p.Name, "盒子") || strings.Contains(l, "hezi") || strings.Contains(l, "pinmingbox")
}

// InstalledBox 本机已安装的品茗盒子（没装返回 nil）。
// 用于区分「没装盒子，该一键安装」和「装了但工具目录找不到，该手动定位」。
func InstalledBox() *Product {
	for _, p := range pinmingProducts() {
		if p.IsBox() {
			return &p
		}
	}
	return nil
}

// isPinmingName 卸载表 DisplayName 是否属于品茗系产品。
func isPinmingName(name string) bool {
	return strings.Contains(name, "品茗") || strings.Contains(strings.ToLower(name), "pinming")
}

// relTool 每个盘根下已知的工具目录模式（* 匹配「品茗盒子+」等版本目录名）。
func relTool(name string) [][]string {
	return [][]string{
		{"PinMing", "PMSS", "*", "Tools", name},
		{"Program Files", "PinMing", "PMSS", "*", "Tools", name},
		{"Program Files (x86)", "PinMing", "PMSS", "*", "Tools", name},
		{"品茗软件", "PMSS", "*", "Tools", name},
	}
}

var (
	relRockTool = relTool("RockTool")
	relLockTool = relTool("LockTool")
)

// candidateDirGlobs 由盘符列表与注册表命中的目录拼出 RockTool 目录 glob 全集。
// registryDirs 放最前（更可信）。
func candidateDirGlobs(drives, registryDirs []string) []string {
	return candidateToolGlobs(drives, registryDirs, relRockTool)
}

func candidateToolGlobs(drives, registryDirs []string, rels [][]string) []string {
	globs := make([]string, 0, len(registryDirs)+len(drives)*len(rels))
	globs = append(globs, registryDirs...)
	for _, d := range drives {
		for _, rel := range rels {
			parts := append([]string{d}, rel...)
			globs = append(globs, filepath.Join(parts...))
		}
	}
	return globs
}

func lockToolGlobs() []string {
	return candidateToolGlobs(logicalDrives(), registryLockToolDirs(), relLockTool)
}

func rockToolGlobs() []string {
	return candidateToolGlobs(logicalDrives(), registryRockToolDirs(), relRockTool)
}

// isToolDir 目录是指定工具目录（名匹配，或目录里有对应 exe）。
func isToolDir(dir, name string) bool {
	if dir == "" || name == "" {
		return false
	}
	if strings.EqualFold(filepath.Base(dir), name) {
		return true
	}
	st, err := os.Stat(filepath.Join(dir, name+".exe"))
	return err == nil && !st.IsDir()
}

// siblingToolExe 若 nearLog 在 Tools\<其它工具>\error.log，取其兄弟 Tools\<name>\<name>.exe。
func siblingToolExe(nearLog, name string) string {
	if nearLog == "" || name == "" {
		return ""
	}
	dir := nearLog
	if st, err := os.Stat(nearLog); err == nil && !st.IsDir() {
		dir = filepath.Dir(nearLog)
	}
	p := filepath.Join(filepath.Dir(dir), name, name+".exe")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// newestFile 在各 glob 目录下找 name 文件，返回修改时间最新的一个。
func newestFile(dirGlobs []string, name string) string {
	best := ""
	var bestMod int64
	for _, g := range dirGlobs {
		dirs, _ := filepath.Glob(g)
		for _, dir := range dirs {
			p := filepath.Join(dir, name)
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				continue
			}
			if m := st.ModTime().Unix(); m > bestMod {
				best, bestMod = p, m
			}
		}
	}
	return best
}

// resolveHint 把用户配置的路径归一成 RockTool 目录下的目标文件：
// 接受 error.log / ReadLock.exe 文件路径，或它们所在的目录。
// 不存在则返回空。
func resolveHint(hint, name string) string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return ""
	}
	st, err := os.Stat(hint)
	if err != nil {
		return ""
	}
	dir := hint
	if !st.IsDir() {
		dir = filepath.Dir(hint)
	}
	p := filepath.Join(dir, name)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// FindRockToolLog 定位 RockTool\error.log。hint 为手动配置路径，可为空。
func FindRockToolLog(hint string) string {
	if p := resolveHint(hint, "error.log"); p != "" && !isToolDir(filepath.Dir(p), "LockTool") {
		return p
	}
	return newestFile(rockToolGlobs(), "error.log")
}

// FindLockToolLog 定位 LockTool\error.log（全量授权明文首选）。hint 可为空。
func FindLockToolLog(hint string) string {
	if p := resolveHint(hint, "error.log"); p != "" && isToolDir(filepath.Dir(p), "LockTool") {
		return p
	}
	return newestFile(lockToolGlobs(), "error.log")
}

// FindLockToolExe 定位 LockTool.exe。nearLog 若非空优先取其同目录或兄弟 LockTool。
func FindLockToolExe(hint, nearLog string) string {
	if p := resolveHint(hint, "LockTool.exe"); p != "" {
		return p
	}
	if nearLog != "" {
		if p := resolveHint(filepath.Dir(nearLog), "LockTool.exe"); p != "" {
			return p
		}
		if p := siblingToolExe(nearLog, "LockTool"); p != "" {
			return p
		}
	}
	return newestFile(lockToolGlobs(), "LockTool.exe")
}

// FindAuthLog 定位读锁明文：hint → LockTool\error.log → RockTool\error.log。
func FindAuthLog(hint string) string {
	if p := FindLockToolLog(hint); p != "" {
		return p
	}
	return FindRockToolLog(hint)
}

// FindReadLockExe 定位读锁工具：LockTool.exe 有则返回它，否则 ReadLock.exe。
// nearLog 若非空优先取其同目录，再到兄弟工具目录，最后全盘候选。
func FindReadLockExe(hint, nearLog string) string {
	if p := FindLockToolExe(hint, nearLog); p != "" {
		return p
	}
	if p := resolveHint(hint, "ReadLock.exe"); p != "" {
		return p
	}
	if nearLog != "" {
		if p := resolveHint(filepath.Dir(nearLog), "ReadLock.exe"); p != "" {
			return p
		}
		if p := siblingToolExe(nearLog, "RockTool"); p != "" {
			return p
		}
	}
	return newestFile(rockToolGlobs(), "ReadLock.exe")
}
