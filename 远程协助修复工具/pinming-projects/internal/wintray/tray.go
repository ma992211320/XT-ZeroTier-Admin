package wintray

// Tray 右下角通知区图标。非 Windows 上 Start/Stop 为空操作。
type Tray struct {
	Tip    string
	OnShow func()
	OnQuit func()
	impl   *trayImpl
}

// Start 放入托盘。重复调用只保留一份。
func (t *Tray) Start() error {
	if t == nil {
		return nil
	}
	return t.start()
}

// Stop 去掉托盘图标。
func (t *Tray) Stop() {
	if t == nil {
		return
	}
	t.stop()
}
