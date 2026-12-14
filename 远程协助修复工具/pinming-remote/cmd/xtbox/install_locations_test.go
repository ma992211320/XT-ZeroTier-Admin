package main

import (
	"path/filepath"
	"testing"
)

func TestInstallLocationDefaults(t *testing.T) {
	box := filepath.Join("test", "XT Box")
	dirs := (settings{DownloadDir: "custom-cache"}).locations(box)
	if dirs.DownloadDir != "custom-cache" || dirs.InstallDir != filepath.Join(box, "apps") {
		t.Fatalf("unexpected settings: %+v", dirs)
	}
	defaults := (settings{}).locations(box)
	if defaults.DownloadDir != filepath.Join(box, "downloads") {
		t.Fatalf("unexpected download default: %+v", defaults)
	}
}

func TestAppInstallDir(t *testing.T) {
	root := filepath.Join("test", "XT Box", "apps")
	app := catalogApp{Key: "assist", Kind: "setup", BetaRegKey: "separate"}
	for _, tc := range []struct {
		channel string
		app     catalogApp
		found   bool
		want    string
	}{
		{"stable", app, false, filepath.Join(root, "assist")},
		{"beta", app, false, filepath.Join(root, "assist-beta")},
		{"beta", catalogApp{Key: "meshhelper", Kind: "setup"}, false, filepath.Join(root, "meshhelper")},
		{"beta", app, true, ""},
		{"stable", catalogApp{Key: "zerotier", Kind: "msi"}, false, ""},
	} {
		if got := appInstallDir(root, tc.app, tc.channel, installed{Found: tc.found}); got != tc.want {
			t.Errorf("%s %s (installed=%t): got %q, want %q", tc.app.Key, tc.channel, tc.found, got, tc.want)
		}
	}
}

func TestChangeSettingsPreservesExistingSelections(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if err := changeSettings(func(s *settings) { s.Channels["assist"] = "beta" }); err != nil {
		t.Fatal(err)
	}
	if err := changeSettings(func(s *settings) { s.DownloadDir = "downloads" }); err != nil {
		t.Fatal(err)
	}
	if err := changeSettings(func(s *settings) { s.DupKept["assist"] = "old|new" }); err != nil {
		t.Fatal(err)
	}
	s := loadSettings()
	if s.Channels["assist"] != "beta" || s.DownloadDir != "downloads" || s.DupKept["assist"] != "old|new" {
		t.Fatalf("lost settings: %+v", s)
	}
}
