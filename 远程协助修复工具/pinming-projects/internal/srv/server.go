// Package srv 是储存端的 HTTP 接口层：路由、鉴权、上传下载、管理接口。
//
// 只在 ZeroTier 网卡地址上监听，配合防火墙把来源限定在 ZeroTier 网段，
// 服务本身不对公网暴露。
package srv

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/guard"
	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// 编译期断言：协议里的块大小与数据层必须一致，否则续传会静默错位。
const (
	_ = uint(proto.ChunkSize - store.ChunkSize)
	_ = uint(store.ChunkSize - proto.ChunkSize)
)

// Server 储存端服务。
type Server struct {
	st      *store.Store
	ins     *guard.Inspector
	brk     *guard.Breaker
	version string

	mu         sync.RWMutex
	adminToken string

	// adminMux 进程内执行网站指令用的路由（不记请求日志），见 AdminCall
	adminMux     *http.ServeMux
	adminMuxOnce sync.Once
	listenIP     string
	startedAt    time.Time

	httpSrv     *http.Server
	udpConn     *net.UDPConn
	listeners   []net.Listener
	listenAddrs []string

	ztInstallMu sync.Mutex
	listenMu    sync.Mutex

	onAclChanged     func()
	onNetworkChanged func()
	cloudArchive     func(projectID string) error
	scanChangeCheck  func(string) error
	onForeground     func() func()
	onTransfer       func() func()

	identityKey func() (installID, publicKey string, err error)

	regLimit     ipLimiter
	proveLimit   ipLimiter // 局域网验身份：用户端每分钟最多探一次
	panelNamesMu sync.Mutex
}

// ipLimiter 按来源 IP 限频，缺省 10 分钟 20 次。注册不需要令牌，
// 正常用户端只有首次接入和重装才会调用。
type ipLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
	max  int // 0 表示 20
}

func (l *ipLimiter) allow(ip string) bool {
	const window = 10 * time.Minute
	max := l.max
	if max <= 0 {
		max = 20
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	cut := time.Now().Add(-window)
	keep := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		l.hits[ip] = keep
		return false
	}
	l.hits[ip] = append(keep, time.Now())
	if len(l.hits) > 4096 { // 防止表无限长：太大就整体清一次
		l.hits = map[string][]time.Time{ip: l.hits[ip]}
	}
	return true
}

// Config 建服务需要的参数。
type Config struct {
	OnForeground    func() func()
	OnTransfer      func() func()
	ScanChangeCheck func(string) error
	Store           *store.Store
	Version         string
	AdminToken      string
	// IdentityKey 验身份票用的本机安装 ID 与网站公钥。空则从许可票读取。
	IdentityKey func() (installID, publicKey string, err error)
}

// New 建一个服务实例。
func New(c Config) *Server {
	st := c.Store
	if store.RepairAuditDir == nil {
		store.RepairAuditDir = guard.EnsureAuditDirAccess
	}
	key := c.IdentityKey
	if key == nil {
		key = func() (string, string, error) { return license.IdentityKey(st.Root()) }
	}
	return &Server{
		st:              st,
		scanChangeCheck: c.ScanChangeCheck,
		ins:             &guard.Inspector{ScanEnabled: st.Settings().ScanUploads},
		brk:             guard.NewBreaker(guard.DefaultBreakerConfig()),
		version:         c.Version,
		adminToken:      c.AdminToken,
		startedAt:       time.Now(),
		identityKey:     key,
		onForeground:    c.OnForeground,
		onTransfer:      c.OnTransfer,
		proveLimit:      ipLimiter{max: 60},
	}
}

// Store 暴露数据层，供储存端界面直接调用（同进程时不必绕 HTTP）。
func (s *Server) Store() *store.Store { return s.st }

// SetOnAclChanged 本地设备/共享变更后通知（由 Runtime 上报网站）。
func (s *Server) SetOnAclChanged(fn func()) {
	s.mu.Lock()
	s.onAclChanged = fn
	s.mu.Unlock()
}

// SetCloudArchive 项目「已存档」时关掉云端保留（先取回云端待收的文件），由 Runtime 实现。
func (s *Server) SetCloudArchive(fn func(projectID string) error) {
	s.mu.Lock()
	s.cloudArchive = fn
	s.mu.Unlock()
}

