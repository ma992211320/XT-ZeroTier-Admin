package wintray

// AutoStartState 当前用户（及安装版机器级）是否会在登录时拉起界面。
func AutoStartState(kind string) (on, locked bool, hint string) {
	return autoStartState(kind)
}

// SetAutoStart 开关当前用户登录自启。tray 为真时命令带 -tray（储存端登录开窗应传 false）。
func SetAutoStart(kind string, on, tray bool) error {
	return setAutoStart(kind, on, tray)
}

// SyncAutoStartArgs 自启已开时改写命令行是否带 -tray。
func SyncAutoStartArgs(kind string, tray bool) error {
	on, _, _ := AutoStartState(kind)
	if !on {
		return nil
	}
	return SetAutoStart(kind, true, tray)
}
