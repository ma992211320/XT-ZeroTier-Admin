package probe

import (
	"strings"
	"testing"

	"pinming-remote/internal/model"
)

func TestClassifyLockLevel(t *testing.T) {
	// 复现现场：服务日志有锁号 + Agent Error + 授权项为 0 → 不能判 ok
	errInfo := &model.LockInfo{Error: "没明文", LockNumber: "PMS-N00001"}
	lv, sum := classifyLockLevel(errInfo, 0, true, false, true)
	if lv != "warn" || !strings.Contains(sum, "暂无授权明细") {
		t.Errorf("仅有锁号+Error 应为 warn，got %s %s", lv, sum)
	}

	okInfo := &model.LockInfo{LockNumber: "PMS-N00001"}
	lv, _ = classifyLockLevel(okInfo, 3, true, false, true)
	if lv != "ok" {
		t.Errorf("有授权项应为 ok，got %s", lv)
	}

	// 仅有锁号、无 Error、无授权项：也不算 ok
	onlyNo := &model.LockInfo{LockNumber: "PMS-N00001"}
	lv, _ = classifyLockLevel(onlyNo, 0, true, false, true)
	if lv != "warn" {
		t.Errorf("仅有锁号无授权项应为 warn，got %s", lv)
	}
}
