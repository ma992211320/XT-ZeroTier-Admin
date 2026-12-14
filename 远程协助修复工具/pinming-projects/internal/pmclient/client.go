package pmclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/winsys"
)

// Client 用户端到储存端的 API 客户端。
type Client struct {
	cfg            *Config
	http           *http.Client
	slow           *http.Client // 不设总超时，由 ctx 控制：大文件 done 要合并、扫描、落盘
	transport      *http.Transport
	route          lanRoute
	cfgMu          sync.Mutex // 改储存端列表、线路相关配置时用
	persistMu      sync.Mutex
	session        *storageSession
	accountID      int
	accountName    string
	identity       *proto.IdentityTicket
	zeroTierNodeID string
}

// New 建客户端。
func New(cfg *Config) *Client {
	return newClient(cfg, nil)
}

func newClient(cfg *Config, session *storageSession) *Client {
	c := &Client{cfg: cfg, session: session}
	c.transport = c.newTransport()
	// 传输接口自己另开长超时的请求，这里的超时只管控制类接口
	c.http = c.httpClient(30 * time.Second)
	c.slow = c.httpClient(0)
	return c
}

// httpClient 访问储存端的客户端，timeout 为 0 表示不设总超时。都走同一个 Transport（局域网直连）。
func (c *Client) httpClient(timeout time.Duration) *http.Client {
	hc := &http.Client{Timeout: timeout, Transport: c.Transport()}
	if c.session != nil {
		hc.CheckRedirect = noStorageRedirect
	}
	return hc
}

// Config 当前配置。独立会话返回快照，通过 UpdateConfig 修改设置。
func (c *Client) Config() *Config {
	if c.session == nil {
		return c.cfg
	}
	return c.ConfigSnapshot()
}

// ConfigSnapshot copies the current configuration, including nested settings.
func (c *Client) ConfigSnapshot() *Config {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	return cloneConfig(c.cfg)
}

// Configured 是否已经填过储存端地址。
func (c *Client) Configured() bool { return c.cfg.Host != "" && c.cfg.Port > 0 }

// SetPanelAccount 注册时附带本站账号，待批准阶段也能让储存端/网站认出申请人。
func (c *Client) SetPanelAccount(id int, name string) {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	c.accountID = id
	c.accountName = strings.TrimSpace(name)
}

// SetIdentity 注册时附带网站身份票，储存端验过才认账号。nil 表示不带。
func (c *Client) SetIdentity(t *proto.IdentityTicket) {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	if t == nil {
		c.identity = nil
	} else {
		ticket := *t
		c.identity = &ticket
	}
}

// SetZeroTierNodeID associates the existing local ZeroTier lookup with future registration requests.
func (c *Client) SetZeroTierNodeID(id string) {
	if id != "" {
		c.cfgMu.Lock()
		c.zeroTierNodeID = id
		c.cfgMu.Unlock()
	}
}

// BaseURL 储存端根地址。
func (c *Client) BaseURL() string {
	return "http://" + net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
}

// SaveZeroTierNetworkID 记住连接框里填过的网络 ID。
func (c *Client) SaveZeroTierNetworkID(id string) error {
	return c.UpdateConfig(func(cfg *Config) {
		cfg.ZeroTierNetworkID = strings.ToLower(strings.TrimSpace(id))
	})
}

// SetServer 指定储存端地址并保存。
func (c *Client) SetServer(host string, port int) error {
	if port == 0 {
		port = proto.DefaultAPIPort
	}
	if c.session != nil {
		return c.requireSessionEndpoint(host, port, "")
	}
	c.cfgMu.Lock()
	c.cfg.Host, c.cfg.Port = host, port
	// 手填地址：认得的储存端就带上它的身份和局域网地址，不认得的等 hello 再说
	c.cfg.InstallID, c.cfg.LANAddrs = "", nil
	for _, s := range c.cfg.Servers {
		if s.Host == host && s.Port == port {
			c.cfg.InstallID = s.InstallID
			c.cfg.LANAddrs = append([]string(nil), s.LANAddrs...)
			break
		}
	}
	c.cfgMu.Unlock()
	c.resetRoute()
	return c.SaveConfig()
}

// ---------------------------------------------------------------------------
// 请求
// ---------------------------------------------------------------------------

