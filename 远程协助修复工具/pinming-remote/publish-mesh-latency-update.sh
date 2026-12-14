#!/usr/bin/env bash
# Windows 已安装版本的测速更新包；使用原后台任务，保留账号、路由及分流内核。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$ROOT" "publish-mesh-latency-update.sh" "$@"
PANEL="${XT_SITE_ROOT:?}"
VER="$(tr -d ' \r\n' < "$ROOT/meshhelper-version.txt")"
[[ "$VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
WINRES_BIN="${WINRES_BIN:-/root/go/bin/go-winres}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=1 -buildvcs=false' GOMAXPROCS=2
STAGE="$(mktemp -d /tmp/mesh-latency-update.XXXXXX)"
trap 'rm -rf "$STAGE"' EXIT
cp -R "$ROOT/cmd" "$ROOT/internal" "$ROOT/build" "$ROOT/go.mod" "$ROOT/go.sum" "$STAGE/"
python3 - "$STAGE" "$VER" <<'PY'
import json, sys
from pathlib import Path
p = Path(sys.argv[1]) / 'cmd/meshhelper/winres/winres.json'
v = sys.argv[2]; fv = v + '.0'; r = json.loads(p.read_text())
r['RT_MANIFEST']['#1']['0409']['identity']['version'] = fv
i = r['RT_VERSION']['#1']['0000']
i['fixed'] = {'file_version': fv, 'product_version': fv}
i['info']['0804'].update(FileVersion=v, ProductVersion=v)
p.write_text(json.dumps(r, ensure_ascii=False))
PY
cd "$STAGE"
"$GO_BIN" test ./internal/meshagent ./internal/meshroute ./internal/meshrule ./cmd/xtmesh
(cd cmd/meshhelper && "$WINRES_BIN" make --arch amd64 --product-version "$VER" --file-version "$VER.0")
mkdir "$STAGE/package"
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags desktop,production -ldflags="-w -s -H windowsgui -X pinming-remote/internal/meshdesk.AppVersion=$VER" -o "$STAGE/package/XTMeshHelper.exe" ./cmd/meshhelper
python3 - "$ROOT" "$STAGE" "$XT_PACKAGE_DIR" "$VER" <<'PY'
import hashlib, sys, zipfile, os
from pathlib import Path
root, stage, panel = map(Path, sys.argv[1:4]); ver = sys.argv[4]; pkg = stage / 'package'
digest = hashlib.sha256((pkg / 'XTMeshHelper.exe').read_bytes()).hexdigest().upper()
ps = (root / 'installer/mesh-latency-update.ps1').read_text().replace('__PAYLOAD_SHA256__', digest).replace('__VERSION__', ver)
(pkg / 'update.ps1').write_bytes(b'\xef\xbb\xbf' + ps.replace('\n', '\r\n').encode())
(pkg / '升级.cmd').write_bytes(b'@echo off\r\npowershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0update.ps1"\r\n')
(pkg / '使用说明.txt').write_text('XT组网助手 ' + ver + ' 出口实时延迟更新包\n\n先完整解压到独立文件夹，再双击「升级.cmd」，允许管理员权限。\n本更新包适用于已安装组网助手的 Windows 10/11 64 位电脑。\n更新时会短暂重启组网助手后台，保留登录账号、出口选择和分流配置。\n更新后打开网站「组网助手」，约 30 秒后显示设备到首尔和其他出口的实测延迟。\n', encoding='utf-8-sig')
out = panel / ('XT组网助手-延迟更新-' + ver + '.zip')
tmp = out.with_suffix('.zip.part')
with zipfile.ZipFile(tmp, 'w', zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for p in sorted(pkg.iterdir()): z.write(p, p.name)
os.chmod(tmp, 0o644); os.replace(tmp, out)
print('已生成 Windows 测速更新包: ' + out.name)
PY
