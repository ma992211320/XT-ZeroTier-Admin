package meshdesk

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pinming-remote/internal/meshtimezone"
)

const unsetBrowserLanguage = "unset"

type browserLanguagePolicy struct {
	key  string
	name string
	list bool
}

type localeBrowser struct {
	id   string
	name string
	exe  string
	ui   browserLanguagePolicy
	web  browserLanguagePolicy
}

var localeBrowsers = []localeBrowser{
	{"chrome", "Chrome", "chrome.exe",
		browserLanguagePolicy{key: `SOFTWARE\Policies\Google\Chrome`, name: "ApplicationLocaleValue"},
		browserLanguagePolicy{key: `SOFTWARE\Policies\Google\Chrome\ForcedLanguages`, name: "1", list: true}},
	{"edge", "Microsoft Edge", "msedge.exe",
		browserLanguagePolicy{key: `SOFTWARE\Policies\Microsoft\Edge`, name: "ApplicationLocaleValue"},
		browserLanguagePolicy{key: `SOFTWARE\Policies\Microsoft\Edge`, name: "DefinePreferredLanguages"}},
}

func allowedExitLanguage(state meshtimezone.State) bool {
	for _, tag := range exitLanguages {
		if state == (meshtimezone.State{ID: tag}) {
			return true
		}
	}
	return false
}

func (p browserLanguagePolicy) read(root registry.Key, view uint32, checkList bool) (meshtimezone.State, error) {
	unset := meshtimezone.State{ID: unsetBrowserLanguage}
	key, err := registry.OpenKey(root, p.key, registry.QUERY_VALUE|view)
	if errors.Is(err, registry.ErrNotExist) {
		return unset, nil
	}
	if err != nil {
		return meshtimezone.State{}, err
	}
	defer key.Close()
	if checkList && p.list {
		names, err := key.ReadValueNames(-1)
		if err != nil {
			return meshtimezone.State{}, err
		}
		for _, name := range names {
			if name != p.name {
				return meshtimezone.State{}, fmt.Errorf("已有组织首选语言列表")
			}
		}
	}
	value, kind, err := key.GetStringValue(p.name)
	if errors.Is(err, registry.ErrNotExist) {
		return unset, nil
	}
	if err == nil && kind != registry.SZ {
		err = fmt.Errorf("浏览器语言策略类型异常")
	}
	if err == nil && value == unsetBrowserLanguage {
		err = fmt.Errorf("已有无效的浏览器语言策略")
	}
	return meshtimezone.State{ID: value}, err
}

type browserLanguageSetting struct {
	browserLanguagePolicy
	changed bool
}

func (s *browserLanguageSetting) Current() (meshtimezone.State, error) {
	return s.read(registry.CURRENT_USER, registry.WOW64_64KEY, false)
}

func (s *browserLanguageSetting) Set(state meshtimezone.State) error {
	if state == (meshtimezone.State{ID: unsetBrowserLanguage}) {
		key, err := registry.OpenKey(registry.CURRENT_USER, s.key, registry.SET_VALUE|registry.WOW64_64KEY)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer key.Close()
		err = key.DeleteValue(s.name)
		s.changed = err == nil
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	if !allowedExitLanguage(state) {
		return fmt.Errorf("浏览器语言恢复记录包含无效语言")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, s.key, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	err = key.SetStringValue(s.name, state.ID)
	s.changed = err == nil
	return err
}

func syncBrowserLanguage(browser localeBrowser, tag string) (bool, error) {
	var changed bool
	err := withLocaleLock(func() error {
		settings := []*browserLanguageSetting{{browserLanguagePolicy: browser.web}, {browserLanguagePolicy: browser.ui}}
		managers := make([]meshtimezone.Manager, 0, len(settings))
		for _, setting := range settings {
			store := meshtimezone.FileStore{Path: filepath.Join(dataDir(), "browser-language-"+browser.id+"-"+setting.name+".json")}
			journal, err := store.Load()
			if err != nil && !errors.Is(err, meshtimezone.ErrNoJournal) {
				return err
			}
			if journal.Version != 0 && journal.Original != (meshtimezone.State{ID: unsetBrowserLanguage}) {
				return fmt.Errorf("浏览器语言恢复记录无效")
			}
			if tag != "" {
				for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
					state, err := setting.read(registry.LOCAL_MACHINE, view, true)
					if err != nil || state.ID != unsetBrowserLanguage {
						return fmt.Errorf("已有或无法读取设备语言策略，未接管 %s", browser.name)
					}
				}
				state, err := setting.read(registry.CURRENT_USER, registry.WOW64_64KEY, true)
				if err != nil || (journal.Version == 0 && state.ID != unsetBrowserLanguage) {
					return fmt.Errorf("已有或无法读取用户语言策略，未接管 %s", browser.name)
				}
			}
			managers = append(managers, meshtimezone.Manager{System: setting, Store: store, Allow: allowedExitLanguage})
		}
		var result error
		for i, manager := range managers {
			var err error
			if tag == "" {
				err = manager.Restore()
			} else {
				err = manager.Ensure(meshtimezone.State{ID: tag})
			}
			changed = changed || settings[i].changed
			result = errors.Join(result, err)
		}
		return result
	})
	return changed, err
}

func syncBrowserLanguages(selected, tag string) ([]localeBrowser, error) {
	var changed []localeBrowser
	var result error
	for _, browser := range localeBrowsers {
		target := ""
		if selected == browser.id {
			target = tag
		}
		updated, err := syncBrowserLanguage(browser, target)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("%s：%w", browser.name, err))
		} else if updated {
			changed = append(changed, browser)
		}
	}
	return changed, result
}

