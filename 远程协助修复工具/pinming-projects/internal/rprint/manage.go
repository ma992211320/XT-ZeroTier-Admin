package rprint

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PSQuote 把字符串包成 PowerShell 单引号字面量。
func PSQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ErrDriverArch 两边系统位数不同，驱动拷过来也用不了。
var ErrDriverArch = errors.New("两边电脑的系统位数不同，驱动不能通用")

// LocalPortName 远程打印机在本机的端口名。
func LocalPortName(port int) string { return fmt.Sprintf("%s%d", LocalPortPrefix, port) }

// DownloadDriver 从共享端取驱动包。系统自带驱动返回 ("", nil)，按名字装即可。
// 返回解压后的 INF 完整路径。
func DownloadDriver(addr string, port int, key, printer, destRoot string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, HostURL(addr, port, "/v1/driver?printer="+url.QueryEscape(printer)), nil)
	if err != nil {
		return "", err
	}
	if key != "" {
		req.Header.Set(HeaderKey, key)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Minute}).Do(req)
	if err != nil {
		return "", fmt.Errorf("下载驱动失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("下载驱动失败: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if resp.StatusCode == http.StatusNoContent {
		return "", nil // 系统自带驱动，本机按名字装自己架构的那份
	}
	// 32 位和 64 位的驱动包不能通用（比如打印机接在 32 位 Win7 上，这边是 64 位 Win10）
	if env := resp.Header.Get(HeaderEnv); env != "" && !strings.EqualFold(env, LocalDriverEnv()) {
		return "", fmt.Errorf("%w：共享端是「%s」，本机是「%s」", ErrDriverArch, env, LocalDriverEnv())
	}
	inf := filepath.FromSlash(resp.Header.Get(HeaderInf))
	if inf == "" || strings.Contains(inf, "..") {
		return "", errors.New("共享端没有给出驱动 INF")
	}
	dest := filepath.Join(destRoot, NewID())
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	tmp := dest + ".zip"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, resp.Body)
	f.Close()
	defer os.Remove(tmp)
	if err != nil {
		return "", fmt.Errorf("下载驱动中断: %w", err)
	}
	if err := unzip(tmp, dest); err != nil {
		return "", fmt.Errorf("驱动包不完整: %w", err)
	}
	return filepath.Join(dest, inf), nil
}

// unzip 解压到 dest，拒绝跳出目录的路径。
func unzip(src, dest string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	root := filepath.Clean(dest) + string(os.PathSeparator)
	for _, zf := range zr.File {
		p := filepath.Join(dest, filepath.FromSlash(zf.Name))
		if !strings.HasPrefix(p, root) {
			return fmt.Errorf("非法路径 %s", zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(p)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
