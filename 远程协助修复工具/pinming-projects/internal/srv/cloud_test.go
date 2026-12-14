package srv

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pinming-projects/internal/store"
)

func cloudTmp(t *testing.T, data []byte) (string, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(data)
	return p, hex.EncodeToString(s[:])
}

func TestImportCloudFile(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("工程")
	p, err := h.st.CreateProject(sh.ID, "一号楼", []string{"初审"}, "测")
	if err != nil {
		t.Fatal(err)
	}
	// 跨块的文件：两整块加一点
	data := []byte(strings.Repeat("x", int(store.ChunkSize)*2+123))
	path, sum := cloudTmp(t, data)
	in := CloudImport{OpID: "op1", ShareID: sh.ID, ProjectID: p.ID, Category: "初审", RelDir: "结构/一层",
		Name: "平面.dwg", Size: int64(len(data)), SHA256: sum, Path: path, By: "小李", DeviceID: "devLi"}

	name, err := h.s.ImportCloudFile(in)
	if err != nil || name != "平面.dwg" {
		t.Fatalf("落盘: %q %v", name, err)
	}
	dir, _ := h.st.CategoryRelPath(sh, p, "初审", "结构/一层")
	got, err := os.ReadFile(filepath.Join(dir, "平面.dwg"))
	if err != nil || string(got) != string(data) {
		t.Fatalf("落盘内容不对: %v", err)
	}

	// 回执丢了重放同一个：内容相同直接算成功，不多出一份
	if name, err := h.s.ImportCloudFile(in); err != nil || name != "平面.dwg" {
		t.Fatalf("重放: %q %v", name, err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("重放后应只有一个文件，实有 %d", len(ents))
	}

	// 同名不同内容：另存，不覆盖本地
	path2, sum2 := cloudTmp(t, []byte("新内容"))
	in2 := in
	in2.OpID, in2.Path, in2.SHA256, in2.Size = "op2", path2, sum2, int64(len("新内容"))
	name, err = h.s.ImportCloudFile(in2)
	if err != nil || name == "平面.dwg" || !strings.HasPrefix(name, "平面") {
		t.Fatalf("同名应另存: %q %v", name, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "平面.dwg")); string(got) != string(data) {
		t.Fatal("本地原文件被覆盖了")
	}

	// 项目没了、分类没了、名字不合法：拒收
	for _, bad := range []CloudImport{
		{OpID: "op3", ShareID: sh.ID, ProjectID: "nope", Category: "初审", Name: "a.txt"},
		{OpID: "op4", ShareID: sh.ID, ProjectID: p.ID, Category: "不存在", Name: "a.txt"},
		{OpID: "op5", ShareID: sh.ID, ProjectID: p.ID, Category: "初审", Name: "a:b.txt"},
	} {
		bad.Path, bad.SHA256, bad.Size = path2, sum2, in2.Size
		_, err := h.s.ImportCloudFile(bad)
		var rej *ErrCloudReject
		if !errors.As(err, &rej) {
			t.Fatalf("%+v 应拒收，实得 %v", bad, err)
		}
	}
}
