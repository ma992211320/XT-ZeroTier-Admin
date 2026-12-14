#!/usr/bin/env bash
# 用法：publish-print-paid.sh x.y.z；生成收费打印双端候选，不发布。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-print-paid.sh" "$@"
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
VER="${1:-}"
if [[ ! "$VER" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
	echo '用法：./publish-print-paid.sh 1.1.0（正式版号是纯数字）' >&2
	exit 1
fi
PREFIX=""
. "$ROOT/publish-print-paid-common.sh"
