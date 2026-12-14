// Package remoteassist manages the Pinming build of RustDesk (PinmingRemote).
// Screen capture, authentication, consent, transport and session termination
// belong to RustDesk; this package never invents an authenticated session state.
//
// The build comes from https://github.com/ma992211320/rustdesk (branch pinming):
// official 1.5.0 source with APP_NAME "PinmingRemote" and the self-hosted
// ID/relay server and key compiled in. The separate app name gives it its own
// config folder, IPC pipe and service, so an official RustDesk on the same PC
// can no longer take over the device registration.
package remoteassist

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const Version = "1.5.0"

// pm2: when requesting consent the viewer waits for the recipient instead of
// asking for a password (patched in the fork's workflow).
const Build = "pm2"
const AppName = "PinmingRemote"
const ZipName = AppName + "-" + Version + "-" + Build + "-x64.zip"

// ZipSHA256 pins the package published in the panel's downloads folder.
const ZipSHA256 = "00900f0edfd2376b232f452de8eaa2337b27e605697f70ae156989c5639edada"

// ZipExe is the program's name inside the package. RustDesk's installer copies
// the folder as is but registers the service and decides "installed" by
// <APP_NAME>.exe, so unpack renames it to ExeName.
const ZipExe = "rustdesk.exe"
const ExeName = AppName + ".exe"
const SourceURL = "https://github.com/ma992211320/rustdesk/tree/pinming"

// Self-hosted ID/relay server (rustdesk-server on the panel host). Compiled
// into the build; kept here for display and for tests.
const ServerHost = "zero.kj1001.top"

const maxZip int64 = 256 << 20
const maxUnpacked int64 = 768 << 20
const manifestName = ".pinming-manifest.json"

// Files whose digests are recorded at unpack time and checked before launch.
var critical = []string{ExeName, "librustdesk.dll"}

var digits = regexp.MustCompile(`^[0-9]{6,16}$`)

// NormalizeID accepts copied numeric IDs with presentation spaces. Reject URLs,
// command switches and IP addresses so the ID field cannot select another mode.
func NormalizeID(raw string) (string, error) {
	id := strings.NewReplacer(" ", "", " ", "", " ", "").Replace(strings.TrimSpace(raw))
	if !digits.MatchString(id) {
		return "", errors.New("请输入对方远程协助窗口中的 6 至 16 位数字设备码，不是激活码或 ZeroTier ID")
	}
	return id, nil
}

// ParseDeviceIDOutput accepts one unambiguous numeric ID among engine status lines.
func ParseDeviceIDOutput(output string) (string, error) {
	var found string
	for _, line := range strings.Split(output, "\n") {
		id, err := NormalizeID(strings.TrimSpace(line))
		if err != nil {
			continue
		}
		if found != "" && found != id {
			return "", errors.New("引擎返回了不一致的设备 ID")
		}
		found = id
	}
	if found == "" {
		return "", errors.New("设备 ID 尚未就绪，请稍后刷新")
	}
	return found, nil
}

func ConnectArgs(raw, mode, password string) ([]string, error) {
	id, err := NormalizeID(raw)
	if err != nil {
		return nil, err
	}
	switch mode {
	case "consent":
		// The recipient accepts in RustDesk's connection manager prompt.
		return []string{"--connect", id}, nil
	case "password":
		// The password typed in the assist window is handed to RustDesk so its
		// viewer logs in without a second prompt. It is not stored here.
		if err := CheckPassword(password); err != nil {
			return nil, errors.New("请输入对方远程协助页面显示的连接密码")
		}
		return []string{"--connect", id, "--password", password}, nil
	}
	return nil, errors.New("请选择密码连接或申请授权")
}

// Home is the unpacked component folder; ExePath the program inside it.
func Home(dir string) string    { return filepath.Join(dir, AppName+"-"+Version+"-"+Build) }
func ExePath(dir string) string { return filepath.Join(Home(dir), ExeName) }

// LegacyFiles are what earlier versions kept in dir: the official portable exe
// and its server-configured copy.
func LegacyFiles(dir string) []string {
	out := []string{filepath.Join(dir, "rustdesk-1.5.0-x86_64.exe")}
	if m, _ := filepath.Glob(filepath.Join(dir, "rustdesk-host=*.exe")); len(m) > 0 {
		out = append(out, m...)
	}
	return out
}

type manifest struct {
	Zip   string            `json:"zip"`
	Files map[string]string `json:"files"`
}

// Verify checks the unpacked component against the digests recorded when the
// pinned package was unpacked.
func Verify(dir string) error {
	upgradeLayout(dir)
	b, err := os.ReadFile(filepath.Join(Home(dir), manifestName))
	if err != nil {
		return err
	}
	var m manifest
	if json.Unmarshal(b, &m) != nil || m.Zip != ZipSHA256 {
		return errors.New("远程组件版本不符，请重新准备组件")
	}
	for _, name := range critical {
		got, err := fileSHA(filepath.Join(Home(dir), name))
		if err != nil || got != m.Files[name] {
			return errors.New("远程组件文件校验失败，请重新准备组件")
		}
	}
	return verifyPE(ExePath(dir))
}

