#!/bin/bash
set -euo pipefail
PLIST="$HOME/Library/LaunchAgents/com.xt.buildrelay.plist"
launchctl bootout "gui/$(id -u)" "$PLIST" 2>/dev/null || true
rm -f "$PLIST"
echo 'Startup agent removed. Work files and private configuration were retained.'
