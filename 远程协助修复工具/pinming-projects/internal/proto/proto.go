// Package proto 定义储存端与用户端之间的 JSON 协议。
// 两端共用同一份结构体，字段改动只需改这里，避免协议漂移。
package proto

// APIVersion 协议版本。用户端连上后与储存端比对，大版本不同直接提示升级。
const APIVersion = 1

// 默认端口。储存端 HTTP 服务与 UDP 发现各占一个。
const (
	DefaultAPIPort       = 7820
	DefaultDiscoveryPort = 7821
)

// DiscoverMagic 用户端广播的探测口令，储存端只对完全匹配的包应答。
const DiscoverMagic = "PMPROJ-DISCOVER-v1"

// ChunkSize 分块上传的块大小（4 MiB）。客户端必须按此大小切块，
// 最后一块可以更小。改这个值会让进行中的续传作废。
const ChunkSize = 4 << 20

// ---------------------------------------------------------------------------
// 发现
// ---------------------------------------------------------------------------

// DiscoverReply 储存端对 UDP 探测包的应答。
type DiscoverReply struct {
	Magic      string `json:"magic"`
	ServerName string `json:"serverName"` // 储存端机器名，界面上给用户辨认
	Host       string `json:"host"`       // 储存端 ZeroTier IP
	APIPort    int    `json:"apiPort"`
	Version    string `json:"version"`
	APIVersion int    `json:"apiVersion"`
	NetworkID  string `json:"networkId"` // ZeroTier 网络 ID，用户端可校验是否同网
	// DriveEnabled 个人网盘是否开放。旧储存端不带此字段，用户端视为开启。
	DriveEnabled *bool `json:"driveEnabled,omitempty"`
	// InstallID 储存端安装 ID，用户端拿它向网站申请身份票。未激活时为空。
	InstallID string `json:"installId,omitempty"`
	// CatalogRev 文件名目录版本。0 表示这台储存端还没有全局搜索。
	CatalogRev        int  `json:"catalogRev,omitempty"`
	CatalogQuery      bool `json:"catalogQuery,omitempty"`
	CatalogRefreshing bool `json:"catalogRefreshing,omitempty"`
	// LANAddrs 储存端在局域网上监听的地址（带前缀，如 192.168.1.10/24）。
	// 用户端同网段时先用 /api/route/prove 验明身份，再改走局域网直连。
	LANAddrs []string `json:"lanAddrs,omitempty"`
}

// RouteProveLabel 局域网直连验身份的 HMAC 前缀，防止与别处的 HMAC 混用。
const RouteProveLabel = "xt-route-v1\x00"

// RouteProveReq 用户端发随机数，储存端用该设备令牌的哈希做 HMAC 回答。
// 冒充者不知道令牌哈希答不上来，用户端验过才把令牌发到这个地址。
type RouteProveReq struct {
	DeviceID string `json:"deviceId"`
	Nonce    string `json:"nonce"`
}

// RouteProveResp 见 RouteProveReq。
type RouteProveResp struct {
	MAC string `json:"mac"`
}

// IdentityTicket 网站签发的身份票，字段与网站 /api/desktop/software/identity 返回一致。
type IdentityTicket struct {
	InstallID  string `json:"install_id"`
	AccountID  int    `json:"account_id"`
	Name       string `json:"name"`
	Exp        int64  `json:"exp"`
	ServerTime int64  `json:"server_time"`
	Signature  string `json:"signature"`
}

// IdentityReq 用户端提交身份票。
type IdentityReq struct {
	Ticket IdentityTicket `json:"ticket"`
}

// 身份。管理员即激活本机储存端的账号；副管理员由管理员指定。
const (
	RoleUnverified = "unverified"
	RoleMember     = "member"
	RoleDeputy     = "deputy"
	RoleOwner      = "owner"
)

