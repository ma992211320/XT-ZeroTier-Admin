#!/usr/bin/env bash
# 用 Go 1.20（最后一个支持 Win7 的版本）编译 XT远程打印 Win7 版，输出
#   bin/XTRemotePrint7-x64.exe、bin/XTRemotePrint7-x86.exe
# 主模块依赖的新版 x/sys 要求新 Go，所以把用到的包拷到临时目录，
# 配上 win7/go.mod（同样叫 pinming-projects，import 路径不用改）单独编译。
# 仅由安装候选入口调用；版本号默认取 cmd/printd7/version.go。
set -euo pipefail

[[ "${XT_INTERNAL_INSTALLER_BUILD:-}" == 1 ]] || { echo 'Win7 内部程序不再单独发行，请用 publish-print.sh 或 publish-print-beta.sh 生成安装包。' >&2; exit 1; }

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "build-print7.sh" "$@"
GO120="${GO120:-/opt/go120/bin/go}"
VER="${1:-}"
cd "$ROOT"
if [[ ! -x "$GO120" ]]; then
	echo "找不到 Go 1.20：$GO120（从 https://golang.google.cn/dl/ 下载 go1.20.14 解压到 /opt/go120）" >&2
	exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/internal" "$TMP/cmd"
for p in rprint printsvc update winsys gbk ztsetup elevate panel legal; do
	cp -r "internal/$p" "$TMP/internal/"
done
cp -r cmd/printd7 "$TMP/cmd/"
find "$TMP" -name '*_test.go' -delete
cp win7/go.mod win7/go.sum "$TMP/"

LDF="-w -s -H windowsgui"
if [[ -n "$VER" ]]; then
	LDF="$LDF -X main.AppVersion=$VER"
fi
export GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local
mkdir -p bin
(cd "$TMP" && GOOS=windows GOARCH=amd64 "$GO120" build -trimpath -ldflags="$LDF" -o "$ROOT/bin/XTRemotePrint7-x64.exe" ./cmd/printd7)
(cd "$TMP" && GOOS=windows GOARCH=386 "$GO120" build -trimpath -ldflags="$LDF" -o "$ROOT/bin/XTRemotePrint7-x86.exe" ./cmd/printd7)
echo "Win7 版已编译：bin/XTRemotePrint7-x64.exe、bin/XTRemotePrint7-x86.exe"
