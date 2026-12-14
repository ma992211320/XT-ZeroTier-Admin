// Package lockhost 在锁主机上采集数据：读锁明文 error.log、服务日志
// log_*.log、锁服务实时 TCP 连接、NetBIOS 反查机器名、ServerConfig.ini。
// 全部只读，不修改品茗任何文件、配置或服务。
package lockhost

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"pinming-remote/internal/gbk"
	"pinming-remote/internal/model"
	"pinming-remote/internal/pmpath"
)

// 明文来源（对应 Tools\LockTool / Tools\RockTool / 服务端 CommonDll）。
const (
	AuthSourceLockTool  = "LockTool"
	AuthSourceRockTool  = "RockTool"
	AuthSourceCommonDll = "CommonDll"
)

// AuthEntry 一条授权：节点总数 + 到期日（9999-* 归一为“永久”）。
type AuthEntry struct {
	Total  string
	Expire string
}

// AuthInfo 读锁明文解析结果。
type AuthInfo struct {
	LockCode   string
	Hardware   string
	Company    string
	Auth       map[string]AuthEntry // softId -> 授权
	Modules    []model.SoftModule
	Source     string // LockTool / RockTool / CommonDll
	SourcePath string // 明文来自哪个文件（自检与界面提示用）
}

// LogCursor 增量读的文件锚点：启动 LockTool 前记下 size/mtime。
type LogCursor struct {
	Path  string
	Size  int64
	Mtime int64
}

var (
	itemRx        = regexp.MustCompile(`"Item"\s*:\s*"(True\|[^"]*)"`)
	successTrueRx = regexp.MustCompile(`"Success"\s*:\s*true`)
)

// lastAuthItem 取最后一条 Success=true 且 Item 以 True| 开头的记录；没有 Success 标记则退回最后一条 True|。
func lastAuthItem(text string) string {
	locs := itemRx.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return ""
	}
	lastAny := ""
	lastOK := ""
	for _, loc := range locs {
		item := text[loc[2]:loc[3]]
		lastAny = item
		if successTrueRx.MatchString(objectAround(text, loc[0])) {
			lastOK = item
		}
	}
	if lastOK != "" {
		return lastOK
	}
	return lastAny
}

