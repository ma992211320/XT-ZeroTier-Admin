package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pinming-projects/internal/store"
)

func TestMirrorStatusAcrossProcesses(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rt := &Runtime{st: st}
	id := "../project/without-a-path"
	if _, ok := readMirrorProgress(root, id); ok {
		t.Fatal("new project should have no progress")
	}
	rt.mirrorReport(id, mirrorProgress{State: "checking", Done: 1})
	initial, ok := readMirrorProgress(root, id)
	if !ok || initial.State != "checking" || initial.Done != 1 {
		t.Fatalf("initial progress: %+v", initial)
	}
	rt.mirrorReport(id, mirrorProgress{State: "checking", Done: 2})
	throttled, _ := readMirrorProgress(root, id)
	if throttled.Updated != initial.Updated || throttled.Done != 1 {
		t.Fatal("unchanged phase wrote too frequently")
	}
	rt.mirrorReport(id, mirrorProgress{State: "syncing", Done: 1, Total: 3})
	syncing, _ := readMirrorProgress(root, id)
	if syncing.State != "syncing" || syncing.Total != 3 {
		t.Fatal("phase change was throttled")
	}
	rt.mirrorReport(id, mirrorProgress{State: "error", Detail: "GET https://test.invalid/?signature=secret"})
	failed, _ := readMirrorProgress(root, id)
	if failed.State != "error" || strings.Contains(failed.Detail, "secret") || failed.Detail == "" {
		t.Fatal("unsafe error detail")
	}
	rt.mirrorReport(id, mirrorProgress{State: "ready", Done: 3, Total: 3})
	ready, _ := readMirrorProgress(root, id)
	if ready.State != "ready" || !ready.Updated.After(initial.Updated) {
		t.Fatal("completion not published")
	}
	if filepath.Dir(mirrorProgressPath(root, id)) != filepath.Join(root, store.SysDir, "cloud", "mirror-progress") {
		t.Fatal("untrusted project ID altered progress location")
	}
	if err := os.WriteFile(mirrorProgressPath(root, id), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	corrupt, ok := readMirrorProgress(root, id)
	if !ok || corrupt.State != "unavailable" {
		t.Fatal("invalid progress must not look like success")
	}
	if msg := mirrorProgressError(errors.New("request failed https://test.invalid/?signature=secret")); strings.Contains(msg, "secret") {
		t.Fatal("redaction failed")
	}
}