// SetOnNetworkChanged 局域网直连开关变了，由 Runtime 重新算监听地址与防火墙。
func (s *Server) SetOnNetworkChanged(fn func()) {
	s.mu.Lock()
	s.onNetworkChanged = fn
	s.mu.Unlock()
}

func (s *Server) notifyNetworkChanged() {
	s.mu.RLock()
	fn := s.onNetworkChanged
	s.mu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func (s *Server) notifyAclChanged() {
	s.mu.RLock()
	fn := s.onAclChanged
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// SetListenIP 记录当前对外地址，状态接口和发现应答里要用。
func (s *Server) SetListenIP(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listenIP = ip
}

// ListenIP 当前对外地址。
func (s *Server) ListenIP() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listenIP
}

// ListenAddrs 当前实际听着的地址（含 127.0.0.1）。
func (s *Server) ListenAddrs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.listenAddrs))
	copy(out, s.listenAddrs)
	return out
}

// ReloadGuard 设置变更后刷新防护开关。
func (s *Server) ReloadGuard() {
	s.ins.ScanEnabled = s.st.Settings().ScanUploads
}

// Routes 装配路由。用 Go 1.22 起的方法+路径模式，省掉手写分发。
func (s *Server) Routes() http.Handler { return logRequests(s.mux()) }

