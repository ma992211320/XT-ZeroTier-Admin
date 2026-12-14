// Package prodlock 检测并修复各业务软件自己的独立网络锁配置（主程序同目录 jencli.ini）。
// 与 pmnet 分开：盒子/PmNet 仍改 5 个键且 Check=2；独立客户端默认只改 LoadNetUrl 和 Online。
package prodlock

import "time"

// 锁客户端模式。
const (
	ModeIndependent           = "independent"
	ModeIndependentMissingINI = "independent_missing_ini"
	ModeSharedBox             = "shared_box"
)

// 修复策略。盒子不走本包。
const (
	ProfileWocai   = "wocai"
	ProfileDefault = "independent"
)

const (
	ConfigName     = "jencli.ini"
	RockeyName     = "rockeyInfo.ini"
	ConfigToolName = "新加密锁客户端配置程序.exe"
	wantOnline     = "1"
	secURL         = "ComponentUrl"
	keyURL         = "LoadNetUrl"
	secEnc         = "EncryptTypeSet"
	keyOnline      = "Online"
	keyZjLock      = "ZjLock"
	secOnline      = "OnlineParamSet"
	keyCheck       = "CheckNetLockWhenLocalLockEnabled"
	keySearch      = "AutoSearch"
	wocaiSoftID    = 261
)

// Expected 期望的锁主机（来自协助端设置，不写死盘符）。
type Expected struct {
	Host string
	Port int
}

// URL 拼 LoadNetUrl。
func (e Expected) URL() string {
	return "http://" + trim(e.Host) + ":" + itoa(e.Port)
}

// AuthContext 上次诊断读到的锁授权。Known=false 表示还没检测/读锁。
type AuthContext struct {
	Known bool
	Items []AuthItem
}

// AuthItem 锁上一条软件授权（只用于对照 SoftId）。
type AuthItem struct {
	SoftID   string
	SoftName string
	Total    *int
	Expire   string
}

// Product 已安装程序列表里的一条，供批量检测。
type Product struct {
	ProductKey string
	Name       string
	ExePath    string
}

// Options 一次检测的输入。
type Options struct {
	ExePath         string
	Name            string
	ProductKey      string
	ProductName     string // 版本资源产品名，可空
	Expected        Expected
	Auth            AuthContext
	LaunchAfter     time.Time // 零值：不扫历史「学习版」
	LogSizeBefore   int64     // <0 表示未知，只用时间戳行
	TCPTimeout      time.Duration
	SkipTCP         bool
	CachedReachable *bool
	Now             time.Time
}

// Report 一个业务软件的独立锁配置检测结果。
type Report struct {
	ProductKey              string `json:"productKey"`
	Name                    string `json:"name"`
	ExePath                 string `json:"exePath"`
	Profile                 string `json:"profile"`
	Mode                    string `json:"mode"`
	ConfigPath              string `json:"configPath"`
	ConfigToolPath          string `json:"configToolPath"`
	RockeyPath              string `json:"rockeyPath"`
	LogPath                 string `json:"logPath"`
	SoftwareID              int    `json:"softwareId"`
	LoadNetURL              string `json:"loadNetUrl"`
	Online                  string `json:"online"`
	ZjLock                  string `json:"zjLock"`
	CheckMode               string `json:"checkMode"`
	AutoSearch              string `json:"autoSearch"`
	AreaID                  string `json:"areaId"`
	RockeyInfo              string `json:"rockeyInfo"`
	RunMode                 string `json:"runMode"`
	ServerConfigured        bool   `json:"serverConfigured"`
	NewNetLockEnabled       bool   `json:"newNetLockEnabled"`
	ServerReachable         bool   `json:"serverReachable"`
	Authorized              *bool  `json:"authorized"`
	AuthText                string `json:"authText"`
	Running                 bool   `json:"running"`
	NeedRepair              bool   `json:"needRepair"`
	CanRepair               bool   `json:"canRepair"`
	HasConfigTool           bool   `json:"hasConfigTool"`
	LearningVersionDetected bool   `json:"learningVersionDetected"`
	Diagnostic              string `json:"diagnostic"`
	Summary                 string `json:"summary"`
	Level                   string `json:"level"`
}
