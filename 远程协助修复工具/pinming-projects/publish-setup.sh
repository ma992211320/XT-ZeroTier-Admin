#!/usr/bin/env bash
# 在独立源码副本中先编译双端程序，再生成安装候选包；不复用原 bin。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-setup.sh" "$@"
DL="${XT_PACKAGE_DIR:?}"
export PATH="/opt/gotc/go/bin:${PATH}:/tmp/go/bin:/root/go/bin:${HOME}/go/bin"
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}"
export WINEARCH="${WINEARCH:-win32}"
export WINEDLLOVERRIDES="mscoree,mshtml="
export WINEDEBUG=-all
ISCC="${ISCC:-$WINEPREFIX/drive_c/Program Files/Inno Setup 6/ISCC.exe}"

ver_of() {
	grep -oE 'AppVersion = "[0-9.]+"' "$1" | grep -oE '[0-9.]+'
}

STOR_VER="$(ver_of "$ROOT/cmd/storaged/version.go")"
CLI_VER="$(ver_of "$ROOT/cmd/client/version.go")"
if [[ -z "$STOR_VER" || -z "$CLI_VER" ]]; then
	echo "读不到 version.go 里的版本号" >&2
	exit 1
fi

if [[ ! -x "$ISCC" && ! -f "$ISCC" ]]; then
	echo "未找到 ISCC.exe：$ISCC" >&2
	echo "请先用 Wine 安装 Inno Setup 6 到 $WINEPREFIX" >&2
	exit 1
fi
cd "$ROOT"
mkdir -p bin
echo "=== 测试 ==="
go test ./internal/...

echo "=== 资源 ==="
(cd cmd/storaged && go-winres make)
(cd cmd/client && go-winres make)

# 这两个 exe 仅供安装器打包，不作为绿色版候选导出。
echo "=== 编译安装器内部程序 ==="
GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="-w -s -H windowsgui" \
	-o bin/PinmingProjectsStorage.exe ./cmd/storaged
GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="-w -s -H windowsgui" \
	-o bin/PinmingProjectsClient.exe ./cmd/client

echo "=== 储存端 Setup $STOR_VER ==="
xvfb-run -a wine "$ISCC" "/DMyFileVersion=${STOR_VER}.0" installer/storage-setup.iss
echo "=== 用户端 Setup $CLI_VER ==="
xvfb-run -a wine "$ISCC" "/DMyFileVersion=${CLI_VER}.0" installer/client-setup.iss

STOR_NAME="XT项目管理-储存端-Setup-${STOR_VER}.exe"
CLI_NAME="XT项目管理-用户端-Setup-${CLI_VER}.exe"
mkdir -p "$DL"
cp -f "installer/Output/${STOR_NAME}" "$DL/${STOR_NAME}"
cp -f "installer/Output/${CLI_NAME}" "$DL/${CLI_NAME}"
chmod 644 "$DL/${STOR_NAME}" "$DL/${CLI_NAME}"

echo "候选已生成（未发布）安装版:"
ls -lh "$DL/${STOR_NAME}" "$DL/${CLI_NAME}"
echo "候选不会清理正式版本；项目管理双端仅提供安装版。"
