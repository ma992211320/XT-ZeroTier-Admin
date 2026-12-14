#!/usr/bin/env bash
# 在独立源码副本中生成助手正式安装候选（内含 Agent）；不发布。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-stable.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
VER="$(sed -n 's/^var AppVersion = "\([0-9.]*\)"$/\1/p' "$ROOT/cmd/assist/version.go")"
ISSVER="$(sed -n 's/^#define MyAppVersion "\([0-9.]*\)"$/\1/p' "$ROOT/installer/setup.iss")"
[[ "$VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '版本号格式错误' >&2; exit 1; }
[[ "$VER" == "$ISSVER" ]] || { echo "版本不一致：version.go=$VER setup.iss=$ISSVER" >&2; exit 1; }
FILEVER="$VER.0"
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
WINRES_BIN="${WINRES_BIN:-/root/go/bin/go-winres}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=1 -buildvcs=false' GOMAXPROCS=2
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}" WINEARCH="${WINEARCH:-win32}" WINEDLLOVERRIDES="mscoree,mshtml=" WINEDEBUG=-all
ISCC="${ISCC:-$WINEPREFIX/drive_c/Program Files/Inno Setup 6/ISCC.exe}"

cd "$ROOT"
# 只跑能在 Linux 上跑的包（与 publish-beta.sh 相同；ztsetup/boxsetup 等依赖 Windows API）
"$GO_BIN" test ./internal/access ./internal/prodlock ./internal/pmnet ./internal/pminstall ./internal/inidoc ./internal/remoteassist ./internal/update
(cd cmd/assist && "$WINRES_BIN" make --arch amd64 --product-version "$VER" --file-version "$FILEVER")
(cd cmd/agent && "$WINRES_BIN" make --arch amd64 --product-version "$VER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 "$GO_BIN" build -ldflags="-w -s" -o bin/PinmingLockAgent.exe ./cmd/agent
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags desktop,production -ldflags="-w -s -H windowsgui -X main.ReleaseChannel=stable" -o bin/PinmingRemoteAssist.exe ./cmd/assist

setup="XT远程修复助手-Setup-$VER.exe"
rm -f "installer/Output/$setup"
(cd installer && xvfb-run -a wine "$ISCC" /Q "/DMyFileVersion=$FILEVER" setup.iss)
[[ -s "installer/Output/$setup" ]] || { echo "安装包没有生成: $setup" >&2; exit 1; }
# 内部程序只供安装器打包，不再导出绿色版。
cp "installer/Output/$setup" "$XT_PACKAGE_DIR/$setup.part"
chmod 644 "$XT_PACKAGE_DIR/$setup.part"
mv "$XT_PACKAGE_DIR/$setup.part" "$XT_PACKAGE_DIR/$setup"
echo "正式安装候选已生成（未发布）: $setup"
