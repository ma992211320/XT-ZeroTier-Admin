//go:build paidprint && paidclient

package rprint

// 收费版用户端：要打印的电脑装，添加服务端的打印机、登录付款。
// 服务名、数据目录、本机端口段与服务端都不同，两个可以装在同一台电脑上。
const PaidEdition = true
const PaidRole = "client"
const DefaultPort = 9650 // 服务端的共享端口，搜索和添加时用
const localPortBase = 20900
const localPortMax = 21159
const LocalPortPrefix = "XTPPC_"
const DataDirName = "XTPaidPrintClient"
const ProductTitle = "XT远程打印收费版用户端"
const FirewallRuleName = "XT远程打印收费版用户端"
