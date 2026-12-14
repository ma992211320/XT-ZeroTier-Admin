// Package pminstall 检测本机品茗业务软件是否真实安装，以及能否被品茗盒子+工作台识别。
// 盒子缓存只能证明「工作台曾识别到」，最终状态必须由缓存记录 + 主 EXE 现场验证共同决定。
package pminstall

import "time"

// InstallStatus 本机安装状态。
type InstallStatus string

const (
	InstallVerified     InstallStatus = "installed"
	InstallStale        InstallStatus = "stale"
	InstallDriveOffline InstallStatus = "drive_offline"
	InstallDiscovered   InstallStatus = "discovered"
	InstallUnknown      InstallStatus = "unknown"
)

// PMBoxVisibility 该产品在品茗盒子工作台中的可见性。
type PMBoxVisibility string

const (
	PMBoxVisible     PMBoxVisibility = "visible"
	PMBoxNotVisible  PMBoxVisibility = "not_visible"
	PMBoxUnavailable PMBoxVisibility = "box_unavailable"
)

// InstalledPMSoftware 一条业务软件检测结果。
type InstalledPMSoftware struct {
	ProductKey       string          `json:"productKey"`
	SoftType         int             `json:"softType"`
	Name             string          `json:"name"`
	Area             string          `json:"area"`
	CachedVersion    string          `json:"cachedVersion"`
	FileVersion      string          `json:"fileVersion"`
	RegistryVersion  string          `json:"registryVersion,omitempty"`
	EffectiveVersion string          `json:"effectiveVersion"`
	InstallDate      string          `json:"installDate"`
	InstallLocation  string          `json:"installLocation"`
	ExeName          string          `json:"exeName"`
	ExePath          string          `json:"exePath"`
	Status           InstallStatus   `json:"status"`
	HasUpdate        bool            `json:"hasUpdate"`
	UpdateSource     string          `json:"updateSource"`
	UpdateText       string          `json:"updateText"`
	DiscoverySource  string          `json:"discoverySource"`
	CacheModifiedAt  time.Time       `json:"cacheModifiedAt"`
	PMBoxVisibility  PMBoxVisibility `json:"pmBoxVisibility"`
	Warning          string          `json:"warning"`
}

// CommonComponent 公共组件（品茗盒子+、PmNet），不计入业务实际安装。
type CommonComponent struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Version   string `json:"version"`
	ExePath   string `json:"exePath"`
	Installed bool   `json:"installed"`
}

// BoxInfo 品茗盒子+ 定位与缓存读取情况。Installed 以 PMBox.exe 为准，
// 与 boxsetup 的「能找到 ReadLock.exe」不是同一套语义。
type BoxInfo struct {
	Installed     bool   `json:"installed"`
	Name          string `json:"name"`
	ExePath       string `json:"exePath"`
	Version       string `json:"version"`
	CachePath     string `json:"cachePath"`
	CacheReadable bool   `json:"cacheReadable"`
	CacheError    string `json:"cacheError"`
}

// Report 一次完整检测。
type Report struct {
	Box               BoxInfo                `json:"box"`
	CachePath         string                 `json:"cachePath"`
	CacheReadable     bool                   `json:"cacheReadable"`
	CacheModifiedAt   time.Time              `json:"cacheModifiedAt"`
	CacheTimeText     string                 `json:"cacheTimeText"`
	CacheFreshness    string                 `json:"cacheFreshness"`
	CacheWarning      string                 `json:"cacheWarning"`
	ProductCount      int                    `json:"productCount"`
	InstanceCount     int                    `json:"instanceCount"`
	InstalledCount    int                    `json:"installedCount"`
	StaleCount        int                    `json:"staleCount"`
	DriveOfflineCount int                    `json:"driveOfflineCount"`
	DiscoveredCount   int                    `json:"discoveredCount"`
	UnknownCount      int                    `json:"unknownCount"`
	ScanWarning       string                 `json:"scanWarning"`
	Commons           []CommonComponent      `json:"commons"`
	Products          []InstalledPMSoftware  `json:"products"`
}

// CanLaunch 仅真实存在的主程序可启动（路径失效、盘符离线不行）。
func CanLaunch(status InstallStatus) bool {
	return status == InstallVerified || status == InstallDiscovered
}

// Options 一次检测的输入。
type Options struct {
	Hint        string
	ExtraEXEs   []string
	ScanTimeout time.Duration
	Now         time.Time
}

// UninstallEntry 卸载表一项（比 pmpath.Product 多 Publisher / DisplayIcon）。
type UninstallEntry struct {
	Name        string
	Version     string
	Publisher   string
	Location    string
	DisplayIcon string
}

// PMBoxSoftDictionary 对应 soft_dic.cache。
type PMBoxSoftDictionary struct {
	AreaList []string        `json:"areaList"`
	SoftList []PMBoxSoftware `json:"softList"`
}

// PMBoxSoftware 工作台一条软件记录。JSON 字段名与盒子缓存保持一致。
type PMBoxSoftware struct {
	Version         string       `json:"sVersion"`
	UninstallString string       `json:"_sUninstallString"`
	IsMainVersion   bool         `json:"IsMainVerSion"`
	InstallDate     string       `json:"sInstallDate"`
	Success         bool         `json:"bSuccess"`
	SoftType        int          `json:"nSoftType"`
	VersionNeed     string       `json:"sVersion_Need"`
	HasUpdate       bool         `json:"hasUpdate"`
	DisplayIcon     string       `json:"sDisplayIcon"`
	Area            string       `json:"sArea"`
	Publisher       string       `json:"sPublisher_Sub"`
	DisplayName     string       `json:"sDisplayName_Sub"`
	ExeName         string       `json:"sExeName"`
	InstallLocation string       `json:"sInstallLocation"`
	Child           []PMBoxChild `json:"child"`
}

// PMBoxChild 缓存中的子项（解析保留，不单独计入产品）。
type PMBoxChild struct {
	SoftType int    `json:"nSoftType"`
	Name     string `json:"sName"`
}

type foundExe struct {
	Path    string
	Name    string
	Area    string
	Version string
	Source  string
	Exists  bool
}
