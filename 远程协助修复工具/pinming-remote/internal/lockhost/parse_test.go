package lockhost

// 样本取自 PS 版自测（PinmingLockMonitor.ps1 -SelfTest / Agent 日志格式）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pinming-remote/internal/model"
	"pinming-remote/internal/session"
)

const sample12 = `{"Msg":"ok","Success":true,"Code":0,"Items":null,"Item":"True||PMS-N00001|10000001|961,10,9999-12-31;261,10,2028-05-27;1,10,9999-12-31;19,5,2027-01-01;2,3,9999-12-31;3,2,2026-12-31;4,1,9999-12-31;5,8,2029-06-01;7,4,9999-12-31;9,6,2028-01-01;10,2,9999-12-31;11,1,2027-12-31|961,1,330000,4,10,3709,36135;261,51,1,4,10,3709,36135","TotalCount":0}`

func TestParseAuthText(t *testing.T) {
	sample := `2026.8.27 12:37:39...{"Msg":"ok","Success":true,"Code":0,"Items":null,"Item":"True||PMS-N00001|10000001|961,10,9999-12-31;261,10,2028-05-27;1,10,9999-12-31|1,51,1,4,10,3709,36135","TotalCount":0}`
	a := ParseAuthText(sample)
	if a == nil {
		t.Fatal("授权解析失败")
	}
	if a.LockCode != "PMS-N00001" || a.Hardware != "10000001" {
		t.Errorf("锁号/硬件号错误: %s / %s", a.LockCode, a.Hardware)
	}
	if a.Company != "" {
		t.Errorf("空单位名应为空串，got %q", a.Company)
	}
	if len(a.Auth) != 3 {
		t.Fatalf("授权条数应为 3，got %d", len(a.Auth))
	}
	if e := a.Auth["961"]; e.Total != "10" || e.Expire != "永久" {
		t.Errorf("961 应为 10 节点永久，got %+v", e)
	}
	if e := a.Auth["261"]; e.Total != "10" || e.Expire != "2028-05-27" {
		t.Errorf("261 应为 10 节点 2028-05-27，got %+v", e)
	}
}

func TestParseAuthTextTwelveAndModules(t *testing.T) {
	a := ParseAuthText(sample12)
	if a == nil {
		t.Fatal("12 项授权解析失败")
	}
	if a.Company != "" {
		t.Errorf("True|| 单位名应为空，got %q", a.Company)
	}
	if len(a.Auth) != 12 {
		t.Fatalf("授权条数应为 12，got %d", len(a.Auth))
	}
	if e := a.Auth["961"]; e.Expire != "永久" {
		t.Errorf("9999-12-31 应归一为永久，got %s", e.Expire)
	}
	if len(a.Modules) != 2 {
		t.Fatalf("模块段应为 2 条，got %d", len(a.Modules))
	}
	m0 := a.Modules[0]
	if m0.SoftID != "961" || m0.ModuleID != "1" || m0.RegionID != "330000" {
		t.Errorf("模块前三列错误: %+v", m0)
	}
	if m0.Raw4 != "4" || m0.Raw5 != "10" || m0.Raw6 != "3709" || m0.Raw7 != "36135" {
		t.Errorf("Raw4-7 应原样保存: %+v", m0)
	}
}

func TestParseAuthTextCompanyName(t *testing.T) {
	sample := `{"Success":true,"Item":"True|某某建设集团|PMS-N00001|10000001|961,10,9999-12-31|961,1,330000"}`
	a := ParseAuthText(sample)
	if a == nil || a.Company != "某某建设集团" {
		t.Fatalf("应解析单位名，got %+v", a)
	}
	if a.LockCode != "PMS-N00001" {
		t.Errorf("锁号错误: %s", a.LockCode)
	}
}

