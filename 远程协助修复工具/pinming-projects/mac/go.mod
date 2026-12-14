// XT远程打印 Mac 版专用的依赖清单，由 mac/build-mac.sh 使用。
// Mac 版只用 Go 标准库，所以不需要 go.sum，编译时也不用联网下载依赖。
module pinming-projects

go 1.21
