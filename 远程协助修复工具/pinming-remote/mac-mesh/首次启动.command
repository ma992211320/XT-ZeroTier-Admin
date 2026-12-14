#!/bin/bash
set -euo pipefail
APP="$(cd "$(dirname "$0")" && pwd)/XT组网助手.app"
if [[ "$(uname -m)" != "arm64" ]]; then echo '这个测试版适用于 Apple 芯片 Mac。'; exit 1; fi
# Developer ID 包直接打开，避免本机临时签名覆盖正式签名。
if /usr/bin/codesign --verify --strict "$APP" >/dev/null 2>&1; then
  /usr/bin/open "$APP"
  exit 0
fi
# 未签名测试包：只去掉下载隔离标记并作本机签名，不修改 Gatekeeper。
/usr/bin/xattr -dr com.apple.quarantine "$APP" 2>/dev/null || true
/usr/bin/codesign --force --sign - --identifier com.xt.meshmac.ui "$APP"
/usr/bin/codesign --verify --strict "$APP"
"$APP/Contents/MacOS/XTMeshHelperMac" --bootstrap-update
