package prodlock

import (
	"strconv"

	"pinming-remote/internal/elevate"
)

// TaskRepair 提权写业务目录 jencli.ini（安装目录在 Program Files 时需要）。
const TaskRepair = "prodlock-repair"

// HandleElevated 提权子进程入口。参数：exePath host port。
func HandleElevated(t *elevate.Task) bool {
	if t.Name != TaskRepair {
		return false
	}
	if len(t.Args) < 3 {
		_ = elevate.WriteResult(t.ResultPath, false, "修复任务参数不全")
		return true
	}
	port, _ := strconv.Atoi(t.Args[2])
	msg, err := Repair(Options{
		ExePath:  t.Args[0],
		Expected: Expected{Host: t.Args[1], Port: port},
	})
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
		return true
	}
	_ = elevate.WriteResult(t.ResultPath, true, msg)
	return true
}