func TestParseAuthTextTakesLast(t *testing.T) {
	two := `{"Item":"True||PMS-OLD|111|1,5,9999-12-31|x"} {"Success":true,"Item":"True||PMS-NEW|222|1,8,9999-12-31|x"}`
	a := ParseAuthText(two)
	if a == nil || a.LockCode != "PMS-NEW" {
		t.Fatalf("应取最后一条 Success=true 的 True|| 记录，got %+v", a)
	}
	if a.Auth["1"].Total != "8" {
		t.Errorf("应用最新授权节点数 8，got %s", a.Auth["1"].Total)
	}
}

func TestParseAuthTextPrefersSuccessTrue(t *testing.T) {
	// 最后一条没有 Success=true，应取前面那条成功记录
	text := `{"Success":true,"Item":"True||PMS-OK|111|1,9,9999-12-31|x"} {"Success":false,"Item":"True||PMS-BAD|222|1,1,9999-12-31|x"}`
	a := ParseAuthText(text)
	if a == nil || a.LockCode != "PMS-OK" {
		t.Fatalf("应取 Success=true 的记录，got %+v", a)
	}
}

func TestReadAuthIncrementalRotation(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "error.log")
	old := `{"Success":true,"Item":"True||PMS-OLD|111|1,5,9999-12-31|x"}` + "\n"
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := StatLog(p)
	if prev.Size <= 0 {
		t.Fatal("应记下旧文件大小")
	}

	// 追加新记录：增量读只看新增
	more := `{"Success":true,"Item":"True||PMS-NEW|222|1,8,9999-12-31|x"}`
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(more); err != nil {
		t.Fatal(err)
	}
	f.Close()
	got := ReadAuthIncremental(p, prev)
	if got == nil || got.LockCode != "PMS-NEW" {
		t.Fatalf("增量应读到新记录，got %+v", got)
	}

	// 轮转：文件变短，从 0 读
	if err := os.WriteFile(p, []byte(`{"Success":true,"Item":"True||PMS-ROT|333|2,3,9999-12-31|x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rot := ReadAuthIncremental(p, prev)
	if rot == nil || rot.LockCode != "PMS-ROT" {
		t.Fatalf("变短应当轮转从 0 读，got %+v", rot)
	}
}

func TestAssembleLockInfoUnmatchedAndUsedOverTotal(t *testing.T) {
	t0 := time.Date(2026, 8, 29, 12, 0, 0, 0, time.Local)
	auth := &AuthInfo{
		LockCode:   "PMS-N00001",
		Hardware:   "10000001",
		Source:     AuthSourceLockTool,
		SourcePath: filepath.Join(t.TempDir(), "LockTool", "error.log"),
		Auth: map[string]AuthEntry{
			"961": {Total: "2", Expire: "永久"},
		},
		Modules: []model.SoftModule{{SoftID: "961", ModuleID: "1", RegionID: "330000"}},
	}
	_ = os.MkdirAll(filepath.Dir(auth.SourcePath), 0o755)
	_ = os.WriteFile(auth.SourcePath, []byte("x"), 0o644)

	pack := LogPack{
		LogDir: "D:\\log",
		Events: []session.Event{
			{Time: t0.Add(-2 * time.Minute), Type: session.EventToken, SoftID: "961", Hwid: "aa", Pss: "p1", Machine: "M1"},
			{Time: t0.Add(-2 * time.Minute), Type: session.EventToken, SoftID: "961", Hwid: "bb", Pss: "p2", Machine: "M2"},
			{Time: t0.Add(-2 * time.Minute), Type: session.EventToken, SoftID: "961", Hwid: "cc", Pss: "p3", Machine: "M3"},
			{Time: t0.Add(-1 * time.Minute), Type: session.EventToken, SoftID: "357", Hwid: "dd", Pss: "p4", Machine: "M4"},
		},
	}
	info := assembleLockInfo(nil, pack, auth, session.LiveSnapshot{}, 30, t0)

	if info.SchemaVersion != 2 {
		t.Errorf("schemaVersion 应为 2，got %d", info.SchemaVersion)
	}
	if info.AuthSource != AuthSourceLockTool {
		t.Errorf("authSource 应为 LockTool，got %s", info.AuthSource)
	}
	if info.LockNumber != "PMS-N00001" || info.HardwareID != "10000001" {
		t.Errorf("旧字段锁号/硬件号丢失: %s / %s", info.LockNumber, info.HardwareID)
	}

	var s961, s357 *model.Software
	for i := range info.Softwares {
		if info.Softwares[i].SoftID == "961" {
			s961 = &info.Softwares[i]
		}
		if info.Softwares[i].SoftID == "357" {
			s357 = &info.Softwares[i]
		}
	}
	if s961 == nil {
		t.Fatal("961 应在 softwares 里")
	}
	if s961.Used == nil || *s961.Used != 3 {
		t.Errorf("used>total 不丢会话: used=%v", s961.Used)
	}
	if s961.Total == nil || *s961.Total != 2 {
		t.Errorf("total 应为 2，got %v", s961.Total)
	}
	if s961.Available == nil || *s961.Available != 0 {
		t.Errorf("剩余应为 max(0,total-used)=0，got %v", s961.Available)
	}
	if len(s961.Clients) != 3 {
		t.Errorf("3 个会话都应保留，got %d", len(s961.Clients))
	}
	if len(s961.Modules) != 1 {
		t.Errorf("961 应带模块，got %d", len(s961.Modules))
	}
	if s357 == nil || !s357.Unmatched {
		t.Fatal("357 不在授权 map，应输出并标 unmatched")
	}
	found := false
	for _, id := range info.UnmatchedSessions {
		if id == "357" {
			found = true
		}
	}
	if !found {
		t.Errorf("unmatchedSessions 应含 357，got %v", info.UnmatchedSessions)
	}

	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"lockNumber", "softwares", "generatedAt", "source"} {
		if _, ok := m[k]; !ok {
			t.Errorf("旧字段 %s 应仍在 JSON 里", k)
		}
	}
	softs, _ := m["softwares"].([]any)
	if len(softs) == 0 {
		t.Fatal("softwares 为空")
	}
	first, _ := softs[0].(map[string]any)
	for _, k := range []string{"softId", "used", "total", "expire", "clients"} {
		if _, ok := first[k]; !ok {
			t.Errorf("software 旧字段 %s 应仍在 JSON 里", k)
		}
	}
}

func TestParseServiceLogText(t *testing.T) {
	sample := "2026-08-26 08:49:11,021 [137] INFO  PMSoft.NetServer.Bll.Controllers.TokenController - 用户,DEMO-PC-01 申请Token：aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@softid@19@pss_101\r\n" +
		"2026-08-26 13:24:10,912 [107] INFO  PMSoft.NetServer.Bll.Controllers.TokenController - 用户,DEMO-PC-02 申请Token：bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@261@\r\n" +
		"2026-08-26 13:25:00,100 [12] INFO  PMSoft.NetServer.Bll.SessionManager - 用户首次登录：bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@261@pss_100\r\n" +
		"2026-08-26 14:00:00,200 [13] INFO  PMSoft.NetServer.Bll.SessionManager - 用户不在线(Session不存在)：bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@261@pss_100\r\n"
	events, hits, _, _ := ParseServiceLogText(sample)
	if hits != 2 {
		t.Errorf("token 行应为 2，got %d", hits)
	}
	if len(events) != 4 {
		t.Fatalf("事件总数应为 4，got %d", len(events))
	}
	e0 := events[0]
	if e0.Machine != "DEMO-PC-01" || e0.SoftID != "19" || e0.Pss != "pss_101" ||
		e0.Hwid != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Errorf("token 行字段解析错误: %+v", e0)
	}
	if e0.Time.Hour() != 8 || e0.Time.Minute() != 49 {
		t.Errorf("时间解析错误: %v", e0.Time)
	}
	// 第二条 token 的 pss 为空
	if events[1].Pss != "" {
		t.Errorf("空 pss 应解析为空串，got %q", events[1].Pss)
	}
	// login / offline 类型
	if events[2].Type != "login" || events[3].Type != "offline" {
		t.Errorf("login/offline 类型错误: %s / %s", events[2].Type, events[3].Type)
	}
}
