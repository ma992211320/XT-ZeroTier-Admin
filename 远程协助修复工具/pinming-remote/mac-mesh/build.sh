#!/usr/bin/env bash
# Build the self-contained Apple Silicon .app on Linux or macOS. No Wails,
# Xcode, package registries, or administrator privileges are needed to compile.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-go}"
VER="${1:-0.1.3}"
OUT="${MESH_MAC_OUTPUT:-$ROOT/mac-mesh/dist}"
if [[ ! "$VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then echo '版本号应为 x.y.z' >&2; exit 1; fi
if [[ ! -f "$ROOT/cmd/meshhelper-mac/assets/manifest.json" ]]; then
  echo '先运行 python3 mac-mesh/prepare-assets.py 准备并校验分流内核。' >&2
  exit 1
fi
TMP="$(mktemp -d /tmp/xtmesh-mac-build.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/src/cmd" "$TMP/src/internal" "$OUT"
cp -R "$ROOT/cmd/meshhelper-mac" "$TMP/src/cmd/"
for pkg in meshagent meshroute meshrule meshmac meshtunaddr; do cp -R "$ROOT/internal/$pkg" "$TMP/src/internal/"; done
cp "$ROOT/go.mod" "$ROOT/go.sum" "$TMP/src/"
cd "$TMP/src"
GOTOOLCHAIN=local "$GO_BIN" test ./internal/meshmac ./internal/meshagent ./internal/meshroute ./internal/meshrule ./cmd/meshhelper-mac
APP="$TMP/测试版-XT组网助手-Mac-CS$VER/XT组网助手.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 "$GO_BIN" build -buildvcs=false -trimpath -ldflags="-s -w -X main.AppVersion=$VER" -o "$APP/Contents/MacOS/XTMeshHelperMac" ./cmd/meshhelper-mac
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 "$GO_BIN" build -buildvcs=false -trimpath -o "$APP/Contents/MacOS/XTLauncher" ./cmd/meshhelper-mac/launcher
cat > "$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>XTLauncher</string>
<key>CFBundleIdentifier</key><string>com.xt.meshmac.ui</string>
<key>CFBundleName</key><string>XT组网助手</string>
<key>CFBundleDisplayName</key><string>XT组网助手</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$VER</string>
<key>CFBundleVersion</key><string>$VER</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>LSUIElement</key><true/>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
EOF
BASE="$(dirname "$APP")"
cp "$ROOT/mac-mesh/首次启动.command" "$BASE/首次启动.command"
cp "$ROOT/mac-mesh/升级并启动.command" "$BASE/升级并启动.command"
cp "$ROOT/mac-mesh/卸载后台.command" "$BASE/卸载后台.command"
cp "$ROOT/mac-mesh/README.md" "$BASE/使用说明.md"
cp "$ROOT/cmd/meshhelper-mac/assets/manifest.json" "$BASE/资源校验.json"
cp "$ROOT/installer/redist/meshcore/LICENSE-mihomo.txt" "$BASE/LICENSE-mihomo.txt"
cp "$ROOT/installer/redist/meshcore/LICENSE-mihomo.txt" "$APP/Contents/Resources/LICENSE-mihomo.txt"
cp "$ROOT/mac-mesh/README.md" "$APP/Contents/Resources/README.md"
chmod +x "$BASE/首次启动.command" "$BASE/升级并启动.command" "$BASE/卸载后台.command"
python3 "$ROOT/mac-mesh/package.py" "$BASE" "$OUT"
echo "Apple Silicon Mac 测试版已构建到 $OUT"
