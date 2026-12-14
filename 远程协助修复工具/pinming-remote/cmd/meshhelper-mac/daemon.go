package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshrule"
)

type savedAccount struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Username string `json:"username"`
}
type userInfo struct {
	Username string `json:"username"`
	Email    string `json:"email"`
}
type macState struct {
	Version  string              `json:"version"`
	LoggedIn bool                `json:"loggedIn"`
	Email    string              `json:"email"`
	Username string              `json:"username"`
	ZT       ztSnapshot          `json:"zt"`
	Networks []meshagent.Network `json:"networks"`
	Quota    *meshagent.Quota    `json:"quota"`
	Status   meshagent.Status    `json:"status"`
	Rules    meshrule.Settings   `json:"rules"`
	Error    string              `json:"error"`
}

type daemonState struct {
	op           sync.Mutex
	mu           sync.RWMutex
	state        macState
	account      savedAccount
	settings     meshrule.Settings
	core         coreProcess
	api          *meshagent.Client
	latency      *meshagent.LatencyReporter
	wake         chan struct{}
	shutdown     chan struct{}
	shutdownOnce sync.Once
	fails        int
}

func newDaemon() *daemonState {
	d := &daemonState{wake: make(chan struct{}, 1), shutdown: make(chan struct{}), settings: meshrule.Settings{Mode: meshrule.ModeSmart}}
	_ = readJSON(filepath.Join(home, "account.json"), &d.account)
	_ = readJSON(filepath.Join(home, "rules.json"), &d.settings)
	if d.settings.Mode != "global" && d.settings.Mode != "smart" && d.settings.Mode != "list" {
		d.settings = meshrule.Settings{Mode: "smart"}
	}
	d.api = &meshagent.Client{Base: panel, UserAgent: "XTMeshHelperMac/" + AppVersion + " (darwin arm64)", HTTP: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil}}}
	d.latency = meshagent.NewLatencyReporter(pingMS, d.api.ReportLatency)
	d.publish(macState{Version: AppVersion, Rules: d.settings, LoggedIn: d.account.Token != "", Email: d.account.Email, Username: d.account.Username})
	return d
}

func (d *daemonState) publish(s macState) { d.mu.Lock(); d.state = s; d.mu.Unlock() }
func (d *daemonState) snapshot() macState { d.mu.RLock(); defer d.mu.RUnlock(); return d.state }
func (d *daemonState) kick() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}
func (d *daemonState) close() {
	d.op.Lock()
	defer d.op.Unlock()
	if e := d.core.stop(); e != nil {
		log.Printf("恢复网络失败：%v", e)
	}
}

func (d *daemonState) loop(ctx context.Context) {
	go d.latency.Run(ctx)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		d.op.Lock()
		d.step()
		d.op.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-d.wake:
		}
	}
}

const maxReportedError = 300

