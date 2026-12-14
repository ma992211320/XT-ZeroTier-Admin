package meshdesk

import (
	"encoding/json"
	"os"
	"pinming-remote/internal/meshrule"
)

func dnsProtectionEnabled(st meshrule.Settings) bool {
	return st.DNSProtection || len(st.Applications) > 0
}

// Only Windows opts into a core-backed global route when independent DNS
// protection is requested. Linux retains its existing global routing behavior.
func (p *winPlatform) CoreRules(st meshrule.Settings) meshrule.Settings {
	if st.Mode == meshrule.ModeGlobal && (dnsProtectionEnabled(st) || p.clashTakeover) {
		st.Mode = meshrule.ModeGlobalDNS
	}
	return st
}

func (a *App) SaveIndependentDNSProtection(enabled bool) string {
	st := loadRuleSettings()
	if raw, err := os.ReadFile(rulesPath()); err == nil {
		if err = json.Unmarshal(raw, &st); err != nil {
			return "设置文件损坏，未修改 DNS 保护"
		}
	} else if !os.IsNotExist(err) {
		return err.Error()
	}
	if !enabled && len(st.Applications) > 0 {
		return "应用保护仍启用，DNS 防泄漏会保持开启；请先停用应用保护再关闭"
	}
	st.DNSProtection = enabled
	if err := saveRuleSettings(st); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}
