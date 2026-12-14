package main

// AppVersion 远程打印版本号。
// 必须与 installer/print-setup.iss 里的 MyAppVersion 一致。
// 测试版由 publish-print-beta.sh 在编译时用 -ldflags -X 改成 CS 版本号（如 CS1.0.1），
// 所以这里是 var 不是 const。
var AppVersion = "1.0.0"
