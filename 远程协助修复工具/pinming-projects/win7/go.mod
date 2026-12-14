// XT远程打印 Win7 版专用的依赖清单，由 build-print7.sh 使用。
// Go 1.20 是最后一个支持 Win7 的版本，这里的依赖都要选 Go 1.20 能编的旧版。
module pinming-projects

go 1.20

require (
	golang.org/x/sys v0.28.0
	golang.org/x/text v0.21.0
)