// Me 当前设备在储存端上的身份。
type Me struct {
	DeviceID  string `json:"deviceId"`
	AccountID int    `json:"accountId"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	// VerifiedUntil 身份票失效时间（unix 秒），用户端据此提前换票。
	VerifiedUntil int64 `json:"verifiedUntil,omitempty"`
}

// ---------------------------------------------------------------------------
// 成员（按本站账号汇总设备）
// ---------------------------------------------------------------------------

// Member 一个已验证的本站账号及其名下已批准的设备。
type Member struct {
	AccountID int    `json:"accountId"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Devices   int    `json:"devices"`
	Machines  string `json:"machines"` // 机器名，顿号分隔
	// Perms 取该账号最近改过权限的那台设备；PermsMixed 表示名下设备权限不一致。
	Perms          map[string]Perm `json:"perms"`
	PermsMixed     bool            `json:"permsMixed,omitempty"`
	PermsUpdatedBy string          `json:"permsUpdatedBy,omitempty"`
	PermsUpdatedAt string          `json:"permsUpdatedAt,omitempty"`
	LastSeenAt     string          `json:"lastSeenAt,omitempty"`
}

// MemberDevice 待批准或未验证账号的单台设备。
type MemberDevice struct {
	ID          string          `json:"id"`
	Machine     string          `json:"machine"`
	User        string          `json:"user"`
	IP          string          `json:"ip"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	AccountID   int             `json:"accountId,omitempty"`
	Verified    bool            `json:"verified,omitempty"`
	LegacyAdmin bool            `json:"legacyAdmin,omitempty"`
	Perms       map[string]Perm `json:"perms"`
	CreatedAt   string          `json:"createdAt"`
	LastSeenAt  string          `json:"lastSeenAt"`
}

// MemberShare 成员页权限表的列。
type MemberShare struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
}

// MembersPage GET /api/members 的应答。
type MembersPage struct {
	MyRole       string         `json:"myRole"`
	OwnerID      int            `json:"ownerId"`
	OwnerName    string         `json:"ownerName"`
	DeputyIDs    []int          `json:"deputyIds"`
	Members      []Member       `json:"members"`
	Pending      []MemberDevice `json:"pending"`
	Unverified   []MemberDevice `json:"unverified"`
	Shares       []MemberShare  `json:"shares"`
	LegacyAdmins int            `json:"legacyAdmins"`
}

// DeputiesReq PUT /api/members/deputies。
type DeputiesReq struct {
	AccountIDs []int `json:"accountIds"`
}

// MemberPermsReq PUT /api/members/perms。按账号改其名下全部已批准设备，
// 未验证账号的设备用 DeviceIDs 单独改。
type MemberPermsReq struct {
	AccountIDs []int           `json:"accountIds"`
	DeviceIDs  []string        `json:"deviceIds"`
	Perms      map[string]Perm `json:"perms"`
}

// MemberApproveReq POST /api/members/approve。Perms 为空时按该账号现有权限预填。
// Reject 为真表示拒绝（吊销）。
type MemberApproveReq struct {
	DeviceID string          `json:"deviceId"`
	Perms    map[string]Perm `json:"perms"`
	Reject   bool            `json:"reject,omitempty"`
}

// ---------------------------------------------------------------------------
// 设备与权限
// ---------------------------------------------------------------------------

// 设备状态。
const (
	DevicePending   = "pending"   // 已注册，等管理员批准
	DeviceApproved  = "approved"  // 已批准，可正常使用
	DeviceRevoked   = "revoked"   // 已吊销，令牌立即失效
	DeviceSuspended = "suspended" // 熔断冻结，管理员可解冻
)

// Perm 单个共享上的权限。删除、上传、移动各自独立。
type Perm struct {
	Download bool `json:"download"`
	Upload   bool `json:"upload"`
	Delete   bool `json:"delete"`
	Move     bool `json:"move"`
	Cloud    bool `json:"cloud,omitempty"` // 可关闭云端快照（项目已存档）
}

// DeviceRemark 储存端管理员为一台设备填写的备注。
type DeviceRemark struct {
	Name    string `json:"name,omitempty"`
	Company string `json:"company,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Other   string `json:"other,omitempty"`
}

