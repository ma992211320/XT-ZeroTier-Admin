package meshtimezone

import (
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/winsys"
)

type WindowsDisplayLanguage struct{}

const defaultLanguage = "default"

var languageTag = regexp.MustCompile(`^[A-Za-z0-9]+(?:-[A-Za-z0-9]+){0,7}$`)

var enumUILanguages = windows.NewLazySystemDLL("kernel32.dll").NewProc("EnumUILanguagesW")

type languageLookup struct {
	tag   string
	found bool
}

var onUILanguage = windows.NewCallback(func(name *uint16, lookup *languageLookup) uintptr {
	if strings.EqualFold(windows.UTF16PtrToString(name), lookup.tag) {
		lookup.found = true
	}
	return 1
})

func (WindowsDisplayLanguage) Available(tag string) error {
	lookup := languageLookup{tag: tag}
	ok, _, err := enumUILanguages.Call(onUILanguage, windows.MUI_LANGUAGE_NAME, uintptr(unsafe.Pointer(&lookup)))
	runtime.KeepAlive(&lookup)
	if ok == 0 {
		return fmt.Errorf("读取 Windows 可用显示语言失败：%w", err)
	}
	if !lookup.found {
		return fmt.Errorf("Windows 当前无法使用 %s 显示语言，请在语言设置中确认语言包可用", tag)
	}
	return nil
}

func languageCommand(script string) (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	out, err := winsys.RunHidden(7*time.Second, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; $WarningPreference='SilentlyContinue'; "+script)
	if err != nil {
		return "", fmt.Errorf("Windows 显示语言操作失败：%w", err)
	}
	return strings.TrimSpace(out), nil
}

func (WindowsDisplayLanguage) Current() (State, error) {
	tag, err := languageCommand(`$language=International\Get-WinUILanguageOverride; if ($language) {[Console]::Write($language.Name)}`)
	if err != nil {
		return State{}, err
	}
	if tag == "" {
		tag = defaultLanguage
	}
	if !languageTag.MatchString(tag) || !((State{ID: tag}).Valid()) {
		return State{}, fmt.Errorf("无法确认原 Windows 显示语言")
	}
	return State{ID: tag}, nil
}

func (WindowsDisplayLanguage) Set(target State) error {
	if target.DSTDisabled || !target.Valid() || !languageTag.MatchString(target.ID) {
		return fmt.Errorf("Windows 显示语言标识无效")
	}
	command := `International\Set-WinUILanguageOverride`
	if target.ID != defaultLanguage {
		command += " -Language '" + target.ID + "'"
	}
	_, err := languageCommand(command)
	return err
}
