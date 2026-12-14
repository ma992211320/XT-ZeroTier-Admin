package drivesync

import (
	"os"
	"testing"
)

func TestLoadBaselineBind(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	saveBaseline(baselineFile{
		AccountID: 1,
		Folder:    "/data/a",
		Files:     map[string]string{"x.txt": "H"},
	})
	if got := loadBaseline(1, "/data/b"); len(got.Files) != 0 {
		t.Fatalf("换目录应视为空基线: %+v", got)
	}
	if got := loadBaseline(2, "/data/a"); len(got.Files) != 0 {
		t.Fatalf("换账号应视为空基线: %+v", got)
	}
	got := loadBaseline(1, "/data/a")
	if got.Files["x.txt"] != "H" {
		t.Fatalf("同账号同目录应读到基线: %+v", got)
	}
	if err := os.WriteFile(baselinePath(), []byte(`{"files":{"old.txt":"Z"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadBaseline(1, "/data/a"); len(got.Files) != 0 {
		t.Fatalf("旧基线无绑定字段应视为空: %+v", got)
	}
}
