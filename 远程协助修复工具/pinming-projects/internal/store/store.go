// Package store 是储存端的数据层：磁盘布局、共享/项目/文件、设备与权限、
// 版本库、回收站、审计。
//
// 设计原则：文件系统是文件的唯一真相来源。共享、项目、设备、权限以及任务、
// 网盘锁、上传会话和回收站条目记在 _系统/meta.db。这样即使程序坏了，
// 用资源管理器进去照样能把文件全部拿走。
//
// 本包不依赖任何 Windows API，可在任意平台跑单元测试。
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TimeFormat 所有对外时间字段的统一格式。
const TimeFormat = "2006-01-02 15:04:05"

var (
	// ErrNotFound 共享/项目/文件/设备不存在。
	ErrNotFound = errors.New("对象不存在")
	// ErrExists 同名对象已存在。
	ErrExists = errors.New("同名对象已存在")
	// ErrDenied 权限不足。
	ErrDenied = errors.New("权限不足")
	// ErrUploading 改名时该共享或项目还有未完成的上传会话。
	ErrUploading = errors.New("有进行中的上传，请等传完再改名")
	// ErrScanShare 对扫描共享误用了项目共享接口。
	ErrScanShare = errors.New("这是扫描共享，不能按项目共享操作")
	// ErrNotScan 对项目共享误用了扫描接口。
	ErrNotScan = errors.New("这不是扫描共享")
	// ErrDirNotEmpty 扫描共享只允许删除空文件夹。
	ErrDirNotEmpty = errors.New("文件夹不是空的，请先清空再删")
	// ErrScanPath 绑定目录不存在、不是目录或已不可用。
	ErrScanPath = errors.New("绑定目录不可用")
	// ErrScanTooMany 单目录条目超过列举上限。
	ErrScanTooMany = errors.New("这个文件夹里的项目太多，请先在本机整理后再打开")
)

// 共享类型。缺省或空串视为项目共享，兼容旧 config.json。
const (
	ShareKindProject = "project"
	ShareKindScan    = "scan"
)

// Settings 储存端全局设置，走完向导后写入。
type Settings struct {
	NetworkID     string `json:"networkId"`  // ZeroTier 网络 ID
	ServerName    string `json:"serverName"` // 储存端显示名，默认机器名
	APIPort       int    `json:"apiPort"`
	DiscoveryPort int    `json:"discoveryPort"`
	KeepVersions  int    `json:"keepVersions"` // 默认版本保留数，共享可覆盖
	RecycleDays   int    `json:"recycleDays"`  // 回收站保留天数
	Configured    bool   `json:"configured"`   // 四步向导是否走完
	ScanUploads   bool   `json:"scanUploads"`  // 上传是否过隔离区扫描
	EnableCFA     bool   `json:"enableCFA"`    // 是否启用 Defender 受控文件夹访问
	PanelBase     string `json:"panelBase"`    // 面板地址，用于拉人名
	PanelToken    string `json:"panelToken"`
	// PanelTokenSet 仅接口回传，表示库里已有令牌；不把明文回给界面。
	PanelTokenSet bool `json:"panelTokenSet,omitempty"`
	// DriveQuota 默认网盘配额（字节）。0 表示用 DefaultDriveQuota。
	DriveQuota int64 `json:"driveQuota,omitempty"`
	// DriveQuotaByAccount 按本站账号覆盖，key 为账号数字。
	DriveQuotaByAccount map[string]int64 `json:"driveQuotaByAccount,omitempty"`
	// DriveDisabled 为真时关闭全站个人网盘。缺省视为开启，避免旧配置被读成关闭。
	DriveDisabled bool `json:"driveDisabled,omitempty"`
	// OwnerAccountID 管理员：激活本机储存端的本站账号，随许可票刷新。
	OwnerAccountID   int    `json:"ownerAccountId,omitempty"`
	OwnerAccountName string `json:"ownerAccountName,omitempty"`
	// DeputyAccountIDs 管理员指定的副管理员账号。
	DeputyAccountIDs []int `json:"deputyAccountIds,omitempty"`
	// NoAutoUpdate 为真时服务不在凌晨自动升级。缺省视为开启。
	NoAutoUpdate bool `json:"noAutoUpdate,omitempty"`
	// LANDirectOff 为真时只走 ZeroTier，不在局域网地址上监听。缺省视为开启。
	LANDirectOff bool `json:"lanDirectOff,omitempty"`
}

