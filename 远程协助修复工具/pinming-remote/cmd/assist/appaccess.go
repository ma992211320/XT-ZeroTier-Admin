package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"pinming-remote/internal/access"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pmnet"
	"pinming-remote/internal/prodlock"
	"pinming-remote/internal/ztsetup"
)

type assistSession struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Secret   string `json:"secret"`
}
type ConnectResult struct {
	NodeID     string `json:"nodeId"`
	OK         bool   `json:"ok"`
	Message    string `json:"message"`
	LoggedIn   bool   `json:"loggedIn"`
	Username   string `json:"username"`
	UserType   string `json:"userType"`
	AccessType string `json:"accessType"`
	Valid      bool   `json:"valid"`
	ExpiresAt  string `json:"expiresAt"`
	State      string `json:"state"`
}

func sessionPath() string { return filepath.Join(filepath.Dir(configPath()), "assist-session.dat") }
func readAssistSession() (assistSession, error) {
	var s assistSession
	b, err := os.ReadFile(sessionPath())
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	plain, err := access.Unprotect(b)
	if err != nil {
		return s, fmt.Errorf("无法读取本机凭据，请联系管理员解绑后重新激活：%w", err)
	}
	err = json.Unmarshal(plain, &s)
	return s, err
}

// otherChannelSecret 读另一个发布通道（正式版/测试版）保存的设备密钥，没有返回空串。
func otherChannelSecret() string {
	name := "PinmingRemoteAssistBeta"
	if ReleaseChannel == "beta" {
		name = "PinmingRemoteAssist"
	}
	b, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), name, "assist-session.dat"))
	if err != nil {
		return ""
	}
	plain, err := access.Unprotect(b)
	if err != nil {
		return ""
	}
	var s assistSession
	if json.Unmarshal(plain, &s) != nil {
		return ""
	}
	return s.Secret
}
func saveAssistSession(s assistSession) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	b, err = access.Protect(b)
	if err != nil {
		return err
	}
	p := sessionPath()
	if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0600)
}
func (a *App) accessClient(s assistSession) access.Client {
	return access.Client{Base: a.GetConfig().ApiBase, Token: s.Token}
}
func (a *App) accessProgress(message string) { runtime.EventsEmit(a.ctx, "connect:progress", message) }
func (a *App) applyAccessSettings(s access.Settings) error {
	if len(s.NetworkID) != 16 || net.ParseIP(s.LockHost) == nil || s.LockPort < 1 || s.LockPort > 65535 {
		return errors.New("接入设置无效，请联系管理员")
	}
	if _, err := hex.DecodeString(s.NetworkID); err != nil {
		return errors.New("网络 ID 无效")
	}
	cfg := a.GetConfig()
	cfg.NetworkID = s.NetworkID
	cfg.HostIP = s.LockHost
	cfg.LockPort = s.LockPort
	a.SaveConfig(cfg)
	return nil
}

