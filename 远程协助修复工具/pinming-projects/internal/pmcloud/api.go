package pmcloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Target 云端文件在项目里的位置。
type Target struct {
	ShareID   string `json:"share_id"`
	ProjectID string `json:"project_id"`
	Category  string `json:"category"`
	RelDir    string `json:"rel_dir"`
	Name      string `json:"name"`
}

// UploadReq 开始/续传一次上传。
type UploadReq struct {
	Target
	OpID   string `json:"op_id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Via 用户端上传的来由：manual 在云端页主动上传（储存端在线时计流量）、fallback 连不上储存端自动转云端。储存端推镜像不填。
	Via string `json:"via,omitempty"`
}

// ---------------------------------------------------------------- 储存端

// Storage 储存端身份：安装 ID + 续票令牌，与 acl-sync 相同。
type Storage struct {
	API
	InstallID string
	Refresh   string
}

func (s *Storage) with(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m["install_id"] = s.InstallID
	m["refresh_token"] = s.Refresh
	return m
}

// ProjectSnap 上报给网站的项目目录结构。
type ProjectSnap struct {
	ShareID    string   `json:"share_id"`
	ProjectID  string   `json:"project_id"`
	Name       string   `json:"name"`
	Categories []string `json:"categories"`
}

// Landing 一个等储存端接收的离线上传。
type Landing struct {
	FileID     int64  `json:"file_id"`
	OpID       string `json:"op_id"`
	ShareID    string `json:"share_id"`
	ProjectID  string `json:"project_id"`
	Category   string `json:"category"`
	RelDir     string `json:"rel_dir"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	By         string `json:"by"`
	DeviceID   string `json:"device_id"`
	AccountID  int    `json:"account_id"`
	UploadedAt string `json:"uploaded_at"`
	Metered    bool   `json:"metered"` // 储存端在线时用户主动传到云端的（计流量）；false 是离线时传的
}

// CreateProject 储存端离线时用户在云端新建的项目，要按这个 ID 在本地建出来。
type CreateProject struct {
	ProjectID  string   `json:"project_id"`
	ShareID    string   `json:"share_id"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Categories []string `json:"categories"`
	By         string   `json:"by"`
	DeviceID   string   `json:"device_id"`
}

// SyncResult 每轮同步的返回。Enabled=false 表示这台储存端没开通云端。
type SyncResult struct {
	Enabled        bool            `json:"enabled"`
	Quota          int64           `json:"quota"`
	Used           int64           `json:"used"`
	Land           []Landing       `json:"land"`
	RetainProjects []string        `json:"retain_projects"`
	CreateProjects []CreateProject `json:"create_projects"`
}

// ProjectCreated 离线新建项目的回执。existingID 非空表示本地已有同名项目，云端把文件改投过去；ok=false 时 reason 写原因。
func (s *Storage) ProjectCreated(ctx context.Context, projectID string, ok bool, existingID, reason string) error {
	return s.Call(ctx, "/api/desktop/software/pmcloud/project/created", s.with(map[string]any{
		"project_id": projectID, "ok": ok, "existing_id": existingID, "reason": reason,
	}), nil)
}

// Sync 上报项目结构（nil 表示没变，不传），领取待接收文件和要镜像的项目。
func (s *Storage) Sync(ctx context.Context, projects []ProjectSnap) (*SyncResult, error) {
	body := map[string]any{}
	if projects != nil {
		body["projects"] = projects
	}
	var out SyncResult
	if err := s.Call(ctx, "/api/desktop/software/pmcloud/sync", s.with(body), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Landed 接收回执。ok=false 时 reason 写拒收原因（准入不过、项目没了等，不会再重试）。
func (s *Storage) Landed(ctx context.Context, fileID int64, ok bool, finalName, sum, reason string) error {
	return s.Call(ctx, "/api/desktop/software/pmcloud/landed", s.with(map[string]any{
		"file_id": fileID, "ok": ok, "final_name": finalName, "sha256": sum, "reason": reason,
	}), nil)
}

// FetchRequest 下载一个云端文件的请求（经网站网关）。
func (s *Storage) FetchRequest(ctx context.Context, fileID int64) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(s.Base, "/")+"/api/desktop/software/pmcloud/fetch?file_id="+strconv.FormatInt(fileID, 10), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Install-Id", s.InstallID)
	req.Header.Set("X-Refresh-Token", s.Refresh)
	return req, nil
}

// MirrorFile 云端已有的一份镜像。
type MirrorFile struct {
	FileID   int64  `json:"file_id"`
	Category string `json:"category"`
	RelDir   string `json:"rel_dir"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

// MirrorList 某个云端保留项目当前的镜像清单。
func (s *Storage) MirrorList(ctx context.Context, projectID string) ([]MirrorFile, error) {
	var out struct {
		Files []MirrorFile `json:"files"`
	}
	if err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/list", s.with(map[string]any{"project_id": projectID}), &out); err != nil {
		return nil, err
	}
	return out.Files, nil
}

