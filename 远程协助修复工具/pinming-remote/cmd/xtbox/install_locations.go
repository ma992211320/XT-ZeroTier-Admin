package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type installLocations struct {
	DownloadDir string `json:"downloadDir"`
	InstallDir  string `json:"installDir"`
}

func (s settings) locations(boxDir string) installLocations {
	dirs := installLocations{DownloadDir: s.DownloadDir, InstallDir: s.InstallDir}
	if dirs.DownloadDir == "" {
		dirs.DownloadDir = filepath.Join(boxDir, "downloads")
	}
	if dirs.InstallDir == "" {
		dirs.InstallDir = filepath.Join(boxDir, "apps")
	}
	return dirs
}

func appInstallDir(root string, app catalogApp, channel string, existing installed) string {
	if existing.Found || app.Kind != "setup" {
		return ""
	}
	folder := safeName(app.Key)
	if channel == "beta" && app.separateBeta() {
		folder += "-beta"
	}
	return filepath.Join(root, folder)
}

func normalizeLocation(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	// Only ordinary local drive paths are accepted by both the box and Inno Setup.
	if !filepath.IsAbs(value) || len(value) < 3 || value[1] != ':' ||
		strings.ContainsAny(value[2:], "\"<>|?*:") ||
		strings.IndexFunc(value, func(r rune) bool { return r < 32 }) >= 0 {
		return "", errors.New("请输入本地磁盘的完整路径，例如 D:\\XT软件")
	}
	value = filepath.Clean(value)
	if info, err := os.Stat(value); err == nil {
		if !info.IsDir() {
			return "", errors.New("请选择文件夹")
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return value, nil
}
