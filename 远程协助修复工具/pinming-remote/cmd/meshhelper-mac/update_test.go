package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func bytesClient(body []byte) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header), ContentLength: int64(len(body)), Request: r}, nil
	})}
}
func validManifest() releaseManifest {
	return releaseManifest{Version: "0.1.3", Channel: "beta", Platform: "darwin", Arch: "arm64", URL: updateBase + "release.zip", Size: 123, SHA256: strings.Repeat("a", 64)}
}

func TestSignedManifestRejectsTamperingAndUnsupportedPackages(t *testing.T) {
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []string{"valid", "tampered", "wrong-key", "wrong-platform", "wrong-arch", "foreign-url", "http-url", "large", "bad-version"} {
		t.Run(tc, func(t *testing.T) {
			m := validManifest()
			switch tc {
			case "wrong-platform":
				m.Platform = "windows"
			case "wrong-arch":
				m.Arch = "amd64"
			case "foreign-url":
				m.URL = "https://evil.example/release.zip"
			case "http-url":
				m.URL = "http://zero.kj1001.top/downloads/xtmesh-mac/release.zip"
			case "large":
				m.Size = maxUpdateSize + 1
			case "bad-version":
				m.Version = "0.1.3;command"
			}
			raw, _ := json.Marshal(m)
			sig := ed25519.Sign(key, raw)
			if tc == "tampered" {
				raw = bytes.ReplaceAll(raw, []byte("0.1.3"), []byte("9.9.9"))
			}
			verify := pub
			if tc == "wrong-key" {
				verify, _, _ = ed25519.GenerateKey(rand.Reader)
			}
			body, _ := json.Marshal(map[string]string{"payload": base64.StdEncoding.EncodeToString(raw), "signature": base64.StdEncoding.EncodeToString(sig)})
			got, e := checkRelease(context.Background(), bytesClient(body), updateBase, verify)
			if tc == "valid" {
				if e != nil || got.Version != "0.1.3" {
					t.Fatal(got, e)
				}
			} else if e == nil {
				t.Fatal("untrusted manifest accepted")
			}
		})
	}
}

func TestUpdaterDoesNotFollowUntrustedRedirects(t *testing.T) {
	c := updateHTTPClient(updateBase)
	for _, address := range []string{"https://evil.example/release.zip", "http://zero.kj1001.top/downloads/xtmesh-mac/release.zip", panel + "/downloads/xtmesh-mac/../other.zip", panel + "/downloads/xtmesh-mac/%2e%2e/other.zip", "https://user:pass@zero.kj1001.top/downloads/xtmesh-mac/a.zip"} {
		u, _ := url.Parse(address)
		if e := c.CheckRedirect(&http.Request{URL: u}, nil); e == nil {
			t.Fatal("unsafe redirect", address)
		}
	}
	u, _ := url.Parse(updateBase + "release.zip")
	if e := c.CheckRedirect(&http.Request{URL: u}, nil); e != nil {
		t.Fatal(e)
	}
	for _, v := range [][3]string{{"0.1.10", "0.1.9", "1"}, {"0.1.2", "0.1.3", "-1"}, {"1.0.0", "1.0.0", "0"}} {
		got, e := compareRelease(v[0], v[1])
		if e != nil || strings.TrimSpace(v[2]) != map[int]string{-1: "-1", 0: "0", 1: "1"}[got] {
			t.Fatal(v, got, e)
		}
	}
	if _, e := compareRelease("01.2.3", "0.1.2"); e == nil {
		t.Fatal("ambiguous version accepted")
	}
}

func TestDownloadHashAndSizeFailuresRemovePartialPackage(t *testing.T) {
	data := []byte("a verified archive")
	sum := sha256.Sum256(data)
	for _, name := range []string{"valid", "bad-hash", "short", "long"} {
		t.Run(name, func(t *testing.T) {
			m := validManifest()
			m.Size = int64(len(data))
			m.SHA256 = hex.EncodeToString(sum[:])
			body := append([]byte(nil), data...)
			switch name {
			case "bad-hash":
				body[0] ^= 1
			case "short":
				body = body[:len(body)-1]
			case "long":
				body = append(body, 0)
			}
			file := filepath.Join(t.TempDir(), "release.zip")
			e := downloadRelease(context.Background(), bytesClient(body), m, file, nil)
			if name == "valid" {
				if e != nil {
					t.Fatal(e)
				}
			} else {
				if e == nil {
					t.Fatal("corrupt file accepted")
				}
				if _, e = os.Stat(file); !os.IsNotExist(e) {
					t.Fatal("failed download left executable material")
				}
			}
		})
	}
}

