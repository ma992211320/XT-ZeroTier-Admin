//go:build paidprint && !paidclient

package rprint

// 收费版服务端：接打印机的电脑装，共享打印机、收款、看用户列表。
// 沿用收费版 1.0.0 的服务名、数据目录和防火墙规则名，旧版可以直接升级。
const PaidEdition = true
const PaidRole = "server"
const DefaultPort = 9650
const localPortBase = 20640
const localPortMax = 20899
const LocalPortPrefix = "XTPP_"
const DataDirName = "XTPaidPrint"
const ProductTitle = "XT远程打印收费版服务端"
const FirewallRuleName = "XT远程打印收费版"
