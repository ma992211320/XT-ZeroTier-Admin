#!/bin/bash
set -euo pipefail
BIN='/Library/Application Support/XTMeshMac/XTMeshHelperMac'
if [[ -x "$BIN" ]]; then sudo "$BIN" --uninstall; else echo '后台未安装。'; fi
echo '可以删除 XT组网助手.app。ZeroTier 和现有网络会保留。'
read -r -p '按回车关闭窗口…'