// clipText 按字符截断文本，超出部分以省略号结尾。
func clipText(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func (d *daemonState) step() {
	before := d.snapshot()
	s := macState{Version: AppVersion, LoggedIn: d.account.Token != "", Email: d.account.Email, Username: d.account.Username, Rules: d.settings, ZT: queryZT()}
	stamp := time.Now().Format("2006-01-02 15:04:05")
	s.Status.UpdatedAt = stamp
	defer func() { d.publish(s) }()
	fail := func(e error) {
		if stopErr := d.core.stop(); stopErr != nil {
			e = fmt.Errorf("%v；恢复网络失败：%v", e, stopErr)
		}
		s.Error = e.Error()
		s.Status.Error = e.Error()
		log.Printf("出口：%v", e)
	}
	if d.account.Token == "" {
		d.latency.Configure("", "", nil, nil, 0)
		if e := d.core.stop(); e != nil {
			fail(e)
		}
		return
	}
	if s.ZT.Error != "" {
		fail(errors.New(s.ZT.Error))
		return
	}
	var nets []string
	for _, n := range s.ZT.Networks {
		nets = append(nets, n.ID)
	}
	// 上报给网站的状态只带截短后的错误摘要，防止错误文本在请求地址中逐轮累积。
	report := before.Status
	report.Error = clipText(report.Error, maxReportedError)
	status, _ := json.Marshal(report)
	host, _ := os.Hostname()
	cfg, e := d.api.FetchConfig(d.account.Token, s.ZT.Node, nets, url.Values{"host": {host}, "status": {string(status)}})
	if e != nil {
		// No stale authorization is used after an explicit token rejection.
		if meshagent.IsCode(e, "TOKEN_INVALID") {
			d.account = savedAccount{}
			_ = os.Remove(filepath.Join(home, "account.json"))
			s.LoggedIn = false
		}
		fail(e)
		return
	}
	s.Networks, s.Quota = cfg.Networks, cfg.Quota
	d.latency.Configure(d.account.Token, s.ZT.Node, nets, cfg.Networks, cfg.LatencyWatchSeconds)
	if len(cfg.Routes) == 0 {
		if e := d.core.stop(); e != nil {
			fail(e)
		}
		return
	}
	var target *meshagent.Route
	for i := range cfg.Routes {
		r := cfg.Routes[i]
		if !r.Ready {
			continue
		}
		if target != nil && r.ExitMember != target.ExitMember {
			continue
		}
		if target == nil {
			target = &r
		}
		if pingMS(r.Gateway) >= 0 {
			target = &r
			d.fails = 0
			break
		}
	}
	if target == nil {
		fail(errors.New("所选出口尚未就绪"))
		return
	}
	// Count a full unsuccessful probe round, not a single dropped packet.
	if pingMS(target.Gateway) < 0 {
		d.fails++
		if d.fails >= 3 || !d.core.running() {
			fail(errors.New("出口「" + target.Label + "」连不上，已恢复直连"))
			return
		}
		s.Status = before.Status
		s.Status.UpdatedAt = stamp
		return
	}
	d.fails = 0
	if yield, detail := clashStandDown(); yield {
		if e := d.core.stop(); e != nil {
			fail(e)
			return
		}
		s.Status = meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: detail, UpdatedAt: stamp}
		_ = d.api.Report(d.account.Token, s.ZT.Node, target.NetworkID, false, detail)
		return
	}
	rules := d.settings
	if target.Mode != "" {
		rules = meshrule.Settings{Mode: target.Mode, Items: target.Items}
	}
	if e := d.core.ensure(*target, rules, s.ZT.Networks); e != nil {
		fail(e)
		_ = d.api.Report(d.account.Token, s.ZT.Node, target.NetworkID, false, e.Error())
		return
	}
	s.Status = meshagent.Status{Active: true, Mode: rules.Mode, NetworkID: target.NetworkID, Label: target.Label, Gateway: target.Gateway, Since: d.core.since, UpdatedAt: stamp}
	_ = d.api.Report(d.account.Token, s.ZT.Node, target.NetworkID, true, "")
}

func jsonReply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
func decodeBody(w http.ResponseWriter, r *http.Request, out any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}

var networkID = regexp.MustCompile(`^[a-f0-9]{16}$`)