// MirrorInit 开始/续传一份镜像上传。
func (s *Storage) MirrorInit(ctx context.Context, in UploadReq) (*UploadPlan, error) {
	var out UploadPlan
	err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/init", s.with(map[string]any{
		"manifest_protocol": 1, "project_root_files": true, "op_id": in.OpID, "share_id": in.ShareID, "project_id": in.ProjectID, "category": in.Category,
		"rel_dir": in.RelDir, "name": in.Name, "size": in.Size, "sha256": in.SHA256,
	}), &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// MirrorComplete 所有块传完后让网站合并。
func (s *Storage) MirrorComplete(ctx context.Context, fileID int64) error {
	var confirm struct {
		FileID int64  `json:"file_id"`
		State  string `json:"state"`
	}
	if err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/complete", s.with(map[string]any{"file_id": fileID}), &confirm); err != nil {
		return err
	}
	if confirm.FileID != fileID || confirm.State != "ready" {
		return fmt.Errorf("云端尚未确认完成这个文件")
	}
	return nil
}

// RetainState 云端是否开通、哪些项目开着云端保留。
type RetainState struct {
	Enabled    bool     `json:"enabled"`
	Projects   []string `json:"retain_projects"`
	Shares     []string `json:"retain_shares"`
	Individual []string `json:"individual_projects"`
}

