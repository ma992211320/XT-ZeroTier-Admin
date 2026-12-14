// Package panel 储存端 UI 调用本站桌面 JSON API。
package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultBase 官网面板。
const DefaultBase = "https://zero.kj1001.top"

// User 账号公开字段。
type User struct {
	ID          int      `json:"id"`
	Username    string   `json:"username"`
	Email       string   `json:"email"`
	Role        string   `json:"role"`
	Balance     string   `json:"balance"`
	ZeroTierID  *string  `json:"zerotier_id"`
	ZeroTierIDs []string `json:"zerotier_ids"`
	AccountType string   `json:"account_type"`
	CompanyName string   `json:"company_name"`
	// Membership 会员等级与到期（网站 2026-10-28 起返回，老网站为 nil）。
	Membership *Membership `json:"membership,omitempty"`
}

// Membership 平台会员：tier 为 free/pro/ultra/admin。
type Membership struct {
	Tier      string `json:"tier"`
	Name      string `json:"name"`
	Active    bool   `json:"active"`
	ExpiresAt string `json:"expires_at"`
	DaysLeft  int    `json:"days_left"`
}

// Session 登录/注册成功。
type Session struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
	User      User   `json:"user"`
}

// Product 商城商品。
type Product struct {
	ID                int           `json:"id"`
	ProductType       string        `json:"product_type"`
	Name              string        `json:"name"`
	Description       string        `json:"description"`
	Price             string        `json:"price"`
	DurationDays      int           `json:"duration_days"`
	ServerName        string        `json:"server_name"`
	TargetNetworkID   string        `json:"target_network_id"`
	TargetNetworkName string        `json:"target_network_name"`
	Tiers             []ProductTier `json:"tiers"`
}

// ProductTier 网络商品授权档位。
type ProductTier struct {
	ID    int    `json:"id"`
	Seats int    `json:"seats"`
	Price string `json:"price"`
}

// Network 我的网络。
type Network struct {
	DBID            int       `json:"db_id"`
	NetworkID       string    `json:"network_id"`
	Name            string    `json:"name"`
	LifecycleStatus string    `json:"lifecycle_status"`
	ExpiryDate      string    `json:"expiry_date"`
	MemberCount     int       `json:"member_count"`
	MyMember        *MyMember `json:"my_member"`
}

// MyMember 本账号节点在该网的授权。
type MyMember struct {
	Authorized bool   `json:"authorized"`
	ExpiryAt   string `json:"expiry_at"`
}

// StoragedLicenseInfo 网站上的储存端授权摘要。
type StoragedLicenseInfo struct {
	Purchased   bool   `json:"purchased"`
	Usable      bool   `json:"usable"`
	Bound       bool   `json:"bound"`
	Expired     bool   `json:"expired"`
	Disabled    bool   `json:"disabled"`
	ExpiresAt   string `json:"expires_at"`
	InstallID   string `json:"install_id"`
	MachineName string `json:"machine_name"`
	DailyCode   string `json:"daily_code"`
	LastSyncAt  string `json:"last_sync_at"`
}

// StoragedTicket 网站签发的 24 小时许可票。
type StoragedTicket struct {
	InstallID  string `json:"install_id"`
	UserID     int    `json:"user_id"`
	Exp        int64  `json:"exp"`
	ServerTime int64  `json:"server_time"`
	DailyCode  string `json:"daily_code"`
	Signature  string `json:"signature"`
	PublicKey  string `json:"public_key"`
}

// StoragedActivate 激活成功：续票令牌只出现这一次。
type StoragedActivate struct {
	RefreshToken string              `json:"refresh_token"`
	Ticket       StoragedTicket      `json:"ticket"`
	License      StoragedLicenseInfo `json:"license"`
}

// PurchaseResult 购买结果。
type PurchaseResult struct {
	OrderID     int    `json:"order_id"`
	Type        string `json:"type"`
	NetworkID   string `json:"network_id"`
	NetworkDBID int    `json:"network_db_id"`
	NetworkName string `json:"network_name"`
	ExpiryAt    string `json:"expiry_at"`
	MemberAddr  string `json:"member_address"`
	Authorized  bool   `json:"authorized"`
	SeatLimit   int    `json:"seat_limit"`
	TierID      int    `json:"tier_id"`
}

// APIError 桌面 API 业务错误。
type APIError struct {
	Code    string
	Message string
	Data    map[string]any
	HTTP    int
}

func (e *APIError) Error() string {
	if e == nil || e.Message == "" {
		return "请求失败"
	}
	return e.Message
}

// IsNotFound 网站尚未部署桌面接口。
func IsNotFound(err error) bool {
	ae, ok := err.(*APIError)
	return ok && ae.HTTP == http.StatusNotFound
}