// DriveOn 个人网盘是否对用户端开放。
func (st Settings) DriveOn() bool { return !st.DriveDisabled }

// LANDirectOn 同一路由器下的用户端是否可以走局域网直连。
func (st Settings) LANDirectOn() bool { return !st.LANDirectOff }

// Config 全部持久化元数据，存 <root>/_系统/meta.db。旧库的 config.json 在首次打开时导入。
type Config struct {
	Version  int                `json:"version"`
	Settings Settings           `json:"settings"`
	Shares   []*Share           `json:"shares"`
	Projects []*Project         `json:"projects"`
	Devices  map[string]*Device `json:"devices"` // deviceID -> 设备
}

// Share 共享的持久化形态（对外结构在 proto 包，这里只存不派生的字段）。
type Share struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Dir          string   `json:"dir"`
	Categories   []string `json:"categories"`
	Types        []string `json:"types,omitempty"` // 业务类型模板；空表示没有这一层
	KeepVer      int      `json:"keepVer"`
	NoCreate     bool     `json:"noCreate,omitempty"`     // 禁止用户端新建项目
	Kind         string   `json:"kind,omitempty"`         // project（缺省）或 scan
	ExternalPath string   `json:"externalPath,omitempty"` // 扫描共享绑定的本机绝对路径
	Sort         int      `json:"sort,omitempty"`         // 显示顺序，越小越靠前
	CreatedAt    string   `json:"createdAt"`
}

// IsScan 是否为扫描共享。
func (sh *Share) IsScan() bool {
	return sh != nil && sh.Kind == ShareKindScan
}

// Project 项目的持久化形态。
type Project struct {
	ID          string   `json:"id"`
	ShareID     string   `json:"shareId"`
	Name        string   `json:"name"`
	Dir         string   `json:"dir"`            // 相对共享目录，有业务类型时为「类型/项目名」
	Type        string   `json:"type,omitempty"` // 业务类型；空为未分类，目录直接在共享下
	Categories  []string `json:"categories"`
	CreatedBy   string   `json:"createdBy"`
	CreatedByID string   `json:"createdById,omitempty"`
	CreatedAt   string   `json:"createdAt"`
}

// Perm 单共享权限。删除、上传、移动各自独立，扫描类共享可以只许传不许删。
type Perm struct {
	Download bool `json:"download"`
	Upload   bool `json:"upload"`
	Delete   bool `json:"delete"`
	Move     bool `json:"move"`
	// Cloud 可以把项目标为已存档、关闭云端快照（会删云端副本）。2026-10-28 从「删除」里分出来。
	Cloud bool `json:"cloud,omitempty"`
}

// Device 一台注册设备。TokenHash 只在服务端出现，绝不返回给用户端。
type Device struct {
	ID          string `json:"id"`
	Machine     string `json:"machine"`
	User        string `json:"user"`
	IP          string `json:"ip"`
	DisplayName string `json:"displayName"`
	AccountName string `json:"accountName,omitempty"` // 用户端登录后上报的账号姓名
	AccountID   int    `json:"accountId,omitempty"`   // 本站 user.id，网盘按此隔离
	// AccountVerifiedUntil 网站身份票验过后的有效期（unix 秒，含宽限）。
	// 只有在有效期内，AccountID 才被网盘、成员、任务采信。
	AccountVerifiedUntil int64           `json:"accountVerifiedUntil,omitempty"`
	TokenHash            string          `json:"tokenHash"`
	Status               string          `json:"status"`
	Admin                bool            `json:"admin"`
	Perms                map[string]Perm `json:"perms"`
	Note                 string          `json:"note"`
	Remark               DeviceRemark    `json:"remark,omitempty"`
	CreatedAt            string          `json:"createdAt"`
	LastSeenAt           string          `json:"lastSeenAt"`
	// PermsUpdatedBy / PermsUpdatedAt 最近一次改权限的人与时间。
	PermsUpdatedBy string `json:"permsUpdatedBy,omitempty"`
	PermsUpdatedAt string `json:"permsUpdatedAt,omitempty"`
	// ClientVersion 用户端最近一次请求带的版本号（2026-10-28 起的用户端才带）。
	ClientVersion string `json:"clientVersion,omitempty"`
	// ZeroTierNodeID is the node reported by this device for display lookup only.
	ZeroTierNodeID string `json:"zeroTierNodeId,omitempty"`
}

