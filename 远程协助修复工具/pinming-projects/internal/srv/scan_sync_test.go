package srv

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func TestScanSyncListingPermissionAndCompleteness(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	root := t.TempDir()
	const folder = "合同"
	const name = "资料.bin"
	child := filepath.Join(root, folder)
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(child, name)
	if err := os.WriteFile(file, []byte("file data"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := h.st.CreateScanShare("同步测试", root)
	if err != nil {
		t.Fatal(err)
	}
	read := h.approvedDevice("sync-read", map[string]store.Perm{sh.ID: {Download: true}})
	write := h.approvedDevice("sync-write", map[string]store.Perm{sh.ID: {Upload: true}})
	endpoint := "/api/scan/sync-list?shareId=" + sh.ID
	if code, _ := h.do(http.MethodGet, endpoint, write, nil); code != http.StatusForbidden {
		t.Fatalf("upload-only device: %d", code)
	}
	code, resp := h.do(http.MethodGet, endpoint, read, nil)
	if code != http.StatusOK {
		t.Fatalf("list root: %d %s", code, resp.Message)
	}
	var first proto.ScanSyncListing
	h.into(resp, &first)
	if len(first.Binding) != 64 || len(first.Entries) != 1 || !first.Entries[0].IsDir || first.Entries[0].Name != folder {
		t.Fatalf("root: %+v", first)
	}
	nested := endpoint + "&path=" + url.QueryEscape(folder)
	code, resp = h.do(http.MethodGet, nested, read, nil)
	if code != http.StatusOK {
		t.Fatalf("list child: %d %s", code, resp.Message)
	}
	var second proto.ScanSyncListing
	h.into(resp, &second)
	if second.Binding != first.Binding || len(second.Entries) != 1 {
		t.Fatalf("child: %+v", second)
	}
	got := second.Entries[0]
	if got.ID != store.EncodeScanID(sh.ID, folder+"/"+name) || got.Size != info.Size() ||
		got.ModTime != info.ModTime().UTC().Format(time.RFC3339Nano) {
		t.Fatalf("child file: %+v", got)
	}
	if err := os.RemoveAll(child); err != nil {
		t.Fatal(err)
	}
	if code, _ := h.do(http.MethodGet, nested, read, nil); code == http.StatusOK {
		t.Fatal("missing child returned a successful listing")
	}
	code, resp = h.do(http.MethodGet, endpoint, read, nil)
	h.into(resp, &second)
	if code != http.StatusOK || second.Entries == nil || len(second.Entries) != 0 || second.Binding != first.Binding {
		t.Fatalf("empty root: %d %+v", code, second)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if code, _ := h.do(http.MethodGet, endpoint, read, nil); code == http.StatusOK {
		t.Fatal("unavailable root returned a successful listing")
	}
	if _, err := h.st.RebindScanShare(sh.ID, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	code, resp = h.do(http.MethodGet, endpoint, read, nil)
	h.into(resp, &second)
	if code != http.StatusOK || second.Binding == "" || second.Binding == first.Binding {
		t.Fatalf("rebound root: %d %+v", code, second)
	}
}
