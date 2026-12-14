package main

import (
	"os"
	"path/filepath"
)

// runUninstallCleanup 卸载程序（管理员）调用：做一遍「一键恢复」再删本助手的数据。
// 和手动恢复的区别：ZeroTier 一律保留（别的 XT 软件也在用，网络身份不能丢）；
// 正在运行的软件的配置跳过（那时改了也会被它写回去），其余照做；最后删 %APPDATA%\XTLockHelper（登录、安装记录、工具缓存），
// 只留 device.bin：账号租期按它认电脑，删了重装会被当成换电脑扣 3 天。
func runUninstallCleanup() {
	plan := NewApp().RestorePlan()
	var items []restoreItem
	for _, it := range plan.Items {
		if it.Kind == itemZtRemove || it.Running {
			continue
		}
		items = append(items, it)
	}
	if len(items) > 0 {
		_, _ = restoreItems(items)
	}
	entries, _ := os.ReadDir(dataDir())
	for _, e := range entries {
		if e.Name() != "device.bin" {
			_ = os.RemoveAll(filepath.Join(dataDir(), e.Name()))
		}
	}
}