func (s *Server) mux() *http.ServeMux {
	mux := http.NewServeMux()

	// 公开：连通性探测与设备注册
	mux.HandleFunc("GET /api/hello", s.handleHello)
	mux.HandleFunc("POST /api/register", s.handleRegister)
	mux.HandleFunc("POST /api/route/prove", s.handleRouteProve)
	mux.HandleFunc("GET /api/route/speed", s.auth(s.handleRouteSpeed))

	// 用户端
	mux.HandleFunc("POST /api/profile", s.auth(s.handleSetProfile))
	mux.HandleFunc("POST /api/identity", s.auth(s.handleIdentity))
	mux.HandleFunc("DELETE /api/identity", s.auth(s.handleClearIdentity))
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("GET /api/members", s.auth(s.handleMembers))
	mux.HandleFunc("GET /api/members/prefill", s.auth(s.handleMemberPrefill))
	mux.HandleFunc("PUT /api/members/deputies", s.auth(s.handleSetDeputies))
	mux.HandleFunc("PUT /api/members/perms", s.auth(s.handleSetMemberPerms))
	mux.HandleFunc("POST /api/members/approve", s.auth(s.handleApproveMember))
	mux.HandleFunc("GET /api/assignees", s.auth(s.handleAssignees))
	mux.HandleFunc("GET /api/tasks/mine", s.auth(s.handleMyTasks))
	mux.HandleFunc("GET /api/projects/{id}/steps", s.auth(s.handleGetSteps))
	mux.HandleFunc("POST /api/projects/{id}/steps", s.auth(s.handleAddStep))
	mux.HandleFunc("PUT /api/projects/{id}/steps", s.auth(s.handleSaveSteps))
	mux.HandleFunc("POST /api/projects/{id}/assignments/{aid}/status", s.auth(s.handleAssignmentStatus))
	mux.HandleFunc("GET /api/shares", s.auth(s.handleShares))
	mux.HandleFunc("GET /api/scan/list", s.auth(s.handleScanList))
	mux.HandleFunc("GET /api/scan/sync-list", s.auth(s.handleScanSyncList))
	mux.HandleFunc("GET /api/scan/count", s.auth(s.handleScanCount))
	mux.HandleFunc("POST /api/scan/mkdir", s.auth(s.handleScanMkdir))
	mux.HandleFunc("POST /api/scan/rename", s.auth(s.handleScanRename))
	mux.HandleFunc("DELETE /api/scan/entry", s.auth(s.handleScanDelete))
	mux.HandleFunc("GET /api/scan/zip", s.auth(s.handleScanZip))
	mux.HandleFunc("POST /api/scan/zip", s.auth(s.handleScanZip))
	mux.HandleFunc("GET /api/projects", s.auth(s.handleListProjects))
	mux.HandleFunc("POST /api/projects", s.auth(s.handleCreateProject))
	mux.HandleFunc("POST /api/projects/rename", s.auth(s.handleUserRenameProject))
	mux.HandleFunc("POST /api/projects/move", s.auth(s.handleMoveProject))
	mux.HandleFunc("POST /api/projects/{id}/type", s.auth(s.handleSetProjectType))
	mux.HandleFunc("POST /api/projects/{id}/cloud-archive", s.auth(s.handleCloudArchive))
	mux.HandleFunc("DELETE /api/projects", s.auth(s.handleDeleteProject))
	mux.HandleFunc("GET /api/files", s.auth(s.handleListFiles))
	mux.HandleFunc("GET /api/search/catalog", s.auth(s.handleSearchCatalog))
	mux.HandleFunc("POST /api/files/mkdir", s.auth(s.handleCategoryMkdir))
	mux.HandleFunc("DELETE /api/files", s.auth(s.handleDeleteFile))
	mux.HandleFunc("POST /api/files/move", s.auth(s.handleMoveFile))
	mux.HandleFunc("POST /api/files/rename", s.auth(s.handleRenameFile))
	mux.HandleFunc("POST /api/upload/init", s.auth(s.handleUploadInit))
	mux.HandleFunc("POST /api/upload/chunk", s.auth(s.handleUploadChunk))
	mux.HandleFunc("POST /api/upload/done", s.auth(s.handleUploadDone))
	mux.HandleFunc("GET /api/download", s.auth(s.handleDownload))
	mux.HandleFunc("GET /api/download/zip", s.auth(s.handleDownloadZip))
	mux.HandleFunc("POST /api/download/zip", s.auth(s.handleDownloadZip))
	mux.HandleFunc("GET /api/versions", s.auth(s.handleListVersions))
	mux.HandleFunc("GET /api/versions/download", s.auth(s.handleDownloadVersion))
	mux.HandleFunc("POST /api/versions/restore", s.auth(s.handleRestoreVersion))
	mux.HandleFunc("GET /api/recycle", s.auth(s.handleListRecycle))
	mux.HandleFunc("POST /api/recycle/restore", s.auth(s.handleRestoreRecycle))
	mux.HandleFunc("DELETE /api/recycle", s.auth(s.handlePurgeRecycle))
	mux.HandleFunc("GET /api/drive/list", s.auth(s.handleDriveList))
	mux.HandleFunc("POST /api/drive/mkdir", s.auth(s.handleDriveMkdir))
	mux.HandleFunc("POST /api/drive/upload/init", s.auth(s.handleDriveUploadInit))
	mux.HandleFunc("POST /api/drive/upload/chunk", s.auth(s.handleUploadChunk))
	mux.HandleFunc("POST /api/drive/upload/done", s.auth(s.handleDriveUploadDone))
	mux.HandleFunc("GET /api/drive/download", s.auth(s.handleDriveDownload))
	mux.HandleFunc("POST /api/drive/delete", s.auth(s.handleDriveDelete))
	mux.HandleFunc("POST /api/drive/lock", s.auth(s.handleDriveLock))
	mux.HandleFunc("POST /api/drive/heartbeat", s.auth(s.handleDriveHeartbeat))
	mux.HandleFunc("POST /api/drive/unlock", s.auth(s.handleDriveUnlock))
	mux.HandleFunc("GET /api/drive/versions", s.auth(s.handleDriveVersions))
	mux.HandleFunc("POST /api/drive/versions/restore", s.auth(s.handleDriveRestore))
	mux.HandleFunc("GET /api/drive/versions/download", s.auth(s.handleDriveVersionDownload))

	// 管理（储存端界面，需管理员令牌）
	mux.HandleFunc("GET /api/admin/status", s.admin(s.handleStatus))
	mux.HandleFunc("GET /api/admin/settings", s.admin(s.handleGetSettings))
	mux.HandleFunc("POST /api/admin/settings", s.admin(s.handleSetSettings))
	mux.HandleFunc("POST /api/admin/shares", s.admin(s.handleCreateShare))
	mux.HandleFunc("POST /api/admin/shares/rebind", s.admin(s.handleRebindScanShare))
	mux.HandleFunc("POST /api/admin/shares/update", s.admin(s.handleUpdateShare))
	mux.HandleFunc("POST /api/admin/shares/types", s.admin(s.handleSetShareTypes))
	mux.HandleFunc("POST /api/admin/shares/type-rename", s.admin(s.handleRenameShareType))
	mux.HandleFunc("POST /api/admin/projects/type", s.admin(s.handleAdminSetProjectTypes))
	mux.HandleFunc("POST /api/admin/shares/nocreate", s.admin(s.handleShareNoCreate))
	mux.HandleFunc("POST /api/admin/shares/rename", s.admin(s.handleRenameShare))
	mux.HandleFunc("POST /api/admin/shares/reorder", s.admin(s.handleReorderShares))
	mux.HandleFunc("POST /api/admin/projects/rename", s.admin(s.handleRenameProject))
	mux.HandleFunc("DELETE /api/admin/shares", s.admin(s.handleDeleteShare))
	mux.HandleFunc("GET /api/admin/devices", s.admin(s.handleListDevices))
	mux.HandleFunc("POST /api/admin/devices/remark", s.admin(s.handleDeviceRemark))
	mux.HandleFunc("POST /api/admin/devices/status", s.admin(s.handleDeviceStatus))
	mux.HandleFunc("POST /api/admin/devices/perms", s.admin(s.handleDevicePerms))
	mux.HandleFunc("DELETE /api/admin/devices", s.admin(s.handleDeleteDevice))
	mux.HandleFunc("GET /api/admin/audit", s.admin(s.handleAudit))
	mux.HandleFunc("GET /api/admin/audit/export", s.admin(s.handleAuditExport))
	mux.HandleFunc("POST /api/admin/guard/lockdown", s.admin(s.handleLockdown))
	mux.HandleFunc("POST /api/admin/guard/cfa", s.admin(s.handleCFA))
	mux.HandleFunc("GET /api/admin/zerotier/status", s.admin(s.handleZeroTierStatus))
	mux.HandleFunc("POST /api/admin/zerotier/install", s.admin(s.handleZeroTierInstall))
	mux.HandleFunc("POST /api/admin/zerotier/join", s.admin(s.handleZeroTierJoin))
	mux.HandleFunc("POST /api/admin/refresh-names", s.admin(s.handleRefreshNames))
	mux.HandleFunc("GET /api/admin/drive", s.admin(s.handleAdminDrive))
	mux.HandleFunc("POST /api/admin/drive/unlock", s.admin(s.handleAdminDriveUnlock))
	mux.HandleFunc("POST /api/admin/drive/purge-recycle", s.admin(s.handleAdminDrivePurgeRecycle))
	mux.HandleFunc("POST /api/admin/drive/quota", s.admin(s.handleAdminDriveQuota))
	mux.HandleFunc("GET /api/admin/sidecar-caps", s.admin(s.handleSidecarCaps))

	return mux
}

