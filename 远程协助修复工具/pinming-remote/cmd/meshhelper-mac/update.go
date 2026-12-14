package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Release builds use the production base. Integration builds can set this at link time.
var updateBase = panel + "/downloads/xtmesh-mac/"

const updateManifestName = "update-signed.json"
const updatePublicKey = "LItbneWQfd6qy5+Zj4mVUxzflIzc1EjOpi+6lB9nKw4="
const maxUpdateSize = 150 << 20
const updateAppName = "XT组网助手.app"

type releaseManifest struct {
	Version  string `json:"version"`
	Channel  string `json:"channel"`
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Notes    string `json:"notes"`
}

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func compareRelease(a, b string) (int, error) {
	if !releaseVersion.MatchString(a) || !releaseVersion.MatchString(b) {
		return 0, errors.New("版本号无效")
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		ai, _ := strconv.Atoi(x[i])
		bi, _ := strconv.Atoi(y[i])
		if ai > bi {
			return 1, nil
		}
		if ai < bi {
			return -1, nil
		}
	}
	return 0, nil
}

func permittedUpdateURL(raw, base string) bool {
	u, e := url.Parse(raw)
	b, be := url.Parse(base)
	if e != nil || be != nil {
		return false
	}
	return u.Scheme == "https" && u.Host == b.Host && u.User == nil && u.Fragment == "" && u.RawQuery == "" && u.RawPath == "" && strings.HasPrefix(u.Path, b.Path) && path.Clean(u.Path) == u.Path
}

func updateHTTPClient(base string) *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !permittedUpdateURL(r.URL.String(), base) {
			return errors.New("更新服务器返回了不受信任的跳转")
		}
		return nil
	}}
}

func fetchSmall(ctx context.Context, c *http.Client, address string, limit int64) ([]byte, error) {
	r, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, e
	}
	r.Header.Set("User-Agent", "XTMeshHelperMac/"+AppVersion)
	res, e := c.Do(r)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("更新服务器返回 HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e == nil && int64(len(b)) > limit {
		e = errors.New("更新清单过大")
	}
	return b, e
}

func checkRelease(ctx context.Context, c *http.Client, base string, key ed25519.PublicKey) (releaseManifest, error) {
	var m releaseManifest
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	envelope, e := fetchSmall(ctx, c, base+updateManifestName, 65536)
	if e != nil {
		return m, e
	}
	var signed struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if e = json.Unmarshal(envelope, &signed); e != nil {
		return m, e
	}
	raw, e := base64.StdEncoding.DecodeString(signed.Payload)
	if e != nil {
		return m, e
	}
	sig, e := base64.StdEncoding.DecodeString(signed.Signature)
	if e != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, raw, sig) {
		return m, errors.New("更新清单签名校验失败，未下载或执行更新")
	}
	if e = json.Unmarshal(raw, &m); e != nil {
		return m, e
	}
	if !releaseVersion.MatchString(m.Version) || m.Platform != "darwin" || m.Arch != "arm64" || m.Channel != "beta" || m.Size <= 0 || m.Size > maxUpdateSize || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(m.SHA256) || !permittedUpdateURL(m.URL, base) || !strings.HasSuffix(m.URL, ".zip") {
		return m, errors.New("更新清单的平台、文件或版本信息不正确")
	}
	return m, nil
}

func downloadRelease(ctx context.Context, c *http.Client, m releaseManifest, dest string, progress func(int64, int64)) error {
	f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	good := false
	defer func() {
		_ = f.Close()
		if !good {
			_ = os.Remove(dest)
		}
	}()
	r, e := http.NewRequestWithContext(ctx, "GET", m.URL, nil)
	if e != nil {
		return e
	}
	res, e := c.Do(r)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("更新包下载返回 HTTP %d", res.StatusCode)
	}
	if res.ContentLength >= 0 && res.ContentLength != m.Size {
		return errors.New("更新包长度与已签名清单不一致")
	}
	h := sha256.New()
	reader := io.LimitReader(res.Body, m.Size+1)
	buf := make([]byte, 64<<10)
	var total int64
	for {
		n, re := reader.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > m.Size {
				return errors.New("更新包超过声明大小")
			}
			if _, e = f.Write(buf[:n]); e != nil {
				return e
			}
			_, _ = h.Write(buf[:n])
			if progress != nil {
				progress(total, m.Size)
			}
		}
		if re == io.EOF {
			break
		}
		if re != nil {
			return re
		}
	}
	if total != m.Size || hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return errors.New("更新包 SHA-256 校验失败，保留当前版本")
	}
	if e = f.Close(); e != nil {
		return e
	}
	good = true
	return nil
}

