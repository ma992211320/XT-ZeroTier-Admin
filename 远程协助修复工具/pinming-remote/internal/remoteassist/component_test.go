package remoteassist

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDeviceCodeCannotSelectAnExecutableMode(t *testing.T) {
	for _, raw := range []string{"123 456 789", " 123456789\n", "123\u00a0456\u202f789"} {
		id, err := NormalizeID(raw)
		if err != nil || id != "123456789" {
			t.Fatalf("copied code %q: %q, %v", raw, id, err)
		}
	}
	for _, raw := range []string{"", "12345", "12345678901234567", "--install-service", "--connect 123456", "123456;cmd", "123456\x00", "rustdesk://123456", "192.168.1.20", "aabbccddeeff0011", "１２３４５６", "123\t456"} {
		if _, err := NormalizeID(raw); err == nil {
			t.Errorf("accepted non-code %q", raw)
		}
	}
}

func TestConnectArgs(t *testing.T) {
	args, err := ConnectArgs("123 456 789", "consent", "")
	if err != nil || !reflect.DeepEqual(args, []string{"--connect", "123456789"}) {
		t.Fatalf("consent: %v, %v", args, err)
	}
	args, err = ConnectArgs("123456789", "password", "ab3kx9mq")
	if err != nil || !reflect.DeepEqual(args, []string{"--connect", "123456789", "--password", "ab3kx9mq"}) {
		t.Fatalf("password: %v, %v", args, err)
	}
	for _, bad := range []string{"", "12345", "--uninstall", "a b c d e f", "x&calc"} {
		if _, err := ConnectArgs("123456789", "password", bad); err == nil {
			t.Fatalf("accepted password %q", bad)
		}
	}
	if _, err := ConnectArgs("123456789", "unattended;cmd", "ab3kx9mq"); err == nil {
		t.Fatal("accepted unknown mode")
	}
}

func TestNewPasswordIsValid(t *testing.T) {
	if p := NewPassword(); len(p) != 8 || CheckPassword(p) != nil || p == NewPassword() {
		t.Fatalf("bad password %q", p)
	}
}

func writeZip(t *testing.T, p string, files map[string]string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestMissingOrWrongComponentIsRejected(t *testing.T) {
	dir := t.TempDir()
	if err := Verify(dir); !os.IsNotExist(err) {
		t.Fatalf("missing component: %v", err)
	}
	p := filepath.Join(dir, "pkg.zip")
	writeZip(t, p, map[string]string{ZipExe: "MZ fake", "librustdesk.dll": "fake"})
	if err := VerifyZip(p); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("wrong package accepted: %v", err)
	}
	if err := Import(filepath.Join(dir, "x"), p); err == nil {
		t.Fatal("wrong offline package accepted")
	}
	if _, err := os.Stat(Home(filepath.Join(dir, "x"))); !os.IsNotExist(err) {
		t.Fatal("rejected package was unpacked")
	}
}

func TestUnpackRejectsPathEscape(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"../evil.exe", "/abs.exe", "a/../../evil.exe", `..\evil.exe`, "C:/evil.exe"} {
		p := filepath.Join(dir, "bad.zip")
		writeZip(t, p, map[string]string{bad: "x", ZipExe: "x", "librustdesk.dll": "x"})
		if err := unpack(dir, p); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "bad.zip" {
			t.Fatalf("left %s behind", e.Name())
		}
	}
}

