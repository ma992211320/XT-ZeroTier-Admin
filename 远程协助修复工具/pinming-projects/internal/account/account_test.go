package account

import (
	"os"
	"path/filepath"
	"testing"

	"pinming-projects/internal/panel"
)

func TestSaveLoadClear(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// UserConfigDir on Linux uses XDG_CONFIG_HOME
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	if f, err := Load(); err != nil || f != nil {
		t.Fatalf("空会话: %v %+v", err, f)
	}
	err := Save(&File{
		PanelBase: "https://zero.kj1001.top",
		Token:     "secret-token",
		ExpiresAt: "2099-01-01 00:00:00",
		User:      panel.User{ID: 3, Username: "张三"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got == nil || got.Token != "secret-token" || got.User.Username != "张三" {
		t.Fatalf("读回: %+v %v", got, err)
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	if f, err := Load(); err != nil || f != nil {
		t.Fatalf("清除后: %v %+v", err, f)
	}
	_ = os.RemoveAll(filepath.Join(home, ".config", "XT项目管理"))
}

func TestSaveLoadClearSaved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	got, err := LoadSaved()
	if err != nil || got.Email != "" || got.Password != "" {
		t.Fatalf("空记住: %+v %v", got, err)
	}
	if err := SaveSaved("a@b.c", "pw-secret"); err != nil {
		t.Fatal(err)
	}
	got, err = LoadSaved()
	if err != nil || got.Email != "a@b.c" || got.Password != "pw-secret" {
		t.Fatalf("读回: %+v %v", got, err)
	}
	if err := Save(&File{Token: "tok", User: panel.User{ID: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	got, err = LoadSaved()
	if err != nil || got.Email != "a@b.c" || got.Password != "pw-secret" {
		t.Fatalf("清会话不应删记住密码: %+v %v", got, err)
	}
	if err := ClearSaved(); err != nil {
		t.Fatal(err)
	}
	got, err = LoadSaved()
	if err != nil || got.Email != "" || got.Password != "" {
		t.Fatalf("清除后: %+v %v", got, err)
	}
}
