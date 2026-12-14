// Package rprint XT远程打印：把 USB 打印机共享到 ZeroTier 网络，外面的电脑点打印就直接出纸。
//
// 两头同一个程序：
//   - 共享端（接打印机的电脑）：服务监听 9640 端口，收到打印数据先落临时文件、
//     gzip 校验通过后整份交给本机后台打印（RAW），中途断线不会打出半份乱码；
//   - 使用端（外面的电脑）：本机装同型号驱动，打印端口指向 127.0.0.1 上的转发器，
//     转发器把打印数据压缩后转给共享端。共享端连不上时直接断开，
//     Windows 后台打印会把作业留在队列里自动重试。
//
// 比 Windows 共享打印机快的原因：SMB/RPC 打印要来回交互成百上千次，
// ZeroTier 延迟一高就拖成几分钟；这里整份数据一条连接发完，只有一次往返。
package rprint

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ShareConfig 共享端设置。
type ShareConfig struct {
	Prices   map[string]PaidPrinter `json:"prices,omitempty"`
	Enabled  bool                   `json:"enabled"`
	Port     int                    `json:"port"`
	Key      string                 `json:"key"`      // 访问口令，空表示 ZeroTier/局域网内都能用
	Printers []string               `json:"printers"` // 共享出去的本机打印机名
}

// Remote 使用端添加的一台远程打印机。
type Remote struct {
	PaidSides string       `json:"paidSides,omitempty"`
	Paid      *PaidPrinter `json:"paid,omitempty"`
	ID        string       `json:"id"`
	HostName  string       `json:"hostName"`  // 共享端电脑名
	Addrs     []string     `json:"addrs"`     // 共享端地址，按优先顺序（ZeroTier、局域网）
	Port      int          `json:"port"`      // 共享端端口
	Key       string       `json:"key"`       // 访问口令
	Printer   string       `json:"printer"`   // 共享端上的打印机名
	Driver    string       `json:"driver"`    // 驱动名，两边一致
	LocalName string       `json:"localName"` // 本机看到的打印机名
	LocalPort int          `json:"localPort"` // 本机转发器端口
	AddedAt   string       `json:"addedAt"`
	// Mode 空或 raw：原样转发（本机装同型号驱动，Windows 用）；pdf：发 PDF 由共享端用它的驱动打（Mac 用）。
	Mode string `json:"mode,omitempty"`
	// Queue 本机打印队列名。Mac 上队列名只能是 ASCII，和显示名 LocalName 不同；为空时就是 LocalName。
	Queue string `json:"queue,omitempty"`
}

// ModePDF Remote.Mode 的 PDF 模式。
const ModePDF = "pdf"

// QueueName 本机打印队列名。
func (r Remote) QueueName() string {
	if r.Queue != "" {
		return r.Queue
	}
	return r.LocalName
}

// Config 本机全部设置，服务和设置界面共用一份文件。
type Config struct {
	Share     ShareConfig `json:"share"`
	Remotes   []Remote    `json:"remotes"`
	ZTNetwork string      `json:"ztNetwork"` // 上次加入的 ZeroTier 网络 ID，界面预填
}

// DataDir 数据目录：Windows 是 %ProgramData%\XTRemotePrint，Mac 是 /Library/Application Support/XTRemotePrint。
func DataDir() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join("/Library/Application Support", DataDirName)
	}
	base := os.Getenv("ProgramData")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, DataDirName)
}

// ConfigPath 设置文件。
func ConfigPath() string { return filepath.Join(DataDir(), "config.json") }

var cfgMu sync.Mutex

// LoadConfig 读设置；文件不存在时返回默认值。
func LoadConfig(path string) (*Config, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := &Config{}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.normalize()
			return c, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	c.normalize()
	return c, nil
}

// SaveConfig 原子写：先写临时文件再改名，服务读到的永远是完整文件。
func SaveConfig(path string, c *Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c.normalize()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *Config) normalize() {
	if c.Share.Port <= 0 || c.Share.Port > 65535 {
		c.Share.Port = DefaultPort
	}
	c.Share.Key = strings.TrimSpace(c.Share.Key)
	for i := range c.Remotes {
		if c.Remotes[i].Port <= 0 {
			c.Remotes[i].Port = DefaultPort
		}
	}
}

// Shared 这台打印机有没有共享出去。
func (s ShareConfig) Shared(name string) bool {
	for _, p := range s.Printers {
		if strings.EqualFold(p, name) {
			return true
		}
	}
	return false
}

// FreeLocalPort 给新加的远程打印机挑一个没用过的本机端口。
func (c *Config) FreeLocalPort() (int, error) {
	used := map[int]bool{}
	for _, r := range c.Remotes {
		used[r.LocalPort] = true
	}
	for p := localPortBase; p <= localPortMax; p++ {
		if !used[p] {
			return p, nil
		}
	}
	return 0, errors.New("远程打印机太多了，请先删掉不用的")
}

// FindRemote 按 ID 找远程打印机。
func (c *Config) FindRemote(id string) (int, *Remote) {
	for i := range c.Remotes {
		if c.Remotes[i].ID == id {
			return i, &c.Remotes[i]
		}
	}
	return -1, nil
}

// NewID 随机 ID。
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