func (c *Client) newReq(method, path string, body any) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL()+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path != "/api/hello" && c.cfg.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
	}
	req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
	if AppVersion != "" {
		req.Header.Set(proto.ClientVersionHeader, AppVersion)
	}
	return req, nil
}

// AppVersion 用户端版本，main 启动时设置；随请求带给储存端。
var AppVersion string

// call 发请求并把返回的 Data 解到 out。
func (c *Client) call(method, path string, body, out any) error {
	return c.doCall(context.Background(), method, path, body, out)
}

// doCall 带上下文的控制类请求。超时由 ctx 控制，文案单独写，避免资源管理器干等 30 秒。
func (c *Client) doCall(ctx context.Context, method, path string, body, out any) error {
	return c.doCallWith(c.http, ctx, method, path, body, out)
}

// callSlow 储存端要处理很久的请求（大文件 done）。超时按 ctx，不受控制类接口的 30 秒限制。
func (c *Client) callSlow(ctx context.Context, method, path string, body, out any) error {
	return c.doCallWith(c.slow, ctx, method, path, body, out)
}

// doneTimeout 等储存端合并入库的上限：基础 10 分钟，再按最慢 20 MB/s 加时。
func doneTimeout(size int64) time.Duration {
	return 10*time.Minute + time.Duration(size/(20<<20))*time.Second
}

func (c *Client) doCallWith(hc *http.Client, ctx context.Context, method, path string, body, out any) error {
	probe := probeFromContext(ctx)
	if !c.Configured() {
		probe.fail("build_request", "storage address is not configured")
		return fmt.Errorf("还没连接储存端")
	}
	req, err := c.newReq(method, path, body)
	if err != nil {
		if probe != nil {
			probe.fail("build_request", safeProbeError(err))
		}
		return err
	}
	if ctx != nil && ctx != context.Background() {
		req = req.WithContext(ctx)
	}
	resp, err := hc.Do(req)
	if err != nil {
		if probe != nil {
			probe.fail("transport", safeProbeError(err))
		}
		if ctx != nil && ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fmt.Errorf("储存端响应超时，请检查网络后重试")
			}
			return ctx.Err()
		}
		if errors.Is(err, ErrStorageIdentityChanged) || errors.Is(err, context.Canceled) {
			return err
		}
		return fmt.Errorf("连不上储存端 %s：%v", c.BaseURL(), netHint(err))
	}
	defer resp.Body.Close()
	probe.response(resp.StatusCode)
	if c.session != nil && path == "/api/hello" && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("储存端没有返回有效信息（HTTP %d）", resp.StatusCode)
	}

	var env proto.Resp
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		if probe != nil {
			stage := "decode_response"
			if ctx.Err() != nil || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				stage = "read_response_body"
			}
			probe.fail(stage, safeProbeError(err))
		}
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("储存端版本过旧，不支持该功能，请先升级储存端")
		}
		return fmt.Errorf("储存端返回异常（HTTP %d）", resp.StatusCode)
	}
	if !env.Success {
		if probe != nil {
			probe.fail("storage_response", probeResponseError(env.Message))
		}
		return fmt.Errorf("%s", env.Message)
	}
	if out == nil {
		return nil
	}
	b, err := json.Marshal(env.Data)
	if err != nil {
		if probe != nil {
			probe.fail("decode_response", safeProbeError(err))
		}
		return err
	}
	err = json.Unmarshal(b, out)
	if probe != nil && err != nil {
		probe.fail("decode_response", safeProbeError(err))
	}
	return err
}

// netHint 把底层网络错误翻译成现场能照着做的提示。
// 用户看到「dial tcp: i/o timeout」不知道该干什么，看到「检查两台机器
// 是不是在同一个 ZeroTier 网络」就知道了。
func netHint(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "refused"):
		return "对方端口没开——储存端服务可能没启动"
	case strings.Contains(s, "timeout") || strings.Contains(s, "deadline exceeded"):
		return "连接超时——检查两台机器是否都在同一个 ZeroTier 网络里，以及储存端防火墙是否放行"
	case strings.Contains(s, "unreachable") || strings.Contains(s, "no route"):
		return "路由不通——ZeroTier 可能没连上"
	}
	return err.Error()
}

