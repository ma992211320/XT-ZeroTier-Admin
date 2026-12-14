// Package boxsetup 协助端的品茗盒子一键下载安装。
//
// 为什么要装盒子：授权总数和到期日只能从盒子自带的官方读锁工具
// Tools\LockTool\LockTool.exe（兼容 RockTool\ReadLock.exe）读出来。
// 新机器上没装盒子时，协助端读不到授权明文，「授权明细」页就只有占用没有总数。
//
// 安装包不从品茗官网直连（官网下载地址会变），走面板 downloads/ 并强制校验 sha256；
// 安装包是 Inno Setup 打的，静默安装要管理员，走 internal/elevate 提一次 UAC。
package boxsetup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pmpath"
	"pinming-remote/internal/update"
)

// TaskInstall 提权子任务名（main.go 收到 --elevated 时按名分发）。
const TaskInstall = "box-install"

// Status 本机品茗盒子的可用性。
// Installed 以「能不能定位到 ReadLock.exe」为准——装了盒子但工具目录被裁剪，
// 对协助端来说和没装一样。
type Status struct {
	Installed   bool             `json:"installed"`
	ReadLockExe string           `json:"readLockExe"`
	LogPath     string           `json:"logPath"`
	LogTime     string           `json:"logTime"`
	BoxProduct  string           `json:"boxProduct"`
	Products    []pmpath.Product `json:"products"`
}

// Query 采集本机盒子状态。hint 为用户手动配置过的 ReadLock.exe/明文路径（可空）。
func Query(hint string) Status {
	s := Status{Products: pmpath.PinmingProducts()}
	for _, p := range s.Products {
		if p.IsBox() {
			s.BoxProduct = strings.TrimSpace(p.Name + " " + p.Version)
			break
		}
	}
	s.LogPath = pmpath.FindAuthLog(hint)
	s.ReadLockExe = pmpath.FindReadLockExe(hint, s.LogPath)
	s.Installed = s.ReadLockExe != ""
	if s.LogPath != "" {
		if st, err := os.Stat(s.LogPath); err == nil {
			s.LogTime = st.ModTime().Format("2006-01-02 15:04")
		}
	}
	return s
}

// ---------------------------------------------------------------------------
// 动作（父进程侧）
// ---------------------------------------------------------------------------

// Install 确保本机能用上盒子的读锁工具。
// 已能定位 ReadLock.exe 就什么都不做；已装盒子但定位不到则不重复下载 150 MB
// 安装包，直接引导手动定位；都没有才下载安装包（校验 sha256）并提权静默安装。
func Install(apiBase, hint string, progress func(done, total int64)) (string, error) {
	st := Query(hint)
	if st.Installed {
		return "本机已安装品茗盒子，读锁工具：" + st.ReadLockExe, nil
	}
	if st.BoxProduct != "" {
		return "", fmt.Errorf("本机已装「%s」，但没找到 Tools\\LockTool\\LockTool.exe。"+
			"请点「重新读取网络锁」手动定位一次（装在非常规目录时需要），不必重装盒子", st.BoxProduct)
	}

	info, err := update.CheckBox(apiBase, 8*time.Second)
	if err != nil {
		return "", fmt.Errorf("获取安装包信息失败: %w", err)
	}
	if info == nil {
		return "", errors.New("面板暂未发布品茗盒子安装包，请联系管理员")
	}
	pkg, err := update.Download(info, filepath.Join(os.TempDir(), "PinmingRemoteAssist"), 40*time.Minute, progress)
	if err != nil {
		return "", fmt.Errorf("下载安装包失败: %w", err)
	}
	msg, err := runTask(TaskInstall, []string{pkg}, 40*time.Minute)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已安装品茗盒子 %s。%s", info.Version, msg), nil
}

// runTask 已是管理员就直接干，否则弹一次 UAC 让管理员身份的自身去干。
func runTask(name string, args []string, timeout time.Duration) (string, error) {
	if elevate.IsElevated() {
		return Do(name, args)
	}
	res, err := elevate.Run(name, args, timeout)
	if err != nil {
		return "", err
	}
	if !res.Ok {
		return "", errors.New(res.Message)
	}
	return res.Message, nil
}

// ---------------------------------------------------------------------------
// 动作（子进程侧：已经是管理员，真正执行）
// ---------------------------------------------------------------------------

// HandleElevated 提权子进程入口：执行任务并把结果写进结果文件。
// 认识的任务返回 true（调用方应直接退出，不要开窗口）。
func HandleElevated(t *elevate.Task) bool {
	if t.Name != TaskInstall {
		return false
	}
	msg, err := Do(t.Name, t.Args)
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
		return true
	}
	_ = elevate.WriteResult(t.ResultPath, true, msg)
	return true
}

// Do 以当前（管理员）权限执行任务本体。
func Do(name string, args []string) (string, error) {
	if name != TaskInstall {
		return "", errors.New("未知任务: " + name)
	}
	if len(args) < 1 {
		return "", errors.New("安装任务参数不全")
	}
	return doInstall(args[0])
}

// doInstall 静默装盒子。安装包是 Inno Setup 5.5 打的，参数含义：
// /VERYSILENT 全程无界面、/SUPPRESSMSGBOXES 不弹确认框、/NORESTART 不自动重启、
// /SP- 跳过「即将安装」那一页。安装目录用安装包默认值，不去猜。
func doInstall(pkg string) (string, error) {
	if _, err := os.Stat(pkg); err != nil {
		return "", fmt.Errorf("安装包不存在: %s", pkg)
	}
	out, code, err := run(35*time.Minute, pkg, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-")
	switch code {
	case 0, 3010, 1641: // 3010/1641 = 装好了但要求重启
	case 2, 5:
		return "", errors.New("安装被取消（静默安装被中断，请重试或手动运行安装包）")
	default:
		return "", fmt.Errorf("静默安装失败（安装程序退出码 %d）%s", code, trimDetail(out, err))
	}

	// 装完注册表才会有 InstallLocation，读锁工具也才定位得到；给盒子收尾留点时间
	if exe := waitReadLock(90 * time.Second); exe != "" {
		return "读锁工具：" + exe, nil
	}
	return "", errors.New("安装程序已执行完，但仍未找到 Tools\\LockTool\\LockTool.exe。" +
		"请打开品茗盒子确认安装是否完成，或点「重新读取网络锁」手动定位")
}

// waitReadLock 轮询等 ReadLock.exe 出现，返回其路径（超时返回空）。
func waitReadLock(timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	for {
		if exe := pmpath.FindReadLockExe("", ""); exe != "" {
			return exe
		}
		if time.Now().After(deadline) {
			return ""
		}
		time.Sleep(3 * time.Second)
	}
}

// run 执行外部命令，返回输出、退出码与错误（不闪黑窗）。
func run(timeout time.Duration, name string, args ...string) (string, int, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return strings.TrimSpace(string(out)), -1, errors.New("执行超时")
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		code = -1
	}
	return strings.TrimSpace(string(out)), code, err
}

func trimDetail(out string, err error) string {
	detail := out
	if i := strings.IndexAny(detail, "\r\n"); i >= 0 {
		detail = detail[:i]
	}
	detail = strings.TrimSpace(detail)
	if detail == "" && err != nil {
		detail = err.Error()
	}
	if detail == "" {
		return ""
	}
	return "：" + detail
}
