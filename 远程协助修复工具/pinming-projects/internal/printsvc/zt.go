package printsvc

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/ztsetup"
)

// ZTView 界面上的 ZeroTier 状态。
type ZTView struct {
	Installed bool     `json:"installed"`
	Joined    bool     `json:"joined"`
	Ready     bool     `json:"ready"` // 已有虚拟网 IP
	NetworkID string   `json:"networkId"`
	IPs       []string `json:"ips"`
	Address   string   `json:"address"` // 本机 10 位节点地址，管理员授权时用
	Hint      string   `json:"hint"`
	Legacy    bool     `json:"legacy"` // Win7/8：装旧版 ZeroTier
	Busy      bool     `json:"busy"`   // 正在安装/加入
	Msg       string   `json:"msg"`    // 最近一次安装/加入的结果
	MsgOK     bool     `json:"msgOk"`
}

var zt struct {
	mu   sync.Mutex
	busy bool
	msg  string
	ok   bool
}

// ZTState 查本机 ZeroTier。nwid 空时用设置里记住的网络。
func ZTState(nwid string) ZTView {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid == "" {
		if cfg, err := rprint.LoadConfig(rprint.ConfigPath()); err == nil {
			nwid = cfg.ZTNetwork
		}
	}
	st := ztsetup.Query(nwid)
	v := ZTView{
		Installed: st.Installed,
		Joined:    st.Joined || st.Authorized,
		Ready:     st.Authorized,
		NetworkID: nwid,
		IPs:       st.IPs,
		Legacy:    BelowWin10(),
	}
	if v.IPs == nil {
		v.IPs = []string{}
	}
	if st.Installed {
		v.Address = ztsetup.ParseAddress(winsys.RunZeroTierCli("info"))
	}
	switch {
	case !v.Installed:
		v.Hint = "本机还没装 ZeroTier。填上网络 ID 点「安装并加入」，会自动下载安装" + map[bool]string{true: "（Win7 用 1.6 版）", false: ""}[v.Legacy] + "。"
	case v.Ready:
		v.Hint = "已连上 ZeroTier，本机地址 " + strings.Join(v.IPs, "、") + "。"
	case v.Joined:
		v.Hint = "已加入网络，正在等管理员在 ZeroTier 网络里授权本机（节点地址 " + v.Address + "）。授权后会自动分到 IP。"
	default:
		v.Hint = "已装 ZeroTier，但还没加入网络。填上网络 ID 点「加入网络」。"
	}
	zt.mu.Lock()
	v.Busy, v.Msg, v.MsgOK = zt.busy, zt.msg, zt.ok
	zt.mu.Unlock()
	return v
}

// StartZTSetup 后台安装 ZeroTier 并加入网络（要几分钟），进度从 ZTState 里看。
// 调用方必须是管理员或 SYSTEM。
func StartZTSetup(nwid string) error {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !ztsetup.IsNWID(nwid) {
		return errors.New("网络 ID 不对，应该是 16 位（0-9、a-f），在 ZeroTier 管理页面能看到")
	}
	zt.mu.Lock()
	if zt.busy {
		zt.mu.Unlock()
		return errors.New("正在安装，请稍等")
	}
	zt.busy, zt.msg, zt.ok = true, "正在准备…", false
	zt.mu.Unlock()

	if cfg, err := rprint.LoadConfig(rprint.ConfigPath()); err == nil && cfg.ZTNetwork != nwid {
		cfg.ZTNetwork = nwid
		_ = rprint.SaveConfig(rprint.ConfigPath(), cfg)
	}
	go func() {
		msg, err := setupZeroTier(nwid)
		zt.mu.Lock()
		defer zt.mu.Unlock()
		zt.busy = false
		if err != nil {
			zt.msg, zt.ok = err.Error(), false
		} else {
			zt.msg, zt.ok = msg, true
		}
	}()
	return nil
}

func ztProgress(msg string) {
	zt.mu.Lock()
	zt.msg = msg
	zt.mu.Unlock()
}

func setupZeroTier(nwid string) (string, error) {
	st := ztsetup.Query(nwid)
	if st.Installed {
		if st.Joined || st.Authorized {
			return "本机已经加入这个网络。", nil
		}
		ztProgress("正在加入网络 " + nwid + "…")
		return ztsetup.Do(ztsetup.TaskJoin, []string{nwid})
	}
	legacy := BelowWin10()
	ztProgress("正在获取 ZeroTier 安装包…")
	info, err := update.CheckZeroTierFor("", legacy, 15*time.Second)
	if err != nil {
		return "", fmt.Errorf("获取 ZeroTier 安装包失败: %w", err)
	}
	if info == nil {
		return "", errors.New("网站上还没有放这个系统能用的 ZeroTier 安装包，请联系管理员")
	}
	ztProgress(fmt.Sprintf("正在下载 ZeroTier %s（约 %.0f MB）…", info.Version, float64(info.Size)/1024/1024))
	// 下到只有管理员能写的目录，免得以 SYSTEM 身份装被调包的 MSI
	msi, err := update.Download(info, updateDir(), 20*time.Minute, nil)
	if err != nil {
		return "", fmt.Errorf("下载 ZeroTier 失败: %w", err)
	}
	defer os.Remove(msi)
	ztProgress(fmt.Sprintf("正在安装 ZeroTier %s，可能要一两分钟…", info.Version))
	msg, err := ztsetup.Do(ztsetup.TaskInstall, []string{msi, nwid})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已安装 ZeroTier %s。", info.Version) + msg, nil
}