// IsUnreachable 是否因储存端关机、服务未开或网络不通而连不上。
func IsUnreachable(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	keys := []string{
		"timeout", "deadline exceeded", "refused", "unreachable", "no route",
		"reset by peer", "connection reset", "i/o timeout",
		// Windows 的说法：connectex 连接超时/被拒、wsarecv/wsasend 中途断开
		"connectex", "did not properly respond", "failed to respond", "forcibly closed", "wsarecv", "wsasend", "broken pipe",
		"连不上储存端", "储存端响应超时", "储存端已下线",
	}
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// OfflineMessage 已配置地址但探不到储存端时的界面文案。
func OfflineMessage(host string, port int) string {
	return "储存端已下线（" + net.JoinHostPort(host, strconv.Itoa(port)) + "）"
}

// ---------------------------------------------------------------------------
// 发现与注册
// ---------------------------------------------------------------------------

// Discover 广播找储存端。
func Discover(timeout time.Duration) ([]proto.DiscoverReply, error) {
	return srv.Discover(proto.DefaultDiscoveryPort, timeout)
}

// Hello 探一下这个地址上是不是储存端（不需要令牌）。
func (c *Client) Hello() (proto.DiscoverReply, error) {
	return c.HelloCtx(context.Background())
}

// HelloCtx 带超时的 Hello，给连接状态轮询用。
func (c *Client) HelloCtx(ctx context.Context) (proto.DiscoverReply, error) {
	var rep proto.DiscoverReply
	err := c.doCall(ctx, http.MethodGet, "/api/hello", nil, &rep)
	if c.session != nil {
		if err != nil {
			c.session.verified.Store(false)
		} else {
			err = c.verifySessionReply(rep)
		}
	}
	return rep, err
}

// SetAccountName 把本站账号姓名报到储存端，权限页和审计用这个名字。
func (c *Client) SetAccountName(name string) error {
	return c.call(http.MethodPost, "/api/profile", map[string]string{"name": name}, nil)
}

// SetProfile 上报本站姓名与账号 ID，网盘按账号隔离。
func (c *Client) SetProfile(name string, accountID int) error {
	return c.call(http.MethodPost, "/api/profile", proto.ProfileReq{Name: name, AccountID: accountID}, nil)
}

// Register 提交本机注册申请。已批准时返回的 Status 为 approved。
func (c *Client) Register() (proto.RegisterResp, error) {
	return c.RegisterCtx(context.Background())
}

// RegisterCtx 带超时的注册，给连接状态轮询用。
func (c *Client) RegisterCtx(ctx context.Context) (proto.RegisterResp, error) {
	var out proto.RegisterResp
	body := map[string]any{
		"deviceId": c.cfg.DeviceID,
		"machine":  winsys.Hostname(),
		"user":     winsys.CurrentUser(),
		"secret":   c.cfg.Secret,
	}
	c.cfgMu.Lock()
	if c.zeroTierNodeID != "" {
		body["zeroTierNodeId"] = c.zeroTierNodeID
	}
	// 1.0.59 及更早的储存端只认自报的 accountId；新储存端忽略它，只认身份票。
	if c.accountID > 0 {
		body["accountId"] = c.accountID
		body["accountName"] = c.accountName
	}
	if c.identity != nil {
		body["identity"] = c.identity
	}
	c.cfgMu.Unlock()
	err := c.doCall(ctx, http.MethodPost, "/api/register", body, &out)
	return out, err
}

// SubmitIdentity 把网站身份票交给储存端，返回储存端认定的身份。
func (c *Client) SubmitIdentity(t proto.IdentityTicket) (proto.Me, error) {
	var out proto.Me
	err := c.call(http.MethodPost, "/api/identity", proto.IdentityReq{Ticket: t}, &out)
	return out, err
}

// ClearIdentity 退出本站登录后通知储存端。
func (c *Client) ClearIdentity() error {
	return c.ClearIdentityCtx(context.Background())
}

func (c *Client) ClearIdentityCtx(ctx context.Context) error {
	return c.doCall(ctx, http.MethodDelete, "/api/identity", nil, nil)
}

// Members 成员页数据，原样返回 JSON。
func (c *Client) Members() (json.RawMessage, error) {
	var out json.RawMessage
	err := c.call(http.MethodGet, "/api/members", nil, &out)
	return out, err
}

// SetDeputies 覆盖副管理员名单（仅管理员）。
func (c *Client) SetDeputies(ids []int) error {
	return c.call(http.MethodPut, "/api/members/deputies", proto.DeputiesReq{AccountIDs: ids}, nil)
}

// SetMemberPerms 批量改成员权限，返回改动的设备数。
func (c *Client) SetMemberPerms(req proto.MemberPermsReq) (int, error) {
	var out struct {
		Devices int `json:"devices"`
	}
	err := c.call(http.MethodPut, "/api/members/perms", req, &out)
	return out.Devices, err
}

// ApproveMember 批准或拒绝待批准设备。
func (c *Client) ApproveMember(req proto.MemberApproveReq) error {
	return c.call(http.MethodPost, "/api/members/approve", req, nil)
}

// Assignees 可派工的人（仅管理员、副管理员）。
func (c *Client) Assignees() ([]proto.Assignee, error) {
	var out []proto.Assignee
	err := c.call(http.MethodGet, "/api/assignees", nil, &out)
	return out, err
}

// ProjectTasks 项目进度。
func (c *Client) ProjectTasks(projectID string) (proto.ProjectTasks, error) {
	var out proto.ProjectTasks
	err := c.call(http.MethodGet, "/api/projects/"+url.PathEscape(projectID)+"/steps", nil, &out)
	return out, err
}

// SaveSteps 整体覆盖项目进度。
func (c *Client) SaveSteps(projectID string, req proto.TaskStepsReq) (proto.ProjectTasks, error) {
	var out proto.ProjectTasks
	err := c.call(http.MethodPut, "/api/projects/"+url.PathEscape(projectID)+"/steps", req, &out)
	return out, err
}

// SetTaskStatus 改一行分工的状态。
func (c *Client) SetTaskStatus(projectID, assignmentID string, req proto.TaskStatusReq) (proto.ProjectTasks, error) {
	var out proto.ProjectTasks
	err := c.call(http.MethodPost, "/api/projects/"+url.PathEscape(projectID)+"/assignments/"+
		url.PathEscape(assignmentID)+"/status", req, &out)
	return out, err
}

// MyTasks 派给当前账号的全部分工。
func (c *Client) MyTasks() ([]proto.MyTask, error) {
	var out []proto.MyTask
	err := c.call(http.MethodGet, "/api/tasks/mine", nil, &out)
	return out, err
}

// Me 当前设备在储存端上的身份。旧储存端没有这个接口。
func (c *Client) Me() (proto.Me, error) {
	var out proto.Me
	err := c.call(http.MethodGet, "/api/me", nil, &out)
	return out, err
}

// ---------------------------------------------------------------------------
// 浏览
// ---------------------------------------------------------------------------

// SearchCatalog 拉取当前账号可见的文件名目录。
func (c *Client) SearchCatalog() (proto.CatalogResp, error) {
	var out proto.CatalogResp
	err := c.call(http.MethodGet, "/api/search/catalog", nil, &out)
	return out, err
}

// SearchCatalogFor requests a bounded set of authorized file and folder matches.
func (c *Client) SearchCatalogFor(query string, refresh bool) (proto.CatalogResp, error) {
	var out proto.CatalogResp
	if strings.TrimSpace(query) == "" {
		return out, nil
	}
	params := url.Values{"q": {query}}
	if refresh {
		params.Set("refresh", "1")
	}
	err := c.call(http.MethodGet, "/api/search/catalog?"+params.Encode(), nil, &out)
	return out, err
}

// Shares 我有权限的共享。
func (c *Client) Shares() ([]proto.Share, error) {
	return c.SharesCtx(context.Background())
}

// SharesCtx 带超时的共享列表，给网络位置用。
func (c *Client) SharesCtx(ctx context.Context) ([]proto.Share, error) {
	var out []proto.Share
	err := c.doCall(ctx, http.MethodGet, "/api/shares", nil, &out)
	return out, err
}

// Projects 某共享下的项目。
func (c *Client) Projects(shareID string) ([]proto.Project, error) {
	return c.ProjectsCtx(context.Background(), shareID)
}

// ProjectsCtx 带超时的项目列表。
func (c *Client) ProjectsCtx(ctx context.Context, shareID string) ([]proto.Project, error) {
	var out []proto.Project
	err := c.doCall(ctx, http.MethodGet, "/api/projects?shareId="+url.QueryEscape(shareID), nil, &out)
	return out, err
}

// CreateProject 新建项目。typ 为业务类型，共享没设类型时留空。
func (c *Client) CreateProject(shareID, name string, categories []string, typ string) (proto.Project, error) {
	var out proto.Project
	err := c.call(http.MethodPost, "/api/projects", proto.CreateProjectReq{
		ShareID: shareID, Name: name, Categories: categories, Type: typ,
	}, &out)
	return out, err
}

// RenameProject 改项目名（创建人或该共享有删除权限的人）。
func (c *Client) RenameProject(id, name string) (proto.Project, error) {
	var out proto.Project
	err := c.call(http.MethodPost, "/api/projects/rename", proto.RenameProjectReq{ID: id, Name: name}, &out)
	return out, err
}

// MoveProject 把项目搬到另一个项目共享。destType 为目标业务类型，可留空。
func (c *Client) MoveProject(id, destShareID, destType string) (proto.Project, error) {
	var out proto.Project
	err := c.call(http.MethodPost, "/api/projects/move", proto.MoveProjectReq{ID: id, DestShareID: destShareID, DestType: destType}, &out)
	return out, err
}

// SetProjectType 改项目的业务类型。typ 为空表示未分类。
func (c *Client) SetProjectType(id, typ string) (proto.Project, error) {
	var out proto.Project
	err := c.call(http.MethodPost, "/api/projects/"+url.PathEscape(id)+"/type", proto.SetProjectTypeReq{ID: id, Type: typ}, &out)
	return out, err
}

// CloudArchiveProject 项目已存档：储存端先取回云端待收文件，再关掉云端保留。
func (c *Client) CloudArchiveProject(id string) error {
	// 要先把云端没收的文件拉回本地，可能要一会儿
	return c.doCallWith(c.httpClient(10*time.Minute), context.Background(), http.MethodPost, "/api/projects/"+url.PathEscape(id)+"/cloud-archive", nil, nil)
}

// DeleteProject 删项目（进回收站）。
func (c *Client) DeleteProject(projectID string) error {
	return c.call(http.MethodDelete, "/api/projects?id="+url.QueryEscape(projectID), nil, nil)
}

// Files 列某项目某分类根下的一层。
func (c *Client) Files(projectID, category string) ([]proto.FileItem, error) {
	return c.FilesIn(projectID, category, "")
}

// FilesIn 列某项目某分类相对目录下的一层。category 为空时列项目根（分类文件夹 + 散文件）。
func (c *Client) FilesIn(projectID, category, relDir string) ([]proto.FileItem, error) {
	return c.FilesCtx(context.Background(), projectID, category, relDir)
}

// FilesCtx 带超时的文件列表。
func (c *Client) FilesCtx(ctx context.Context, projectID, category, relDir string) ([]proto.FileItem, error) {
	return c.filesCtx(ctx, projectID, category, relDir, "")
}

func (c *Client) filesCtx(ctx context.Context, projectID, category, relDir, q string) ([]proto.FileItem, error) {
	var out []proto.FileItem
	u := fmt.Sprintf("/api/files?projectId=%s&category=%s",
		url.QueryEscape(projectID), url.QueryEscape(category))
	if relDir != "" {
		u += "&path=" + url.QueryEscape(relDir)
	}
	if q != "" {
		u += "&q=" + url.QueryEscape(q)
	}
	err := c.doCall(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

// SearchFiles 在当前层及以下按文件名搜索。
func (c *Client) SearchFiles(projectID, category, relDir, q string) ([]proto.FileItem, error) {
	return c.filesCtx(context.Background(), projectID, category, relDir, q)
}

// MkdirCategory 在项目分类相对路径下建文件夹。
func (c *Client) MkdirCategory(projectID, category, relDir, name string) error {
	return c.mkdirCategoryCtx(context.Background(), projectID, category, relDir, name)
}

func (c *Client) mkdirCategoryCtx(ctx context.Context, projectID, category, relDir, name string) error {
	return c.doCall(ctx, http.MethodPost, "/api/files/mkdir", proto.CategoryMkdirReq{
		ProjectID: projectID, Category: category, Path: relDir, Name: name,
	}, nil)
}

func (c *Client) ensureTargetDir(ctx context.Context, tgt UploadTarget) error {
	if tgt.ProjectID == "" {
		return c.ensureScanPath(ctx, tgt.ShareID, tgt.ScanPath)
	}
	return c.ensureCatPath(ctx, tgt.ProjectID, tgt.Category, tgt.RelDir)
}

func (c *Client) ensureCatPath(ctx context.Context, projectID, category, rel string) error {
	cur := ""
	for _, seg := range splitRelSegs(rel) {
		err := c.mkdirCategoryCtx(ctx, projectID, category, cur, seg)
		if err != nil && !isAlreadyExists(err) {
			return err
		}
		cur = joinRel(cur, seg)
	}
	return nil
}

func (c *Client) ensureScanPath(ctx context.Context, shareID, rel string) error {
	cur := ""
	for _, seg := range splitRelSegs(rel) {
		err := c.scanMkdirCtx(ctx, shareID, cur, seg)
		if err != nil && !isAlreadyExists(err) {
			return err
		}
		cur = joinRel(cur, seg)
	}
	return nil
}

// DeleteFile 删文件（进回收站）。
func (c *Client) DeleteFile(fileID string) error {
	return c.call(http.MethodDelete, "/api/files?f="+url.QueryEscape(fileID), nil, nil)
}

// MoveFile 把项目文件挪到同一项目的另一个分类。
func (c *Client) MoveFile(fileID, category string, overwrite bool) error {
	return c.call(http.MethodPost, "/api/files/move", proto.MoveFileReq{
		FileID: fileID, Category: category, Overwrite: overwrite,
	}, nil)
}

// RenameFile 改项目内文件或文件夹名。
func (c *Client) RenameFile(fileID, name string) error {
	return c.call(http.MethodPost, "/api/files/rename", proto.RenameFileReq{
		FileID: fileID, Name: name,
	}, nil)
}

// Versions 某文件的历史版本。
func (c *Client) Versions(fileID string) ([]proto.VersionItem, error) {
	var out []proto.VersionItem
	err := c.call(http.MethodGet, "/api/versions?f="+url.QueryEscape(fileID), nil, &out)
	return out, err
}

// RestoreVersion 把某历史版本还原为当前文件。
func (c *Client) RestoreVersion(versionID string) error {
	return c.call(http.MethodPost, "/api/versions/restore",
		map[string]string{"versionId": versionID}, nil)
}

// ListRecycle 当前设备能看到的回收站条目。
func (c *Client) ListRecycle() ([]proto.RecycleItem, error) {
	var out []proto.RecycleItem
	err := c.call(http.MethodGet, "/api/recycle", nil, &out)
	if out == nil {
		out = []proto.RecycleItem{}
	}
	return out, err
}

// RestoreRecycle 把回收站条目放回原位置。
func (c *Client) RestoreRecycle(id string) error {
	return c.call(http.MethodPost, "/api/recycle/restore",
		map[string]string{"id": id}, nil)
}

// PurgeRecycle 彻底删除自己回收站里的一条。
func (c *Client) PurgeRecycle(id string) error {
	return c.call(http.MethodDelete, "/api/recycle?id="+url.QueryEscape(id), nil, nil)
}

// OpenDownload 打开一个文件的下载流，给拖出到资源管理器用。
// 不用 Client.http，避免 30 秒超时掐断大文件。
func (c *Client) OpenDownload(ctx context.Context, fileID string) (io.ReadCloser, int64, error) {
	return c.OpenDownloadAt(ctx, fileID, 0)
}

// DownloadError retains the HTTP status when storage rejects a download. A zero
// status means that the connection failed before receiving a response.
type DownloadError struct {
	Status  int
	Message string
	Cause   error
}

func (e *DownloadError) Error() string { return e.Message }
func (e *DownloadError) Unwrap() error { return e.Cause }

// OpenDownloadAt 从 offset 起读下载流。储存端认 Range 时走 206；不认则跳过前缀。
func (c *Client) OpenDownloadAt(ctx context.Context, fileID string, offset int64) (io.ReadCloser, int64, error) {
	if fileID == "" {
		return nil, 0, fmt.Errorf("缺少文件")
	}
	if offset < 0 {
		offset = 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.BaseURL()+"/api/download?f="+url.QueryEscape(fileID), nil)
	if err != nil {
		return nil, 0, err
	}
	if c.cfg.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
	}
	req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := c.httpClient(0).Do(req)
	if err != nil {
		return nil, 0, &DownloadError{Message: fmt.Sprintf("下载失败: %s", netHint(err)), Cause: err}
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if offset > 0 {
			if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
				resp.Body.Close()
				return nil, 0, fmt.Errorf("下载失败: 无法跳到指定位置")
			}
		}
		remain := resp.ContentLength
		if remain > 0 && offset > 0 {
			remain -= offset
			if remain < 0 {
				remain = 0
			}
		}
		return resp.Body, remain, nil
	case http.StatusPartialContent:
		return resp.Body, resp.ContentLength, nil
	default:
		defer resp.Body.Close()
		var env proto.Resp
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env.Message == "" {
			env.Message = fmt.Sprintf("下载失败（HTTP %d）", resp.StatusCode)
		}
		return nil, 0, &DownloadError{Status: resp.StatusCode, Message: env.Message}
	}
}

// ScanList 列出扫描共享某一层。
func (c *Client) ScanList(shareID, rel string) ([]proto.ScanEntry, error) {
	return c.ScanListCtx(context.Background(), shareID, rel)
}

// ScanListCtx 带超时的扫描目录列表。
func (c *Client) ScanListCtx(ctx context.Context, shareID, rel string) ([]proto.ScanEntry, error) {
	return c.scanList(ctx, shareID, rel, "", false, false)
}

// ScanListMetadataCtx requests a shallow listing for the Windows network location.
func (c *Client) ScanListMetadataCtx(ctx context.Context, shareID, rel string) ([]proto.ScanEntry, error) {
	return c.scanList(ctx, shareID, rel, "", true, false)
}

// ScanBrowse lists or searches using names and attributes without counting descendants.
func (c *Client) ScanBrowse(shareID, rel, q string) ([]proto.ScanEntry, error) {
	return c.scanList(context.Background(), shareID, rel, q, true, true)
}

func (c *Client) scanList(ctx context.Context, shareID, rel, q string, metadata, ordered bool) ([]proto.ScanEntry, error) {
	params := url.Values{"shareId": {shareID}, "path": {rel}}
	if q != "" {
		params.Set("q", q)
	}
	if metadata {
		params.Set("metadata", "1")
	}
	if ordered {
		params.Set("order", "name")
	}
	var out []proto.ScanEntry
	err := c.doCall(ctx, http.MethodGet, "/api/scan/list?"+params.Encode(), nil, &out)
	return out, err
}

// SearchScan 在扫描共享当前路径及以下按文件名搜索。
func (c *Client) SearchScan(shareID, rel, q string) ([]proto.ScanEntry, error) {
	return c.scanList(context.Background(), shareID, rel, q, false, false)
}

// ScanFolderCount counts files on demand and allows more time for large trees.
func (c *Client) ScanFolderCount(shareID, rel string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	params := url.Values{"shareId": {shareID}, "path": {rel}}
	var out struct {
		FileCount int `json:"fileCount"`
	}
	err := c.callSlow(ctx, http.MethodGet, "/api/scan/count?"+params.Encode(), nil, &out)
	return out.FileCount, err
}

// ScanMkdir 在扫描共享当前路径建文件夹。
func (c *Client) ScanMkdir(shareID, rel, name string) error {
	return c.scanMkdirCtx(context.Background(), shareID, rel, name)
}

func (c *Client) scanMkdirCtx(ctx context.Context, shareID, rel, name string) error {
	return c.doCall(ctx, http.MethodPost, "/api/scan/mkdir", proto.ScanMkdirReq{
		ShareID: shareID, Path: rel, Name: name,
	}, nil)
}

// ScanRename 改扫描共享当前路径下的名字。
func (c *Client) ScanRename(shareID, rel, oldName, newName string) error {
	return c.call(http.MethodPost, "/api/scan/rename", proto.ScanRenameReq{
		ShareID: shareID, Path: rel, OldName: oldName, NewName: newName,
	}, nil)
}

// ScanDelete 删除扫描共享中的文件或空文件夹。
func (c *Client) ScanDelete(id string) error {
	return c.call(http.MethodDelete, "/api/scan/entry?f="+url.QueryEscape(id), nil, nil)
}