func objectAround(text string, pos int) string {
	if pos < 0 {
		pos = 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	start := strings.LastIndex(text[:pos], "{")
	if start < 0 {
		start = 0
	}
	endRel := strings.Index(text[pos:], "}")
	if endRel < 0 {
		return text[start:]
	}
	return text[start : pos+endRel+1]
}

// ParseAuthText 从读锁明文文本解析最后一条授权记录。
// 明文格式：`"Item":"True|{单位名}|锁号|硬件号|softId,节点数,到期日;...|模块段"`。
// 单位名可空（`True||PMS-...`）；锁号仍认 PMS-；模块段 `;` 分隔，至少软件ID,模块ID,地区ID。
func ParseAuthText(text string) *AuthInfo {
	item := lastAuthItem(text)
	if item == "" {
		return nil
	}
	parts := strings.Split(item, "|")

	lockIdx := -1
	for i, p := range parts {
		if strings.HasPrefix(p, "PMS-") {
			lockIdx = i
			break
		}
	}
	if lockIdx < 0 {
		return nil
	}
	info := &AuthInfo{LockCode: parts[lockIdx], Auth: map[string]AuthEntry{}}
	if lockIdx >= 1 {
		if c := strings.TrimSpace(parts[lockIdx-1]); c != "" && !strings.EqualFold(c, "True") {
			info.Company = c
		}
	}
	if lockIdx+1 < len(parts) {
		info.Hardware = parts[lockIdx+1]
	}
	authSeg := ""
	if lockIdx+2 < len(parts) {
		authSeg = parts[lockIdx+2]
	}
	for _, entry := range strings.Split(authSeg, ";") {
		e := strings.TrimSpace(entry)
		if e == "" {
			continue
		}
		f := strings.Split(e, ",")
		if len(f) < 3 {
			continue
		}
		sid := strings.TrimSpace(f[0])
		if sid == "" {
			continue
		}
		expire := strings.TrimSpace(f[2])
		if strings.HasPrefix(expire, "9999-") {
			expire = "永久"
		}
		info.Auth[sid] = AuthEntry{Total: strings.TrimSpace(f[1]), Expire: expire}
	}
	if lockIdx+3 < len(parts) {
		info.Modules = parseModules(parts[lockIdx+3])
	}
	return info
}

func parseModules(seg string) []model.SoftModule {
	var out []model.SoftModule
	for _, entry := range strings.Split(seg, ";") {
		e := strings.TrimSpace(entry)
		if e == "" {
			continue
		}
		f := strings.Split(e, ",")
		if len(f) < 3 {
			continue
		}
		m := model.SoftModule{
			SoftID:   strings.TrimSpace(f[0]),
			ModuleID: strings.TrimSpace(f[1]),
			RegionID: strings.TrimSpace(f[2]),
		}
		if m.SoftID == "" {
			continue
		}
		if len(f) > 3 {
			m.Raw4 = strings.TrimSpace(f[3])
		}
		if len(f) > 4 {
			m.Raw5 = strings.TrimSpace(f[4])
		}
		if len(f) > 5 {
			m.Raw6 = strings.TrimSpace(f[5])
		}
		if len(f) > 6 {
			m.Raw7 = strings.TrimSpace(f[6])
		}
		out = append(out, m)
	}
	return out
}

func sourceFromPath(path string) string {
	p := strings.ToLower(filepath.ToSlash(path))
	switch {
	case strings.Contains(p, "/locktool/"):
		return AuthSourceLockTool
	case strings.Contains(p, "/rocktool/"):
		return AuthSourceRockTool
	case strings.Contains(p, "/commondll/"):
		return AuthSourceCommonDll
	default:
		return ""
	}
}

// ReadAuthFromErrorLog 读锁主机的读锁明文，顺序：
// LockTool\error.log → RockTool\error.log → CommonDll\error.log。
func ReadAuthFromErrorLog(installDir string) *AuthInfo {
	if p := pmpath.FindLockToolLog(""); p != "" {
		if info := readAuthFile(p); info != nil {
			return info
		}
	}
	if p := pmpath.FindRockToolLog(""); p != "" {
		if info := readAuthFile(p); info != nil {
			return info
		}
	}
	if info := readAuthFile(filepath.Join(installDir, "CommonDll", "error.log")); info != nil {
		return info
	}
	return nil
}

// StatLog 记下当前明文文件的 size/mtime，供启动 LockTool 后增量读。
func StatLog(path string) LogCursor {
	if path == "" {
		return LogCursor{}
	}
	st, err := os.Stat(path)
	if err != nil {
		return LogCursor{Path: path}
	}
	return LogCursor{Path: path, Size: st.Size(), Mtime: st.ModTime().Unix()}
}

// ReadAuthIncremental 只读 prev 之后新增的内容；Size 变小或换文件则当轮转从 0 读。
func ReadAuthIncremental(path string, prev LogCursor) *AuthInfo {
	if path == "" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	offset := int64(0)
	if prev.Path == path && st.Size() >= prev.Size {
		offset = prev.Size
	}
	text, err := gbk.ReadFileFrom(path, offset)
	if err != nil || text == "" {
		return nil
	}
	info := ParseAuthText(text)
	if info == nil {
		return nil
	}
	info.SourcePath = path
	info.Source = sourceFromPath(path)
	return info
}

// ReadAuthFromPath 读指定明文文件（文件尾部最新一条 Success=true / True|）。
func ReadAuthFromPath(path string) *AuthInfo {
	return readAuthFile(path)
}

// readAuthFile 从一个读锁明文文件解析授权。
// 文件可达几十 MB 且持续增长：先读尾部 256KB 快路径，没有再整文件搜（上限 64MB）。
func readAuthFile(path string) *AuthInfo {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	text, _ := gbk.ReadFileTail(path, 262144)
	if text == "" || lastAuthItem(text) == "" {
		if st.Size() <= 64*1024*1024 {
			if full, err := gbk.ReadFile(path); err == nil {
				text = full
			}
		}
	}
	if text == "" {
		return nil
	}
	info := ParseAuthText(text)
	if info != nil {
		info.SourcePath = path
		info.Source = sourceFromPath(path)
	}
	return info
}