func plistStrings(data []byte) (map[string]string, error) {
	d := xml.NewDecoder(strings.NewReader(string(data)))
	out := map[string]string{}
	key := ""
	for {
		tok, e := d.Token()
		if e == io.EOF {
			return out, nil
		}
		if e != nil {
			return nil, e
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "key" {
			if e = d.DecodeElement(&key, &start); e != nil {
				return nil, e
			}
		} else if start.Name.Local == "string" && key != "" {
			var value string
			if e = d.DecodeElement(&value, &start); e != nil {
				return nil, e
			}
			if _, exists := out[key]; exists {
				return nil, errors.New("应用属性包含重复字段")
			}
			out[key] = value
			key = ""
		} else if start.Name.Local != "plist" && start.Name.Local != "dict" {
			key = ""
		}
	}
}

func updateExecutable(app, version string) (string, error) {
	b, e := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if e != nil {
		return "", e
	}
	p, e := plistStrings(b)
	if e != nil {
		return "", e
	}
	exe := p["CFBundleExecutable"]
	if p["CFBundleIdentifier"] != "com.xt.meshmac.ui" || p["CFBundleShortVersionString"] != version ||
		(exe != "XTMeshHelperMac" && exe != "XTLauncher") || (exe == "XTLauncher" && p["CFBundleVersion"] != version) {
		return "", errors.New("应用身份或版本与已签名清单不符")
	}
	return exe, nil
}

func verifyApp(app, version string) error {
	exe, e := updateExecutable(app, version)
	if e != nil {
		return e
	}
	if e = verifyArm64(appExecutable(app)); e != nil {
		return e
	}
	if exe == "XTLauncher" {
		return verifyArm64(filepath.Join(app, "Contents", "MacOS", exe))
	}
	return nil
}

func verifyArm64(binary string) error {
	f, e := os.Open(binary)
	if e != nil {
		return e
	}
	defer f.Close()
	h := make([]byte, 8)
	if _, e = io.ReadFull(f, h); e != nil {
		return e
	}
	if string(h) != "\xcf\xfa\xed\xfe\x0c\x00\x00\x01" {
		return errors.New("更新包不是 Apple 芯片 Mac 程序")
	}
	return nil
}

func appFileMode(name string) os.FileMode {
	switch name {
	case "Contents/MacOS/XTMeshHelperMac", "Contents/MacOS/XTLauncher":
		return 0755
	default:
		return 0644
	}
}

func extractRelease(archive, dest, version string) (string, error) {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return "", e
	}
	defer z.Close()
	if len(z.File) > 256 {
		return "", errors.New("更新包文件数量异常")
	}
	root := ""
	var expanded uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || path.IsAbs(name) || strings.Contains(name, `\`) || path.Clean(name) != name || strings.HasPrefix(name, "../") {
			return "", errors.New("更新包包含不安全路径")
		}
		base := strings.SplitN(name, "/", 2)[0]
		if root == "" {
			root = base
		}
		if root != base {
			return "", errors.New("更新包包含多个根目录")
		}
		if f.Mode()&os.ModeSymlink != 0 || (!f.Mode().IsRegular() && !f.FileInfo().IsDir()) {
			return "", errors.New("更新包包含链接或特殊文件")
		}
		if f.UncompressedSize64 > 250<<20-expanded {
			return "", errors.New("更新包解压体积异常")
		}
		expanded += f.UncompressedSize64
	}
	appRoot := root
	if root != updateAppName {
		appRoot = path.Join(root, updateAppName)
	}
	seen := map[string]bool{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if seen[name] {
			return "", errors.New("更新包含重复路径")
		}
		seen[name] = true
		if name != appRoot && !strings.HasPrefix(name, appRoot+"/") {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if e = os.MkdirAll(target, 0755); e != nil {
				return "", e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
			return "", e
		}
		mode := appFileMode(strings.TrimPrefix(name, appRoot+"/"))
		out, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if e != nil {
			return "", e
		}
		in, e := f.Open()
		if e != nil {
			_ = out.Close()
			return "", e
		}
		_, e = io.Copy(out, io.LimitReader(in, 250<<20))
		_ = in.Close()
		ce := out.Close()
		if e == nil {
			e = ce
		}
		if e != nil {
			return "", e
		}
	}
	app := filepath.Join(dest, filepath.FromSlash(appRoot))
	if e = verifyApp(app, version); e != nil {
		return "", e
	}
	return app, nil
}