// Device 一台已注册的用户端设备。TokenHash 不出现在任何返回给用户端的结构里。
type Device struct {
	ID           string          `json:"id"`                     // 设备指纹（客户端生成，稳定）
	Machine      string          `json:"machine"`                // 机器名
	User         string          `json:"user"`                   // 登录用户名
	IP           string          `json:"ip"`                     // 最后一次连接的 IP
	DisplayName  string          `json:"displayName"`            // 面板人名，管理员界面显示用
	ZeroTierName string          `json:"zeroTierName,omitempty"` // 所选网络中的成员名，仅本机管理端使用
	Status       string          `json:"status"`
	Admin        bool            `json:"admin"`
	Perms        map[string]Perm `json:"perms"` // shareID -> 权限
	Note         string          `json:"note"`  // 熔断原因等
	Remark       *DeviceRemark   `json:"remark,omitempty"`
	CreatedAt    string          `json:"createdAt"`
	LastSeenAt   string          `json:"lastSeenAt"`
	AccountID    int             `json:"accountId,omitempty"`
	AccountName  string          `json:"accountName,omitempty"`
	// AccountVerified 账号经网站身份票核对过。
	AccountVerified bool `json:"accountVerified,omitempty"`
	// Role 该设备账号的身份：owner / deputy / member / unverified。
	Role string `json:"role,omitempty"`
}

// RegisterReq 用户端首次连接时提交的注册信息。
// AccountID 为旧用户端自报，储存端不再采信；新用户端改带 Identity。
type RegisterReq struct {
	DeviceID       string          `json:"deviceId"`
	Machine        string          `json:"machine"`
	User           string          `json:"user"`
	AccountID      int             `json:"accountId,omitempty"`
	AccountName    string          `json:"accountName,omitempty"`
	Identity       *IdentityTicket `json:"identity,omitempty"`
	ZeroTierNodeID string          `json:"zeroTierNodeId,omitempty"`
}

