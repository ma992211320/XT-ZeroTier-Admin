package main

// AppVersion Win7 版版本号。必须与 installer/print7-setup.iss 里的 MyAppVersion 一致。
// 测试版由 publish-print7-beta.sh 编译时用 -ldflags -X 改成 CS 版本号。
var AppVersion = "1.0.0"