func plistFixture(version string) []byte {
	return []byte(`<?xml version="1.0"?><plist><dict><key>CFBundleIdentifier</key><string>com.xt.meshmac.ui</string><key>CFBundleExecutable</key><string>XTMeshHelperMac</string><key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`)
}
func appFixture(t *testing.T, path, version string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Join(path, "Contents", "MacOS"), 0755); e != nil {
		t.Fatal(e)
	}
	_ = os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), plistFixture(version), 0600)
	_ = os.WriteFile(appExecutable(path), []byte("\xcf\xfa\xed\xfe\x0c\x00\x00\x01test"), 0755)
}

func TestArchiveExtractionRejectsTraversalLinksAndWrongVersion(t *testing.T) {
	for _, tc := range []string{"valid", "traversal", "symlink", "version", "arch", "duplicate", "roots"} {
		t.Run(tc, func(t *testing.T) {
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			add := func(name string, b []byte) {
				w, e := z.Create(name)
				if e != nil {
					t.Fatal(e)
				}
				_, _ = w.Write(b)
			}
			base := "release/XT组网助手.app/Contents/"
			v := "0.1.3"
			if tc == "version" {
				v = "0.1.0"
			}
			add(base+"Info.plist", plistFixture(v))
			binary := []byte("\xcf\xfa\xed\xfe\x0c\x00\x00\x01bin")
			if tc == "arch" {
				binary = []byte("windows exe")
			}
			add(base+"MacOS/XTMeshHelperMac", binary)
			switch tc {
			case "traversal":
				add("../escape", []byte("bad"))
			case "symlink":
				h := &zip.FileHeader{Name: "release/link"}
				h.SetMode(os.ModeSymlink | 0755)
				w, _ := z.CreateHeader(h)
				_, _ = w.Write([]byte("/tmp"))
			case "duplicate":
				add(base+"Info.plist", plistFixture(v))
			case "roots":
				add("other/file", []byte("bad"))
			}
			_ = z.Close()
			dir := t.TempDir()
			file := filepath.Join(dir, "a.zip")
			_ = os.WriteFile(file, buf.Bytes(), 0600)
			app, e := extractRelease(file, filepath.Join(dir, "extract"), "0.1.3")
			if tc == "valid" {
				if e != nil {
					t.Fatal(e)
				}
				if e = verifyApp(app, "0.1.3"); e != nil {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("unsafe archive accepted")
			}
			if _, e = os.Stat(filepath.Join(dir, "escape")); !os.IsNotExist(e) {
				t.Fatal("wrote outside extraction directory")
			}
		})
	}
}

func TestApplicationReplacementCanRestorePreviousBundle(t *testing.T) {
	old := command
	defer func() { command = old }()
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if filepath.Base(bin) == "XTMeshHelperMac" {
			return "XTMeshHelper Mac 0.1.3 darwin/arm64", nil
		}
		return "", nil
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "source.app")
	apps := filepath.Join(dir, "Applications")
	target := filepath.Join(apps, "XT组网助手.app")
	appFixture(t, src, "0.1.3")
	appFixture(t, target, "0.1.2")
	swap, e := prepareUserApp(src, apps, "0.1.3")
	if e != nil {
		t.Fatal(e)
	}
	if e = verifyApp(target, "0.1.3"); e != nil {
		t.Fatal(e)
	}
	if e = swap.rollback(); e != nil {
		t.Fatal(e)
	}
	if e = verifyApp(target, "0.1.2"); e != nil {
		t.Fatal("old app not restored", e)
	}
	command = func(time.Duration, string, ...string) (string, error) { return "", errors.New("sign rejected") }
	if _, e = prepareUserApp(src, apps, "0.1.3"); e == nil {
		t.Fatal("signature failure accepted")
	}
	if e = verifyApp(target, "0.1.2"); e != nil {
		t.Fatal("signature failure changed old app")
	}
}

