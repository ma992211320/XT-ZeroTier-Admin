// Package ztsetup 协助端的 ZeroTier 一键安装/加网/网卡类别修复。
// 只有需要管理员的三步（msiexec 静默安装、zerotier-cli join、Set-NetConnectionProfile）
// 走 internal/elevate 提权，其余查询都是普通权限的只读操作。
//
// 安装包不从 download.zerotier.com 直连（国内不稳），走面板 downloads/ 并校验 sha256。
package ztsetup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/update"
	"pinming-remote/internal/winsys"
)

// 提权子任务名（main.go 收到 --elevated 时按名分发）。
const (
	TaskInstall = "zt-install" // 静默安装 MSI 后顺带 join，一次 UAC 干完
	TaskJoin    = "zt-join"    // 已装但没加网时只 join
	TaskPrivate = "zt-private" // 把 ZeroTier 网卡的网络类别改成专用
)

// ServiceName ZeroTier 的 Windows 服务名。
const ServiceName = "ZeroTierOneService"

// Status 本机 ZeroTier 相对于「目标网络」的四步状态：装了没 → 服务在不在 →
// 加没加入这张网 → 有没有被授权（拿到受管 IP）。
type Status struct {
	Installed      bool     `json:"installed"`
	ServiceStatus  string   `json:"serviceStatus"`
	ServiceRunning bool     `json:"serviceRunning"`
	NodeID         string   `json:"nodeId"`
	Version        string   `json:"version"`
	State          string   `json:"state"`
	NetworkID      string   `json:"networkId"`
	Joined         bool     `json:"joined"`
	NetStatus      string   `json:"netStatus"`
	Authorized     bool     `json:"authorized"`
	IPs            []string `json:"ips"`
	Profile        string   `json:"profile"`
	CategoryOk     bool     `json:"categoryOk"`
	CliOk          bool     `json:"cliOk"`
}

var (
	rxInfo  = regexp.MustCompile(`info\s+(\S+)\s+(\S+)\s+(\S+)`)
	rxIPv4  = regexp.MustCompile(`(\d{1,3}(?:\.\d{1,3}){3})/\d+`)
	netStat = []string{"OK", "ACCESS_DENIED", "REQUESTING_CONFIGURATION", "NOT_FOUND", "PORT_ERROR", "AUTHENTICATION_REQUIRED"}
)

// Query 采集本机 ZeroTier 状态。nwid 为空时只查装没装、服务和节点信息。
func Query(nwid string) Status {
	s := Status{NetworkID: strings.ToLower(strings.TrimSpace(nwid)), ServiceStatus: "未安装"}

	svcStatus, svcFound := winsys.ServiceStatus(ServiceName)
	if svcFound {
		s.ServiceStatus = svcStatus
		s.ServiceRunning = svcStatus == "Running"
	}
	s.CliOk = winsys.FindZeroTierCli() != ""
	s.Installed = svcFound || s.CliOk
	if !s.Installed {
		return s
	}

	if m := rxInfo.FindStringSubmatch(winsys.RunZeroTierCli("info")); m != nil {
		s.NodeID, s.Version, s.State = m[1], m[2], m[3]
	}
	if s.NetworkID != "" {
		for _, ln := range strings.Split(winsys.RunZeroTierCli("listnetworks"), "\n") {
			ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
			if strings.Contains(ln, "<nwid>") || !strings.Contains(strings.ToLower(ln), s.NetworkID) {
				continue
			}
			s.Joined = true
			s.NetStatus = parseNetStatus(ln)
			s.Authorized = s.NetStatus == "OK"
			for _, m := range rxIPv4.FindAllStringSubmatch(ln, -1) {
				s.IPs = appendUnique(s.IPs, m[1])
			}
		}
	}
	if len(s.IPs) == 0 {
		s.IPs = winsys.ZeroTierAdapterIPs()
	}
	s.Profile = winsys.ZeroTierNetworkCategory()
	s.CategoryOk = IsPrivateCategory(s.Profile)
	return s
}