// CatalogItem 全局文件名目录里的一条。只含名字和位置，不含文件内容。
type CatalogItem struct {
	Kind        string `json:"kind"` // project、scan 或 drive
	ShareID     string `json:"shareId,omitempty"`
	ShareName   string `json:"shareName,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Type        string `json:"type,omitempty"`
	Category    string `json:"category,omitempty"`
	Rel         string `json:"rel,omitempty"` // 父路径；文件名在 Name
	Name        string `json:"name"`
	IsDir       bool   `json:"isDir,omitempty"`
	ProjectRoot bool   `json:"projectRoot,omitempty"` // 项目目录本身，不是项目里的子文件夹
	FileID      string `json:"fileId,omitempty"`
	AccountID   int    `json:"accountId,omitempty"`
}

// CatalogResp GET /api/search/catalog。
type CatalogResp struct {
	Rev        int           `json:"rev"`
	Items      []CatalogItem `json:"items"`
	Refreshing bool          `json:"refreshing,omitempty"`
}

// RegisterResp 注册结果。Status=pending 时 Token 为空，用户端轮询等待批准。
type RegisterResp struct {
	Status     string `json:"status"`
	Token      string `json:"token"`
	ServerName string `json:"serverName"`
	APIVersion int    `json:"apiVersion"`
	Message    string `json:"message"`
}

// ---------------------------------------------------------------------------
// 共享与项目
// ---------------------------------------------------------------------------

// DefaultCategories 新建共享时的默认分类模板。管理员可在储存端增删。
var DefaultCategories = []string{
	"项目资料", "报告存档", "初审", "终审", "中标通知书存档", "合同存档",
}

// DefaultTypes 新建项目共享时的默认业务类型。每个共享一份，可增删改名。
var DefaultTypes = []string{
	"结算审核", "结算复审", "预算审核", "预算编制",
	"概算审核", "招标控制价", "概算编制", "清单编制",
}

// Share 一个顶层共享（A公司 / B公司）。
type Share struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Dir          string   `json:"dir"`             // 磁盘目录名，与 Name 可不同（重名或含非法字符时）
	Categories   []string `json:"categories"`      // 该共享的项目分类模板
	Types        []string `json:"types,omitempty"` // 业务类型模板；空表示没有这一层
	KeepVer      int      `json:"keepVer"`         // 版本保留数 2~8
	NoCreate     bool     `json:"noCreate,omitempty"`
	Kind         string   `json:"kind,omitempty"`         // project（缺省）或 scan
	ExternalPath string   `json:"externalPath,omitempty"` // 仅管理员回传
	CreatedAt    string   `json:"createdAt"`
	// 下面字段只在返回给用户端时填，表示「我」在这个共享上的权限。
	CanDownload      bool `json:"canDownload"`
	CanUpload        bool `json:"canUpload"`
	CanCreateProject bool `json:"canCreateProject"`
	CanDelete        bool `json:"canDelete"`
	CanMove          bool `json:"canMove"`
	CanCloud         bool `json:"canCloud"` // 可关闭云端快照（项目已存档）
}

// ClientVersionHeader 用户端在每个请求里带上自己的版本号，储存端记下来报给网站。
const ClientVersionHeader = "X-PM-Client-Version"

// 用户端声明已支持扫描共享的请求头。旧客户端不带此头，服务端不下发扫描共享。
const (
	FeatureHeader = "X-XT-Features"
	FeatureScan   = "scan"
)

// HeaderUncompressedSize 打包下载的未压缩总字节数。zip 本身边写边发，没有 Content-Length。
const HeaderUncompressedSize = "X-Uncompressed-Size"

// Project 共享下的一个项目。
type Project struct {
	ID         string   `json:"id"`
	ShareID    string   `json:"shareId"`
	Name       string   `json:"name"`
	Dir        string   `json:"dir"`
	Type       string   `json:"type,omitempty"` // 业务类型；空为未分类
	Categories []string `json:"categories"`     // 建项目时勾选的分类，是共享模板的子集
	CreatedBy  string   `json:"createdBy"`
	CreatedAt  string   `json:"createdAt"`
	CanRename  bool     `json:"canRename"`
	// 任务摘要：「1/4 · 出初稿」。TaskState 为 none 表示还没排任务。
	TaskDone    int    `json:"taskDone"`
	TaskTotal   int    `json:"taskTotal"`
	TaskCurrent string `json:"taskCurrent,omitempty"`
	TaskState   string `json:"taskState,omitempty"`
}

// ---------------------------------------------------------------------------
// 项目任务
// ---------------------------------------------------------------------------

// 分工状态。
const (
	TaskPending = "pending"
	TaskDoing   = "doing"
	TaskDone    = "done"
)

// TaskAssignment 进度里的一行分工。
type TaskAssignment struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	AccountID   int    `json:"accountId"`
	AccountName string `json:"accountName"`
	Status      string `json:"status"`
	StartedAt   string `json:"startedAt,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// TaskStep 一条进度。State 为 unassigned / pending / doing / done。
type TaskStep struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Sort        int              `json:"sort"`
	State       string           `json:"state"`
	CompletedAt string           `json:"completedAt,omitempty"`
	Assignments []TaskAssignment `json:"assignments"`
}

