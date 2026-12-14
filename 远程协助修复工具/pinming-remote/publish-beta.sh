#!/usr/bin/env bash
# 在独立源码副本中生成测试候选包，不发布。
# 项目管理用法：publish-beta.sh CSx.y.z；助手版本取 beta-version.txt。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-beta.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
VER="$(tr -d ' \r\n' < "$ROOT/beta-version.txt")"
[[ "$VER" =~ ^CS([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo '测试版本号格式错误' >&2; exit 1; }
FILEVER="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}.0"
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
WINRES_BIN="${WINRES_BIN:-/root/go/bin/go-winres}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=1 -buildvcs=false' GOMAXPROCS=2
STAGE="$(mktemp -d /tmp/assist-beta-build.XXXXXX)"
echo "测试版构建目录: $STAGE"
cp -R "$ROOT/cmd" "$ROOT/internal" "$ROOT/build" "$ROOT/go.mod" "$ROOT/go.sum" "$STAGE/"
mkdir -p "$STAGE/bin" "$STAGE/installer/redist"
cp "$ROOT/installer/redist/MicrosoftEdgeWebview2Setup.exe" "$STAGE/installer/redist/"
export STAGE VER FILEVER
python3 - <<'PY'
import os,json
from pathlib import Path
p=Path(os.environ['STAGE'])/'cmd/assist/winres/winres.json'
r=json.loads(p.read_text());m=r['RT_MANIFEST']['#1']['0409'];m['identity']['name']='PinmingRemoteAssistBeta';m['identity']['version']=os.environ['FILEVER'];m['description']='XT远程修复助手（测试版）'
v=r['RT_VERSION']['#1']['0000'];v['fixed']['file_version']=os.environ['FILEVER'];v['fixed']['product_version']=os.environ['FILEVER']
for item in v['info'].values():
 item.update(ProductName='XT远程修复助手（测试版）',FileDescription='品茗网络锁激活与修复（测试版）',FileVersion=os.environ['VER'],ProductVersion=os.environ['VER'],OriginalFilename='PinmingRemoteAssistBeta.exe')
p.write_text(json.dumps(r,ensure_ascii=False))
PY
cd "$STAGE"
"$GO_BIN" test ./internal/access ./internal/prodlock ./internal/pmnet ./internal/pminstall ./internal/inidoc ./internal/remoteassist
"$GO_BIN" test ./internal/update -run 'TestBetaNumericVersionOrder|TestCompareVersions'
(cd cmd/assist && "$WINRES_BIN" make --product-version "$VER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags desktop,production -ldflags="-w -s -H windowsgui -X main.AppVersion=$VER -X main.ReleaseChannel=beta" -o bin/PinmingRemoteAssistBeta.exe ./cmd/assist
cp bin/PinmingRemoteAssistBeta.exe "$ROOT/bin/PinmingRemoteAssistBeta.exe"
# 原生 Windows 测试版安装器；与正式版 Inno 安装器的 AppId/进程/路径完全分开。
mkdir -p installer/native/payload installer/native/winres installer/OutputBeta
cp "$ROOT/installer/native/main.go" installer/native/main.go
cp bin/PinmingRemoteAssistBeta.exe installer/native/payload/assist.exe
cp installer/redist/MicrosoftEdgeWebview2Setup.exe installer/native/payload/WebViewSetup.exe
python3 - <<'PYCODE'
import os,json
from pathlib import Path
p=Path('cmd/assist/winres/winres.json');r=json.loads(p.read_text())
r['RT_GROUP_ICON']['#3']['0000']=['../../../build/icon.png']
r['RT_MANIFEST']['#1']['0409']['identity']['name']='PinmingRemoteAssistBetaSetup'
r['RT_MANIFEST']['#1']['0409']['execution-level']='require administrator'
Path('installer/native/winres/winres.json').write_text(json.dumps(r,ensure_ascii=False))
PYCODE
(cd installer/native && "$WINRES_BIN" make --product-version "$VER" --file-version "$FILEVER")
GOOS=windows GOARCH=amd64 "$GO_BIN" build -ldflags="-w -s -H windowsgui -X main.Version=$VER" -o "installer/OutputBeta/测试版-XT远程修复助手-Setup-$VER.exe" ./installer/native
setup="测试版-XT远程修复助手-Setup-$VER.exe"
mkdir -p "$ROOT/installer/OutputBeta"
cp "installer/OutputBeta/$setup" "$ROOT/installer/OutputBeta/$setup"
# 只收集安装候选，内部程序不作为绿色版导出。
cp "installer/OutputBeta/$setup" "$XT_PACKAGE_DIR/$setup.part"
chmod 644 "$XT_PACKAGE_DIR/$setup.part"
mv "$XT_PACKAGE_DIR/$setup.part" "$XT_PACKAGE_DIR/$setup"
echo "测试安装候选已生成（未发布）: $setup"
