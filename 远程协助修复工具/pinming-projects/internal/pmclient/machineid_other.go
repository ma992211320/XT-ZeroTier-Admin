//go:build !windows

package pmclient

// machineGUID 非 Windows 上没有等价物，指纹回落到机器名+用户名。
func machineGUID() string { return "" }
