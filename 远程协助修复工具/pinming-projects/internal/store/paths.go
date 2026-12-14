package store

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// 磁盘布局。除项目数据外的一切都在 SysDir 下，该目录由 ACL 锁给 SYSTEM，
// 登录用户无权限，勒索病毒以用户身份运行时碰不到版本库和回收站。
const (
	SysDir          = "_系统"
	RootVersionDir  = "_根"
	VersionsDir     = "版本库"
	QuarantDir      = "隔离区"
	RecycleDir      = "回收站"
	AuditDir        = "审计日志"
	ConfigFile      = "config.json"
	DBFile          = "meta.db"
	DriveDir        = "网盘"
	DriveLocksFile  = "_locks.json"
	DriveRecycleDir = "_recycle"
	DriveCacheDir   = "_cache"
	ActivityLogName = "操作记录.txt"
)

// MaxNameLen 单个名字（共享/项目/分类/文件名）的字符上限。
// Windows 单段上限 255，留出版本库加时间戳后缀的余量。
const MaxNameLen = 120

var (
	// ErrEmptyName 名字为空或只有空白。
	ErrEmptyName = errors.New("名称不能为空")
	// ErrNameTooLong 名字过长。
	ErrNameTooLong = errors.New("名称过长（最多 120 个字）")
	// ErrBadName 名字含非法字符或是保留名。
	ErrBadName = errors.New("名称含有非法字符或是系统保留名")
	// ErrReservedName 名字命中系统目录。
	ErrReservedName = errors.New("该名称被系统占用，请换一个")
)

// winReserved Windows 保留设备名，作为文件名会导致各种诡异行为。
var winReserved = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// SanitizeName 校验并规范化一个路径段（共享名/项目名/分类名/文件名）。
//
// 这是整套服务对外的第一道防线：所有来自网络的名字都必须过这里，
// 拒绝而不是「清洗」——静默改名会让用户困惑，也更容易漏掉边界情况。
func SanitizeName(name string) (string, error) {
	s := strings.TrimSpace(name)
	if s == "" {
		return "", ErrEmptyName
	}
	if utf8.RuneCountInString(s) > MaxNameLen {
		return "", ErrNameTooLong
	}
	// 路径穿越与分隔符
	if s == "." || s == ".." || strings.ContainsAny(s, `/\`) {
		return "", ErrBadName
	}
	// Windows 文件名禁止字符 + 控制字符
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", ErrBadName
		}
		if strings.ContainsRune(`<>:"|?*`, r) {
			return "", ErrBadName
		}
	}
	// 首尾空白已在上面裁掉；结尾的点 Windows 会静默吃掉，
	// 导致建出来的目录名和请求的不一致，必须拒绝。
	if strings.HasSuffix(s, ".") {
		return "", ErrBadName
	}
	// 保留设备名（含带扩展名的形式，如 con.txt 同样有问题）
	base := strings.ToLower(s)
	if i := strings.Index(base, "."); i > 0 {
		base = base[:i]
	}
	if winReserved[base] {
		return "", ErrBadName
	}
	// 系统目录不可占用
	if s == SysDir || IsCopyTemp(s) {
		return "", ErrReservedName
	}
	return s, nil
}

// SanitizeShareName 共享名额外禁止下划线开头，给系统目录留出命名空间。
func SanitizeShareName(name string) (string, error) {
	s, err := SanitizeName(name)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(s, "_") {
		return "", ErrReservedName
	}
	return s, nil
}

// SafeJoin 把若干路径段拼到 root 下，并确认结果确实还在 root 里面。
// 每段都过 SanitizeName；最终再用相对路径复核一次，双保险。
func SafeJoin(root string, parts ...string) (string, error) {
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		s, err := SanitizeName(p)
		if err != nil {
			return "", err
		}
		clean = append(clean, s)
	}
	full := filepath.Join(append([]string{root}, clean...)...)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrBadName
	}
	return full, nil
}

// UniqueName 目标目录里已有同名时，生成 "名字 (2).ext" 这样的备选名。
// exists 由调用方提供，便于测试。
func UniqueName(name string, exists func(string) bool) string {
	if !exists(name) {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 10000; i++ {
		cand := stem + " (" + itoa(i) + ")" + ext
		if !exists(cand) {
			return cand
		}
	}
	return name
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
