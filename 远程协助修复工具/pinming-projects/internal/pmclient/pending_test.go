package pmclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPendingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	in := []PendingUpload{{
		ID: "u1", Name: "a.pdf", LocalPath: filepath.Join(dir, "a.pdf"),
		Size: 12, Paused: true,
		Target: UploadTarget{ShareID: "s", ProjectID: "p", Category: "初审"},
	}}
	SavePending(in)
	out, err := LoadPending()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || !out[0].Paused || out[0].Target.Category != "初审" {
		t.Fatalf("记录不对: %+v", out)
	}
	SavePending(nil)
	out, err = LoadPending()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("清空后还应读到空列表: %+v", out)
	}
	if _, err := os.Stat(PendingPath()); err != nil {
		t.Fatal(err)
	}
}
