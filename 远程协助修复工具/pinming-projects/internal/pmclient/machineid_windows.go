//go:build windows

package pmclient

import "golang.org/x/sys/windows/registry"

// machineGUID 读 Windows 的 MachineGuid。装机时生成、重装系统才会变，
// 是这台机器最稳的标识；读不到就返回空串，指纹回落到机器名+用户名。
func machineGUID() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("MachineGuid")
	if err != nil {
		return ""
	}
	return v
}
