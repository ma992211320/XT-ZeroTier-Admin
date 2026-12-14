#!/usr/bin/env bash
# 在 Mac 上编译 XT远程打印 Mac 版并打成安装包，输出到 dist/：
#   XT远程打印-Mac-<版本>.pkg            正式版
#   测试版-XT远程打印-Mac-CS<版本>.pkg    测试版（BETA=1）
#
# 需要：macOS 上装好 Go 1.21 以上（https://golang.google.cn/dl/）和 Xcode 命令行工具（xcode-select --install）。
# 用法：
#   ./mac/build-mac.sh [版本号]          版本号默认取 cmd/printd-mac/version.go
#   BETA=1 ./mac/build-mac.sh 1.0.1      打测试版
# 有 Apple 开发者账号时可签名并公证（不设就只做本机临时签名，别人安装时要在「隐私与安全性」里放行）：
#   APP_SIGN="Developer ID Application: 公司名 (TEAMID)"
#   PKG_SIGN="Developer ID Installer: 公司名 (TEAMID)"
#   NOTARY_PROFILE=xt   （先执行一次 xcrun notarytool store-credentials xt 保存账号）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
if [[ "$(uname)" != "Darwin" ]]; then
	echo "这个脚本要在 Mac 上执行（要用 lipo、pkgbuild 等 macOS 自带工具）" >&2
	exit 1
fi
command -v go >/dev/null || { echo "没装 Go：从 https://golang.google.cn/dl/ 下载 macOS 安装包装上后再执行" >&2; exit 1; }
command -v pkgbuild >/dev/null || { echo "没有 pkgbuild：先执行 xcode-select --install 装命令行工具" >&2; exit 1; }

VER="${1:-$(sed -n 's/^var AppVersion = "\(.*\)"/\1/p' cmd/printd-mac/version.go)}"
if [[ "${BETA:-}" == "1" ]]; then
	OUT_NAME="测试版-XT远程打印-Mac-CS${VER}.pkg"
else
	OUT_NAME="XT远程打印-Mac-${VER}.pkg"
fi
APP_NAME="XT远程打印.app"
echo "== 编译 XT远程打印 Mac 版 ${VER}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# 1. 编译：只拷 Mac 版用到的包，配上 mac/go.mod（只用标准库，不用联网）
SRC="$TMP/src"
mkdir -p "$SRC/internal" "$SRC/cmd"
for p in rprint macprint winsys; do
	cp -R "internal/$p" "$SRC/internal/"
done
cp -R cmd/printd-mac "$SRC/cmd/"
cp mac/go.mod "$SRC/"
LDF="-s -w -X main.AppVersion=${VER}"
for arch in arm64 amd64; do
	(cd "$SRC" && GOOS=darwin GOARCH=$arch CGO_ENABLED=0 GOFLAGS=-mod=mod GOTOOLCHAIN=local \
		go build -trimpath -ldflags="$LDF" -o "$TMP/XTRemotePrint-$arch" ./cmd/printd-mac)
done
lipo -create -output "$TMP/XTRemotePrint" "$TMP/XTRemotePrint-arm64" "$TMP/XTRemotePrint-amd64"
lipo -info "$TMP/XTRemotePrint"

# 2. 安装内容
PAY="$TMP/root"
DAEMON_DIR="$PAY/Library/Printers/XTRemotePrint"
APP="$PAY/Applications/$APP_NAME"
mkdir -p "$DAEMON_DIR" "$PAY/Library/LaunchDaemons" "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$TMP/XTRemotePrint" "$DAEMON_DIR/XTRemotePrint"
cp mac/uninstall.sh "$DAEMON_DIR/uninstall.sh"
cp mac/com.xt.remoteprint.plist "$PAY/Library/LaunchDaemons/"
cp "$TMP/XTRemotePrint" "$APP/Contents/MacOS/XTRemotePrint"
chmod 755 "$DAEMON_DIR/XTRemotePrint" "$DAEMON_DIR/uninstall.sh" "$APP/Contents/MacOS/XTRemotePrint"
chmod 644 "$PAY/Library/LaunchDaemons/com.xt.remoteprint.plist"

# App 图标
ICONSET="$TMP/AppIcon.iconset"
mkdir -p "$ICONSET"
for s in 16 32 128 256; do
	sips -z $s $s mac/AppIcon.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
	d=$((s * 2))
	sips -z $d $d mac/AppIcon.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"

cat >"$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>XTRemotePrint</string>
	<key>CFBundleIdentifier</key><string>com.xt.remoteprint.app</string>
	<key>CFBundleName</key><string>XT远程打印</string>
	<key>CFBundleDisplayName</key><string>XT远程打印</string>
	<key>CFBundleIconFile</key><string>AppIcon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>${VER}</string>
	<key>CFBundleVersion</key><string>${VER}</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
EOF

# 3. 签名：有开发者证书就正式签名（公证要求开启 hardened runtime），没有就临时签名
SIGN_ID="${APP_SIGN:--}"
SIGN_OPTS=(--force --sign "$SIGN_ID")
if [[ "$SIGN_ID" != "-" ]]; then
	SIGN_OPTS+=(--options runtime --timestamp)
fi
codesign "${SIGN_OPTS[@]}" "$DAEMON_DIR/XTRemotePrint"
codesign "${SIGN_OPTS[@]}" "$APP"

# 4. 打包。App 不允许被安装器「搬家」到别处已有的同名 App 上
pkgbuild --analyze --root "$PAY" "$TMP/component.plist" >/dev/null
/usr/libexec/PlistBuddy -c "Set :0:BundleIsRelocatable false" "$TMP/component.plist"
pkgbuild --root "$PAY" --component-plist "$TMP/component.plist" --scripts mac/scripts \
	--identifier com.xt.remoteprint.pkg --version "$VER" --install-location / "$TMP/core.pkg" >/dev/null

cat >"$TMP/distribution.xml" <<EOF
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
	<title>XT远程打印 ${VER}</title>
	<options customize="never" require-scripts="false" hostArchitectures="arm64,x86_64"/>
	<domains enable_localSystem="true"/>
	<volume-check><allowed-os-versions><os-version min="11.0"/></allowed-os-versions></volume-check>
	<choices-outline><line choice="default"/></choices-outline>
	<choice id="default" title="XT远程打印"><pkg-ref id="com.xt.remoteprint.pkg"/></choice>
	<pkg-ref id="com.xt.remoteprint.pkg" version="${VER}" onConclusion="none">core.pkg</pkg-ref>
</installer-gui-script>
EOF
mkdir -p dist
OUT="dist/$OUT_NAME"
PB_OPTS=(--distribution "$TMP/distribution.xml" --package-path "$TMP")
if [[ -n "${PKG_SIGN:-}" ]]; then
	PB_OPTS+=(--sign "$PKG_SIGN" --timestamp)
fi
productbuild "${PB_OPTS[@]}" "$OUT" >/dev/null

if [[ -n "${NOTARY_PROFILE:-}" ]]; then
	if [[ -z "${PKG_SIGN:-}" || "$SIGN_ID" == "-" ]]; then
		echo "公证要先设 APP_SIGN 和 PKG_SIGN" >&2
		exit 1
	fi
	echo "== 提交公证（几分钟）"
	xcrun notarytool submit "$OUT" --keychain-profile "$NOTARY_PROFILE" --wait
	xcrun stapler staple "$OUT"
fi

echo "== 完成：$ROOT/$OUT"
if [[ "$SIGN_ID" == "-" ]]; then
	echo "   没有签名公证：别的 Mac 双击安装包被拦时，到「系统设置 → 隐私与安全性」点「仍要打开」。"
fi
