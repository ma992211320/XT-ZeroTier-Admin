#!/usr/bin/env bash
# 在独立源码副本中生成双端测试安装候选包，不发布。
# 项目管理用法：publish-beta.sh CSx.y.z。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-beta.sh" "$@"
DL="${XT_PACKAGE_DIR:?}"
export PATH="/opt/gotc/go/bin:${PATH}:/root/go/bin:${HOME}/go/bin"
# 这台服务器内存小：编译 modernc sqlite 时并发高了会把机器拖死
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
echo "=== 测试版 $VER ==="

echo "=== 测试 ==="
go test ./internal/... ./cmd/...

echo "=== 编译 ==="
LDF="-w -s -H windowsgui -X main.AppVersion=$VER"
(cd cmd/storaged && go-winres make --product-version "$VER" --file-version "$FILEVER")
(cd cmd/client && go-winres make --product-version "$VER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="$LDF" -o bin/PinmingProjectsStorage.exe ./cmd/storaged
GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="$LDF" -o bin/PinmingProjectsClient.exe ./cmd/client
for exe in bin/PinmingProjectsStorage.exe bin/PinmingProjectsClient.exe; do
	if ! grep -aqF "$VER" "$exe"; then # 不用管道：pipefail 下 grep -q 提前退出会让 strings 收到 SIGPIPE
		echo "$exe 里没有写进版本号 $VER" >&2
		exit 1
	fi
done

echo "=== 安装包 ==="
xvfb-run -a wine "$ISCC" "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" installer/storage-setup.iss
xvfb-run -a wine "$ISCC" "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" installer/client-setup.iss

echo "=== 收集候选包 ==="
mkdir -p "$DL"
# 仅收集安装包；bin 中的 exe 只是安装器的内部程序。
for k in 储存端 用户端; do
	cp -f "installer/Output/XT项目管理-$k-Setup-$VER.exe" "$DL/测试版-XT项目管理-$k-Setup-$VER.exe"
done
chmod 644 "$DL"/测试版-XT项目管理-*"$VER".exe


echo "候选已生成（未发布）测试版 $VER："
ls -lh "$DL"/测试版-XT项目管理-*"$VER".exe
echo "未发布，现有机器不会收到此候选。"
