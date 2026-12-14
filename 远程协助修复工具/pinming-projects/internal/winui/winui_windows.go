//go:build windows

package winui

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// idYes 是 MessageBox 点「是」的返回值（winuser.h IDYES），x/sys 未导出。
const idYes = 6

type webView2Key struct {
	root registry.Key
	path string
	sam  uint32
}

func webView2Keys() []webView2Key {
	path := `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webView2ClientID
	wow := `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + webView2ClientID
	return []webView2Key{
		{registry.LOCAL_MACHINE, wow, registry.QUERY_VALUE},
		{registry.LOCAL_MACHINE, path, registry.QUERY_VALUE | registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, path, registry.QUERY_VALUE},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + webView2ClientID, registry.QUERY_VALUE},
	}
}

// WebView2Installed 本机是否已装 WebView2 Evergreen（机器级或用户级）。
func WebView2Installed() bool {
	for _, item := range webView2Keys() {
		k, err := registry.OpenKey(item.root, item.path, item.sam)
		if err != nil {
			continue
		}
		ver, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && webView2VersionOK(ver) {
			return true
		}
	}
	return false
}

// ShowError 弹出错误对话框。windowsgui 下这是用户能看到失败原因的唯一途径。
func ShowError(title, text string) {
	_, _ = windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr(title),
		windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

// OfferWebView2Download 询问是否打开微软 WebView2 下载页。
func OfferWebView2Download(title, text string) {
	ret, _ := windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr(title),
		windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND)
	if ret != idYes {
		return
	}
	_ = windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(WebView2DownloadURL), nil, nil, windows.SW_SHOWNORMAL)
}

// RelaunchElevated 用 runas 再拉起自身，弹出 UAC。用户点「否」时返回错误。
// 保留当前启动参数（如 -tray、-wait-pid），避免提权后丢标志。
func RelaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	var paramPtr *uint16
	if p := ShellParams(os.Args[1:]); p != "" {
		paramPtr = windows.StringToUTF16Ptr(p)
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"),
		windows.StringToUTF16Ptr(exe), paramPtr,
		windows.StringToUTF16Ptr(filepath.Dir(exe)), windows.SW_SHOWNORMAL)
}
