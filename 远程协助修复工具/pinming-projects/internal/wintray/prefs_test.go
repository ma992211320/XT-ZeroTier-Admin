package wintray

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAction(t *testing.T) {
	cases := map[string]string{
		"":       ActionAsk,
		"ASK":    ActionAsk,
		"tray":   ActionTray,
		" QUIT ": ActionQuit,
		"other":  ActionAsk,
	}
	for in, want := range cases {
		if got := NormalizeAction(in); got != want {
			t.Fatalf("NormalizeAction(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestHasTrayFlag(t *testing.T) {
	if HasTrayFlag([]string{"app.exe"}) {
		t.Fatal("无参数不应进托盘")
	}
	if !HasTrayFlag([]string{"app.exe", "-tray"}) {
		t.Fatal("应识别 -tray")
	}
	if !HasTrayFlag([]string{"app.exe", "--tray"}) {
		t.Fatal("应识别 --tray")
	}
}

func TestCommand(t *testing.T) {
	got := Command(`C:\Program Files\PinmingProjectsClient\PinmingProjectsClient.exe`, true)
	want := `"C:\Program Files\PinmingProjectsClient\PinmingProjectsClient.exe" -tray`
	if got != want {
		t.Fatalf("Command 带托盘: got %q want %q", got, want)
	}
	got = Command(`D:\a.exe`, false)
	if got != `"D:\a.exe"` {
		t.Fatalf("Command 不带托盘: %q", got)
	}
}

func TestRunValueName(t *testing.T) {
	if RunValueName(KindClient) != "PinmingProjectsClient" {
		t.Fatal(RunValueName(KindClient))
	}
	if RunValueName(KindStorage) != "PinmingProjectsStorageUI" {
		t.Fatal(RunValueName(KindStorage))
	}
}

func TestSaveLoadPrefs(t *testing.T) {
	dir := t.TempDir()
	old := prefsPathFn
	prefsPathFn = func(kind string) string {
		name := "ui-window.json"
		if kind == KindStorage {
			name = "ui-window-storage.json"
		}
		return filepath.Join(dir, name)
	}
	defer func() { prefsPathFn = old }()

	if Load(KindClient).CloseAction != ActionAsk {
		t.Fatal("缺省应询问")
	}
	if err := Save(KindClient, "tray"); err != nil {
		t.Fatal(err)
	}
	if Load(KindClient).CloseAction != ActionTray {
		t.Fatal(Load(KindClient))
	}
	if Load(KindStorage).CloseAction != ActionAsk {
		t.Fatal("两端偏好应分开")
	}
	if _, err := os.Stat(PrefsPath(KindClient)); err != nil {
		t.Fatal(err)
	}
}

func TestSessionSetCloseAction(t *testing.T) {
	dir := t.TempDir()
	old := prefsPathFn
	prefsPathFn = func(kind string) string {
		return filepath.Join(dir, kind+".json")
	}
	defer func() { prefsPathFn = old }()

	s := &Session{Kind: KindClient}
	if err := s.SetCloseAction("quit"); err != nil {
		t.Fatal(err)
	}
	if s.Prefs().CloseAction != ActionQuit {
		t.Fatal(s.Prefs())
	}
}

func TestStorageSetCloseActionKeepsWindowAutostart(t *testing.T) {
	dir := t.TempDir()
	old := prefsPathFn
	prefsPathFn = func(kind string) string {
		return filepath.Join(dir, kind+".json")
	}
	defer func() { prefsPathFn = old }()

	s := &Session{Kind: KindStorage}
	if err := s.SetCloseAction("tray"); err != nil {
		t.Fatal(err)
	}
	if s.Prefs().CloseAction != ActionTray {
		t.Fatal(s.Prefs())
	}
}