// TaskSummary 项目进度摘要。
type TaskSummary struct {
	Done        int    `json:"done"`
	Total       int    `json:"total"`
	Current     string `json:"current"`
	State       string `json:"state"`
	StartedAt   string `json:"startedAt,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// ProjectTasks GET /api/projects/{id}/steps 的应答。
type ProjectTasks struct {
	ProjectID string      `json:"projectId"`
	Rev       int         `json:"rev"`
	Steps     []TaskStep  `json:"steps"`
	Summary   TaskSummary `json:"summary"`
	CanEdit   bool        `json:"canEdit"`
	UpdatedAt string      `json:"updatedAt,omitempty"`
	UpdatedBy string      `json:"updatedBy,omitempty"`
}

// TaskAssignmentInput 编辑时的一行分工。ID 为空表示新加；姓名由储存端按账号补。
type TaskAssignmentInput struct {
	ID        string `json:"id,omitempty"`
	Role      string `json:"role"`
	AccountID int    `json:"accountId"`
}

// TaskStepInput 编辑时的一条进度。ID 为空表示新建。
type TaskStepInput struct {
	ID          string                `json:"id,omitempty"`
	Name        string                `json:"name"`
	Assignments []TaskAssignmentInput `json:"assignments"`
}

// TaskStepsReq PUT /api/projects/{id}/steps：整体覆盖。Rev 为读到的版本。
type TaskStepsReq struct {
	Rev   int             `json:"rev"`
	Steps []TaskStepInput `json:"steps"`
}

// TaskAddStepReq POST /api/projects/{id}/steps：追加一条。
type TaskAddStepReq struct {
	Rev  int           `json:"rev"`
	Step TaskStepInput `json:"step"`
}

// TaskStatusReq POST /api/projects/{id}/assignments/{aid}/status。From 为界面上看到的状态。
type TaskStatusReq struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Assignee 派工下拉里的一个人：已批准且已验证的本站账号。
type Assignee struct {
	AccountID int    `json:"accountId"`
	Name      string `json:"name"`
	Role      string `json:"role"`
}

// MyTask 「我的任务」里的一行。
type MyTask struct {
	ProjectID    string `json:"projectId"`
	ProjectName  string `json:"projectName"`
	ShareID      string `json:"shareId"`
	ShareName    string `json:"shareName"`
	Type         string `json:"type,omitempty"` // 项目的业务类型
	StepID       string `json:"stepId"`
	StepName     string `json:"stepName"`
	StepSort     int    `json:"stepSort"`
	StepTotal    int    `json:"stepTotal"`
	AssignmentID string `json:"assignmentId"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	StartedAt    string `json:"startedAt,omitempty"`
	CompletedAt  string `json:"completedAt,omitempty"`
}

// CreateProjectReq 新建项目。
type CreateProjectReq struct {
	ShareID    string   `json:"shareId"`
	Name       string   `json:"name"`
	Categories []string `json:"categories"`
	Type       string   `json:"type,omitempty"` // 业务类型；共享设了类型时必填
}

// RenameProjectReq 用户端改项目名。
type RenameProjectReq struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MoveProjectReq 把项目搬到另一个项目共享。
type MoveProjectReq struct {
	ID          string `json:"id"`
	DestShareID string `json:"destShareId"`
	DestType    string `json:"destType,omitempty"` // 目标业务类型；目标共享没有原类型时必填
}

// SetProjectTypeReq 改项目的业务类型。Type 为空表示改回未分类。
type SetProjectTypeReq struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// FileItem 项目某个分类下某一层的文件或文件夹。
type FileItem struct {
	ID        string `json:"id"` // 不透明句柄，下载/版本/删除都用它
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	ModTime   string `json:"modTime"`
	Versions  int    `json:"versions"` // 版本库里有几个历史版本
	IsDir     bool   `json:"isDir,omitempty"`
	RelPath   string `json:"relPath,omitempty"`   // 相对当前层的子目录，搜索下级时有值
	FileCount int    `json:"fileCount,omitempty"` // 文件夹及下级可见文件数
}

// VersionItem 版本库里的一个历史版本。
type VersionItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	SavedAt string `json:"savedAt"`
}

// RecycleItem 回收站里的一条记录。
type RecycleItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Where      string `json:"where"` // 原位置，形如 A公司/示例工程三期/初审
	Size       int64  `json:"size"`
	DeletedAt  string `json:"deletedAt"`
	DeletedBy  string `json:"deletedBy"`
	IsDir      bool   `json:"isDir"`
	CanRestore bool   `json:"canRestore"`
	CanPurge   bool   `json:"canPurge"`
}

// ---------------------------------------------------------------------------
// 上传
// ---------------------------------------------------------------------------

