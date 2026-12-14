# XT远程打印 Mac 版：在 Mac 上编译打包

Mac 版是使用端：Mac 添加办公室 Windows 电脑共享的打印机，在任何软件里点打印就从办公室出纸，Mac 上不用装打印机驱动。原理和接口见 `docs/printer-mac.md`。

## 1. 准备（只做一次）

1. 装 Go：到 <https://golang.google.cn/dl/> 下载 macOS 安装包（Apple 芯片选 `darwin-arm64.pkg`，Intel 选 `darwin-amd64.pkg`），双击安装。
2. 装命令行工具：打开「终端」，执行 `xcode-select --install`，按提示安装。已经装过会提示 already installed，不用管。

## 2. 编译打包

在「终端」里进入解压出来的源码目录，执行：

```sh
cd ~/Downloads/XTRemotePrint-Mac-src     # 换成实际解压的位置
chmod +x mac/build-mac.sh
./mac/build-mac.sh
```

一两分钟后生成 `dist/XT远程打印-Mac-1.0.0.pkg`。同一个安装包 Apple 芯片和 Intel 的 Mac 都能装。

- 指定版本号：`./mac/build-mac.sh 1.0.1`
- 打测试版：`BETA=1 ./mac/build-mac.sh 1.0.1`，生成 `测试版-XT远程打印-Mac-CS1.0.1.pkg`

Mac 版只用 Go 自带的库，编译时不用联网下载依赖。

## 3. 安装和使用

1. 双击 `.pkg` 安装，要输入本机登录密码。装完会自动用浏览器打开设置页面（`http://127.0.0.1:9641`）。以后在「应用程序」里双击「XT远程打印」也能打开。
2. 点「搜索」找到办公室电脑，选打印机，点「添加」。
3. 在 Word、WPS、预览、浏览器等任何软件里点打印，选刚添加的打印机即可。

办公室电脑要先装最新版 XT远程打印（安装版）并开启共享，旧版不支持 Mac 打印，添加时会提示升级。

**没有签名时的提示**：没有 Apple 开发者账号签名公证的安装包，从网上下载后双击会提示「无法验证开发者」。到「系统设置 → 隐私与安全性」，在下方找到这个安装包，点「仍要打开」。在编译的这台 Mac 上直接双击 `dist/` 里的安装包一般不会被拦。

## 4. 签名和公证（可选，正式发给客户时建议做）

需要 Apple 开发者账号（每年 99 美元），在钥匙串里装好「Developer ID Application」和「Developer ID Installer」两个证书，然后：

```sh
xcrun notarytool store-credentials xt     # 只做一次，按提示填 Apple ID、团队 ID、App 专用密码
APP_SIGN="Developer ID Application: 公司名 (TEAMID)" \
PKG_SIGN="Developer ID Installer: 公司名 (TEAMID)" \
NOTARY_PROFILE=xt \
./mac/build-mac.sh
```

签名公证后的安装包，客户双击直接就能装，不会被拦。

## 5. 卸载

在「终端」执行（要输入登录密码）：

```sh
sudo "/Library/Printers/XTRemotePrint/uninstall.sh"
```

会删除本机添加的远程打印机、后台服务、程序和设置，办公室电脑不受影响。

## 6. 装在哪里、出问题看哪里

| 内容 | 位置 |
|---|---|
| 设置页面程序 | `/Applications/XT远程打印.app` |
| 后台服务程序、卸载脚本 | `/Library/Printers/XTRemotePrint/` |
| 后台服务（开机自启，root 运行） | `/Library/LaunchDaemons/com.xt.remoteprint.plist` |
| 设置、打印记录、每台打印机的 PPD | `/Library/Application Support/XTRemotePrint/` |
| 后台服务日志 | `/Library/Logs/XTRemotePrint.log`（可用「控制台」App 打开） |

- 服务状态：`sudo launchctl print system/com.xt.remoteprint | head -20`
- 重启服务：`sudo launchctl kickstart -k system/com.xt.remoteprint`
- 系统打印队列：`lpstat -v`（XT 添加的打印机地址都是 `socket://127.0.0.1:196xx`）

## 7. 第一次装好后请实测（对应 docs/printer-mac.md 第 7 节）

- [ ] Word、WPS、预览（PDF）、Safari 网页各打印一份，内容和排版正确
- [ ] 打 2 份，确认出 2 份而不是 4 份
- [ ] 双面、A3、纸盒、黑白在纸上生效
- [ ] 办公室电脑关机时打印：作业留在 Mac 的打印队列，开机后自动打出
- [ ] 办公室电脑的打印记录里显示「来自 Mac 电脑名」和文档名
- [ ] 卸载后「系统设置 → 打印机与扫描仪」里没有残留
