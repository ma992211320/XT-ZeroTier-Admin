#!/bin/bash
set -euo pipefail
APP="$(cd "$(dirname "$0")" && pwd)/XT组网助手.app"
if [[ "$(uname -m)" != "arm64" ]]; then echo '这个测试版适用于 Apple 芯片 Mac。'; exit 1; fi
# This local test build has no Developer ID/notarization. User explicitly runs
# this script to trust their downloaded copy; no global Gatekeeper setting changes.
/usr/bin/xattr -dr com.apple.quarantine "$APP" 2>/dev/null || true
/usr/bin/codesign --force --sign - --identifier com.xt.meshmac.ui "$APP"
/usr/bin/codesign --verify --strict "$APP"
"$APP/Contents/MacOS/XTMeshHelperMac" --bootstrap-update