// IsPrivateCategory 网络类别是否已是专用（查不到类别时不算问题，按 true 处理）。
func IsPrivateCategory(profile string) bool {
	p := strings.TrimSpace(profile)
	return p == "" || strings.Contains(p, "Private") || strings.Contains(p, "专用") ||
		strings.Contains(p, "DomainAuthenticated") || strings.Contains(p, "域")
}

// parseNetStatus 从 listnetworks 的一行里挑出网络状态字段。
// 该行列数会随网络有没有名字而变，按已知取值扫比按列取稳。
func parseNetStatus(line string) string {
	for _, f := range strings.Fields(line) {
		for _, want := range netStat {
			if f == want {
				return f
			}
		}
	}
	return ""
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// ---------------------------------------------------------------------------
// 动作（父进程侧：准备好东西，然后交给管理员身份的自己去干）
// ---------------------------------------------------------------------------

// InstallAndJoin 确保本机装好 ZeroTier 并加入 nwid。
// 未安装时先从面板下载 MSI（带 sha256 校验），再用一次 UAC 完成「安装 + join」；
// 已安装未加网则只 join。返回给用户看的过程说明。
func InstallAndJoin(apiBase, nwid string, progress func(done, total int64)) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !isNwid(nwid) {
		return "", errors.New("网络 ID 无效（应为 16 位十六进制）")
	}

	st := Query(nwid)
	if st.Installed && st.Joined && st.ServiceRunning {
		return "本机已安装 ZeroTier 且已加入该网络。", nil
	}

	if st.Installed {
		if _, err := runTask(TaskJoin, []string{nwid}, 2*time.Minute); err != nil {
			return "", err
		}
		return "已加入网络 " + nwid + "。", nil
	}

	info, err := update.CheckZeroTier(apiBase, 8*time.Second)
	if err != nil {
		return "", fmt.Errorf("获取安装包信息失败: %w", err)
	}
	if info == nil {
		return "", errors.New("面板暂未发布 ZeroTier 安装包，请联系管理员")
	}
	msi, err := update.Download(info, filepath.Join(os.TempDir(), "PinmingRemoteAssist"), 10*time.Minute, progress)
	if err != nil {
		return "", fmt.Errorf("下载安装包失败: %w", err)
	}
	if _, err := runTask(TaskInstall, []string{msi, nwid}, 8*time.Minute); err != nil {
		return "", err
	}
	return fmt.Sprintf("已安装 ZeroTier %s 并加入网络 %s。", info.Version, nwid), nil
}

// FixCategory 把 ZeroTier 网卡的网络类别改成专用（公用会被 Windows 防火墙拦入站）。
func FixCategory() (string, error) {
	if _, err := runTask(TaskPrivate, nil, 90*time.Second); err != nil {
		return "", err
	}
	return "已把 ZeroTier 网卡的网络类别改为「专用」。", nil
}

// runTask 已是管理员就直接干，否则弹一次 UAC 让管理员身份的自身去干。
func runTask(name string, args []string, timeout time.Duration) (string, error) {
	if elevate.IsElevated() {
		return Do(name, args)
	}
	res, err := elevate.Run(name, args, timeout)
	if err != nil {
		return "", err
	}
	if !res.Ok {
		return "", errors.New(res.Message)
	}
	return res.Message, nil
}

// ---------------------------------------------------------------------------
// 动作（子进程侧：已经是管理员，真正执行）
// ---------------------------------------------------------------------------

// HandleElevated 提权子进程入口：执行任务并把结果写进结果文件。
// 认识的任务返回 true（调用方应直接退出，不要开窗口）。
func HandleElevated(t *elevate.Task) bool {
	switch t.Name {
	case TaskInstall, TaskJoin, TaskPrivate:
	default:
		return false
	}
	msg, err := Do(t.Name, t.Args)
	winsys.SaveZeroTierToken()
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
		return true
	}
	_ = elevate.WriteResult(t.ResultPath, true, msg)
	return true
}

