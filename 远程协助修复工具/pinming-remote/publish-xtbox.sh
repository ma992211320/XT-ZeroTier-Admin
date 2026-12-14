#!/usr/bin/env bash
# 生成盒子候选；版本取 xtbox-version.txt，不发布。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-xtbox.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
case "$#:${1:-}" in
  0:) channel=stable; version_file=xtbox-version.txt; package_prefix=XT盒子; channel_defines=() ;;
  1:--beta) channel=beta; version_file=xtbox-beta-version.txt; package_prefix=测试版-XT盒子; channel_defines=(/DXTBoxBeta) ;;
  *) echo '用法: publish-xtbox.sh [--beta]' >&2; exit 2 ;;
esac
VER="$(tr -d ' \r\n' < "$ROOT/$version_file")"
[[ "$VER" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo '版本号格式错误' >&2; exit 1; }
FILEVER="$VER.0"
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
WINRES_BIN="${WINRES_BIN:-/root/go/bin/go-winres}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=1 -buildvcs=false' GOMAXPROCS=2
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}" WINEARCH="${WINEARCH:-win32}" WINEDLLOVERRIDES="mscoree,mshtml=" WINEDEBUG=-all
ISCC="${ISCC:-$WINEPREFIX/drive_c/Program Files/Inno Setup 6/ISCC.exe}"
STAGE="$(mktemp -d /tmp/xtbox-build.XXXXXX)"
trap 'rm -rf "$STAGE"' EXIT
cp -R "$ROOT/cmd" "$ROOT/internal" "$ROOT/build" "$ROOT/go.mod" "$ROOT/go.sum" "$STAGE/"
export STAGE VER FILEVER
python3 - <<'PY'
import os,json
from pathlib import Path
st=Path(os.environ['STAGE']); ver=os.environ['VER']; fv=os.environ['FILEVER']
p=st/'cmd/xtbox/winres/winres.json'; r=json.loads(p.read_text())
r['RT_MANIFEST']['#1']['0409']['identity']['version']=fv
v=r['RT_VERSION']['#1']['0000']; v['fixed']={'file_version':fv,'product_version':fv}
v['info']['0804'].update(FileVersion=ver,ProductVersion=ver)
p.write_text(json.dumps(r,ensure_ascii=False))
PY
cd "$STAGE"
"$GO_BIN" test ./cmd/xtbox ./internal/boxsso ./internal/update ./internal/remoteassist ./internal/relayjournal
node cmd/xtbox/frontend/smoke_test.js cmd/xtbox/frontend/dist/app.js
(cd cmd/xtbox && "$WINRES_BIN" make --arch amd64 --product-version "$VER" --file-version "$FILEVER")
(cd cmd/xtbox-identity-repair && "$WINRES_BIN" make --arch amd64)
# A reviewed component tree and its digest manifest must be supplied together.
engine_dir="$ROOT/installer/xt-engine"
engine_manifest="$ROOT/installer/xt-engine-sha256.json"
engine_flags=""
engine_defines=()
if [[ -e "$engine_dir" || -e "$engine_manifest" ]]; then
  engine_digest="$(python3 "$ROOT/tools/verify-xt-engine.py" "$engine_dir" "$engine_manifest")"
  engine_flags=" -X main.xtEngineSHA256=$engine_digest"
  account_pin="$ROOT/installer/xt-account-engine.sha256"
  if [[ -f "$account_pin" ]]; then
    read -r account_digest < "$account_pin"
    if [[ "$account_digest" != "$engine_digest" ]]; then
      echo "同账号认证引擎与已核验摘要不一致" >&2
      exit 1
    fi
    engine_flags+=" -X main.xtAccountEngineSHA256=$account_digest"
  fi
  engine_defines=(/DXTEmbeddedEngine)
fi
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags desktop,production -ldflags="-w -s -H windowsgui -X main.AppVersion=$VER -X pinming-remote/internal/meshdesk.AppVersion=$VER -X main.xtBoxUpdateChannel=$channel$engine_flags" -o "$ROOT/bin/XTBox.exe" ./cmd/xtbox
GOOS=windows GOARCH=amd64 "$GO_BIN" build -trimpath -ldflags="-w -s" -o "$ROOT/bin/XTBoxRelay.exe" ./cmd/xtboxrelay

GOOS=windows GOARCH=amd64 "$GO_BIN" build -trimpath -ldflags="-w -s -H windowsgui" -o "$ROOT/bin/XTBoxIdentityRepair.exe" ./cmd/xtbox-identity-repair

# 标准安装向导（Inno Setup，经 wine 编译）
cd "$ROOT"
setup="$package_prefix-Setup-$VER.exe"
rm -f "installer/OutputXTBox/$setup"
xvfb-run -a wine "$ISCC" /Q "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" "${engine_defines[@]}" "${channel_defines[@]}" installer/xtbox.iss
cp "installer/OutputXTBox/$setup" "$XT_PACKAGE_DIR/$setup.part"
chmod 644 "$XT_PACKAGE_DIR/$setup.part"
mv "$XT_PACKAGE_DIR/$setup.part" "$XT_PACKAGE_DIR/$setup"
echo "候选已生成（未发布）: $setup"
