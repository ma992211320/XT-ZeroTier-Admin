package meshaudit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditSurvivesRestartAndRotatesWithoutUnboundedGrowth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hits.log")
	w, err := Open(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("first\n"))
	w.Close()
	w, err = Open(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Write([]byte("second\n"))
	b, _ := os.ReadFile(path)
	if string(b) != "first\nsecond\n" {
		t.Fatalf("restart lost records: %q", b)
	}
	w.Write([]byte("third\n"))
	previous, _ := os.ReadFile(path + ".previous")
	if string(previous) != "first\nsecond\n" {
		t.Fatalf("rotation lost history: %q", previous)
	}
	w.Write(make([]byte, 128))
	for _, p := range []string{path, path + ".previous"} {
		info, err := os.Stat(p)
		if err != nil || info.Size() > 16 {
			t.Fatalf("unbounded log: %v %v", info, err)
		}
	}
}
