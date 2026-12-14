//go:build !windows

package winui

import "errors"

// WebView2Installed 非 Windows 上视为已具备，避免挡住交叉编译和单测。
func WebView2Installed() bool { return true }

// ShowError 非 Windows 空实现。
func ShowError(string, string) {}

// OfferWebView2Download 非 Windows 空实现。
func OfferWebView2Download(string, string) {}

// RelaunchElevated 非 Windows 空实现。
func RelaunchElevated() error { return errors.New("储存端只支持 Windows") }
