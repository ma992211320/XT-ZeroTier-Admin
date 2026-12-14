#!/usr/bin/env bash
# 用法：publish-print-paid-beta.sh CSx.y.z；生成收费打印测试候选，不递增计数器。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-print-paid-beta.sh" "$@"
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
VER="${1:?必须显式指定收费打印测试版本 CSx.y.z}"
if [[ ! "$VER" =~ ^CS([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
	echo '版本号须形如 CS1.0.0' >&2
	exit 1
fi
PREFIX="测试版-"
. "$ROOT/publish-print-paid-common.sh"
