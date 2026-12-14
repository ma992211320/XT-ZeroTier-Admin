#!/bin/bash
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "$0")" && pwd)"
[[ "$(uname -s)" == Darwin && "$(uname -m)" == arm64 ]] || { echo 'This existing project recipe requires an Apple Silicon Mac.' >&2; exit 1; }
VERSION="$(cat "$ROOT/relay-version.txt")"
export MESH_MAC_OUTPUT="$XT_BUILD_OUTPUT"
exec bash "$ROOT/远程协助修复工具/pinming-remote/mac-mesh/build.sh" "$VERSION"
