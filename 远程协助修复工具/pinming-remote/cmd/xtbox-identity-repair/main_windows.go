package main

import (
	"golang.org/x/sys/windows"
	"pinming-remote/internal/boxrelayclient"
)

func dialog(message string, style uint32) int32 {
	text, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("XT盒子 · ZeroTier 身份权限")
	answer, _ := windows.MessageBox(0, text, title, style|windows.MB_SETFOREGROUND)
	return answer
}

func main() {
	if !windows.GetCurrentProcessToken().IsElevated() {
		dialog("请右键点此文件，选择「以管理员身份运行」。", windows.MB_ICONINFORMATION)
		return
	}
	if !checkDirectories() {
		return
	}
	status := boxrelayclient.CheckIdentityACL(false)
	if status == boxrelayclient.IdentityACLRepairable {
		const yes = 6 // WinUser.h IDYES
		if dialog("发现 ZeroTier 身份文件仍允许普通用户读取。\n\n是否移除这项读取权限？仅修改这一份文件的读取权限，保留节点身份和网络设置。", windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2) != yes {
			return
		}
		status = boxrelayclient.CheckIdentityACL(true)
	}
	var message string
	switch status {
	case boxrelayclient.IdentityACLReady:
		message = "身份文件已通过权限校验。请回到 XT盒子点「刷新状态」。"
	case boxrelayclient.IdentityACLRepaired:
		message = "已移除普通用户的读取权限，复查通过。请回到 XT盒子点「刷新状态」。"
	case boxrelayclient.IdentityACLDirectory:
		message = "ZeroTier 数据目录的权限未通过校验。请把此窗口截图发给项目维护者。"
	case boxrelayclient.IdentityACLUnavailable:
		message = "无法安全打开 ZeroTier 身份文件或数据目录。请把此窗口截图发给项目维护者。"
	case boxrelayclient.IdentityACLOwner:
		message = "ZeroTier 身份文件的所有者未通过校验。请把此窗口截图发给项目维护者。"
	case boxrelayclient.IdentityACLOther:
		message = "ZeroTier 身份文件有其他需要核对的权限。请把此窗口截图发给项目维护者。"
	case boxrelayclient.IdentityACLRestored:
		message = "新权限复查失败，已恢复原有权限。请把此窗口截图发给项目维护者。"
	case boxrelayclient.IdentityACLRollbackErr:
		message = "新权限复查失败，恢复原权限时 Windows 也返回错误。请把此窗口截图发给项目维护者。"
	default:
		message = "Windows 未能保存此项权限调整。请把此窗口截图发给项目维护者。"
	}
	dialog(message+"\n\n结果代码  "+string(status), windows.MB_ICONINFORMATION)
}

func checkDirectories() bool {
	const yes = 6 // WinUser.h IDYES
	const confirm = windows.MB_YESNO | windows.MB_ICONQUESTION | windows.MB_DEFBUTTON2
	for changed := 0; changed <= 2; changed++ {
		status, dir := boxrelayclient.CheckIdentityParent("")
		if status == boxrelayclient.ParentACLReady {
			return true
		}
		if status == boxrelayclient.ParentACLCanRepair && changed < 2 {
			if dialog("目录  "+dir+"\n\n权限条目已通过检查，当前管理员个人是该目录的所有者。盒子要求使用系统认可的所有者。\n\n是否将这个目录的所有者改为本机 Administrators 组？只调整此目录的所有者。", confirm) != yes {
				return false
			}
			status, dir = boxrelayclient.CheckIdentityParent(dir)
			if status == boxrelayclient.ParentACLFixed || status == boxrelayclient.ParentACLReady {
				continue
			}
		}
		var reason string
		switch status {
		case boxrelayclient.ParentACLOpen:
			reason = "Windows 无法安全打开目录。"
		case boxrelayclient.ParentACLDescriptor:
			reason = "Windows 无法读取完整的目录权限。"
		case boxrelayclient.ParentACLPermissions:
			reason = "目录含有需要单独核对的权限条目。"
		case boxrelayclient.ParentACLOwner:
			reason = "目录所有者与当前管理员账户不同，需单独核对。"
		case boxrelayclient.ParentACLRestored:
			reason = "更改后复查未通过，已恢复原所有者。"
		case boxrelayclient.ParentACLRestoreErr:
			reason = "更改后复查与恢复原所有者都未通过，请联系项目维护者。"
		default:
			reason = "Windows 未能完成所有者调整。"
		}
		dialog("目录  "+dir+"\n\n"+reason+"\n\n结果代码  "+string(status), windows.MB_ICONINFORMATION)
		return false
	}
	return false
}
