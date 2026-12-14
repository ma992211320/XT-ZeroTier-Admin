// Package pmclient 是用户端的业务层：连接配置、API 调用、传输队列。
// 不含界面代码，可单独测试。
package pmclient

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// Config 用户端本地配置，存 %APPDATA%\PinmingProjects\client.json。
//
// Secret 是本机身份凭证，首次运行生成后就不再变；储存端只存它的 sha256。
// 这个文件泄露等于身份泄露，所以权限设成仅本人可读。
type Config struct {
	Host     string `json:"host"`     // 储存端 IP
	Port     int    `json:"port"`     // 储存端 API 端口
	DeviceID string `json:"deviceId"` // 机器指纹
	Secret   string `json:"secret"`   // 设备令牌明文
	LastSave string `json:"lastSave"` // 上次选择的下载目录
	// AddNetworkPlaces 旧版总开关。迁移完成后会清掉。缺省（nil）当作开启。
	AddNetworkPlaces *bool `json:"addNetworkPlaces,omitempty"`
	// NetworkPlaces 每个共享是否挂到「此电脑 → 网络位置」，key 是共享 ID。
	NetworkPlaces map[string]bool `json:"networkPlaces,omitempty"`
	// ScopedNetworkPlaces keeps each account and storage's checkboxes independent.
	ScopedNetworkPlaces map[string]map[string]bool `json:"scopedNetworkPlaces,omitempty"`
	// PlacesMigrated 为 true 后，未单独勾选的共享默认不挂。
	PlacesMigrated bool `json:"placesMigrated,omitempty"`
	// ZeroTierNetworkID 上次在连接框填写的 16 位网络 ID。
	ZeroTierNetworkID string `json:"zeroTierNetworkId,omitempty"`
	// DriveFolder 本机网盘同步目录。
	DriveFolder string `json:"driveFolder,omitempty"`
	// DriveSync 是否每 5 秒与储存端对齐。
	DriveSync bool `json:"driveSync,omitempty"`
	// LANAddrs 储存端上次报来的局域网地址，ZeroTier 没起来时也能先试局域网直连。
	LANAddrs []string `json:"lanAddrs,omitempty"`
	// InstallID 当前储存端的安装 ID。按它认储存端，换 IP、走局域网都还是同一台。
	InstallID string `json:"installId,omitempty"`
	// Servers 连过的储存端，界面上按名字切换。
	Servers []KnownServer `json:"servers,omitempty"`
	// DriveServer 网盘同步绑定的储存端（安装 ID）。切到别的储存端时同步暂停，
	// 免得把两台的网盘混在一起，或把这台没有的文件当成「远端已删」删掉本机副本。
	DriveServer string `json:"driveServer,omitempty"`
}

// KnownServer 连过的一台储存端。
type KnownServer struct {
	BackupHosts []string `json:"backupHosts,omitempty"`
	InstallID   string   `json:"installId"`
	Name        string   `json:"name"`
	Host        string   `json:"host"` // ZeroTier 主地址
	Port        int      `json:"port"`
	LANAddrs    []string `json:"lanAddrs,omitempty"`
	LastUsed    string   `json:"lastUsed,omitempty"`
}

func cloneConfig(src *Config) *Config {
	if src == nil {
		return &Config{}
	}
	cfg := *src
	if src.AddNetworkPlaces != nil {
		on := *src.AddNetworkPlaces
		cfg.AddNetworkPlaces = &on
	}
	cfg.NetworkPlaces = maps.Clone(src.NetworkPlaces)
	cfg.ScopedNetworkPlaces = maps.Clone(src.ScopedNetworkPlaces)
	for key, places := range cfg.ScopedNetworkPlaces {
		cfg.ScopedNetworkPlaces[key] = maps.Clone(places)
	}
	cfg.LANAddrs = slices.Clone(src.LANAddrs)
	cfg.Servers = slices.Clone(src.Servers)
	for i := range cfg.Servers {
		cfg.Servers[i].LANAddrs = slices.Clone(src.Servers[i].LANAddrs)
		cfg.Servers[i].BackupHosts = slices.Clone(src.Servers[i].BackupHosts)
	}
	return &cfg
}

// NetworkPlacesOn 旧版总开关：缺省当作开启。只给升级迁移用。
func (c *Config) NetworkPlacesOn() bool {
	return c == nil || c.AddNetworkPlaces == nil || *c.AddNetworkPlaces
}

// PlaceOn 某个共享是否应出现在此电脑的网络位置。
func (c *Config) PlaceOn(shareID string) bool {
	if c == nil || shareID == "" {
		return false
	}
	if v, ok := c.NetworkPlaces[shareID]; ok {
		return v
	}
	if !c.PlacesMigrated {
		return c.NetworkPlacesOn()
	}
	return false
}

// SetPlaceOn 记下某个共享要不要挂到此电脑。
func (c *Config) SetPlaceOn(shareID string, on bool) {
	if c == nil || shareID == "" {
		return
	}
	if c.NetworkPlaces == nil {
		c.NetworkPlaces = map[string]bool{}
	}
	c.NetworkPlaces[shareID] = on
	c.PlacesMigrated = true
	c.AddNetworkPlaces = nil
}

// EnsurePlacesMigrated 把旧总开关收成「当时已有的共享」逐项勾选。
// 旧版开着时：给当前共享列表写 true，之后新共享默认不挂。
// 还没拿到共享列表时不收尾，以免把已挂的入口清掉。
func (c *Config) EnsurePlacesMigrated(shareIDs []string) bool {
	if c == nil || c.PlacesMigrated {
		return false
	}
	oldOn := c.NetworkPlacesOn()
	if oldOn && len(shareIDs) == 0 {
		return false
	}
	if c.NetworkPlaces == nil {
		c.NetworkPlaces = map[string]bool{}
	}
	if oldOn {
		for _, id := range shareIDs {
			if id == "" {
				continue
			}
			if _, ok := c.NetworkPlaces[id]; !ok {
				c.NetworkPlaces[id] = true
			}
		}
	}
	c.PlacesMigrated = true
	c.AddNetworkPlaces = nil
	return true
}

// ConfigPath 配置文件位置。
func ConfigPath() string {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "pinming-projects-client")
	}
	return filepath.Join(dir, "PinmingProjects", "client.json")
}

// LoadConfig 读配置；不存在时生成一份带新指纹和新令牌的。
func LoadConfig() (*Config, error) {
	path := ConfigPath()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		c := &Config{
			DeviceID:       MachineFingerprint(),
			Secret:         store.NewSecret(),
			PlacesMigrated: true, // 新安装按共享勾选，默认不挂
		}
		return c, SaveConfig(c)
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	// 老配置或被改坏时补齐，避免每次启动都当成新设备去注册
	changed := false
	if c.DeviceID == "" {
		c.DeviceID = MachineFingerprint()
		changed = true
	}
	if c.Secret == "" {
		c.Secret = store.NewSecret()
		changed = true
	}
	if changed {
		_ = SaveConfig(&c)
	}
	return &c, nil
}

// SaveConfig 落盘。
func SaveConfig(c *Config) error {
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// MachineFingerprint 生成一个跨重启稳定的机器标识。
//
// 只用于「认出这是同一台机器」和界面显示，不是凭证——真正的凭证是 Secret。
// 所以这里不需要防伪造，稳定就够了。
func MachineFingerprint() string {
	seed := winsys.Hostname() + "\x1f" + winsys.CurrentUser() + "\x1f" + machineGUID()
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:8])
}
