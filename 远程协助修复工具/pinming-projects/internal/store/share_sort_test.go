package store

import (
	"strings"
	"testing"
)

func shareNames(list []*Share) string {
	names := make([]string, 0, len(list))
	for _, sh := range list {
		names = append(names, sh.Name)
	}
	return strings.Join(names, ",")
}

func TestShareSortCreateReorderAndAppend(t *testing.T) {
	s := newTestStore(t)
	a, err := s.CreateShare("A组", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateShare("C组", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateShare("B组", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := shareNames(s.ListShares()); got != "A组,C组,B组" {
		t.Fatalf("创建顺序: %s", got)
	}
	if err := s.ReorderShares([]string{b.ID, a.ID, c.ID}); err != nil {
		t.Fatalf("ReorderShares: %v", err)
	}
	if got := shareNames(s.ListShares()); got != "B组,A组,C组" {
		t.Fatalf("重排后: %s", got)
	}
	if _, err := s.CreateShare("D组", nil, 3); err != nil {
		t.Fatal(err)
	}
	if got := shareNames(s.ListShares()); got != "B组,A组,C组,D组" {
		t.Fatalf("新建应在末尾: %s", got)
	}
	ids := []string{a.ID, b.ID, c.ID}
	if err := s.ReorderShares(ids); err == nil {
		t.Fatal("缺 id 应失败")
	}
	all := s.ListShares()
	dup := []string{all[0].ID, all[1].ID, all[2].ID, all[3].ID, all[3].ID}
	if err := s.ReorderShares(dup); err == nil {
		t.Fatal("多 id 应失败")
	}
}

func TestShareSortMigrateByName(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateShare("C公司", nil, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateShare("A公司", nil, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateShare("B公司", nil, 3); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	for _, sh := range s.cfg.Shares {
		sh.Sort = 0
	}
	if err := s.save(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.mu.Unlock()

	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := shareNames(s2.ListShares()); got != "A公司,B公司,C公司" {
		t.Fatalf("旧库应按名称补顺序: %s", got)
	}
	for i, sh := range s2.ListShares() {
		if sh.Sort != i {
			t.Fatalf("%s sort=%d want %d", sh.Name, sh.Sort, i)
		}
	}
}
