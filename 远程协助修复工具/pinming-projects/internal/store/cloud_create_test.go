package store

import "testing"

func TestCreateProjectFromCloud(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("项目", []string{"图纸", "合同"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	id := "0123456789abcdef"
	p, existing, err := s.CreateProjectFromCloud(id, sh.ID, "三号楼", []string{"图纸"}, "李四", "dev", "")
	if err != nil || existing || p.ID != id || len(p.Categories) != 1 {
		t.Fatalf("按云端 ID 建项目：%+v %v %v", p, existing, err)
	}
	if again, existing, err := s.CreateProjectFromCloud(id, sh.ID, "三号楼", nil, "李四", "dev", ""); err != nil || existing || again.ID != id {
		t.Fatalf("回执丢了重来应拿回同一个：%v %v", existing, err)
	}
	other, existing, err := s.CreateProjectFromCloud("fedcba9876543210", sh.ID, "三号楼", nil, "王五", "dev2", "")
	if err != nil || !existing || other.ID != id {
		t.Fatalf("本地已有同名应返回那个：%+v %v %v", other, existing, err)
	}
	if _, _, err := s.CreateProjectFromCloud("../bad", sh.ID, "四号楼", nil, "x", "", ""); err == nil {
		t.Fatal("ID 不合法应拒绝")
	}
	if _, _, err := s.CreateProjectFromCloud("1111111111111111", "nope", "四号楼", nil, "x", "", ""); err == nil {
		t.Fatal("共享不存在应报错")
	}
}
