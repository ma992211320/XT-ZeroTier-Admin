#!/bin/sh
# 卸载 XT远程打印 Mac 版：删除本机添加的远程打印机、后台服务、程序和设置。
# 只影响这台 Mac，办公室电脑不受影响。
# 用法（在「终端」里执行，会要求输入本机登录密码）：
#   sudo "/Library/Printers/XTRemotePrint/uninstall.sh"
if [ "$(id -u)" != "0" ]; then
	exec /usr/bin/sudo "$0" "$@"
fi

DIR=/Library/Printers/XTRemotePrint
if [ -x "$DIR/XTRemotePrint" ]; then
	"$DIR/XTRemotePrint" -remove-queues
fi
/bin/launchctl bootout system/com.xt.remoteprint 2>/dev/null || true

/bin/rm -f /Library/LaunchDaemons/com.xt.remoteprint.plist
/bin/rm -rf "/Applications/XT远程打印.app"
/bin/rm -rf "/Library/Application Support/XTRemotePrint"
/bin/rm -f /Library/Logs/XTRemotePrint.log
/bin/rm -rf "$DIR"
/usr/sbin/pkgutil --forget com.xt.remoteprint.pkg >/dev/null 2>&1 || true
echo "XT远程打印 已卸载。"