type browserLocaleRestart struct {
	browser localeBrowser
	waiting bool
	done    chan string
	detail  string
}

func (p *winPlatform) applyBrowserLanguage(selected, tag string) string {
	changed, err := syncBrowserLanguages(selected, tag)
	for _, browser := range changed {
		if p.browserRestarts == nil {
			p.browserRestarts = make(map[string]*browserLocaleRestart)
		}
		restart := p.browserRestarts[browser.id]
		if restart == nil {
			restart = &browserLocaleRestart{browser: browser}
			p.browserRestarts[browser.id] = restart
		}
		restart.waiting = true
	}
	if err != nil {
		return "浏览器语言处理未完成：" + err.Error()
	}
	for _, browser := range localeBrowsers {
		if selected == browser.id && tag != "" {
			return browser.name + " 语言策略已设为 " + tag + "。"
		}
	}
	if len(p.browserRestarts) > 0 {
		return "已恢复浏览器原有语言设置。"
	}
	return ""
}

func (p *winPlatform) browserLocaleStatus(detail string) string {
	lines := []string{detail}
	for _, browser := range localeBrowsers {
		restart := p.browserRestarts[browser.id]
		if restart == nil {
			continue
		}
		select {
		case restart.detail = <-restart.done:
			restart.done = nil
		default:
		}
		if restart.waiting && restart.done == nil {
			restart.waiting = false
			restart.done = make(chan string, 1)
			restart.detail = browser.name + " 正在应用语言变更…"
			go func(done chan<- string, browser localeBrowser) {
				restarted, err := restartLocaleBrowser(browser)
				switch {
				case err != nil:
					done <- browser.name + " 未能自动重启，请关闭后重新打开。" + err.Error()
				case restarted:
					done <- browser.name + " 已自动重启。"
				default:
					done <- browser.name + " 未运行，下次打开时应用语言设置。"
				}
			}(restart.done, restart.browser)
		}
		if restart.detail != "" {
			lines = append(lines, restart.detail)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

var (
	restartManager      = windows.NewLazySystemDLL("Rstrtmgr.dll")
	rmStartSession      = restartManager.NewProc("RmStartSession")
	rmRegisterResources = restartManager.NewProc("RmRegisterResources")
	rmShutdown          = restartManager.NewProc("RmShutdown")
	rmRestart           = restartManager.NewProc("RmRestart")
	rmEndSession        = restartManager.NewProc("RmEndSession")
	getRestartSettings  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetApplicationRestartSettings")
)

type restartProcess struct {
	PID     uint32
	Started windows.Filetime
}

type browserRestartCommand struct {
	process restartProcess
	path    string
	args    string
	token   windows.Token
}

func (c browserRestartCommand) start() error {
	cmd := exec.Command(c.path)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Token:   syscall.Token(c.token),
		CmdLine: syscall.EscapeArg(c.path) + " " + c.args,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func browserRestartProcesses(browser localeBrowser) ([]browserRestartCommand, bool, error) {
	processes, err := runningProcesses()
	if err != nil {
		return nil, false, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, false, err
	}
	var session uint32
	if err = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		return nil, false, err
	}
	var registered []browserRestartCommand
	var running bool
	for _, p := range processes {
		if !strings.EqualFold(filepath.Base(p.Path), browser.exe) {
			continue
		}
		if process, owned := browserRestartProcess(p.PID, session, user.User.Sid, browser.exe); owned {
			running = true
			if process.process.PID != 0 {
				registered = append(registered, process)
			}
		}
	}
	return registered, running, nil
}

func browserRestartProcess(pid, session uint32, sid *windows.SID, exe string) (browserRestartCommand, bool) {
	var processSession uint32
	if windows.ProcessIdToSessionId(pid, &processSession) != nil || processSession != session {
		return browserRestartCommand{}, false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return browserRestartCommand{}, false
	}
	defer windows.CloseHandle(handle)
	var token windows.Token
	if windows.OpenProcessToken(handle, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &token) != nil {
		return browserRestartCommand{}, false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || !sid.Equals(user.User.Sid) {
		return browserRestartCommand{}, false
	}
	var path [32768]uint16
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(handle, 0, &path[0], &size) != nil || !strings.EqualFold(filepath.Base(windows.UTF16ToString(path[:size])), exe) {
		return browserRestartCommand{}, false
	}
	var command [1024]uint16
	length := uint32(len(command))
	var flags uint32
	status, _, _ := getRestartSettings.Call(uintptr(handle), uintptr(unsafe.Pointer(&command[0])), uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&flags)))
	if status != 0 {
		return browserRestartCommand{}, true
	}
	var started, exited, kernel, elapsed windows.Filetime
	if windows.GetProcessTimes(handle, &started, &exited, &kernel, &elapsed) != nil {
		return browserRestartCommand{}, true
	}
	// Preserve the browser's original user token and registered session arguments.
	// Restart Manager may decline relaunch for a browser that opts out of patch restarts.
	var primary windows.Token
	err = windows.DuplicateTokenEx(token, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary)
	if err != nil {
		return browserRestartCommand{}, true
	}
	return browserRestartCommand{
		process: restartProcess{PID: pid, Started: started},
		path:    windows.UTF16ToString(path[:size]),
		args:    windows.UTF16ToString(command[:]),
		token:   primary,
	}, true
}

func restartLocaleBrowser(browser localeBrowser) (bool, error) {
	commands, running, err := browserRestartProcesses(browser)
	if err != nil || !running {
		return false, err
	}
	if len(commands) == 0 {
		return false, fmt.Errorf("浏览器尚未向 Windows 注册重启")
	}
	processes := make([]restartProcess, 0, len(commands))
	for _, command := range commands {
		defer command.token.Close()
		processes = append(processes, command.process)
	}
	var session uint32
	var key [33]uint16
	status, _, _ := rmStartSession.Call(uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0])))
	if status != 0 {
		return false, syscall.Errno(status)
	}
	defer rmEndSession.Call(uintptr(session))
	status, _, _ = rmRegisterResources.Call(uintptr(session), 0, 0, uintptr(len(processes)), uintptr(unsafe.Pointer(&processes[0])), 0, 0)
	if status != 0 {
		return false, syscall.Errno(status)
	}
	// Ask Windows to close only registered applications. Never force shutdown.
	const shutdownOnlyRegistered = 0x10
	shutdown, _, _ := rmShutdown.Call(uintptr(session), shutdownOnlyRegistered, 0)
	restart, _, _ := rmRestart.Call(uintptr(session), 0, 0)
	if shutdown != 0 {
		return false, fmt.Errorf("Windows 重启浏览器返回 %d/%d", shutdown, restart)
	}
	// A successful RmRestart call can still skip a registered browser.
	// Confirm a new main process before reporting success or using its saved launch.
	for attempt := 0; attempt < 4; attempt++ {
		time.Sleep(250 * time.Millisecond)
		current, _, err := browserRestartProcesses(browser)
		if err != nil {
			return false, err
		}
		fresh := false
		for _, command := range current {
			_ = command.token.Close()
			fresh = fresh || !slices.Contains(processes, command.process)
		}
		if fresh {
			return true, nil
		}
	}
	for _, command := range commands {
		if err := command.start(); err != nil {
			return false, fmt.Errorf("重新打开浏览器失败：%w", err)
		}
	}
	return true, nil
}
