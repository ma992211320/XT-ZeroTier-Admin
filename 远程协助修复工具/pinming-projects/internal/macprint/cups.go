package macprint

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"pinming-projects/internal/rprint"
)

// 本机打印队列。都用 macOS 自带的命令（lpadmin / lpstat / lp），后台服务以 root 运行，不用再要权限。

// QueuePrefix 本程序加的队列名前缀，卸载时按它清理。
const QueuePrefix = "XT_"

// PPDDir 每台远程打印机生成的 PPD 存一份，队列丢了（比如系统升级）可以原样重建。
func PPDDir() string { return filepath.Join(rprint.DataDir(), "ppd") }

func run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if err != nil {
		if s == "" {
			s = err.Error()
		}
		return s, fmt.Errorf("%s: %s", filepath.Base(name), s)
	}
	return s, nil
}

// QueueName 由打印机名生成队列名：只能用字母、数字、下划线，taken 返回 true 的名字会加序号避开。
func QueueName(printer string, taken func(string) bool) string {
	var b strings.Builder
	for _, r := range printer {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	base := strings.Trim(b.String(), "_")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "_")
	}
	if base == "" {
		base = "Printer"
	}
	name := QueuePrefix + base
	for i := 2; taken != nil && taken(name); i++ {
		name = QueuePrefix + base + "_" + strconv.Itoa(i)
	}
	return name
}

// QueueExists 本机有没有这个打印队列。
func QueueExists(queue string) bool {
	_, err := run(10*time.Second, "/usr/bin/lpstat", "-p", queue)
	return err == nil
}

// AddQueue 加一台本机打印机：地址指向本机转发端口，用 ppd 这份 PPD。
func AddQueue(queue, display, location string, port int, ppd string) error {
	if err := os.MkdirAll(PPDDir(), 0o755); err != nil {
		return err
	}
	ppdPath := filepath.Join(PPDDir(), queue+".ppd")
	if err := os.WriteFile(ppdPath, []byte(ppd), 0o644); err != nil {
		return err
	}
	return addQueueFromFile(queue, display, location, port, ppdPath)
}

func addQueueFromFile(queue, display, location string, port int, ppdPath string) error {
	_, err := run(30*time.Second, "/usr/sbin/lpadmin",
		"-p", queue,
		"-D", display,
		"-L", location,
		"-v", "socket://127.0.0.1:"+strconv.Itoa(port),
		"-P", ppdPath,
		"-o", "printer-is-shared=false",
		// 办公室电脑连不上时作业留在队列里过一会儿重试，不把打印机停掉
		"-o", "printer-error-policy=retry-job",
		"-E")
	if err != nil {
		return fmt.Errorf("添加本机打印机失败: %w", err)
	}
	return nil
}

// RemoveQueue 删掉本机打印机和保存的 PPD。队列本来就没有不算错。
func RemoveQueue(queue string) error {
	_ = os.Remove(filepath.Join(PPDDir(), queue+".ppd"))
	if !QueueExists(queue) {
		return nil
	}
	if _, err := run(30*time.Second, "/usr/sbin/lpadmin", "-x", queue); err != nil {
		return fmt.Errorf("删除本机打印机失败: %w", err)
	}
	return nil
}

// RestoreQueues 设置里有、系统里没有的队列按保存的 PPD 重建。服务启动时调用。
func RestoreQueues(remotes []rprint.Remote) {
	for _, r := range remotes {
		if r.Mode != rprint.ModePDF || r.Queue == "" || QueueExists(r.Queue) {
			continue
		}
		ppdPath := filepath.Join(PPDDir(), r.Queue+".ppd")
		if _, err := os.Stat(ppdPath); err != nil {
			if err := os.MkdirAll(PPDDir(), 0o755); err == nil {
				_ = os.WriteFile(ppdPath, []byte(BuildPPD(r.Printer, nil)), 0o644)
			}
		}
		_ = addQueueFromFile(r.Queue, r.LocalName, Location(r.HostName), r.LocalPort, ppdPath)
	}
}

// Location 打印机列表里显示的位置。
func Location(hostName string) string { return "XT远程打印 · " + hostName }

// PrintTestPage 打一张测试页。
func PrintTestPage(queue, machine string) error {
	f, err := os.CreateTemp("", "xt-test-*.pdf")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(TestPagePDF(machine, time.Now())); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if _, err := run(30*time.Second, "/usr/bin/lp", "-d", queue, "-t", "XT远程打印 测试页", f.Name()); err != nil {
		return fmt.Errorf("打印测试页失败: %w", err)
	}
	return nil
}