// IsTokenInvalid 令牌失效。
func IsTokenInvalid(err error) bool {
	ae, ok := err.(*APIError)
	return ok && (ae.Code == "TOKEN_INVALID" || ae.HTTP == http.StatusUnauthorized)
}

// Client 面板客户端。
type Client struct {
	Base    string
	On401   func()
	Timeout time.Duration
	http    *http.Client
}

// New 建客户端。base 空则用官网。
func New(base string) *Client {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = DefaultBase
	}
	d := 15 * time.Second
	return &Client{
		Base:    base,
		Timeout: d,
		http:    &http.Client{Timeout: d},
	}
}

func (c *Client) do(method, path, token string, body any) (json.RawMessage, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, rdr)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上面板：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, &APIError{Code: "NOT_FOUND", Message: "服务端暂不支持，请稍后", HTTP: 404}
	}
	var env struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("面板返回异常（HTTP %d）", resp.StatusCode)
	}
	if !env.OK {
		var data map[string]any
		_ = json.Unmarshal(env.Data, &data)
		ae := &APIError{Code: env.Code, Message: env.Message, Data: data, HTTP: resp.StatusCode}
		if ae.Code == "TOKEN_INVALID" || resp.StatusCode == http.StatusUnauthorized {
			if c.On401 != nil {
				c.On401()
			}
		}
		if ae.Message == "" {
			ae.Message = "请求失败"
		}
		return nil, ae
	}
	return env.Data, nil
}

func decodeData(raw json.RawMessage, out any) error {
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Login 邮箱登录。
func (c *Client) Login(email, password, device, product string) (*Session, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/login", "", map[string]string{
		"email": email, "password": password, "device_name": device, "product": product,
	})
	if err != nil {
		return nil, err
	}
	var s Session
	if err := decodeData(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Register 桌面注册（不填 ZeroTier ID）。
func (c *Client) Register(username, email, password, confirm, invite, device, product, accountType, companyName, emailCode, verificationToken string) (*Session, error) {
	if err := validateRegistrationProof(emailCode, verificationToken); err != nil {
		return nil, err
	}
	raw, err := c.do(http.MethodPost, "/api/desktop/register", "", map[string]string{
		"username": username, "email": email, "password": password,
		"confirm_password": confirm, "invite_ref": invite,
		"device_name": device, "product": product,
		"account_type": accountType, "company_name": companyName,
		"email_code": emailCode, "verification_token": verificationToken,
	})
	if err != nil {
		return nil, err
	}
	var s Session
	if err := decodeData(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Me 当前用户。
func (c *Client) Me(token string) (*User, error) {
	raw, err := c.do(http.MethodGet, "/api/desktop/me", token, nil)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		User User `json:"user"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return nil, err
	}
	return &wrap.User, nil
}

// IdentityTicket 网站签发的储存端身份票，原样转交储存端验签。
type IdentityTicket struct {
	InstallID  string `json:"install_id"`
	AccountID  int    `json:"account_id"`
	Name       string `json:"name"`
	Exp        int64  `json:"exp"`
	ServerTime int64  `json:"server_time"`
	Signature  string `json:"signature"`
}

// IssueIdentity 为某台储存端换一张身份票。
func (c *Client) IssueIdentity(token, installID string) (*IdentityTicket, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/software/identity", token, map[string]string{
		"install_id": installID,
	})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Ticket IdentityTicket `json:"ticket"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return nil, err
	}
	return &wrap.Ticket, nil
}

// Logout 作废令牌。
func (c *Client) Logout(token string) error {
	_, err := c.do(http.MethodPost, "/api/desktop/logout", token, map[string]any{})
	return err
}

// WebTicket 一次性网页登录票。
type WebTicket struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int    `json:"expires_in"`
	Path      string `json:"path"`
}

// IssueWebTicket 用桌面令牌换一张短时一次性网页登录票。
func (c *Client) IssueWebTicket(token string) (*WebTicket, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/web-ticket", token, map[string]any{})
	if err != nil {
		return nil, err
	}
	var t WebTicket
	if err := decodeData(raw, &t); err != nil {
		return nil, err
	}
	if t.Path == "" && t.Ticket != "" {
		t.Path = "/sso/web?ticket=" + t.Ticket
	}
	return &t, nil
}

// Products 可见商品。
func (c *Client) Products(token string) ([]Product, error) {
	raw, err := c.do(http.MethodGet, "/api/desktop/products", token, nil)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Products []Product `json:"products"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return nil, err
	}
	if wrap.Products == nil {
		wrap.Products = []Product{}
	}
	return wrap.Products, nil
}

// CheckName 网络名是否可用。
func (c *Client) CheckName(token string, productID int, name string) (bool, string, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/networks/check-name", token, map[string]any{
		"product_id": productID, "network_name": name,
	})
	if err != nil {
		return false, "", err
	}
	var wrap struct {
		Available bool   `json:"available"`
		Message   string `json:"message"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return false, "", err
	}
	return wrap.Available, wrap.Message, nil
}

