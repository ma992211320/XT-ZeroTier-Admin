package prodlock

import (
	"errors"
	"strings"
)

// ProductDir 主程序所在目录。空路径或排除程序返回空。
func ProductDir(exePath string) string {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" || isExcludedExe(exePath) {
		return ""
	}
	return dirOf(exePath)
}

// ConfigToolInDir 产品目录里的官方配置程序路径（不要求已存在）。
func ConfigToolInDir(dir string) string {
	return joinInstall(dir, ConfigToolName)
}

// ExistingConfigTool 产品目录已有官方配置程序时返回路径。
func ExistingConfigTool(exePath string) string {
	dir := ProductDir(exePath)
	if dir == "" {
		return ""
	}
	p := ConfigToolInDir(dir)
	if fileExists(p) {
		return p
	}
	return ""
}

// PlaceConfigTool 把官方配置程序原名复制到产品目录。已存在则不覆盖。
// src 必须是同名文件。禁止把缓存目录当成启动目录。
func PlaceConfigTool(productDir, src string) (string, error) {
	productDir = strings.TrimSpace(productDir)
	src = strings.TrimSpace(src)
	if productDir == "" || !dirExists(productDir) {
		return "", errors.New("产品目录不存在")
	}
	if strings.ToLower(baseOf(src)) != strings.ToLower(ConfigToolName) {
		return "", errors.New("配置程序文件名必须是 " + ConfigToolName)
	}
	if !fileExists(src) {
		return "", errors.New("源配置程序不存在")
	}
	dest := ConfigToolInDir(productDir)
	if fileExists(dest) {
		return dest, nil
	}
	if err := copyFile(src, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// LaunchableConfigTool 校验启动路径必须在产品目录内（按自身所在目录写 jencli.ini）。
func LaunchableConfigTool(productDir, toolPath string) (string, error) {
	if strings.ToLower(baseOf(toolPath)) != strings.ToLower(ConfigToolName) {
		return "", errors.New("配置程序文件名必须是 " + ConfigToolName)
	}
	if !fileExists(toolPath) {
		return "", errors.New("配置程序不存在")
	}
	if !strings.EqualFold(slashNorm(dirOf(toolPath)), slashNorm(productDir)) {
		return "", errors.New("配置程序必须位于该软件目录，不能从协助端或缓存目录启动")
	}
	return toolPath, nil
}

// MustNotLaunchFrom 缓存/协助端目录，禁止直接启动。
func MustNotLaunchFrom(toolPath, forbiddenDir string) bool {
	if forbiddenDir == "" || toolPath == "" {
		return false
	}
	return strings.EqualFold(slashNorm(dirOf(toolPath)), slashNorm(forbiddenDir))
}
