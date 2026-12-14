package main

// 自动更新：后台每 6 小时看一次本站 /downloads/xtmesh/manifest.json，有新版就下载、校验 sha256、
// 原子替换 /usr/local/bin/xtmesh 后退出，由 systemd 用新程序拉起。分流内核按 sha256 判断要不要换。

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"pinming-remote/internal/update"
)

type manifestFile struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type manifest struct {
	Version string                  `json:"version"`
	Files   map[string]manifestFile `json:"files"`
}

func downloadBase() string { return apiBase + "/downloads/xtmesh/" }

func fetchManifest() (*manifest, error) {
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get(downloadBase() + "manifest.json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// fetchVerified 下载 name 到 dst（先写临时文件，sha256 对了才改名）。gz 结尾的边下边解压，校验的是压缩包。
func fetchVerified(m *manifest, name, dst string) error {
	f, ok := m.Files[name]
	if !ok || len(f.SHA256) != 64 {
		return fmt.Errorf("清单里没有 %s", name)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(downloadBase() + name)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s：HTTP %d", name, resp.StatusCode)
	}
	tmp := dst + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	h := sha256.New()
	body := io.TeeReader(io.LimitReader(resp.Body, 200<<20), h)
	var src io.Reader = body
	if filepath.Ext(name) == ".gz" {
		zr, err := gzip.NewReader(body)
		if err != nil {
			out.Close()
			os.Remove(tmp)
			return err
		}
		src = zr
	}
	_, err = io.Copy(out, src)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	_, _ = io.Copy(io.Discard, body) // 读完剩余字节，校验整个文件
	if err == nil && hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		err = errors.New(name + " 校验不对，已放弃")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// selfUpdate 有新版就装上，返回新版本号；已是最新返回空串。
func selfUpdate() (string, error) {
	if AppVersion == "dev" {
		return "", nil
	}
	m, err := fetchManifest()
	if err != nil {
		return "", err
	}
	// 分流内核单独看 sha256：内核没变的版本不重复下载
	coreName := "xtmesh-core-linux-" + runtime.GOARCH + ".gz"
	if f, ok := m.Files[coreName]; ok {
		shaPath := filepath.Join(coreDir, "core.sha256")
		if cur, _ := os.ReadFile(shaPath); string(cur) != f.SHA256 {
			if err := fetchVerified(m, coreName, coreExe()); err != nil {
				return "", err
			}
			_ = os.WriteFile(shaPath, []byte(f.SHA256), 0644)
			logLine("分流内核已更新")
		}
	}
	if update.CompareVersions(m.Version, AppVersion) <= 0 {
		return "", nil
	}
	if err := fetchVerified(m, "xtmesh-linux-"+runtime.GOARCH, binPath); err != nil {
		return "", err
	}
	return m.Version, nil
}

func cmdUpdate() error {
	v, err := selfUpdate()
	if err != nil {
		return err
	}
	if v == "" {
		fmt.Println("已是最新版本 " + AppVersion)
		return nil
	}
	_ = runSystemctl("restart", "xtmesh")
	fmt.Println("已更新到 " + v + "，后台已重启")
	return nil
}