// Purchase 余额购买。
func (c *Client) Purchase(token, requestID string, productID int, networkName, memberAddr string, tierID int) (*PurchaseResult, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/purchase", token, map[string]any{
		"client_request_id": requestID,
		"product_id":        productID,
		"network_name":      networkName,
		"member_address":    memberAddr,
		"tier_id":           tierID,
	})
	if err != nil {
		if ae, ok := err.(*APIError); ok && ae.Code == "DUPLICATE_REQUEST" {
			var r PurchaseResult
			b, _ := json.Marshal(ae.Data)
			_ = json.Unmarshal(b, &r)
			if r.NetworkID != "" || r.OrderID > 0 {
				return &r, nil
			}
		}
		return nil, err
	}
	var r PurchaseResult
	if err := decodeData(raw, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Networks 我开通的网络。
func (c *Client) Networks(token string) ([]Network, error) {
	raw, err := c.do(http.MethodGet, "/api/desktop/networks", token, nil)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Networks []Network `json:"networks"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return nil, err
	}
	if wrap.Networks == nil {
		wrap.Networks = []Network{}
	}
	return wrap.Networks, nil
}

// BindNode 把一枚 ZeroTier 地址追加到账号，可绑多枚。
func (c *Client) BindNode(token, address, device string) (bound bool, ztID string, err error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/nodes/bind", token, map[string]string{
		"address": address, "device_name": device,
	})
	if err != nil {
		return false, "", err
	}
	var wrap struct {
		Bound      bool   `json:"bound"`
		ZeroTierID string `json:"zerotier_id"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return false, "", err
	}
	return wrap.Bound, wrap.ZeroTierID, nil
}

// UnbindNode 解绑本账号下的一枚 ZeroTier 地址。
func (c *Client) UnbindNode(token, address string) error {
	_, err := c.do(http.MethodPost, "/api/desktop/nodes/unbind", token, map[string]string{
		"address": address,
	})
	return err
}

// StoragedLicense 查询本账号储存端授权。
func (c *Client) StoragedLicense(token string) (*StoragedLicenseInfo, error) {
	raw, err := c.do(http.MethodGet, "/api/desktop/software/license", token, nil)
	if err != nil {
		return nil, err
	}
	var info StoragedLicenseInfo
	if err := decodeData(raw, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// ActivateStoraged 绑定本机安装 ID，返回续票令牌和 24 小时票。
func (c *Client) ActivateStoraged(token, installID, machine string) (*StoragedActivate, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/software/activate", token, map[string]string{
		"install_id": installID, "machine_name": machine,
	})
	if err != nil {
		return nil, err
	}
	var out StoragedActivate
	if err := decodeData(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenewStoragedTicket 用续票令牌换新票（服务调用，不带用户登录令牌）。
func (c *Client) RenewStoragedTicket(installID, refreshToken string) (*StoragedTicket, error) {
	raw, err := c.do(http.MethodPost, "/api/desktop/software/ticket", "", map[string]string{
		"install_id": installID, "refresh_token": refreshToken,
	})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Ticket StoragedTicket `json:"ticket"`
	}
	if err := decodeData(raw, &wrap); err != nil {
		return nil, err
	}
	return &wrap.Ticket, nil
}

// AclShareSnap 上报给网站的共享。
type AclShareSnap struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Sort int    `json:"sort"`
	// 下面几项给网站「共享与项目」页用（CS1.0.18 起）
	Dir          string   `json:"dir"`
	Categories   []string `json:"categories"`
	Types        []string `json:"types"`
	KeepVer      int      `json:"keep_ver"`
	NoCreate     bool     `json:"no_create"`
	ExternalPath string   `json:"external_path,omitempty"`
	Projects     int      `json:"projects"`
}