type countedMu struct {
	mu sync.Mutex
	n  int
}

// Store 是储存端数据层的入口。所有方法自带锁，可并发调用。
type Store struct {
	mu   sync.RWMutex
	root string
	db   *sql.DB
	cfg  *Config

	auditErrMu   sync.Mutex
	lastAuditErr string

	activityMu   sync.Mutex
	driveLockMu  sync.Mutex
	driveCacheMu sync.Mutex

	destMu    sync.Mutex
	destLocks map[string]*countedMu

	// taskMu 保护任务文件与缓存。需要同时持 mu 时，先 mu 后 taskMu。
	taskMu    sync.Mutex
	taskCache map[string]*ProjectTasks

	// 文件名目录的后台任务在项目库关闭时取消。
	catCh     chan catalogJob
	catCtx    context.Context
	catCancel context.CancelFunc
	catalog   catalogState

	scanCounts scanCountCache
}

// Open 打开（必要时初始化）指定根目录下的项目库。
func Open(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("未设置项目库根目录")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s := &Store{root: abs, scanCounts: scanCountCache{walk: make(chan struct{}, 1)}}
	for _, d := range []string{
		abs,
		s.SysPath(),
		s.SysPath(VersionsDir),
		s.SysPath(VersionsDir, DriveDir),
		s.SysPath(QuarantDir),
		s.SysPath(RecycleDir),
		s.SysPath(AuditDir),
		s.SysPath(DriveDir),
		s.SysPath(DriveDir, DriveRecycleDir),
		s.SysPath(DriveDir, DriveCacheDir),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("创建目录失败 %s: %w", d, err)
		}
	}
	if err := s.load(); err != nil {
		_ = s.Close()
		return nil, err
	}
	s.startCatalog()
	s.noteCatalogRebuild()
	return s, nil
}

// Root 返回项目库根目录。
func (s *Store) Root() string { return s.root }

// SysPath 拼出 _系统 目录下的路径。
func (s *Store) SysPath(parts ...string) string {
	return filepath.Join(append([]string{s.root, SysDir}, parts...)...)
}

func (s *Store) configPath() string { return s.SysPath(ConfigFile) }

func (s *Store) load() error {
	if err := s.openDB(); err != nil {
		return err
	}
	if err := s.ensureSchema(); err != nil {
		return err
	}
	if err := s.migrateLegacy(); err != nil {
		return err
	}
	c, err := s.readConfig()
	if err != nil {
		return err
	}
	normalizeSettings(&c.Settings)
	changed := migrateConfig(c)
	if migrateShareSort(c) {
		changed = true
	}
	s.cfg = c
	if changed {
		return s.save()
	}
	return nil
}

// ConfigVersion 当前元数据结构版本。旧 config.json 的 version 字段沿用这个号。
const ConfigVersion = 2

func defaultConfig() *Config {
	c := &Config{Version: ConfigVersion, Devices: map[string]*Device{}}
	normalizeSettings(&c.Settings)
	return c
}

// migrateConfig 把旧库升到当前版本。Version 小于 2 时按「有上传＝可删除」补齐，
// 避免升级后所有人突然失去删除权。
func migrateConfig(c *Config) bool {
	if c.Version >= ConfigVersion {
		return false
	}
	if c.Version < 2 {
		for _, d := range c.Devices {
			if d == nil || d.Perms == nil {
				continue
			}
			for id, p := range d.Perms {
				p.Delete = p.Upload
				d.Perms[id] = p
			}
		}
	}
	c.Version = ConfigVersion
	return true
}

