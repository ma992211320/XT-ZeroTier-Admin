package pmclient

import (
	"sort"
	"testing"
)

func TestPlanScanUpload(t *testing.T) {
	remote := map[string]map[string]bool{
		"扫描":     {"合同.pdf": false, "合同 (1).pdf": false, "图纸": true},
		"扫描/子目录": {"a.jpg": false},
	}
	listed := map[string]int{}
	list := func(dir string) map[string]bool {
		listed[dir]++
		out := map[string]bool{}
		for n, d := range remote[dir] {
			out[n] = d
		}
		return out
	}
	files := []UploadItem{
		{Path: `/x/合同.PDF`},  // 大小写不同也算同名
		{Path: `/x/新文件.pdf`}, // 不冲突
		{Path: `/y/新文件.pdf`}, // 与本批次前一个同名
		{Path: `/x/图纸`},      // 撞上同名文件夹
		{Path: `/z/a.jpg`, RelDir: "子目录"},
		{Path: `/z/b.jpg`, RelDir: "子目录"},
	}
	plan := planScanUpload(files, "扫描", list)

	want := []ScanConflict{
		{Path: `/x/合同.PDF`, Dir: "扫描", Name: "合同.PDF", Suggest: "合同 (2).PDF"},
		{Path: `/y/新文件.pdf`, Dir: "扫描", Name: "新文件.pdf", Suggest: "新文件 (1).pdf"},
		{Path: `/x/图纸`, Dir: "扫描", Name: "图纸", Suggest: "图纸 (1)", IsDir: true},
		{Path: `/z/a.jpg`, Dir: "扫描/子目录", Name: "a.jpg", Suggest: "a (1).jpg"},
	}
	if len(plan.Conflicts) != len(want) {
		t.Fatalf("conflicts = %+v", plan.Conflicts)
	}
	for i, w := range want {
		if plan.Conflicts[i] != w {
			t.Errorf("conflict %d = %+v, want %+v", i, plan.Conflicts[i], w)
		}
	}
	if listed["扫描"] != 1 || listed["扫描/子目录"] != 1 {
		t.Errorf("每个文件夹只列一次: %v", listed)
	}
	// Taken 不含建议名，前端才能直接用默认名
	got := plan.Taken["扫描"]
	sort.Strings(got)
	wantTaken := []string{"合同 (1).pdf", "合同.pdf", "图纸", "新文件.pdf"}
	if len(got) != len(wantTaken) {
		t.Fatalf("taken = %v", got)
	}
	for i := range got {
		if got[i] != wantTaken[i] {
			t.Errorf("taken = %v, want %v", got, wantTaken)
			break
		}
	}
}

func TestSuggestName(t *testing.T) {
	used := map[string]bool{"报告 (1).docx": true}
	if got := suggestName("报告.docx", used); got != "报告 (2).docx" {
		t.Errorf("got %q", got)
	}
	if got := suggestName("README", map[string]bool{}); got != "README (1)" {
		t.Errorf("got %q", got)
	}
}
