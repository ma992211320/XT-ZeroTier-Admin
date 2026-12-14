// Package model 定义协助端与锁主机 Agent 之间的 JSON 协议。
// 字段名与 PowerShell 版 Agent v1.4.11 逐字段一致，保证新旧两端可互连。
package model

// LockInfo 是 /lockinfo 的响应体。
// schemaVersion=2 只追加字段，旧字段（lockNumber / softwares[].softId|used|total|expire|clients）一律保留。
type LockInfo struct {
	PmAgent     bool       `json:"_pmagent"`
	GeneratedAt string     `json:"generatedAt"`
	Source      string     `json:"source"`
	LockNumber  string     `json:"lockNumber"`
	Company     string     `json:"company"`
	HardwareID  string     `json:"hardwareId"`
	Note        string     `json:"note"`
	Error       string     `json:"error"`
	LiveOnline  LiveOnline `json:"liveOnline"`
	Softwares   []Software `json:"softwares"`
	// 2.6.0 兼容扩展：旧 Agent / 旧协助端没有这些字段也能工作。
	SchemaVersion     int      `json:"schemaVersion"`
	AuthSource        string   `json:"authSource,omitempty"`
	AuthTime          string   `json:"authTime,omitempty"`
	UnmatchedSessions []string `json:"unmatchedSessions,omitempty"`
}

// Software 一条软件授权及其在线占用。
type Software struct {
	SoftID   string `json:"softId"`
	SoftName string `json:"softName"`
	// Used/Total 用指针表达 PS 版的 int-or-null 语义
	Used      *int         `json:"used"`
	Total     *int         `json:"total"`
	Expire    string       `json:"expire"`
	Clients   []Client     `json:"clients"`
	Available *int         `json:"available,omitempty"`
	Modules   []SoftModule `json:"modules,omitempty"`
	Unmatched bool         `json:"unmatched,omitempty"`
}

// SoftModule 授权明文模块段（至少软件ID,模块ID,地区ID；其余 Raw 原样保存、不猜含义）。
type SoftModule struct {
	SoftID   string `json:"softId"`
	ModuleID string `json:"moduleId"`
	RegionID string `json:"regionId"`
	Raw4     string `json:"raw4,omitempty"`
	Raw5     string `json:"raw5,omitempty"`
	Raw6     string `json:"raw6,omitempty"`
	Raw7     string `json:"raw7,omitempty"`
}

// Client 会话模型判定的在线机器（日志无 IP，实时连接反查补充）。
type Client struct {
	IP         string `json:"ip"`
	Machine    string `json:"machine"`
	LastActive string `json:"lastActive"`
}

// LiveOnline 锁服务端口的已建立 TCP 连接（真实客户端 IP）。
type LiveOnline struct {
	Count   int          `json:"count"`
	Clients []LiveClient `json:"clients"`
}

type LiveClient struct {
	IP      string   `json:"ip"`
	Machine string   `json:"machine"`
	Conns   int      `json:"conns"`
	Ports   []string `json:"ports"`
}

// Health 是 /health 的响应体。
type Health struct {
	Status    string   `json:"status"`
	AgentVer  string   `json:"agentVer"`
	Time      string   `json:"time"`
	Endpoints []string `json:"endpoints"`
}

// Status 是 /status 的响应体。
type Status struct {
	PmAgent     bool           `json:"_pmagent"`
	Kind        string         `json:"kind"`
	GeneratedAt string         `json:"generatedAt"`
	Host        string         `json:"host"`
	ZeroTier    ZeroTierStatus `json:"zeroTier"`
	Pinming     PinmingStatus  `json:"pinming"`
	Firewall    FirewallStatus `json:"firewall"`
	Error       *string        `json:"error"`
}

type ZeroTierStatus struct {
	Service    *string  `json:"service"`
	Info       *string  `json:"info"`
	Networks   []string `json:"networks"`
	AdapterIPs []string `json:"adapterIps"`
}

type PinmingStatus struct {
	Service      *string       `json:"service"`
	Processes    []ProcessInfo `json:"processes"`
	Listen       []string      `json:"listen"`
	Loopback7799 bool          `json:"loopback7799"`
	Loopback7800 bool          `json:"loopback7800"`
}

type ProcessInfo struct {
	Name  string `json:"name"`
	PID   int    `json:"pid"`
	MemKB int    `json:"memKB"`
}

type FirewallStatus struct {
	ZtProfile *string `json:"ztProfile"`
}

// IntPtr 便捷构造 *int。
func IntPtr(v int) *int { return &v }
