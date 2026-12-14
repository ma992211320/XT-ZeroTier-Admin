package drivesync

import (
	"os"
	"path/filepath"
	"testing"

	"pinming-projects/internal/store"
)

func TestPlanAlignAndConflict(t *testing.T) {
	local := []LocalFile{
		{Path: "only-local.txt", Hash: "L1"},
		{Path: "same.txt", Hash: "S"},
		{Path: "local-changed.txt", Hash: "L2"},
		{Path: "both-changed.txt", Hash: "LB"},
		{Path: "Thumbs.db", Hash: "x"},
	}
	remote := []RemoteFile{
		{Path: "same.txt", Hash: "S"},
		{Path: "only-remote.txt", Hash: "R1"},
		{Path: "local-changed.txt", Hash: "B"},
		{Path: "both-changed.txt", Hash: "RB"},
		{Path: "locked.docx", Hash: "B", LockDevice: "other"},
	}
	local = append(local, LocalFile{Path: "locked.docx", Hash: "L3"})
	base := map[string]string{
		"local-changed.txt": "B",
		"both-changed.txt":  "B",
		"locked.docx":       "B",
		"gone-remote.txt":   "G",
	}
	local = append(local, LocalFile{Path: "gone-remote.txt", Hash: "G"})

	got := map[string]Action{}
	for _, d := range Plan(local, remote, base, "me", nil) {
		got[d.Path] = d.Action
	}
	if got["only-local.txt"] != ActUpload {
		t.Errorf("仅本机应变上传，得到 %s", got["only-local.txt"])
	}
	if got["only-remote.txt"] != ActDownload {
		t.Errorf("仅远端应下载，得到 %s", got["only-remote.txt"])
	}
	if got["local-changed.txt"] != ActUpload {
		t.Errorf("仅本机变更应上传，得到 %s", got["local-changed.txt"])
	}
	if got["both-changed.txt"] != ActConflict {
		t.Errorf("两边都变应冲突，得到 %s", got["both-changed.txt"])
	}
	if got["locked.docx"] != ActSkip {
		t.Errorf("他机锁定不应上传，得到 %s", got["locked.docx"])
	}
	if got["gone-remote.txt"] != ActDeleteLocal {
		t.Errorf("远端已删应删本地，得到 %s", got["gone-remote.txt"])
	}
	if _, ok := got["Thumbs.db"]; ok {
		t.Error("垃圾文件不应进入计划")
	}
	if got["same.txt"] != ActSkip {
		t.Errorf("相同哈希应跳过，得到 %s", got["same.txt"])
	}
}

func TestPlanLocalDelete(t *testing.T) {
	remote := []RemoteFile{{Path: "a.txt", Hash: "H"}}
	base := map[string]string{"a.txt": "H"}
	ds := Plan(nil, remote, base, "me", nil)
	if len(ds) != 1 || ds[0].Action != ActDeleteRemote {
		t.Fatalf("本机删除应删远端: %+v", ds)
	}
}

func TestPlanSkipsRemoteDir(t *testing.T) {
	remote := []RemoteFile{
		{Path: "造26/新", IsDir: true},
		{Path: "造26/新/a.txt", Hash: "H"},
	}
	ds := Plan(nil, remote, nil, "me", nil)
	for _, d := range ds {
		if d.Path == "造26/新" {
			t.Fatalf("目录不应进入计划: %+v", d)
		}
	}
	if len(ds) != 1 || ds[0].Action != ActDownload || ds[0].Path != "造26/新/a.txt" {
		t.Fatalf("只应下载目录下的文件: %+v", ds)
	}
}

func TestEnsureRemoteDirsCreatesNested(t *testing.T) {
	root := t.TempDir()
	if err := EnsureRemoteDirs(root, []string{"造26/新", "", "Thumbs.db"}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(root, "造26", "新"))
	if err != nil || !st.IsDir() {
		t.Fatalf("应建出远端空夹: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Thumbs.db")); err == nil {
		t.Fatal("垃圾名不应建目录")
	}
}

func TestPlanUnreadableSkips(t *testing.T) {
	unread := map[string]bool{"a.txt": true, "b.txt": true, "c.txt": true}
	local := []LocalFile{{Path: "b.txt", Hash: "L"}}
	remote := []RemoteFile{
		{Path: "a.txt", Hash: "H"},
		{Path: "c.txt", Hash: "C"},
	}
	base := map[string]string{"a.txt": "H"}
	got := map[string]Action{}
	for _, d := range Plan(local, remote, base, "me", unread) {
		got[d.Path] = d.Action
	}
	if got["a.txt"] != ActSkip {
		t.Errorf("远端有但本机读不到不应删远端，得到 %s", got["a.txt"])
	}
	if got["b.txt"] != ActSkip {
		t.Errorf("本机读不到不应上传，得到 %s", got["b.txt"])
	}
	if got["c.txt"] != ActSkip {
		t.Errorf("本机读不到不应下载覆盖，得到 %s", got["c.txt"])
	}
}

func TestPlanMassDeleteGuard(t *testing.T) {
	mk := func(n int, act Action) []Decision {
		out := make([]Decision, n)
		for i := 0; i < n; i++ {
			out[i] = Decision{Action: act, Path: filepath.Join("f", string(rune('a'+i%26))+string(rune('0'+i/26)))}
		}
		return out
	}
	// 21 个 > 20，基线 50 的 30% 是 15 → 熔断
	out, paused, pl, pr := GuardDeletes(mk(21, ActDeleteLocal), 50, false, false)
	if !paused || pl != 21 || pr != 0 {
		t.Fatalf("应熔断本机删除: paused=%v pl=%d pr=%d", paused, pl, pr)
	}
	for _, d := range out {
		if d.Action == ActDeleteLocal || d.Action == ActDeleteRemote {
			t.Fatalf("熔断后不应再带删除: %+v", d)
		}
	}
	// 21 个、基线 100 的 30% 是 30 → 未过比例，不熔断
	_, paused, _, _ = GuardDeletes(mk(21, ActDeleteRemote), 100, false, false)
	if paused {
		t.Fatal("未过 30% 不应熔断")
	}
	// 基线非空且远端为空 → 熔断
	one := []Decision{{Action: ActDeleteLocal, Path: "a.txt"}, {Action: ActUpload, Path: "b.txt"}}
	out, paused, pl, pr = GuardDeletes(one, 5, true, false)
	if !paused || pl != 1 || len(out) != 1 || out[0].Action != ActUpload {
		t.Fatalf("远端被掏空应只留下传: paused=%v out=%+v", paused, out)
	}
	// 已确认则放行
	_, paused, _, _ = GuardDeletes(mk(40, ActDeleteLocal), 50, true, true)
	if paused {
		t.Fatal("确认后不应熔断")
	}
}

func TestJunkAndOffice(t *testing.T) {
	if !IsJunk("~$a.docx") || !IsJunk("foo.tmp") || !store.IsDriveJunk("desktop.ini") {
		t.Fatal("垃圾文件识别不对")
	}
	if !IsOffice("a.XLSX") || IsOffice("a.pdf") {
		t.Fatal("Office 扩展名识别不对")
	}
	if !MatchOfficeLock("~$cument.docx", "Document.docx") {
		t.Fatal("Word 锁文件应能对上 Document.docx")
	}
	if MatchOfficeLock("~$cument.docx", "Other.docx") {
		t.Fatal("不该对上无关文件")
	}
}
