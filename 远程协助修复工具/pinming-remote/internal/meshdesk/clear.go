package meshdesk

import (
	"pinming-remote/internal/meshguard"
)

// RunClear 卸载时以管理员身份调用：撤掉本程序加过的路由、DNS 和保护，恢复直连。
// 返回 0 表示恢复完成，非 0 表示恢复记录还在，调用方应停止卸载。
func RunClear() int {
	if err := reapOrphanedCore(); err != nil {
		watchLog("旧内核尚未退出，保留网络恢复记录：" + err.Error())
		return 1
	}
	st := loadRuleSettings()
	st.Applications = nil
	st.DNSProtection = false
	st.FollowExitTimeZone = false
	st.FollowExitLanguage = false
	st.FollowBrowserLanguage = ""
	if st.Mode == "apps" {
		st.Mode = "global"
	}
	if err := saveRuleSettings(st); err != nil {
		watchLog("保存解除保护设置失败：" + err.Error())
		return 1
	}
	if err := syncDNSProtection(false); err != nil {
		watchLog("恢复 DNS 设置失败：" + err.Error())
		return 1
	}
	if err := restoreClashForRecovery(); err != nil {
		watchLog("恢复 Clash 交接失败：" + err.Error())
		return 1
	}
	if err := restoreExitLocale(); err != nil {
		watchLog("恢复语言和时区失败：" + err.Error())
		return 1
	}
	if _, err := syncBrowserLanguages("", ""); err != nil {
		watchLog("恢复浏览器语言失败：" + err.Error())
		return 1
	}
	if err := meshguard.Apply(nil); err != nil {
		watchLog("解除应用保护失败：" + err.Error())
		return 1
	}
	clearRoutes("卸载")
	if err := (&winPlatform{}).cleanupTransport(); err != nil {
		watchLog("恢复 ZeroTier 直连路由失败：" + err.Error())
		return 1
	}
	return 0
}
