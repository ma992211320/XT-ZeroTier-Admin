//go:build !windows

package wintray

func autoStartState(string) (bool, bool, string) {
	return false, false, "开机自启仅在 Windows 上有效"
}

func setAutoStart(string, bool, bool) error {
	return nil
}
