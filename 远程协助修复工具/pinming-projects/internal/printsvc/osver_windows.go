//go:build windows

package printsvc

import "golang.org/x/sys/windows"

// BelowWin10 Win7/8/8.1：新版 ZeroTier、WebView2、新版 Go 都不支持。
func BelowWin10() bool {
	return windows.RtlGetVersion().MajorVersion < 10
}