// Start 启动 HTTP 服务与 UDP 发现应答。
//
// binds 包含 ZeroTier 网卡 IP（对网络成员）和 127.0.0.1
// （给本机设置界面）。不绑 0.0.0.0 是有意的——万一防火墙规则被清掉，
// 服务也不会顺带暴露到办公网或公网上。
func (s *Server) Start(binds []string, apiPort, discoveryPort int) error {
	if len(binds) == 0 {
		return fmt.Errorf("没有可用的监听地址")
	}
	hs := &http.Server{
		Handler:           s.Routes(),
		ReadHeaderTimeout: 15 * time.Second,
		// 上传大文件可能持续很久，不设写超时；连接空闲由 IdleTimeout 收
		IdleTimeout: 5 * time.Minute,
	}
	s.httpSrv = hs

	var started []string
	for _, ip := range binds {
		addr := net.JoinHostPort(ip, strconv.Itoa(apiPort))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			// 某个地址起不来不算致命（比如 ZeroTier 还没分到 IP），
			// 只要还有别的地址能服务就继续
			log.Printf("在 %s 监听失败: %v", addr, err)
			continue
		}
		s.listeners = append(s.listeners, ln)
		started = append(started, ip)
		go func(l net.Listener) {
			if err := hs.Serve(l); err != nil && err != http.ErrServerClosed {
				log.Println("HTTP 服务退出:", err)
			}
		}(ln)
	}
	if len(started) == 0 {
		return fmt.Errorf("全部监听地址都启动失败，端口 %d 可能被占用", apiPort)
	}

	s.setListenAddrs(started)

	if err := s.startDiscovery(apiPort, discoveryPort); err != nil {
		log.Println("UDP 发现服务启动失败（用户端需手填 IP）:", err)
	}
	return nil
}

