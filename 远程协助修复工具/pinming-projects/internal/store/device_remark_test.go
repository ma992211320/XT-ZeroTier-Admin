package store

import (
	"strings"
	"testing"
)

func TestDeviceRemarkPersistsAndMigrates(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	token := NewSecret()
	if _, err := s.Register("device", "old-pc", "user", "10.0.0.2", token); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceStatus("device", "approved", "保留审批说明"); err != nil {
		t.Fatal(err)
	}
	// 模拟从旧版数据库升级，设备和审批说明仍应完整。
	if _, err := s.db.Exec(`ALTER TABLE devices DROP COLUMN remark`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.DeviceByID("device")
	if err != nil || d.Remark != (DeviceRemark{}) || d.Note != "保留审批说明" {
		t.Fatalf("old device after upgrade: %+v, %v", d, err)
	}
	want := DeviceRemark{Name: "档案室", Company: "公司甲", Branch: "北京分公司", Phone: "010-00000000 转 123", Other: "座机\n工作时间联系"}
	input := want
	input.Name = "  " + input.Name + " "
	input.Other = "\r\n座机\r\n工作时间联系\r\n"
	if err := s.SetDeviceRemark("device", input); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register("device", "renamed-pc", "user", "192.168.0.20", token); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceRemark("device", DeviceRemark{Name: strings.Repeat("测", 81)}); err == nil {
		t.Fatal("overlong remark accepted")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, err = s.DeviceByID("device")
	if err != nil || d.Remark != want || d.Status != "approved" || d.Note != "保留审批说明" || d.Machine != "renamed-pc" {
		t.Fatalf("saved device after restart: %+v, %v", d, err)
	}
}
