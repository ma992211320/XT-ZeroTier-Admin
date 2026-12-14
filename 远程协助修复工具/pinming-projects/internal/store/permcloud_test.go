package store

import "testing"

// 「关闭云端」权限能存能读；老库（device_perms 没有 can_cloud 列）打开时自动补列。
func TestPermCloudPersistsAndMigrates(t *testing.T) {
	root := t.TempDir()
	st, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateShare("项目", []string{"图纸"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Register("d1", "PC", "u", "127.0.0.1", "secret-d1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPerms("d1", map[string]Perm{sh.ID: {Download: true, Cloud: true}}); err != nil {
		t.Fatal(err)
	}
	// 模拟老库：删掉新列再重开
	for _, q := range []string{`ALTER TABLE device_perms DROP COLUMN can_cloud`, `ALTER TABLE devices DROP COLUMN client_version`} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(root)
	if err != nil {
		t.Fatalf("老库打开失败: %v", err)
	}
	d, _ := st.DeviceByID("d1")
	if p := d.Perms[sh.ID]; !p.Download || p.Cloud {
		t.Fatalf("老库补列后默认没有关闭云端权限，得到 %+v", p)
	}
	st.NoteClientVersion("d1", "CS1.0.17")
	if err := st.SetPerms("d1", map[string]Perm{sh.ID: {Download: true, Cloud: true}}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	st, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d, _ = st.DeviceByID("d1")
	if !d.Perms[sh.ID].Cloud {
		t.Fatal("关闭云端权限没存住")
	}
	if d.ClientVersion != "CS1.0.17" {
		t.Fatalf("用户端版本没存住：%q", d.ClientVersion)
	}
}
