#!/usr/bin/env bash
# 在独立源码副本中生成免费打印正式安装候选包（内含 Win7 子程序）；不发布。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-print.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
DL="${XT_PACKAGE_DIR:?}"
export PATH="/opt/gotc/go/bin:${PATH}:/root/go/bin:${HOME}/go/bin"
export GOMAXPROCS="${GOMAXPROCS:-1}" GOFLAGS="${GOFLAGS:--p=1}"
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}"
export WINEARCH="${WINEARCH:-win32}"
export WINEDLLOVERRIDES="mscoree,mshtml="
export WINEDEBUG=-all
ISCC="${ISCC:-$WINEPREFIX/drive_c/Program Files/Inno Setup 6/ISCC.exe}"

cd "$ROOT"
VER="$(grep -oE 'AppVersion = "[0-9.]+"' cmd/printd/version.go | grep -oE '[0-9.]+')"
ISS_VER="$(grep -oE '#define MyAppVersion "[0-9.]+"' installer/print-setup.iss | grep -oE '[0-9.]+')"
VER7="$(grep -oE 'AppVersion = "[0-9.]+"' cmd/printd7/version.go | grep -oE '[0-9.]+')"
if [[ -z "$VER" || "$VER" != "$ISS_VER" || "$VER" != "$VER7" ]]; then
	echo "版本号不一致：printd/version.go=$VER printd7/version.go=$VER7 print-setup.iss=$ISS_VER" >&2
	exit 1
fi
echo "=== XT远程打印 正式版 $VER ==="

echo "=== 测试 ==="
go test ./internal/rprint/ ./internal/printsvc/ ./internal/update/ ./cmd/printd/ ./cmd/printd7/

echo "=== 编译 ==="
(cd cmd/printd && go-winres make)
GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="-w -s -H windowsgui" \
	-o bin/XTRemotePrint.exe ./cmd/printd
(cd cmd/printd7 && go-winres make)
XT_INTERNAL_INSTALLER_BUILD=1 ./build-print7.sh

echo "=== 安装包 ==="
xvfb-run -a wine "$ISCC" "/DMyFileVersion=${VER}.0" installer/print-setup.iss

echo "=== 收集候选包 ==="
mkdir -p "$DL"
cp -f "installer/Output/XT远程打印-Setup-$VER.exe" "$DL/XT远程打印-Setup-$VER.exe"
chmod 644 "$DL"/XT远程打印-*"$VER".exe
echo "候选已生成（未发布） XT远程打印 $VER："
ls -lh "$DL"/XT远程打印-*"$VER".exe
