package main

// AppVersion 当前版本。发版时改这里，并保持 installer/setup.iss 的
// MyAppVersion 一致（build.ps1 会校验）。发布文件名必须带同样的版本号：
//
//	安装版  XT远程修复助手-Setup-2.1.0.exe
//	绿色版  XT远程修复助手-2.1.0.exe
//
// 服务器 /api/assist/latest 靠文件名解析版本，客户端据此提示更新。
var AppVersion = "3.2.9"

// 测试包通过构建参数覆盖，不改正式版本号。
var ReleaseChannel = "stable"