func TestUnpackRequiresWindowsProgram(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "pkg.zip")
	writeZip(t, p, map[string]string{ZipExe: "not a PE", "librustdesk.dll": "x"})
	if err := unpack(dir, p); err == nil {
		t.Fatal("non-PE program accepted")
	}
	writeZip(t, p, map[string]string{ZipExe: "x"})
	if err := unpack(dir, p); err == nil || !strings.Contains(err.Error(), "librustdesk.dll") {
		t.Fatalf("missing library accepted: %v", err)
	}
	if _, err := os.Stat(Home(dir)); !os.IsNotExist(err) {
		t.Fatal("failed unpack left a component")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadUsesPanelOnlyAndChecksHash(t *testing.T) {
	dir := t.TempDir()
	var urls []string
	in := Installer{HTTP: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		if req.Header.Get("Authorization") != "" {
			t.Fatal("panel credentials leaked to component download")
		}
		body := "not the package"
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}}
	err := in.Install(context.Background(), dir, "https://panel.example/")
	if err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("invalid package accepted: %v", err)
	}
	if !reflect.DeepEqual(urls, []string{"https://panel.example/downloads/" + ZipName}) {
		t.Fatalf("unexpected sources: %v", urls)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("download left files: %v", entries)
	}
}

func TestDownloadRefusesInsecurePanelAndCancel(t *testing.T) {
	called := false
	in := Installer{HTTP: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, errors.New("offline")
	})}}
	if err := in.Install(context.Background(), t.TempDir(), "http://panel.example"); err == nil || called {
		t.Fatalf("insecure panel used: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := in.Install(ctx, t.TempDir(), "https://panel.example"); err == nil {
		t.Fatal("cancelled download succeeded")
	}
}

func TestDownloadRejectsOversizedResponse(t *testing.T) {
	in := Installer{HTTP: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: maxZip + 1, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})}}
	if err := in.Install(context.Background(), t.TempDir(), "https://panel.example"); err == nil {
		t.Fatal("oversized response was accepted")
	}
}

func TestPinnedPackageMetadata(t *testing.T) {
	b, err := hex.DecodeString(ZipSHA256)
	if err != nil || len(b) != 32 {
		t.Fatal("invalid pinned digest")
	}
	if !strings.Contains(ZipName, Version) || !strings.Contains(ZipName, Build) || !strings.HasPrefix(ZipName, AppName) {
		t.Fatal("version, build and package name disagree")
	}
}

func TestLegacyAndUserLeftovers(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"rustdesk-1.5.0-x86_64.exe", "rustdesk-host=zero.kj1001.top,key=abc=,.exe", "keep.txt"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0600)
	}
	got := LegacyFiles(dir)
	if len(got) != 2 {
		t.Fatalf("legacy files: %v", got)
	}
	for _, p := range got {
		if strings.HasSuffix(p, "keep.txt") {
			t.Fatal("unrelated file selected")
		}
	}
	l := userLeftovers(`C:\Users\a\AppData\Roaming`, `C:\Users\a\AppData\Local`)
	if len(l) != 2 || !strings.HasSuffix(l[0], "rustdesk") || !strings.HasSuffix(l[1], "RustDesk") {
		t.Fatalf("leftovers: %v", l)
	}
	if len(userLeftovers("", "")) != 0 {
		t.Fatal("empty env must not select paths")
	}
	if Cleaned(dir) {
		t.Fatal("not cleaned yet")
	}
	if err := markCleaned(dir); err != nil || !Cleaned(dir) {
		t.Fatal("marker not recorded")
	}
}

func TestUpgradeLayoutRenamesOldProgram(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(Home(dir), 0700)
	os.WriteFile(filepath.Join(Home(dir), ZipExe), []byte("exe"), 0600)
	b, _ := json.Marshal(manifest{Zip: ZipSHA256, Files: map[string]string{ZipExe: "sum", "librustdesk.dll": "dll"}})
	os.WriteFile(filepath.Join(Home(dir), manifestName), b, 0600)
	upgradeLayout(dir)
	if _, err := os.Stat(ExePath(dir)); err != nil {
		t.Fatal("program not renamed")
	}
	b, _ = os.ReadFile(filepath.Join(Home(dir), manifestName))
	var m manifest
	json.Unmarshal(b, &m)
	if m.Files[ExeName] != "sum" || m.Files[ZipExe] != "" {
		t.Fatalf("manifest not moved: %v", m.Files)
	}
}
