package update

import (
	"strconv"
	"strings"
)

const waitPIDFlag = "--wait-pid"

// ParseWaitPID 从命令行读更新重启参数；没有或非法时返回 0。
func ParseWaitPID(argv []string) int {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == waitPIDFlag {
			if i+1 >= len(argv) {
				return 0
			}
			return parsePID(argv[i+1])
		}
		if strings.HasPrefix(a, waitPIDFlag+"=") {
			return parsePID(strings.TrimPrefix(a, waitPIDFlag+"="))
		}
	}
	return 0
}

// WaitPIDArgs 新进程等待旧 PID 退出的启动参数。
func WaitPIDArgs(pid int) []string {
	if pid <= 0 {
		return nil
	}
	return []string{waitPIDFlag, strconv.Itoa(pid)}
}

func parsePID(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
