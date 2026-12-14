package wintray

// Session 把关闭偏好、登录自启和托盘绑到一个界面进程。
type Session struct {
	Kind        string
	Tip         string
	StartHidden bool
	Hide        func()
	Show        func()
	Quit        func()

	tray *Tray
}

// Prefs 前端要的窗口设置。
func (s *Session) Prefs() View {
	if s == nil {
		return View{CloseAction: ActionAsk}
	}
	on, locked, hint := AutoStartState(s.Kind)
	return View{
		CloseAction:     Load(s.Kind).CloseAction,
		AutoStart:       on,
		AutoStartLocked: locked,
		AutoStartHint:   hint,
	}
}

// SetCloseAction 记住关闭选择。用户端自启可带 -tray；储存端登录自启始终开窗口。
func (s *Session) SetCloseAction(action string) error {
	if s == nil {
		return nil
	}
	action = NormalizeAction(action)
	if err := Save(s.Kind, action); err != nil {
		return err
	}
	tray := action == ActionTray && s.Kind != KindStorage
	return SyncAutoStartArgs(s.Kind, tray)
}

// SetAutoStart 开关界面登录自启（不动储存端服务）。
func (s *Session) SetAutoStart(on bool) error {
	if s == nil {
		return nil
	}
	tray := false
	if s.Kind != KindStorage {
		tray = Load(s.Kind).CloseAction == ActionTray
	}
	return SetAutoStart(s.Kind, on, tray)
}

// EnsureTray 放入右下角托盘。
func (s *Session) EnsureTray() error {
	if s == nil {
		return nil
	}
	if s.tray == nil {
		s.tray = &Tray{
			Tip: s.Tip,
			OnShow: func() {
				if s.Show != nil {
					s.Show()
				}
			},
			OnQuit: func() {
				s.Stop()
				if s.Quit != nil {
					s.Quit()
				}
			},
		}
	}
	return s.tray.Start()
}

// HideToTray 窗口从任务栏消失，右下角出现图标。
func (s *Session) HideToTray() error {
	if err := s.EnsureTray(); err != nil {
		return err
	}
	if s.Hide != nil {
		s.Hide()
	}
	return nil
}

// ShowWindow 从托盘打开窗口。
func (s *Session) ShowWindow() {
	if s != nil && s.Show != nil {
		s.Show()
	}
}

// Startup 带 -tray 启动时直接进托盘。储存端登录自启始终开窗口，顺带改掉旧的 -tray 命令。
func (s *Session) Startup() {
	if s == nil {
		return
	}
	if s.Kind == KindStorage {
		_ = SyncAutoStartArgs(s.Kind, false)
	}
	if s.StartHidden {
		_ = s.HideToTray()
	}
}

// Stop 去掉托盘图标。
func (s *Session) Stop() {
	if s != nil && s.tray != nil {
		s.tray.Stop()
	}
}