func (d *daemonState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/state" {
		jsonReply(w, d.snapshot())
		return
	}
	if r.Method == "GET" && r.URL.Path == "/diagnostics" {
		// Logs contain operation outcomes, not account passwords or tokens.
		b, _ := os.ReadFile(filepath.Join(home, "core.log"))
		if len(b) > 12000 {
			b = b[len(b)-12000:]
		}
		jsonReply(w, map[string]any{"state": d.snapshot(), "coreLog": string(b)})
		return
	}
	if r.Method != "POST" {
		http.Error(w, "不支持的请求", 405)
		return
	}
	d.op.Lock()
	defer d.op.Unlock()
	var err error
	switch r.URL.Path {
	case "/login":
		var b struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err = decodeBody(w, r, &b); err != nil {
			break
		}
		if len(b.Password) > 255 || strings.TrimSpace(b.Email) == "" || b.Password == "" {
			err = errors.New("请输入邮箱和密码")
			break
		}
		var reply struct {
			Token string   `json:"token"`
			User  userInfo `json:"user"`
		}
		host, _ := os.Hostname()
		err = d.api.Call("POST", "/api/desktop/login", "", map[string]string{"email": strings.TrimSpace(b.Email), "password": b.Password, "device_name": host + " (Mac)", "product": "client"}, &reply)
		if err == nil && reply.Token == "" {
			err = errors.New("网站没有返回登录令牌")
		}
		if err == nil {
			a := savedAccount{Token: reply.Token, Email: strings.TrimSpace(b.Email), Username: reply.User.Username}
			err = writeJSON(filepath.Join(home, "account.json"), a)
			if err == nil {
				d.account = a
				d.kick()
			}
		}
	case "/logout":
		if d.account.Token != "" {
			_ = d.api.Call("POST", "/api/desktop/logout", d.account.Token, nil, nil)
		}
		d.account = savedAccount{}
		_ = os.Remove(filepath.Join(home, "account.json"))
		err = d.core.stop()
		d.kick()
	case "/join":
		var b struct {
			NetworkID string `json:"network_id"`
		}
		if err = decodeBody(w, r, &b); err != nil {
			break
		}
		b.NetworkID = strings.ToLower(strings.TrimSpace(b.NetworkID))
		if !networkID.MatchString(b.NetworkID) {
			err = errors.New("网络 ID 应为 16 位十六进制字符")
			break
		}
		err = ztCall("POST", "/network/"+b.NetworkID, map[string]bool{"allowDefault": false}, nil)
		if err == nil {
			d.kick()
		}
	case "/choose":
		var b struct {
			NetworkID string `json:"network_id"`
			ExitID    int    `json:"exit_id"`
		}
		if err = decodeBody(w, r, &b); err != nil {
			break
		}
		if !networkID.MatchString(b.NetworkID) || b.ExitID < 0 {
			err = errors.New("出口选择不正确")
			break
		}
		zt := queryZT()
		if d.account.Token == "" || zt.Node == "" {
			err = errors.New("请先登录并安装 ZeroTier")
			break
		}
		err = d.api.Choose(d.account.Token, zt.Node, b.NetworkID, b.ExitID)
		if err == nil {
			if b.ExitID == 0 {
				err = d.core.stop()
			}
			d.kick()
		}
	case "/rules":
		var b struct {
			Mode  string `json:"mode"`
			Items string `json:"items"`
		}
		if err = decodeBody(w, r, &b); err != nil {
			break
		}
		if b.Mode != "global" && b.Mode != "smart" && b.Mode != "list" {
			err = errors.New("分流方式不正确")
			break
		}
		domains, cidrs, bad := meshrule.ParseItems(strings.Split(b.Items, "\n"))
		if len(bad) > 0 || len(domains)+len(cidrs) > 500 {
			err = errors.New("网站列表包含无效项目，或超过 500 条")
			break
		}
		if b.Mode == "list" && len(domains)+len(cidrs) == 0 {
			err = errors.New("指定网站模式至少需要一条规则")
			break
		}
		s := meshrule.Settings{Mode: b.Mode, Items: append(domains, cidrs...)}
		err = writeJSON(filepath.Join(home, "rules.json"), s)
		if err == nil {
			d.settings = s
			d.kick()
		}
	case "/apply":
		d.kick()
	case "/shutdown":
		err = d.core.stop()
		if err == nil {
			d.shutdownOnce.Do(func() { go func() { time.Sleep(200 * time.Millisecond); close(d.shutdown) }() })
		}
	default:
		http.Error(w, "接口不存在", 404)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	jsonReply(w, map[string]bool{"ok": true})
}

// Compile-time interface check also covers accidental HTTP routing regressions.
var _ http.Handler = (*daemonState)(nil)