func TestFormalApplicationRequiresLauncherAndDeveloperID(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, updateAppName)
	appFixture(t, app, "0.1.6")
	info := strings.ReplaceAll(string(plistFixture("0.1.6")), "XTMeshHelperMac", "XTLauncher")
	info = strings.Replace(info, "</dict>", "<key>CFBundleVersion</key><string>0.1.6</string></dict>", 1)
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(info), 0644); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(app, "Contents", "MacOS", "XTLauncher")
	if err := verifyApp(app, "0.1.6"); err == nil {
		t.Fatal("accepted application with missing launcher")
	}
	if err := os.WriteFile(launcher, []byte("\xcf\xfa\xed\xfe\x0c\x00\x00\x01test"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := verifyApp(app, "0.1.6"); err != nil {
		t.Fatal(err)
	}
	original := command
	t.Cleanup(func() { command = original })
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if bin != "/usr/bin/codesign" || args[0] != "--verify" || !strings.Contains(strings.Join(args, " "), "66V43K97HH") {
			t.Fatalf("unexpected command after Developer ID verification failed: %s %v", bin, args)
		}
		return "", errors.New("invalid Developer ID")
	}
	if _, err := prepareUserApp(app, filepath.Join(dir, "Applications"), "0.1.6"); err == nil {
		t.Fatal("accepted an invalid formal signature")
	}
}

func TestNotarizedArchiveOnMac(t *testing.T) {
	archive := os.Getenv("XT_MESH_TEST_NOTARIZED_ARCHIVE")
	if archive == "" {
		t.Skip("set XT_MESH_TEST_NOTARIZED_ARCHIVE to test the original formal ZIP on macOS")
	}
	version := os.Getenv("XT_MESH_TEST_ARCHIVE_VERSION")
	dir := t.TempDir()
	app, err := extractRelease(archive, filepath.Join(dir, "extracted"), version)
	if err != nil {
		t.Fatal(err)
	}
	apps := filepath.Join(dir, "Applications")
	target := filepath.Join(apps, updateAppName)
	appFixture(t, target, "0.1.0")
	swap, err := prepareUserApp(app, apps, version)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := command(15*time.Second, "/usr/bin/xcrun", "stapler", "validate", swap.target); err != nil {
		t.Fatalf("stapled ticket did not survive staging: %s %v", out, err)
	}
	if info, err := os.Stat(filepath.Join(swap.target, "Contents", "MacOS", "XTLauncher")); err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("launcher is not executable: %v %v", info, err)
	}
	if err := swap.rollback(); err != nil {
		t.Fatal(err)
	}
	if err := verifyApp(target, "0.1.0"); err != nil {
		t.Fatalf("failed to restore prior application: %v", err)
	}
}

func TestLegacyBootstrapNeverStopsRootHelperOrUnrelatedProcess(t *testing.T) {
	if !ownedUIProcess(" 501 /Users/test/XT tools/XT组网助手.app/Contents/MacOS/XTMeshHelperMac", 501) {
		t.Fatal("own UI rejected")
	}
	for _, line := range []string{"0 /Library/Application Support/XTMeshMac/XTMeshHelperMac", "502 /Users/other/XTMeshHelperMac", "501 /usr/bin/other", "501 /tmp/XTMeshHelperMac-evil"} {
		if ownedUIProcess(line, 501) {
			t.Fatal("unrelated process accepted", line)
		}
	}
}

func TestCachedUIAddressPreservesPortAndSessionButRejectsUntrustedHosts(t *testing.T) {
	dir := t.TempDir()
	nonce := strings.Repeat("b", 64)
	for _, tc := range []struct {
		address string
		valid   bool
	}{
		{"http://127.0.0.1:52229/#" + nonce, true},
		{"http://evil.example:52229/#" + nonce, false},
		{"http://user@127.0.0.1:52229/#" + nonce, false},
		{"http://127.0.0.1:80/#" + nonce, false},
		{"http://127.0.0.1:52229/?x=y#" + nonce, false},
		{"http://127.0.0.1:52229/#short", false},
	} {
		_ = os.WriteFile(filepath.Join(dir, "ui.url"), []byte(tc.address), 0600)
		cfg, ok := cachedUIConfig(dir)
		if ok != tc.valid {
			t.Fatal(tc.address, ok)
		}
		if ok && (cfg.Host != "127.0.0.1:52229" || cfg.Token != nonce) {
			t.Fatal("cached port or token changed")
		}
	}
}