// UploadInitReq 申请一次上传。同样的四元组 + 大小会命中同一个续传会话。
type UploadInitReq struct {
	ShareID   string `json:"shareId"`
	ProjectID string `json:"projectId"`
	Category  string `json:"category"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Kind      string `json:"kind,omitempty"`     // scan 时走扫描落点
	ScanPath  string `json:"scanPath,omitempty"` // 扫描共享相对目录
	RelDir    string `json:"relDir,omitempty"`   // 项目分类内相对目录
	SHA256    string `json:"sha256,omitempty"`   // 本机文件哈希；与落点相同则跳过
}

// ScanEntry 扫描共享某一层的文件或文件夹。
type ScanEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDir     bool   `json:"isDir"`
	Size      int64  `json:"size"`
	ModTime   string `json:"modTime"`
	RelPath   string `json:"relPath,omitempty"`
	FileCount int    `json:"fileCount,omitempty"`
}

// ScanSyncListing 是同步使用的完整单层清单。Binding 在共享重新绑定时变化。
type ScanSyncListing struct {
	Binding string      `json:"binding"`
	Entries []ScanEntry `json:"entries"`
}

// ScanMkdirReq 在扫描共享当前路径建文件夹。
type ScanMkdirReq struct {
	ShareID string `json:"shareId"`
	Path    string `json:"path"`
	Name    string `json:"name"`
}

// CategoryMkdirReq 在项目当前层建文件夹。Category 与 Path 皆空时在项目根新建分类文件夹。
type CategoryMkdirReq struct {
	ProjectID string `json:"projectId"`
	Category  string `json:"category"`
	Path      string `json:"path"`
	Name      string `json:"name"`
}

// ScanRenameReq 改扫描共享当前路径下的名字。
type ScanRenameReq struct {
	ShareID string `json:"shareId"`
	Path    string `json:"path"`
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
}

// MoveFileReq 把项目文件挪到同一项目的另一个分类。
type MoveFileReq struct {
	FileID    string `json:"fileId"`
	Category  string `json:"category"`
	Overwrite bool   `json:"overwrite"`
}

// RenameFileReq 改项目内文件或文件夹名。
type RenameFileReq struct {
	FileID string `json:"fileId"`
	Name   string `json:"name"`
}

// UploadInitResp 返回续传状态。Received 是已收到的块序号，客户端跳过这些块。
type UploadInitResp struct {
	UploadID  string `json:"uploadId"`
	ChunkSize int    `json:"chunkSize"`
	Chunks    int    `json:"chunks"`
	Received  []int  `json:"received"`
	Skipped   bool   `json:"skipped,omitempty"` // 落点已有相同内容，不必再传
}

// UploadDoneResp 合并落库的结果。
type UploadDoneResp struct {
	OK       bool   `json:"ok"`
	Name     string `json:"name"` // 实际落库文件名
	FileID   string `json:"fileId"`
	Archived bool   `json:"archived"` // 是否把同名旧文件存进了版本库
	Message  string `json:"message"`
}

// ---------------------------------------------------------------------------
// 通用返回
// ---------------------------------------------------------------------------

// AuditEntry 一条审计记录。
type AuditEntry struct {
	Time   string `json:"time"`
	Device string `json:"device"`
	Who    string `json:"who"`
	IP     string `json:"ip"`
	Action string `json:"action"`
	Target string `json:"target"`
	Bytes  int64  `json:"bytes,omitempty"`
	Result string `json:"result"`
}

// AuditPage 管理端审计页。
type AuditPage struct {
	Months     []string     `json:"months"`
	Entries    []AuditEntry `json:"entries"`
	Dir        string       `json:"dir"`
	File       string       `json:"file"`
	Lines      int          `json:"lines"`
	State      string       `json:"state"`
	WriteError string       `json:"writeError,omitempty"`
}

// Resp 统一返回信封。Data 由各接口自定。
type Resp struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// ---------------------------------------------------------------------------
// 网盘
// ---------------------------------------------------------------------------

// DriveLock 网盘 Office 打开锁。
type DriveLock struct {
	Path      string `json:"path"`
	AccountID int    `json:"accountId"`
	DeviceID  string `json:"deviceId"`
	Machine   string `json:"machine"`
	Name      string `json:"name"`
	LastBeat  string `json:"lastBeat"`
}

// DriveFile 网盘清单条目。
type DriveFile struct {
	Path   string     `json:"path"`
	Size   int64      `json:"size"`
	SHA256 string     `json:"sha256"`
	MTime  string     `json:"mtime"`
	IsDir  bool       `json:"isDir,omitempty"`
	Lock   *DriveLock `json:"lock,omitempty"`
}

// DriveListResp 用户端网盘清单。
type DriveListResp struct {
	Files []DriveFile `json:"files"`
	Used  int64       `json:"used"`
	Quota int64       `json:"quota"`
	Locks []DriveLock `json:"locks"`
}

// DriveUploadInitReq 网盘上传申请。
type DriveUploadInitReq struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// DrivePathReq 按相对路径操作。
type DrivePathReq struct {
	Path string `json:"path"`
}

// DriveRestoreReq 还原网盘历史版本。
type DriveRestoreReq struct {
	VersionID string `json:"versionId"`
}

// DriveAdminUnlockReq 储存端代为解锁。
type DriveAdminUnlockReq struct {
	AccountID int    `json:"accountId"`
	Path      string `json:"path"`
}

// DriveAdminPurgeRecycleReq 储存端清空某账号的网盘回收站。
type DriveAdminPurgeRecycleReq struct {
	AccountID int `json:"accountId"`
}

// DriveAdminQuotaReq 改默认配额或某账号覆盖。quotaGB 缺省且带 accountId 表示取消覆盖。
type DriveAdminQuotaReq struct {
	AccountID int      `json:"accountId,omitempty"`
	QuotaGB   *float64 `json:"quotaGB,omitempty"`
}

// DriveUserStat 管理页一行。
type DriveUserStat struct {
	AccountID    int         `json:"accountId"`
	Name         string      `json:"name"`
	FileCount    int         `json:"fileCount"`
	CurrentBytes int64       `json:"currentBytes"`
	VersionBytes int64       `json:"versionBytes"`
	RecycleBytes int64       `json:"recycleBytes"`
	Quota        int64       `json:"quota"`
	Locks        []DriveLock `json:"locks"`
}

// DriveAdminOverview 管理页汇总。
type DriveAdminOverview struct {
	Quota   int64           `json:"quota"`
	Enabled bool            `json:"enabled"`
	Users   []DriveUserStat `json:"users"`
}

// ProfileReq 用户端上报本站姓名与账号。
type ProfileReq struct {
	Name      string `json:"name"`
	AccountID int    `json:"accountId"`
}

// ServerStatus 储存端运行状态，管理界面和用户端首页都用。
type ServerStatus struct {
	Version        string   `json:"version"`
	ServerName     string   `json:"serverName"`
	Root           string   `json:"root"`
	NetworkID      string   `json:"networkId"`
	ListenIP       string   `json:"listenIP"`
	ListenAddrs    []string `json:"listenAddrs"`
	APIPort        int      `json:"apiPort"`
	Configured     bool     `json:"configured"` // 四步向导是否走完
	Shares         int      `json:"shares"`
	Projects       int      `json:"projects"`
	DevicesTotal   int      `json:"devicesTotal"`
	DevicesPend    int      `json:"devicesPending"`
	DiskFreeBytes  int64    `json:"diskFreeBytes"`
	DiskTotalBytes int64    `json:"diskTotalBytes"`
	GuardACL       string   `json:"guardACL"`
	GuardCFA       string   `json:"guardCFA"`
	GuardScan      string   `json:"guardScan"`
	Uptime         string   `json:"uptime"`
	LANDirect      string   `json:"lanDirect"`  // 局域网直连状态，给设置页看
	AutoUpdate     string   `json:"autoUpdate"` // 服务自动更新状态
}

// SidecarCapItem 已达旁路上限的文件，供储存端管理页列出并打开所在目录。
type SidecarCapItem struct {
	ShareName   string `json:"shareName"`
	ProjectName string `json:"projectName"`
	Category    string `json:"category"`
	RelDir      string `json:"relDir"`
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	OpenRel     string `json:"openRel"`
	Sidecars    int    `json:"sidecars"`
	Limit       int    `json:"limit"`
}
