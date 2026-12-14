//go:build !windows

package main

// remoteUpdate 非 Windows 不支持自动安装，只回报一句。
func (rt *Runtime) remoteUpdate() {
	rt.setUpdateNote("这台储存端不是 Windows，不支持远程更新")
}
