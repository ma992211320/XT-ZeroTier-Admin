package winplace

import (
	"errors"
	"time"

	"pinming-projects/internal/elevate"
)

// TaskWebClient 提权短任务：把 WebClient 设为自动启动并拉起。
const TaskWebClient = "webclient"

// HandleElevated 提权子进程入口。认识的任务返回 true。
func HandleElevated(t *elevate.Task) bool {
	if t == nil || t.Name != TaskWebClient {
		return false
	}
	msg, err := doFixWebClient()
	if err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
		return true
	}
	_ = elevate.WriteResult(t.ResultPath, true, msg)
	return true
}

// FixWebClient 弹一次 UAC，把 WebClient 设为自动启动并启动。
func FixWebClient() (string, error) {
	if elevate.IsElevated() {
		return doFixWebClient()
	}
	res, err := elevate.Run(TaskWebClient, nil, 90*time.Second)
	if err != nil {
		return "", err
	}
	if !res.Ok {
		return "", errors.New(res.Message)
	}
	return res.Message, nil
}