// Retain 查（on 为 nil）或开关某个项目的云端保留。
func (s *Storage) Retain(ctx context.Context, projectID string, on *bool) (*RetainState, error) {
	body := map[string]any{"project_id": projectID}
	if on != nil {
		body["on"] = *on
	}
	var out RetainState
	if err := s.Call(ctx, "/api/desktop/software/pmcloud/retain", s.with(body), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ShareRetain applies the storage license's policy for present and future projects of a share.
func (s *Storage) ShareRetain(ctx context.Context, shareID string, on bool) (*RetainState, error) {
	var out RetainState
	err := s.Call(ctx, "/api/desktop/software/pmcloud/retain", s.with(map[string]any{"share_id": shareID, "on": on}), &out)
	return &out, err
}

// PlanView 储存端概览：云端容量、已用、扩容套餐和当前订阅。原样转给界面。
type PlanView = map[string]any

// Plans 查看容量与套餐（本机授权）。
func (s *Storage) Plans(ctx context.Context) (PlanView, error) {
	var out PlanView
	if err := s.Call(ctx, "/api/desktop/software/pmcloud/plans", s.with(nil), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PlanBuy 购买/订阅扩容（账号令牌，须是机主）。a.Token 为账号令牌。
func PlanBuy(ctx context.Context, a API, installID, plan string, autoRenew bool) (map[string]any, error) {
	var out map[string]any
	err := a.Call(ctx, "/api/desktop/pmcloud/plan/buy", map[string]any{"install_id": installID, "plan": plan, "auto_renew": autoRenew}, &out)
	return out, err
}

// PlanCancel 取消自动续费（账号令牌，须是机主）。
func PlanCancel(ctx context.Context, a API, installID string) (map[string]any, error) {
	var out map[string]any
	err := a.Call(ctx, "/api/desktop/pmcloud/plan/cancel", map[string]any{"install_id": installID}, &out)
	return out, err
}

// TrafficBuy 买云端流量包（账号令牌，须是机主）：当月有效，autoRenew 每月 1 号自动续费。
func TrafficBuy(ctx context.Context, a API, installID, plan string, autoRenew bool) (map[string]any, error) {
	var out map[string]any
	err := a.Call(ctx, "/api/desktop/pmcloud/traffic/buy", map[string]any{"install_id": installID, "plan": plan, "auto_renew": autoRenew}, &out)
	return out, err
}

// TrafficCancel 取消流量包自动续费，本月已买的用到月底。
func TrafficCancel(ctx context.Context, a API, installID string) (map[string]any, error) {
	var out map[string]any
	err := a.Call(ctx, "/api/desktop/pmcloud/traffic/cancel", map[string]any{"install_id": installID}, &out)
	return out, err
}

// MirrorDrop 本地已删除或已变化的镜像。
func (s *Storage) MirrorDrop(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.Call(ctx, "/api/desktop/software/pmcloud/mirror/drop", s.with(map[string]any{"file_ids": ids}), nil)
}

// ---------------------------------------------------------------- 用户端

// Client 用户端身份：账号令牌 + 储存端安装 ID + 本机在该储存端的设备 ID。
type Client struct {
	API
	InstallID string
	DeviceID  string
}

func (c *Client) with(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m["install_id"] = c.InstallID
	m["device_id"] = c.DeviceID
	return m
}

// CloudProject 离线时可见的项目。
type CloudProject struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Categories []string `json:"categories"`
	Retain     bool     `json:"retain"`
	Pending    bool     `json:"pending"` // 离线时在云端新建、储存端还没建出来
	Type       string   `json:"type"`
}

// CloudShare 离线时可见的共享及本机权限。
type CloudShare struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Download   bool           `json:"download"`
	Upload     bool           `json:"upload"`
	Projects   []CloudProject `json:"projects"`
	CanCreate  bool           `json:"can_create"` // 能在云端新建项目（权限、共享设置、储存端版本都满足）
	Categories []string       `json:"categories"` // 共享的分类模板
	Types      []string       `json:"types"`      // 共享的业务类型
}

// SpeedTest 测这台电脑传到云端的速度（字节/秒）：网站签一个临时地址，传一小块随机数据计时，传完让网站删掉。
// 同一台电脑 10 分钟内网站只让测一次（TOO_SOON），调用方自己缓存结果。
func (c *Client) SpeedTest(ctx context.Context) (int64, error) {
	var plan struct {
		ID    int64  `json:"id"`
		URL   string `json:"url"`
		Bytes int    `json:"bytes"`
	}
	if err := c.Call(ctx, "/api/desktop/pmcloud/speedtest", c.with(nil), &plan); err != nil {
		return 0, err
	}
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Call(dctx, "/api/desktop/pmcloud/speedtest/done", c.with(map[string]any{"id": plan.ID}), nil)
	}()
	if plan.URL == "" || plan.Bytes <= 0 || plan.Bytes > 16<<20 {
		return 0, fmt.Errorf("测速地址无效")
	}
	data := make([]byte, plan.Bytes)
	_, _ = rand.Read(data) // 随机数据，避免被链路压缩测得偏快
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, plan.URL, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.ContentLength = int64(len(data))
	start := time.Now()
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return 0, fmt.Errorf("测速上传返回 HTTP %d", resp.StatusCode)
	}
	el := time.Since(start).Seconds()
	if el < 0.05 {
		el = 0.05
	}
	return int64(float64(len(data)) / el), nil
}