// migrateShareSort 旧库没有顺序字段时，按名称写成 0、1、2…，保持现有带数字前缀的观感。
func migrateShareSort(c *Config) bool {
	if c == nil || len(c.Shares) < 2 {
		return false
	}
	for _, sh := range c.Shares {
		if sh != nil && sh.Sort != 0 {
			return false
		}
	}
	ordered := append([]*Share(nil), c.Shares...)
	sortedByName(ordered, func(x *Share) string {
		if x == nil {
			return ""
		}
		return x.Name
	})
	for i, sh := range ordered {
		if sh != nil {
			sh.Sort = i
		}
	}
	return true
}

func normalizeSettings(st *Settings) {
	if st.APIPort == 0 {
		st.APIPort = 7820
	}
	if st.DiscoveryPort == 0 {
		st.DiscoveryPort = 7821
	}
	if st.KeepVersions == 0 {
		st.KeepVersions = 8
	}
	if st.RecycleDays == 0 {
		st.RecycleDays = 30
	}
	if st.DriveQuota == 0 {
		st.DriveQuota = DefaultDriveQuota
	}
	if st.DriveQuota > DriveQuotaMax {
		st.DriveQuota = DefaultDriveQuota
	}
	if st.DriveQuotaByAccount != nil {
		for k, v := range st.DriveQuotaByAccount {
			if _, err := strconv.Atoi(k); err != nil || v <= 0 || v > DriveQuotaMax {
				delete(st.DriveQuotaByAccount, k)
			}
		}
	}
}

// save 把内存中的设置、共享、项目、设备写入 meta.db。调用方必须已持有写锁。
func (s *Store) save() error {
	return s.persistConfig(s.cfg)
}

// Save 显式落盘（外部改过设置后调用）。
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save()
}

// Settings 返回设置副本。
func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Settings
}

// UpdateSettings 用回调改设置并落盘。
func (s *Store) UpdateSettings(fn func(*Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.cfg.Settings)
	normalizeSettings(&s.cfg.Settings)
	return s.save()
}

// ---------------------------------------------------------------------------
// 杂项
// ---------------------------------------------------------------------------

// newID 生成 8 字节随机 ID。共享/项目/上传会话都用它，
// ID 与目录名解耦，改名不影响引用。
func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 随机源不可用时退化为时间戳，仍然唯一
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func now() string { return time.Now().Format(TimeFormat) }

// dedupStrings 去重并保持原顺序，空串丢弃。
func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// sortedByName 按名称自然排序（编号按数值：1、1.1、2、10），其余按字节序。
func sortedByName[T any](items []T, name func(T) string) []T {
	sort.SliceStable(items, func(i, j int) bool { return natLess(name(items[i]), name(items[j])) })
	return items
}

// natToken 名字里的一段：文本段 text，或连续编号段 nums（「1.2.10」整体一段，已去前导零）。
type natToken struct {
	text string
	nums []string
}

func natTokens(s string) []natToken {
	var out []natToken
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	for i := 0; i < len(s); {
		if !isDigit(s[i]) {
			j := i
			for j < len(s) && !isDigit(s[j]) {
				j++
			}
			out = append(out, natToken{text: s[i:j]})
			i = j
			continue
		}
		var nums []string
		for {
			j := i
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			n := strings.TrimLeft(s[i:j], "0")
			if n == "" {
				n = "0"
			}
			nums = append(nums, n)
			i = j
			if i+1 < len(s) && s[i] == '.' && isDigit(s[i+1]) {
				i++
				continue
			}
			break
		}
		out = append(out, natToken{nums: nums})
	}
	return out
}

func natLess(a, b string) bool {
	ta, tb := natTokens(a), natTokens(b)
	for i := 0; i < len(ta) && i < len(tb); i++ {
		x, y := ta[i], tb[i]
		if (x.nums != nil) != (y.nums != nil) {
			return x.nums != nil
		}
		if x.nums == nil {
			if x.text != y.text {
				return x.text < y.text
			}
			continue
		}
		for k := 0; k < len(x.nums) && k < len(y.nums); k++ {
			if len(x.nums[k]) != len(y.nums[k]) {
				return len(x.nums[k]) < len(y.nums[k])
			}
			if x.nums[k] != y.nums[k] {
				return x.nums[k] < y.nums[k]
			}
		}
		if len(x.nums) != len(y.nums) {
			return len(x.nums) < len(y.nums)
		}
	}
	if len(ta) != len(tb) {
		return len(ta) < len(tb)
	}
	return a < b
}
