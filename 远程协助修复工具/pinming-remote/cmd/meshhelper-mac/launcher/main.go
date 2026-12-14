// XT组网助手启动器。作为应用包主程序响应双击：界面已在运行时直接打开管理页并退出；
// 未运行时在后台拉起界面进程。进程立即退出，避免系统因程序无窗口而提示没有响应。
package main

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	helper := filepath.Join(filepath.Dir(os.Args[0]), "XTMeshHelperMac")
	if len(os.Args) > 1 && os.Args[1] == "--finish" {
		finish(helper)
		return
	}
	if page, ok := runningPage(helper); ok {
		_ = openPage(page)
		return
	}
	cmd := exec.Command(os.Args[0], "--finish")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

func finish(helper string) {
	if page, ok := runningPage(helper); ok {
		_ = openPage(page)
		return
	}
	stop(helper)
	started := time.Now().Add(-time.Second)
	cmd := exec.Command(helper)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "无法启动界面进程")
		os.Exit(1)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if page, ok := savedPage(); ok && fileNewer(urlFile(), started) && portOpen(page) {
			_ = openPage(page)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "界面已启动，但管理页面没有在时限内准备好")
	os.Exit(1)
}

func runningPage(helper string) (string, bool) {
	if len(helperPIDs(helper)) == 0 {
		return "", false
	}
	page, ok := savedPage()
	if !ok || !portOpen(page) {
		return "", false
	}
	return page, true
}

func helperPIDs(helper string) []int {
	out, err := exec.Command("/bin/ps", "-axo", "uid=,pid=,command=").Output()
	if err != nil {
		return nil
	}
	me := os.Getuid()
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		uid, e1 := strconv.Atoi(fields[0])
		pid, e2 := strconv.Atoi(fields[1])
		if e1 != nil || e2 != nil || uid != me {
			continue
		}
		command := strings.Join(fields[2:], " ")
		if strings.HasPrefix(command, helper) && !strings.Contains(command, "--daemon") {
			pids = append(pids, pid)
		}
	}
	return pids
}

func stop(helper string) {
	for _, pid := range helperPIDs(helper) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(helperPIDs(helper)) > 0 {
		time.Sleep(100 * time.Millisecond)
	}
	for _, pid := range helperPIDs(helper) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func urlFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Caches", "XTMeshMac", "ui.url")
}

func savedPage() (string, bool) {
	b, err := os.ReadFile(urlFile())
	if err != nil {
		return "", false
	}
	page := strings.TrimSpace(string(b))
	u, err := url.Parse(page)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return "", false
	}
	return page, true
}

func fileNewer(path string, than time.Time) bool {
	info, err := os.Stat(path)
	return err == nil && !info.ModTime().Before(than)
}

func portOpen(page string) bool {
	u, err := url.Parse(page)
	if err != nil {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", u.Port()), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func openPage(page string) error {
	return exec.Command("/usr/bin/open", page).Run()
}
