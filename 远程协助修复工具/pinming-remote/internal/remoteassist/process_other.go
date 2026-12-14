//go:build !windows

package remoteassist

import "errors"

func Start(_ string, _ ...string) error { return errors.New("远程协助组件仅支持 Windows") }
func DeviceID(_ string) (string, error) {
	return "", errors.New("设备码只能在 Windows 上读取")
}
func OfficialInstalled() bool        { return false }
func CleanupUser(_ string)           {}
func FinishCleanup(dir string) error { return markCleaned(dir) }
func UninstallOfficial() error       { return errors.New("仅支持 Windows") }
func ServiceInstalled() bool         { return false }
func InstallService(_ string) error  { return errors.New("仅支持 Windows") }
func ServiceReady(_ string) bool     { return false }
func SetPassword(_ string) error     { return errors.New("仅支持 Windows") }
func SavePassword(_, _ string) error { return errors.New("仅支持 Windows") }
func LoadPassword(_ string) string   { return "" }
func ConsoleOnly() bool              { return false }
func SetConsoleOnly() error          { return errors.New("仅支持 Windows") }