// AclProjectSnap 上报给网站的项目。
type AclProjectSnap struct {
	ID        string `json:"id"`
	ShareID   string `json:"share_id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
	TaskDone  int    `json:"task_done"`
	TaskTotal int    `json:"task_total"`
	TaskNow   string `json:"task_now"`
}

// AclPermSnap 单共享权限。
type AclPermSnap struct {
	Download bool `json:"download"`
	Upload   bool `json:"upload"`
	Delete   bool `json:"delete"`
	Move     bool `json:"move"`
	Cloud    bool `json:"cloud"`
}

// AclDeviceSnap 上报给网站的用户端设备（观测字段）。
type AclDeviceSnap struct {
	ID          string                 `json:"id"`
	Machine     string                 `json:"machine"`
	User        string                 `json:"user"`
	IP          string                 `json:"ip"`
	AccountID   int                    `json:"account_id"`
	AccountName string                 `json:"account_name"`
	Status      string                 `json:"status"`
	Perms       map[string]AclPermSnap `json:"perms"`
	CreatedAt   string                 `json:"created_at"`
	LastSeenAt  string                 `json:"last_seen_at"`
	// ClientVersion 用户端版本（用户端 2026-10-28 起上报）。
	ClientVersion string `json:"client_version"`
}

// AclCommand 网站待执行指令。
type AclCommand struct {
	ID       int            `json:"id"`
	DeviceID string         `json:"device_id"`
	Action   string         `json:"action"`
	Payload  map[string]any `json:"payload"`
}

// AclReject 执行失败回执。
type AclReject struct {
	ID     int    `json:"id"`
	Reason string `json:"reason"`
}

// AclSyncResult 网站返回的待执行指令。
type AclSyncResult struct {
	AclSyncedAt string       `json:"acl_synced_at"`
	Commands    []AclCommand `json:"commands"`
	// UpdateNow 网站上点了「远程更新」，储存端收到后立即检查并安装新版本。
	UpdateNow bool `json:"update_now"`
	// ProjectsHash 网站存着的项目清单摘要；和本机一样就不必再传整份清单。
	ProjectsHash string `json:"projects_hash"`
}

// AclWait 挂一个长连接等网站叫醒：网站上有新指令或点了远程更新就马上返回，
// 否则最多挂 25 秒。cursor 传上次返回的值，第一次传 -1 会立即返回当前值。
func (c *Client) AclWait(installID, refreshToken string, cursor int64) (wake bool, next int64, err error) {
	wc := &Client{Base: c.Base, Timeout: 40 * time.Second, http: &http.Client{Timeout: 40 * time.Second}}
	raw, err := wc.do(http.MethodPost, "/api/desktop/software/acl-wait", "", map[string]any{
		"install_id":    installID,
		"refresh_token": refreshToken,
		"cursor":        cursor,
	})
	if err != nil {
		return false, cursor, err
	}
	var out struct {
		Wake   bool  `json:"wake"`
		Cursor int64 `json:"cursor"`
	}
	if err := decodeData(raw, &out); err != nil {
		return false, cursor, err
	}
	return out.Wake, out.Cursor, nil
}

// AclSync 上报快照并拉取待执行授权指令。
func (c *Client) AclSync(installID, refreshToken string, shares []AclShareSnap, devices []AclDeviceSnap, applied []int, rejected []AclReject) (*AclSyncResult, error) {
	return c.AclSyncWith(installID, refreshToken, shares, devices, applied, rejected, nil)
}

// AclSyncWith 同 AclSync，extra 里的字段（储存端版本、远程更新结果等）一并上报。
func (c *Client) AclSyncWith(installID, refreshToken string, shares []AclShareSnap, devices []AclDeviceSnap, applied []int, rejected []AclReject, extra map[string]any) (*AclSyncResult, error) {
	if shares == nil {
		shares = []AclShareSnap{}
	}
	if devices == nil {
		devices = []AclDeviceSnap{}
	}
	if applied == nil {
		applied = []int{}
	}
	if rejected == nil {
		rejected = []AclReject{}
	}
	body := map[string]any{
		"install_id":          installID,
		"refresh_token":       refreshToken,
		"shares":              shares,
		"devices":             devices,
		"applied_command_ids": applied,
		"rejected":            rejected,
	}
	for k, v := range extra {
		body[k] = v
	}
	raw, err := c.do(http.MethodPost, "/api/desktop/software/acl-sync", "", body)
	if err != nil {
		return nil, err
	}
	var out AclSyncResult
	if err := decodeData(raw, &out); err != nil {
		return nil, err
	}
	if out.Commands == nil {
		out.Commands = []AclCommand{}
	}
	return &out, nil
}

// ReportZeroTier 把本机节点地址和已加入网络写到当前桌面登录会话。
func (c *Client) ReportZeroTier(token, address string, nwids []string) error {
	if nwids == nil {
		nwids = []string{}
	}
	_, err := c.do(http.MethodPost, "/api/desktop/session/zerotier", token, map[string]any{
		"zerotier_address": strings.ToLower(strings.TrimSpace(address)),
		"zerotier_nwids":   nwids,
	})
	return err
}

// UnbindStoraged 解绑本机。
func (c *Client) UnbindStoraged(token string) error {
	_, err := c.do(http.MethodPost, "/api/desktop/software/unbind", token, map[string]any{})
	return err
}

// AuthorizeSelf 网主授权本机进网。
func (c *Client) AuthorizeSelf(token, nwid, address, memberName string) error {
	_, err := c.do(http.MethodPost, "/api/desktop/networks/"+nwid+"/authorize-self", token, map[string]string{
		"address": address, "member_name": memberName,
	})
	return err
}