// CreateProject 储存端离线时在云端新建项目，储存端上线后按同一个 ID 在本地建出来。
func (c *Client) CreateProject(ctx context.Context, shareID, name, typ string, categories []string) (*CloudProject, error) {
	var out CloudProject
	if err := c.Call(ctx, "/api/desktop/pmcloud/project/create", c.with(map[string]any{
		"share_id": shareID, "name": name, "type": typ, "categories": categories,
	}), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Status 云端开通情况、储存端在线状态、容量和项目树。
type Status struct {
	Enabled       bool         `json:"enabled"`
	StorageOnline bool         `json:"storage_online"`
	StorageSeenAt string       `json:"storage_seen_at"`
	Quota         int64        `json:"quota"`
	Used          int64        `json:"used"`
	Shares        []CloudShare `json:"shares"`
	// 会员过期后的只读/锁定阶段（网站 2026-10-28 起返回）。没有这两个字段的老网站按可上传下载处理。
	CanUpload   *bool    `json:"can_upload"`
	CanDownload *bool    `json:"can_download"`
	Notice      string   `json:"notice"`
	Traffic     *Traffic `json:"traffic"` // 2026-10-30 起：储存端在线时云端上传的流量
}

// Traffic 本月云端流量（字节）。OnlineEnabled=false 时储存端在线不能用云端页上传。
type Traffic struct {
	OnlineEnabled bool   `json:"online_enabled"`
	Month         string `json:"month"`
	UpTotal       int64  `json:"up_total"`
	UpLeft        int64  `json:"up_left"`
	DownTotal     int64  `json:"down_total"`
	DownLeft      int64  `json:"down_left"`
}

// Status 查询。没开通时返回 CLOUD_OFF 错误。
func (c *Client) Status(ctx context.Context) (*Status, error) {
	var out Status
	if err := c.Call(ctx, "/api/desktop/pmcloud/status", c.with(nil), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadInit 开始/续传离线上传。
func (c *Client) UploadInit(ctx context.Context, in UploadReq) (*UploadPlan, error) {
	var out UploadPlan
	err := c.Call(ctx, "/api/desktop/pmcloud/upload/init", c.with(map[string]any{
		"op_id": in.OpID, "share_id": in.ShareID, "project_id": in.ProjectID, "category": in.Category,
		"rel_dir": in.RelDir, "name": in.Name, "size": in.Size, "sha256": in.SHA256, "via": in.Via,
	}), &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadComplete 所有块传完后让网站合并。
func (c *Client) UploadComplete(ctx context.Context, fileID int64) error {
	return c.Call(ctx, "/api/desktop/pmcloud/upload/complete", c.with(map[string]any{"file_id": fileID}), nil)
}

// UploadAbort 放弃一次没传完的离线上传。
func (c *Client) UploadAbort(ctx context.Context, fileID int64) error {
	return c.Call(ctx, "/api/desktop/pmcloud/upload/abort", c.with(map[string]any{"file_id": fileID}), nil)
}

// UploadState 一次离线上传在网站上的状态。
type UploadState struct {
	FileID     int64  `json:"file_id"`
	State      string `json:"state"` // uploading / ready（等接收）/ landed / rejected / deleted
	LandedName string `json:"landed_name"`
	Note       string `json:"note"`
}

// UploadStates 按操作 ID 批量查状态。
func (c *Client) UploadStates(ctx context.Context, ops []string) (map[string]UploadState, error) {
	var out struct {
		States map[string]UploadState `json:"states"`
	}
	if err := c.Call(ctx, "/api/desktop/pmcloud/upload/states", c.with(map[string]any{"ops": ops}), &out); err != nil {
		return nil, err
	}
	return out.States, nil
}

// CloudFile 云端目录里的一个文件。Pending 为离线上传、还没被储存端接收。
type CloudFile struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Pending bool   `json:"pending"`
	By      string `json:"by"`
	Time    string `json:"time"`
}

// Listing 云端某目录的内容。
type Listing struct {
	Retain bool        `json:"retain"`
	Dirs   []string    `json:"dirs"`
	Files  []CloudFile `json:"files"`
}

// List 云端某目录。
func (c *Client) List(ctx context.Context, shareID, projectID, category, relDir string) (*Listing, error) {
	var out Listing
	err := c.Call(ctx, "/api/desktop/pmcloud/list", c.with(map[string]any{
		"share_id": shareID, "project_id": projectID, "category": category, "rel_dir": relDir,
	}), &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadRequest 下载云端文件的请求（经网站网关）。
func (c *Client) DownloadRequest(ctx context.Context, fileID int64) (*http.Request, error) {
	q := url.Values{}
	q.Set("install_id", c.InstallID)
	q.Set("device_id", c.DeviceID)
	q.Set("file_id", strconv.FormatInt(fileID, 10))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(c.Base, "/")+"/api/desktop/pmcloud/download?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	return req, nil
}
