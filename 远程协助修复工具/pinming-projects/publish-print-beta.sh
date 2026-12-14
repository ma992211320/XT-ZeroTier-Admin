#!/usr/bin/env bash
# 用法：publish-print-beta.sh CSx.y.z；生成独立测试候选，不递增计数器。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-print-beta.sh" "$@"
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
VER="${1:?必须显式指定测试版本 CSx.y.z}"
[[ "$VER" =~ ^CS([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo '版本号格式错误' >&2; exit 1; }
FILEVER="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}.0"
echo "=== XT远程打印 测试版 $VER ==="

echo "=== 测试 ==="
go test ./internal/rprint/ ./internal/printsvc/ ./internal/update/ ./cmd/printd/ ./cmd/printd7/

echo "=== 编译 ==="
(cd cmd/printd && go-winres make --product-version "$VER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 go build -tags desktop,production \
	-ldflags="-w -s -H windowsgui -X main.AppVersion=$VER" -o bin/XTRemotePrint.exe ./cmd/printd
(cd cmd/printd7 && go-winres make --product-version "$VER" --file-version "$FILEVER")
XT_INTERNAL_INSTALLER_BUILD=1 ./build-print7.sh "$VER"
for exe in bin/XTRemotePrint.exe bin/XTRemotePrint7-x64.exe bin/XTRemotePrint7-x86.exe; do
	if ! grep -aqF "$VER" "$exe"; then
		echo "$exe 里没有写进版本号 $VER" >&2
		exit 1
	fi
done

echo "=== 安装包 ==="
xvfb-run -a wine "$ISCC" "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" installer/print-setup.iss

echo "=== 收集候选包 ==="
mkdir -p "$DL"
cp -f "installer/Output/XT远程打印-Setup-$VER.exe" "$DL/测试版-XT远程打印-Setup-$VER.exe"
chmod 644 "$DL"/测试版-XT远程打印-*"$VER".exe

echo "候选已生成（未发布） XT远程打印 测试版 $VER："
ls -lh "$DL"/测试版-XT远程打印-*"$VER".exe