// Do 以当前（管理员）权限执行任务本体。
func Do(name string, args []string) (string, error) {
	switch name {
	case TaskInstall:
		if len(args) < 2 {
			return "", errors.New("安装任务参数不全")
		}
		return doInstall(args[0], args[1])
	case TaskJoin:
		if len(args) < 1 {
			return "", errors.New("加网任务参数不全")
		}
		return doJoin(args[0])
	case TaskPrivate:
		return doPrivate()
	}
	return "", errors.New("未知任务: " + name)
}

func doInstall(msi, nwid string) (string, error) {
	if _, err := os.Stat(msi); err != nil {
		return "", fmt.Errorf("安装包不存在: %s", msi)
	}
	out, code, err := run(6*time.Minute, "msiexec", "/i", msi, "/qn", "/norestart")
	// 3010/1641 = 装好了但要求重启，对 ZeroTier 来说服务已经能起来，按成功处理
	if code != 0 && code != 3010 && code != 1641 {
		return "", fmt.Errorf("静默安装失败（msiexec 退出码 %d）%s", code, trimDetail(out, err))
	}
	if err := waitService(90 * time.Second); err != nil {
		return "", err
	}
	return doJoin(nwid)
}

func doJoin(nwid string) (string, error) {
	if !isNwid(nwid) {
		return "", errors.New("网络 ID 无效（应为 16 位十六进制）")
	}
	if err := waitService(60 * time.Second); err != nil {
		return "", err
	}
	// 服务刚起来时 zerotier-cli 可能还连不上本地控制端口，重试几次
	var last string
	for i := 0; i < 6; i++ {
		out := winsys.RunZeroTierCli("join", nwid)
		last = out
		if strings.Contains(out, "200 join OK") || strings.Contains(strings.ToLower(out), "ok") {
			return "已加入网络 " + nwid + "，等待管理员授权后会自动分配 IP。", nil
		}
		time.Sleep(3 * time.Second)
	}
	if strings.TrimSpace(last) == "" {
		return "", errors.New("加入网络失败：zerotier-cli 无响应（服务可能尚未就绪）")
	}
	return "", errors.New("加入网络失败: " + firstLine(last))
}

func doPrivate() (string, error) {
	out, code, err := run(60*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		`$p = Get-NetConnectionProfile -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceAlias -match 'ZeroTier' };`+
			`if (-not $p) { Write-Output 'NOZT'; exit 0 };`+
			`$p | Set-NetConnectionProfile -NetworkCategory Private -ErrorAction Stop;`+
			`Write-Output 'DONE'`)
	if code != 0 {
		return "", fmt.Errorf("修改网络类别失败%s", trimDetail(out, err))
	}
	if strings.Contains(out, "NOZT") {
		return "", errors.New("没找到 ZeroTier 网卡的网络连接，请确认 ZeroTier 已连上网络")
	}
	return "已把 ZeroTier 网卡的网络类别改为「专用」。", nil
}

// waitService 等 ZeroTier 服务进入 Running。
func waitService(timeout time.Duration) error {
	if st, ok := winsys.ServiceStatus(ServiceName); ok && st != "Running" {
		_, _, _ = run(15*time.Second, "sc", "start", ServiceName)
	}
	deadline := time.Now().Add(timeout)
	for {
		if st, ok := winsys.ServiceStatus(ServiceName); ok && st == "Running" {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("ZeroTier 服务未能在预期时间内启动，请重启电脑后再试")
		}
		time.Sleep(2 * time.Second)
	}
}

// run 执行外部命令，返回输出、退出码与错误（不闪黑窗）。
func run(timeout time.Duration, name string, args ...string) (string, int, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return strings.TrimSpace(string(out)), -1, errors.New("执行超时")
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		code = -1
	}
	return strings.TrimSpace(string(out)), code, err
}

func isNwid(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func trimDetail(out string, err error) string {
	detail := firstLine(out)
	if detail == "" && err != nil {
		detail = err.Error()
	}
	if detail == "" {
		return ""
	}
	return "：" + detail
}
