package ztsetup

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"pinming-projects/internal/elevate"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
)

// 提权子任务名，与修复工具对齐。
const (
	TaskInstall = "zt-install"
	TaskJoin    = "zt-join"
	TaskPrivate = "zt-private"
)

// InstallAndJoin 未安装则下载 MSI 并提权安装，可选同时 join；已装则只 join。
// nwid 可空：未装时只装不加入。
func InstallAndJoin(apiBase, nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid != "" && !IsNWID(nwid) {
		return "", errors.New("网络 ID 无效（应为 16 位十六进制）")
	}

	st := Query(nwid)
	if st.Installed {
		if nwid == "" {
			return "本机已安装 ZeroTier。", nil
		}
		if st.Joined {
			return "本机已安装 ZeroTier 且已加入该网络。", nil
		}
		return JoinNetwork(nwid)
	}

	if apiBase == "" {
		apiBase = DefaultPanelBase
	}
	info, err := update.CheckZeroTier(apiBase, 8*time.Second)
	if err != nil {
		return "", fmt.Errorf("获取安装包信息失败: %w", err)
	}
	if info == nil {
		return "", errors.New("面板暂未发布 ZeroTier 安装包，请联系管理员")
	}
	msi, err := update.Download(info, os.TempDir(), 10*time.Minute, nil)
	if err != nil {
		return "", fmt.Errorf("下载安装包失败: %w", err)
	}
	args := []string{msi}
	if nwid != "" {
		args = append(args, nwid)
	}
	if _, err := runTask(TaskInstall, args, 8*time.Minute); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("已安装 ZeroTier %s。", info.Version)
	if nwid != "" {
		msg = fmt.Sprintf("已安装 ZeroTier %s 并加入网络 %s。有虚拟网 IP 后才能连接储存端。", info.Version, nwid)
	}
	if note := tryPrivate(); note != "" {
		msg += note
	}
	return msg, nil
}

// JoinNetwork 已装时提权加入网络。
func JoinNetwork(nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !IsNWID(nwid) {
		return "", errors.New("网络 ID 无效（应为 16 位十六进制）")
	}
	if _, err := runTask(TaskJoin, []string{nwid}, 2*time.Minute); err != nil {
		return "", err
	}
	msg := "已加入网络 " + nwid + "。请等待管理员授权，有虚拟网 IP 后才能连接储存端。"
	if note := tryPrivate(); note != "" {
		msg += note
	}
	return msg, nil
}

func tryPrivate() string {
	cat := winsys.ZeroTierNetworkCategory()
	if cat == "" || strings.Contains(cat, "Private") || strings.Contains(cat, "专用") ||
		strings.Contains(cat, "Domain") || strings.Contains(cat, "域") {
		return ""
	}
	if _, err := runTask(TaskPrivate, nil, 90*time.Second); err != nil {
		return ""
	}
	return " 已把网卡类别改为专用。"
}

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

// HandleElevated 提权子进程入口。认识的任务返回 true，调用方应直接退出。
func HandleElevated(t *elevate.Task) bool {
	if t == nil {
		return false
	}
	switch t.Name {
	case TaskInstall, TaskJoin, TaskPrivate:
	default:
		return false
	}
	msg, err := Do(t.Name, t.Args)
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
		if len(args) < 1 {
			return "", errors.New("安装任务参数不全")
		}
		nwid := ""
		if len(args) > 1 {
			nwid = args[1]
		}
		return doInstall(args[0], nwid)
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
	if err := InstallMSI(msi); err != nil {
		return "", err
	}
	if strings.TrimSpace(nwid) == "" {
		return "已安装 ZeroTier。", nil
	}
	return doJoin(nwid)
}

func doJoin(nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !IsNWID(nwid) {
		return "", errors.New("网络 ID 无效（应为 16 位十六进制）")
	}
	if err := WaitService(60 * time.Second); err != nil {
		return "", err
	}
	var last string
	for i := 0; i < 6; i++ {
		out := winsys.ZeroTierJoin(nwid)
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
	script := `$p = Get-NetConnectionProfile -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceAlias -match 'ZeroTier' };` +
		`if (-not $p) { Write-Output 'NOZT'; exit 0 };` +
		`$p | Set-NetConnectionProfile -NetworkCategory Private -ErrorAction Stop;` +
		`Write-Output 'DONE'`
	out, err := winsys.RunHidden(60*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if strings.Contains(out, "NOZT") {
		return "", errors.New("没找到 ZeroTier 网卡的网络连接，请确认 ZeroTier 已连上网络")
	}
	if err != nil && !strings.Contains(out, "DONE") {
		return "", fmt.Errorf("修改网络类别失败: %s", firstLine(out+" "+err.Error()))
	}
	return "已把 ZeroTier 网卡的网络类别改为「专用」。", nil
}