// upgradeLayout renames the program of a component unpacked by CS3.2.0/3.2.1,
// which kept the package's rustdesk.exe name, and moves its recorded digest.
func upgradeLayout(dir string) {
	if _, err := os.Stat(ExePath(dir)); err == nil {
		return
	}
	mp := filepath.Join(Home(dir), manifestName)
	b, err := os.ReadFile(mp)
	if err != nil {
		return
	}
	var m manifest
	if json.Unmarshal(b, &m) != nil || m.Files[ZipExe] == "" {
		return
	}
	if os.Rename(filepath.Join(Home(dir), ZipExe), ExePath(dir)) != nil {
		return
	}
	m.Files[ExeName] = m.Files[ZipExe]
	delete(m.Files, ZipExe)
	b, _ = json.Marshal(m)
	os.WriteFile(mp, b, 0600)
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyZip checks a downloaded or imported package against the pinned digest.
func VerifyZip(p string) error {
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxZip {
		return errors.New("远程组件包大小或类型异常")
	}
	got, err := fileSHA(p)
	if err != nil {
		return err
	}
	if got != ZipSHA256 {
		return errors.New("远程组件包 SHA256 校验失败，请重新准备组件")
	}
	return nil
}

func verifyPE(p string) error {
	f, err := pe.Open(p)
	if err != nil {
		return errors.New("远程组件不是有效的 Windows 程序")
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("远程组件必须为 Windows x64 版本")
	}
	return nil
}

// Installer downloads the package from the panel, verifies and unpacks it.
// An interrupted or corrupt download never replaces a working component.
type Installer struct {
	HTTP     *http.Client
	Progress func(done, total int64)
}

func (in Installer) Install(ctx context.Context, dir, panelBase string) error {
	if Verify(dir) == nil {
		return nil
	}
	u, err := url.Parse(panelBase)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("面板地址无效，无法下载远程组件")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	source := strings.TrimRight(panelBase, "/") + "/downloads/" + ZipName
	tmp, err := in.download(ctx, dir, source)
	if err != nil {
		return fmt.Errorf("下载远程组件失败：%w", err)
	}
	defer os.Remove(tmp)
	if err := VerifyZip(tmp); err != nil {
		return err
	}
	return unpack(dir, tmp)
}

func (in Installer) download(ctx context.Context, dir, source string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", source, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "PinmingRemoteAssistBeta/desktop-component")
	hc := in.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 || req.URL.Scheme != "https" || req.URL.User != nil {
				return errors.New("远程组件下载重定向无效")
			}
			return nil
		}}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载服务返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxZip {
		return "", errors.New("远程组件超过大小限制")
	}
	f, err := os.CreateTemp(dir, ".component-*.part")
	if err != nil {
		return "", err
	}
	reader := &progressReader{reader: io.LimitReader(resp.Body, maxZip+1), total: resp.ContentLength, onProgress: in.Progress}
	n, err := io.Copy(f, reader)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && (n > maxZip || (resp.ContentLength >= 0 && n != resp.ContentLength)) {
		err = errors.New("远程组件下载不完整或超过大小限制")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Import unpacks a package the user copied in by hand (same pinned digest).
func Import(dir, source string) error {
	if err := VerifyZip(source); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return unpack(dir, source)
}

// unpack extracts into a staging folder, records digests, then swaps it in.
func unpack(dir, zipPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return errors.New("远程组件包无法解压")
	}
	defer zr.Close()
	stage, err := os.MkdirTemp(dir, ".unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var total int64
	for _, f := range zr.File {
		name := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if name == "." || strings.HasPrefix(name, "../") || name == ".." || path.IsAbs(name) || strings.Contains(name, ":") {
			return errors.New("远程组件包含非法路径")
		}
		dst := filepath.Join(stage, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		n, err := extractFile(f, dst, maxUnpacked-total)
		if err != nil {
			return err
		}
		total += n
	}
	if err := os.Rename(filepath.Join(stage, ZipExe), filepath.Join(stage, ExeName)); err != nil {
		return fmt.Errorf("远程组件包缺少 %s", ZipExe)
	}
	m := manifest{Zip: ZipSHA256, Files: map[string]string{}}
	for _, name := range critical {
		sum, err := fileSHA(filepath.Join(stage, name))
		if err != nil {
			return fmt.Errorf("远程组件包缺少 %s", name)
		}
		m.Files[name] = sum
	}
	if err := verifyPE(filepath.Join(stage, ExeName)); err != nil {
		return err
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(stage, manifestName), b, 0600); err != nil {
		return err
	}
	if err := os.RemoveAll(Home(dir)); err != nil {
		return errors.New("旧的远程组件正在运行，请先退出远程窗口后重试")
	}
	if err := os.Rename(stage, Home(dir)); err != nil {
		return err
	}
	// Earlier builds unpacked next to it; a running one is skipped.
	if old, _ := filepath.Glob(filepath.Join(dir, AppName+"-*")); len(old) > 0 {
		for _, o := range old {
			if o != Home(dir) {
				os.RemoveAll(o)
			}
		}
	}
	return nil
}

func extractFile(f *zip.File, dst string, budget int64) (int64, error) {
	if int64(f.UncompressedSize64) > budget {
		return 0, errors.New("远程组件解压后超过大小限制")
	}
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, io.LimitReader(r, budget+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > budget {
		err = errors.New("远程组件解压后超过大小限制")
	}
	return n, err
}

type progressReader struct {
	reader     io.Reader
	done       int64
	total      int64
	last       time.Time
	onProgress func(int64, int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.reader.Read(b)
	p.done += int64(n)
	if p.onProgress != nil && (time.Since(p.last) >= 150*time.Millisecond || err == io.EOF) {
		p.last = time.Now()
		p.onProgress(p.done, p.total)
	}
	return n, err
}

// PrepareManagedPackage retains the pinned archive so the elevated installer
// can verify it independently instead of trusting a user-writable manifest.
func (in Installer) PrepareManagedPackage(ctx context.Context, dir, panelBase string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, ZipName)
	if VerifyZip(target) == nil {
		return target, nil
	}
	u, err := url.Parse(panelBase)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("组件下载地址无效")
	}
	tmp, err := in.download(ctx, dir, strings.TrimRight(panelBase, "/")+"/downloads/"+ZipName)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if err = VerifyZip(tmp); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, target); err != nil {
		return "", err
	}
	return target, nil
}
