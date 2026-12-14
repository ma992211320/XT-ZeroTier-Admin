#!/usr/bin/env bash
# 生成组网助手候选；版本取 meshhelper-version.txt，不发布。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-meshhelper.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
VER="$(tr -d ' \r\n' < "$ROOT/meshhelper-version.txt")"
PREFIX=''
if [[ $# -gt 0 ]]; then
    [[ $# -eq 1 && "$1" =~ ^CS[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '测试版须明确指定 CSx.y.z' >&2; exit 1; }
    VER="$1"
    PREFIX='测试版-'
fi
NUMVER="${VER#CS}"
[[ "$NUMVER" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo '版本号格式错误' >&2; exit 1; }
FILEVER="$NUMVER.0"
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
WINRES_BIN="${WINRES_BIN:-/root/go/bin/go-winres}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=1 -buildvcs=false' GOMAXPROCS=2
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}" WINEARCH="${WINEARCH:-win32}" WINEDLLOVERRIDES="mscoree,mshtml=" WINEDEBUG=-all
ISCC="${ISCC:-$WINEPREFIX/drive_c/Program Files/Inno Setup 6/ISCC.exe}"
STAGE="$(mktemp -d /tmp/meshhelper-build.XXXXXX)"
trap 'rm -rf "$STAGE"' EXIT
cp -R "$ROOT/cmd" "$ROOT/internal" "$ROOT/build" "$ROOT/go.mod" "$ROOT/go.sum" "$STAGE/"
export STAGE VER FILEVER
python3 - <<'PY'
import os,json
from pathlib import Path
st=Path(os.environ['STAGE']); ver=os.environ['VER']; fv=os.environ['FILEVER']
p=st/'cmd/meshhelper/winres/winres.json'; r=json.loads(p.read_text())
r['RT_MANIFEST']['#1']['0409']['identity']['version']=fv
v=r['RT_VERSION']['#1']['0000']; v['fixed']={'file_version':fv,'product_version':fv}
v['info']['0804'].update(FileVersion=ver,ProductVersion=ver)
p.write_text(json.dumps(r,ensure_ascii=False))
PY
cd "$STAGE"
"$GO_BIN" test ./internal/meshagent ./internal/update ./internal/meshroute ./internal/meshtransport ./internal/meshrule ./internal/meshguard ./internal/meshdns ./internal/meshaudit ./internal/unlock ./internal/meshpreflight ./internal/meshbrowsercheck ./internal/meshcorecheck ./internal/meshtunaddr ./internal/meshtimezone ./internal/meshclash ./internal/meshcontrol ./internal/meshtraffic
node cmd/meshhelper/frontend/application-policy.test.js
node cmd/meshhelper/frontend/preflight.test.js
node cmd/meshhelper/frontend/timezone.test.js
node cmd/meshhelper/frontend/dns-policy.test.js
node cmd/meshhelper/frontend/clash-coordination.test.js
node internal/meshbrowsercheck/page.test.js
(cd cmd/meshhelper && "$WINRES_BIN" make --arch amd64 --product-version "$NUMVER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags desktop,production -ldflags="-w -s -H windowsgui -X pinming-remote/internal/meshdesk.AppVersion=$VER" -o "$ROOT/bin/XTMeshHelper.exe" ./cmd/meshhelper

# 使用候选入口冻结并记录摘要的规则快照，不直接打包动态镜像。
RULES="${XT_RULES_DIR:?}"
CORE="$ROOT/installer/redist/meshcore"
[ -f "$CORE/XTMeshCore.exe" ] || { echo "缺少 $CORE/XTMeshCore.exe（mihomo 内核）" >&2; exit 1; }
cp -f "$RULES/Country.mmdb" "$RULES/geosite.dat" "$CORE/"
mkdir -p "$CORE/ruleset"
for n in applications private icloud apple google proxy direct lancidr cncidr telegramcidr; do cp -f "$RULES/$n.txt" "$CORE/ruleset/"; done

# 标准安装向导（Inno Setup，经 wine 编译）
cd "$ROOT"
installer_args=()
if [[ -n "$PREFIX" ]]; then installer_args+=(/DMeshBeta=1); fi
xvfb-run -a wine "$ISCC" /Q "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" "${installer_args[@]}" installer/meshhelper.iss
setup="${PREFIX}XT组网助手-Setup-$VER.exe"
cp "installer/OutputMeshHelper/$setup" "$XT_PACKAGE_DIR/$setup.part"
chmod 644 "$XT_PACKAGE_DIR/$setup.part"
mv "$XT_PACKAGE_DIR/$setup.part" "$XT_PACKAGE_DIR/$setup"
echo "候选已生成（未发布）: $setup"
