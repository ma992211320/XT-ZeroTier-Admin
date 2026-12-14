package winplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pinming-projects/internal/elevate"
)

func TestShortcutName(t *testing.T) {
	if got := ShortcutName("浙江祥庄"); got != "XT-浙江祥庄" {
		t.Fatalf("得到 %s", got)
	}
	if got := ShortcutName(`a/b:c`); got != "XT-a_b_c" {
		t.Fatalf("非法字符应替换，得到 %s", got)
	}
	if got := ShortcutName("   "); got != "XT-共享" {
		t.Fatalf("空名回落，得到 %s", got)
	}
}

func TestHandleElevatedUnknown(t *testing.T) {
	if HandleElevated(nil) {
		t.Fatal("nil 应返回 false")
	}
	if HandleElevated(&elevate.Task{Name: "nope"}) {
		t.Fatal("未知任务应返回 false")
	}
}

func TestLiveUNC(t *testing.T) {
	got := LiveUNC(17820, "浙江祥庄")
	if got != `\\127.0.0.1@17820\DavWWWRoot\浙江祥庄` {
		t.Fatalf("得到 %s", got)
	}
	if LiveUNC(0, "浙江祥庄") != "" || LiveUNC(17820, "  ") != "" {
		t.Fatal("无效参数应返回空")
	}
}

func TestScopedShortcutPaths(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, b := "1/storage-one", "1/storage-two"
	shared := Place{ID: "share", Name: "合同"}
	other := Place{ID: "other", Name: shared.Name}
	first := scopedShortcutName(a, "储存端/A", shared)
	if !strings.HasPrefix(first, "XT-储存端_A - 合同 ") {
		t.Fatalf("shortcut does not identify storage and share: %q", first)
	}
	for _, name := range []string{scopedShortcutName(b, "储存端/A", shared), scopedShortcutName(a, "储存端/A", other)} {
		if strings.EqualFold(first, name) {
			t.Fatalf("another scope or share got the same shortcut name: %q", name)
		}
	}
	path := ScopePath(a)
	if len(path) != 35 || strings.ContainsAny(path, `/\:.`) || path == ScopePath(b) {
		t.Fatalf("invalid scoped URL component: %q", path)
	}
	want := `\\127.0.0.1@17820\DavWWWRoot\` + path + `\合同`
	if got := scopedLiveUNC(17820, a, shared.Name); got != want {
		t.Fatalf("incorrect scoped UNC: %q", got)
	}
	if scopedLiveUNC(17820, b, shared.Name) == want {
		t.Fatal("reused local ports may not resolve another storage's shortcut")
	}
	mark := shortcutMarker{ID: shared.ID, Name: shared.Name, Scope: a}
	placeholder := shortcutPlaceholder(mark)
	mark.Scope = b
	if placeholder == shortcutPlaceholder(mark) {
		t.Fatal("placeholder must be scoped")
	}
	mark.Scope = a
	mark.ID = other.ID
	if placeholder == shortcutPlaceholder(mark) {
		t.Fatal("same-named shares require distinct placeholders")
	}
}

func TestSelectShortcutDirectoryPreservesUnmarkedAndForeignEntries(t *testing.T) {
	root := t.TempDir()
	base := "XT-Storage"
	makeDir := func(name string, mark *shortcutMarker) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if mark != nil {
			if err := writeMarker(filepath.Join(path, MarkerName), *mark); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	unmarked := makeDir(strings.ToLower(base), nil)
	mark := shortcutMarker{ID: "same-id", Name: "合同", Scope: "this-storage"}
	foreign := shortcutMarker{ID: mark.ID, Name: mark.Name, Scope: "other-storage", Live: true}
	makeDir(base+" (2)", &foreign)
	want := filepath.Join(root, base+" (3)")
	if got, owned, err := selectShortcutDir(root, base, mark); err != nil || owned || got != want {
		t.Fatalf("unmarked or foreign entry was selected: %q owned=%t err=%v", got, owned, err)
	}
	makeDir(base+" (3)", &mark)
	if got, owned, err := selectShortcutDir(root, base, mark); err != nil || !owned || got != want {
		t.Fatalf("existing scoped entry was not reused: %q owned=%t err=%v", got, owned, err)
	}
	if err := os.Remove(unmarked); err != nil {
		t.Fatal(err)
	}
	if got, owned, err := selectShortcutDir(root, base, mark); err != nil || !owned || got != want {
		t.Fatalf("existing path changed when a collision disappeared: %q owned=%t err=%v", got, owned, err)
	}
}

func TestShortcutMarkerBackwardCompatibility(t *testing.T) {
	path := filepath.Join(t.TempDir(), MarkerName)
	for _, marker := range []shortcutMarker{
		{ID: "legacy", Name: "老共享"},
		{ID: "scoped", Name: "新共享", Scope: "account/storage", Live: true},
	} {
		if err := writeMarker(path, marker); err != nil {
			t.Fatal(err)
		}
		out, ok := readMarker(path)
		if !ok || out != marker {
			t.Fatalf("marker did not round-trip: %+v, %t", out, ok)
		}
	}
}
