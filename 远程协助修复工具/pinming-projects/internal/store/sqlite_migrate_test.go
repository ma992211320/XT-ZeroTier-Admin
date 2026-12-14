package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyJSONMigratesOnce(t *testing.T) {
	dir := t.TempDir()
	sys := filepath.Join(dir, SysDir)
	if err := os.MkdirAll(filepath.Join(sys, TasksDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sys, DriveDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sys, QuarantDir, "abcd1234"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sys, RecycleDir, "rc123456"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{
	  "version": 1,
	  "settings": {"serverName": "旧库"},
	  "shares": [{"id":"s1","name":"A公司","dir":"A公司","categories":["初审"],"keepVer":3,"createdAt":"2026-01-01 00:00:00"}],
	  "projects": [{"id":"p1","shareId":"s1","name":"示例工程","dir":"示例工程","categories":["初审"],"createdBy":"张三","createdAt":"2026-01-01 00:00:00"}],
	  "devices": {
	    "fp-1": {
	      "id":"fp-1","machine":"PC","user":"u","status":"approved",
	      "perms":{"s1":{"download":true,"upload":true}},
	      "createdAt":"2026-01-01 00:00:00"
	    }
	  }
	}`
	if err := os.WriteFile(filepath.Join(sys, ConfigFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, TasksDir, "p1.json"), []byte(`{"rev":2,"steps":[{"id":"st","name":"看现场","sort":0}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, TasksDir, "坏的.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, DriveDir, DriveLocksFile), []byte(`{"locks":[{"path":"a.docx","accountId":7,"deviceId":"d1","machine":"PC","name":"张三","lastBeat":"2026-01-01 00:00:00"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, QuarantDir, "abcd1234", "meta.json"), []byte(`{"id":"abcd1234","shareId":"s1","projectId":"p1","category":"初审","name":"a.txt","size":4,"chunks":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, RecycleDir, "rc123456", "meta.json"), []byte(`{"id":"rc123456","name":"旧文件.txt","where":"A公司/示例工程/初审","deletedAt":"2026-01-02 00:00:00","deletedBy":"张三"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, RecycleDir, "rc123456", taskRecycled), []byte(`{"rev":1,"steps":[{"id":"x","name":"存档"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if _, err := os.Stat(filepath.Join(sys, ConfigFile)); !os.IsNotExist(err) {
		t.Fatal("导入后 config.json 应改名为备份")
	}
	if _, err := os.Stat(filepath.Join(sys, ConfigFile+".bak")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sys, TasksDir+".bak", "p1.json")); err != nil {
		t.Fatalf("任务目录应留档: %v", err)
	}
	if _, err := os.Stat(s.driveLocksPath() + ".bak"); err != nil {
		t.Fatal(err)
	}
	if s.Settings().ServerName != "旧库" {
		t.Fatalf("设置没导进来: %+v", s.Settings())
	}
	sh, err := s.ShareByID("s1")
	if err != nil || sh.Name != "A公司" {
		t.Fatalf("共享: %+v %v", sh, err)
	}
	d, err := s.DeviceByID("fp-1")
	if err != nil || !d.Can("s1").Delete {
		t.Fatalf("v1 上传权应补上删除: %+v %v", d, err)
	}
	tk, err := s.ProjectTasks("p1")
	if err != nil || tk.Rev != 2 || len(tk.Steps) != 1 || tk.Steps[0].Name != "看现场" {
		t.Fatalf("任务: %+v %v", tk, err)
	}
	locks := s.readDriveLocks()
	if len(locks) != 1 || locks[0].AccountID != 7 || locks[0].Path != "a.docx" {
		t.Fatalf("网盘锁: %+v", locks)
	}
	up, err := s.readUploadMeta("abcd1234")
	if err != nil || up.Name != "a.txt" || up.ProjectID != "p1" {
		t.Fatalf("上传会话: %+v %v", up, err)
	}
	items := s.ListRecycle()
	if len(items) != 1 || items[0].Name != "旧文件.txt" {
		t.Fatalf("回收站: %+v", items)
	}

	if err := os.WriteFile(filepath.Join(sys, ConfigFile+".bak"), []byte(`{"version":2,"settings":{"serverName":"被改过的备份"},"shares":[],"projects":[],"devices":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	if s2.Settings().ServerName != "旧库" {
		t.Fatalf("第二次打开不应再读备份: %s", s2.Settings().ServerName)
	}
	if len(s2.ListShares()) != 1 {
		t.Fatalf("共享被备份盖掉了: %+v", s2.ListShares())
	}
	s3, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s3.Close() })
	if len(s3.ListProjects("s1")) != 1 || len(s3.readDriveLocks()) != 1 || len(s3.ListRecycle()) != 1 {
		t.Fatal("第三次打开条数变了")
	}
}

func TestCorruptLegacyConfigAbortsOpen(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, SysDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SysDir, ConfigFile), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("损坏的 config.json 应阻止启动")
	}
}
