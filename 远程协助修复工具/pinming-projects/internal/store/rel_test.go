package store

import "testing"

func TestSplitRel(t *testing.T) {
	got, err := SplitRel(`结算资料\合同`)
	if err != nil || len(got) != 2 || got[0] != "结算资料" || got[1] != "合同" {
		t.Fatalf("SplitRel = %v %v", got, err)
	}
	if _, err := SplitRel("../x"); err == nil {
		t.Fatal("应拒绝 ..")
	}
	n, err := NormRel("/a/b/")
	if err != nil || n != "a/b" {
		t.Fatalf("NormRel = %q %v", n, err)
	}
}

func TestFileIDWithRelDir(t *testing.T) {
	id := EncodeFileIDAt("sh", "pj", "项目资料", "结算资料/合同", "a.pdf")
	s, p, c, rel, n, err := DecodeFileID(id)
	if err != nil {
		t.Fatal(err)
	}
	if s != "sh" || p != "pj" || c != "项目资料" || rel != "结算资料/合同" || n != "a.pdf" {
		t.Fatalf("got %q %q %q %q %q", s, p, c, rel, n)
	}
	root := EncodeFileID("sh", "pj", "初审", "a.txt")
	_, _, _, rel, n, err = DecodeFileID(root)
	if err != nil || rel != "" || n != "a.txt" {
		t.Fatalf("旧四段句柄: rel=%q name=%q err=%v", rel, n, err)
	}
}
