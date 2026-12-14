// Package elevate 以管理员身份重跑自身执行一个短任务。
// 父进程 ShellExecute("runas") 拉起「自身 --elevated <任务> <结果文件> [参数...]」，
// 子进程干完活把结果写成 JSON 文件，父进程轮询该文件拿到成功/失败原因。
//
// 为什么用结果文件而不是等进程退出码：x/sys/windows 只导出了 ShellExecute，
// 拿不到子进程句柄；退出码也带不了中文失败原因，结果文件顺手解决这两点。
package elevate

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

// Flag 提权子进程的识别参数，出现它就说明本次启动只为干活，不开窗口。
const Flag = "--elevated"

// Result 子进程回传的结果。
type Result struct {
	Ok      bool   `json:"ok"`
	Message string `json:"message"`
}

// Task 子进程解析出的任务。
type Task struct {
	Name       string
	ResultPath string
	Args       []string
}

// ParseArgs 从命令行解析提权任务；不是提权调用返回 nil。
func ParseArgs(argv []string) *Task {
	for i, a := range argv {
		if a != Flag {
			continue
		}
		if i+2 >= len(argv) {
			return nil
		}
		t := &Task{Name: argv[i+1], ResultPath: argv[i+2]}
		if i+3 < len(argv) {
			t.Args = argv[i+3:]
		}
		if t.Name == "" {
			return nil
		}
		return t
	}
	return nil
}

// WriteResult 子进程写结果文件。
func WriteResult(path string, ok bool, message string) error {
	if path == "" {
		return nil
	}
	b, err := json.Marshal(Result{Ok: ok, Message: message})
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// commandLine 拼给 ShellExecute 的参数串（子进程侧由 Go 运行时负责去引号）。
func commandLine(task, resultPath string, args []string) string {
	parts := []string{Flag, quote(task), quote(resultPath)}
	for _, a := range args {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func readResult(path string) *Result {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return nil
	}
	var r Result
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// waitResult 轮询结果文件直到出现或超时。子进程写文件是一次性 WriteFile，
// 读到不完整 JSON 时当作还没写完，继续等。
func waitResult(path string, timeout time.Duration) (Result, error) {
	deadline := time.Now().Add(timeout)
	for {
		if r := readResult(path); r != nil {
			return *r, nil
		}
		if time.Now().After(deadline) {
			return Result{}, errors.New("等待管理员任务超时（可能未确认 UAC 提示）")
		}
		time.Sleep(300 * time.Millisecond)
	}
}
