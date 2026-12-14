package readlock

import (
	"os"
	"path/filepath"
	"testing"

	"pinming-remote/internal/model"
)

func TestMergeIntoClearsAgentError(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "error.log")
	sample := `{"Item":"True||PMS-N00001|10000001|961,10,9999-12-31;261,10,2028-05-27|x"}`
	if err := os.WriteFile(p, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}

	info := &model.LockInfo{
		PmAgent: true,
		Error:   `日志目录 D:\x\log 里没有解析到申请Token记录，CommonDll\error.log 也没读到授权明文`,
	}
	la := MergeInto(info, p)
	if la == nil {
		t.Fatal("应读到本机明文")
	}
	if info.Error != "" {
		t.Errorf("补出授权项后应清空 Error，got %q", info.Error)
	}
	if len(info.Softwares) != 2 {
		t.Fatalf("授权项数 got %d", len(info.Softwares))
	}
	if info.SchemaVersion != 2 {
		t.Errorf("schemaVersion 应为 2，got %d", info.SchemaVersion)
	}
}

func TestMergeIntoKeepsErrorWhenNoLocalAuth(t *testing.T) {
	info := &model.LockInfo{PmAgent: true, Error: "没明文"}
	if la := MergeInto(info, filepath.Join(t.TempDir(), "无")); la != nil {
		t.Fatal("无明文时应返回 nil")
	}
	if info.Error != "没明文" {
		t.Errorf("没有本机明文时不应改 Error，got %q", info.Error)
	}
}
