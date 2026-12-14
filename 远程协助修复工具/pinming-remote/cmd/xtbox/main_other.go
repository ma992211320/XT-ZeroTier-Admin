//go:build !windows

package main

// 盒子只有 Windows 版；这里只为在服务器上跑单测。
var AppVersion = "dev"

func main() {}
