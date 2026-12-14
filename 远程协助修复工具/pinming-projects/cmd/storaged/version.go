package main

// AppVersion 储存端版本号。
// 必须与 installer/storage-setup.iss 里的 MyAppVersion 一致，
// build.ps1 会校验，不一致直接拒绝打包。
// 测试版由 publish-beta.sh 在编译时用 -ldflags -X 改成 CS 版本号（如 CS1.0.12），
// 所以这里是 var 不是 const。
var AppVersion = "1.0.75"