// PrepareAssist is automatic at startup; it never grants a node permission.
func (a *App) PrepareAssist() ConnectResult {
	a.connectMu.Lock()
	defer a.connectMu.Unlock()
	var settings access.Settings
	if err := a.accessClient(assistSession{}).Call("bootstrap", nil, &settings); err != nil {
		return ConnectResult{Message: err.Error()}
	}
	if err := a.applyAccessSettings(settings); err != nil {
		return ConnectResult{Message: err.Error()}
	}
	a.accessProgress("正在准备网络，首次安装请允许管理员权限提示…")
	msg := a.ZtInstallAndJoin()
	if strings.HasPrefix(msg, "失败") {
		return ConnectResult{Message: msg}
	}
	return ConnectResult{OK: true, Message: "网络已准备，客户请登录并激活；已有授权可直接修复。"}
}
func (a *App) AssistLogin(email, password string) ConnectResult {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	s, err := readAssistSession()
	if err != nil {
		return ConnectResult{Message: err.Error()}
	}
	var reply access.Login
	if err = a.accessClient(s).Call("login", map[string]string{"email": strings.TrimSpace(email), "password": password}, &reply); err != nil {
		return ConnectResult{Message: err.Error()}
	}
	if s.Secret == "" {
		// 正式版和测试版的数据目录不同；同一台电脑换装另一版时沿用已有的设备密钥，
		// 否则服务器认为是另一份安装，报「这台设备已绑定其他账号或安装身份」
		s.Secret = otherChannelSecret()
	}
	if s.Secret == "" {
		b := make([]byte, 32)
		if _, err = rand.Read(b); err != nil {
			return ConnectResult{Message: err.Error()}
		}
		s.Secret = hex.EncodeToString(b)
	}
	s.Token = reply.Token
	s.Username = reply.Username
	if err = saveAssistSession(s); err != nil {
		return ConnectResult{Message: "保存登录失败：" + err.Error()}
	}
	return ConnectResult{OK: true, LoggedIn: true, Username: s.Username, UserType: reply.UserType, Message: "登录成功"}
}
func (a *App) AssistLogout() ConnectResult {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	s, err := readAssistSession()
	if err != nil {
		return ConnectResult{Message: err.Error()}
	}
	if s.Token != "" {
		if err = a.accessClient(s).Call("logout", map[string]string{}, nil); err != nil {
			return ConnectResult{Message: err.Error()}
		}
	}
	s.Token = ""
	s.Username = "" // 保留设备凭据，退出后重新登录不会变成另一台设备。
	if err = saveAssistSession(s); err != nil {
		return ConnectResult{Message: err.Error()}
	}
	return ConnectResult{OK: true, Message: "已退出登录，诊断修复仍可使用"}
}
func (a *App) assistStatus(code string) (ConnectResult, error) {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	s, err := readAssistSession()
	if err != nil {
		return ConnectResult{}, err
	}
	if s.Token == "" {
		return ConnectResult{OK: true, State: "login", Message: "已有授权可直接修复；客户请登录后激活。"}, nil
	}
	cfg := a.GetConfig()
	zt := ztsetup.Query(cfg.NetworkID)
	name, _ := os.Hostname()
	body := map[string]string{"node_id": zt.NodeID, "device_secret": s.Secret, "device_name": name}
	if zt.NodeID == "" {
		return ConnectResult{LoggedIn: true, Username: s.Username}, errors.New("请先完成网络准备")
	}
	if code != "" {
		body["code"] = code
		if err = a.accessClient(s).Call("activate", body, nil); err != nil {
			return ConnectResult{LoggedIn: true, Username: s.Username}, err
		}
	}
	var status access.Status
	if err = a.accessClient(s).Call("status", body, &status); err != nil {
		var apiErr *access.Error
		if errors.As(err, &apiErr) && apiErr.Code == "LOGIN_REQUIRED" {
			s.Token = ""
			s.Username = ""
			_ = saveAssistSession(s)
			return ConnectResult{State: "login"}, err
		}
		return ConnectResult{LoggedIn: true, Username: s.Username}, err
	}
	if err = a.applyAccessSettings(status.Settings); err != nil {
		return ConnectResult{}, err
	}
	message := "请输入激活码，激活后自动连接并配置。"
	if status.UserType == "employee" || status.UserType == "admin" {
		message = "本机 ZeroTier ID 已标记为员工或管理员，无需客户激活码。"
	}
	if status.Valid {
		message = "授权有效，可连接配置。"
	} else if status.AccessType == "customer" {
		message = "授权已到期或已停用，请兑换新码续期。"
	}
	return ConnectResult{OK: true, LoggedIn: true, Username: s.Username, NodeID: status.NodeID, UserType: status.UserType, AccessType: status.AccessType, Valid: status.Valid, ExpiresAt: status.ExpiresAt, State: status.State, Message: message}, nil
}
func (a *App) AssistStatus() ConnectResult {
	r, err := a.assistStatus("")
	if err != nil {
		r.OK = false
		r.Message = err.Error()
	}
	return r
}
func (a *App) OpenAssistRegister() {
	runtime.BrowserOpenURL(a.ctx, strings.TrimRight(a.GetConfig().ApiBase, "/")+"/register")
}