// SyncListen 把监听地址调成 binds：只开新增的、关掉去掉的，已有连接不受影响。
// 局域网地址随 DHCP 变化时用它，不像 RestartListen 那样打断正在传的文件。
func (s *Server) SyncListen(binds []string, apiPort int) error {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.httpSrv == nil {
		return fmt.Errorf("服务还没启动")
	}
	hs := s.httpSrv
	want := map[string]bool{}
	for _, ip := range binds {
		want[ip] = true
	}
	var keep []net.Listener
	var addrs []string
	have := map[string]bool{}
	for _, l := range s.listeners {
		ip := listenerIP(l)
		if want[ip] {
			keep = append(keep, l)
			addrs = append(addrs, ip)
			have[ip] = true
			continue
		}
		_ = l.Close()
		log.Printf("停止在 %s 监听", ip)
	}
	for _, ip := range binds {
		if have[ip] {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(apiPort)))
		if err != nil {
			log.Printf("在 %s 监听失败: %v", ip, err)
			continue
		}
		log.Printf("开始在 %s:%d 监听", ip, apiPort)
		keep = append(keep, ln)
		addrs = append(addrs, ip)
		have[ip] = true
		go func(l net.Listener) {
			if err := hs.Serve(l); err != nil && err != http.ErrServerClosed && !errors.Is(err, net.ErrClosed) {
				log.Println("HTTP 服务退出:", err)
			}
		}(ln)
	}
	s.listeners = keep
	s.setListenAddrs(addrs)
	return nil
}

func (s *Server) setListenAddrs(addrs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listenAddrs = addrs
	s.listenIP = ""
	for _, ip := range addrs {
		s.listenIP = ip
		if ip != "127.0.0.1" {
			break
		}
	}
}

func listenerIP(l net.Listener) string {
	if a, ok := l.Addr().(*net.TCPAddr); ok {
		return a.IP.String()
	}
	host, _, _ := net.SplitHostPort(l.Addr().String())
	return host
}

// Stop 停服务。
func (s *Server) Stop() {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	s.stopInner()
}

func (s *Server) stopInner() {
	if s.udpConn != nil {
		_ = s.udpConn.Close()
		s.udpConn = nil
	}
	if s.httpSrv != nil {
		_ = s.httpSrv.Close()
		s.httpSrv = nil
	}
	for _, l := range s.listeners {
		_ = l.Close()
	}
	s.listeners = nil
	s.setListenAddrs(nil)
}

// RestartListen 停掉当前监听再按新地址启动，用于 ZeroTier 事后分到 IP。
func (s *Server) RestartListen(binds []string, apiPort, discoveryPort int) error {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	s.stopInner()
	return s.Start(binds, apiPort, discoveryPort)
}

// ---------------------------------------------------------------------------
// 通用工具
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, proto.Resp{Success: true, Data: data})
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, proto.Resp{Success: false, Message: msg})
}

// failErr 把内部错误翻译成用户能看懂的话。
func failErr(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		return
	case errors.Is(err, store.ErrSidecarLimit):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrDriveQuota):
		fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrDriveDisabled), errors.Is(err, store.ErrDriveLocked),
		errors.Is(err, store.ErrDriveNoAccount),
		errors.Is(err, store.ErrDenied), strings.Contains(err.Error(), "权限"):
		fail(w, http.StatusForbidden, err.Error())
	default:
		fail(w, http.StatusBadRequest, err.Error())
	}
}

func decodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("请求格式不正确: %w", err)
	}
	return nil
}

// clientIP 取对端 IP（服务只在内网监听，不处理反向代理头）。
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 上传下载会很频繁，只记非 2xx 的情况，日志里留有用的
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.code >= 400 {
			log.Printf("%s %s %s -> %d", clientIP(r), r.Method, r.URL.Path, rec.code)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(c int) {
	s.code = c
	s.ResponseWriter.WriteHeader(c)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
