package meshdesk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeApplicationDiscoveryFindsUserCLIWithoutExecutingIt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	path := filepath.Join(root, ".local", "bin", "claude.exe")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not executable; discovery must never launch it"), 0600); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	report := (&App{}).DiscoverApplications()
	for _, candidate := range report.Candidates {
		if candidate.Path == canonical {
			if candidate.ID != "claude" || !candidate.AutoSelect || candidate.Running {
				t.Fatal(candidate)
			}
			return
		}
	}
	t.Fatal("user-installed CLI not discovered")
}