// ActivateAndConnect accepts an empty code for employees, existing licenses and manual-authorized repair.
func (a *App) ActivateAndConnect(code string) ConnectResult {
	a.connectMu.Lock()
	defer a.connectMu.Unlock()
	a.accessProgress("正在检查本机授权…")
	r, err := a.assistStatus(strings.TrimSpace(code))
	if err != nil {
		r.Message = err.Error()
		r.OK = false
		return r
	}
	cfg := a.GetConfig()
	st := ztsetup.Query(cfg.NetworkID)
	// 无客户授权时仍允许修复已有手动授权，绝不把它登记成客户收费权限。
	if !r.Valid && !(st.Authorized && r.AccessType != "customer") {
		r.OK = false
		return r
	}
	a.accessProgress("等待网络分配地址…")
	for i := 0; i < 15; i++ {
		st = ztsetup.Query(cfg.NetworkID)
		if st.Authorized {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !st.Authorized {
		r.OK = false
		r.Message = "尚未获得网络授权或地址，请稍后重试；员工请联系管理员授权节点。"
		return r
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(cfg.HostIP, fmt.Sprint(cfg.LockPort)), 4*time.Second)
	if err != nil {
		r.OK = false
		r.Message = "已入网，但锁主机不可达，请重试或打开高级诊断。"
		return r
	}
	_ = conn.Close()
	a.accessProgress("正在检测品茗程序并备份配置…")
	report := a.InstalledSoftware()
	pm := a.PmNetStatus()
	args := []string{cfg.HostIP, fmt.Sprint(cfg.LockPort), a.pmHint()}
	needs := pm.ExePath != "" && pm.NeedRepair
	pending := []string{}
	for _, p := range report.Products {
		if p.ExePath == "" {
			continue
		}
		if _, e := os.Stat(p.ExePath); e != nil {
			continue
		}
		q := prodlock.Inspect(prodlock.Options{ExePath: p.ExePath, Name: p.Name, ProductKey: p.ProductKey, Expected: a.prodExpected(), SkipTCP: true})
		if q.Mode == prodlock.ModeSharedBox {
			continue
		}
		if q.Mode == prodlock.ModeIndependentMissingINI {
			pending = append(pending, p.Name+" 缺少独立配置，请打开高级诊断使用官方配置程序")
			continue
		}
		if q.NeedRepair {
			args = append(args, p.ExePath)
			needs = true
		}
	}
	if needs {
		a.accessProgress("正在备份并配置网络锁，请允许管理员权限提示…")
		var msg string
		if elevate.IsElevated() {
			msg, err = doAssistRepair(args)
		} else {
			var res elevate.Result
			res, err = elevate.Run("assist-auto-repair", args, 3*time.Minute)
			msg = res.Message
			if err == nil && !res.Ok {
				err = errors.New(msg)
			}
		}
		if err != nil {
			r.OK = false
			r.Message = "网络已连接，配置尚未完成：" + err.Error()
			return r
		}
	}
	if len(pending) > 0 {
		r.OK = false
		r.Message = "网络已连接，仍需处理：" + strings.Join(pending, "；")
		return r
	}
	if pm.ExePath == "" && report.InstalledCount == 0 {
		r.OK = false
		r.Message = "网络已连接，但未检测到已安装的品茗软件；请先安装品茗，再点击连接配置。"
		return r
	}
	r.OK = true
	r.State = "ready"
	r.Message = "配置完成，可以打开品茗使用。"
	return r
}

// Batch repair performs one elevation for the box and all detected independent clients.
func handleAssistRepair(t *elevate.Task) bool {
	if t.Name != "assist-auto-repair" {
		return false
	}
	msg, err := doAssistRepair(t.Args)
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
	} else {
		_ = elevate.WriteResult(t.ResultPath, true, msg)
	}
	return true
}
func doAssistRepair(args []string) (string, error) {
	if len(args) < 3 {
		return "", errors.New("配置参数不完整")
	}
	port := 0
	if _, err := fmt.Sscan(args[1], &port); err != nil || port < 1 || port > 65535 || net.ParseIP(args[0]) == nil {
		return "", errors.New("锁地址无效")
	}
	failures := []string{}
	pm := pmnet.Inspect(args[2], pmnet.Expected{Host: args[0], Port: port}, time.Second)
	if pm.ExePath != "" && pm.NeedRepair {
		if _, err := pmnet.Repair(args[2], pmnet.Expected{Host: args[0], Port: port}); err != nil {
			failures = append(failures, err.Error())
		}
	}
	for _, exe := range args[3:] {
		if _, err := prodlock.Repair(prodlock.Options{ExePath: exe, Expected: prodlock.Expected{Host: args[0], Port: port}}); err != nil {
			failures = append(failures, filepath.Base(exe)+": "+err.Error())
		}
	}
	if len(failures) > 0 {
		return "", errors.New(strings.Join(failures, "；"))
	}
	return "配置已备份并完成", nil
}
