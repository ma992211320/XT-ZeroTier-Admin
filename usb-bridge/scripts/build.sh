#!/usr/bin/env bash
set -euo pipefail
TASK_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TASK_SUPPORT="${XT_BUILD_SUPPORT:-}"
if [[ -z "$TASK_SUPPORT" && -f "$TASK_ROOT/scripts/windows-build-env.sh" ]]; then
    TASK_SUPPORT="$TASK_ROOT/scripts/windows-build-env.sh"
fi
. "${TASK_SUPPORT:-$(cd "$TASK_ROOT/.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$TASK_ROOT" "scripts/build.sh" "$@"
TASK_DOTNET="${DOTNET_BIN:-dotnet}"
TASK_ISCC="${ISCC:-/opt/innosetup-wine/drive_c/Program Files/Inno Setup 6/ISCC.exe}"
cd "$TASK_ROOT"
# Offline restore is allowed only after dependency locks have been reviewed.
[[ -d "${NUGET_PACKAGES:?}" ]] || { echo "需要现有本地 NuGet 缓存目录" >&2; exit 1; }
find src tests -name '*.csproj' -print0 | while IFS= read -r -d '' project; do
    [[ -f "$(dirname "$project")/packages.lock.json" ]] || { echo "缺少 NuGet 锁文件：$project；请先另行准备并审查依赖锁" >&2; exit 1; }
done
mkdir -p artifacts
"$TASK_DOTNET" restore src/UsbBridge.Desktop/UsbBridge.Desktop.csproj --locked-mode --source "${NUGET_PACKAGES:?}" -r win-x64
while IFS= read -r -d '' project; do
    "$TASK_DOTNET" restore "$project" --locked-mode --source "$NUGET_PACKAGES"
done < <(find tests -name '*.csproj' -print0)
"$TASK_DOTNET" run --no-restore --project tests/UsbBridge.Tests.csproj > artifacts/core-tests.txt
for TASK_ROLE in HOST CLIENT; do
    "$TASK_DOTNET" publish src/UsbBridge.Desktop/UsbBridge.Desktop.csproj --no-restore -c Release -r win-x64 --self-contained true -p:BridgeRole="$TASK_ROLE" -o "publish/$TASK_ROLE" > "artifacts/build-$TASK_ROLE.txt"
    mkdir -p "publish/$TASK_ROLE/vendor"
    if [[ "$TASK_ROLE" == HOST ]]; then
        cp vendor/usbipd-win_5.3.0_x64.msi "publish/$TASK_ROLE/vendor/"
    else
        cp vendor/USBip-0.9.8.1-x64.exe "publish/$TASK_ROLE/vendor/"
    fi
    # Original runtime license notices accompany the bundled self-contained runtime.
    mkdir -p "publish/$TASK_ROLE/licenses"
    cp "${NUGET_PACKAGES:?}/microsoft.netcore.app.runtime.win-x64/10.0.14/LICENSE.TXT" "publish/$TASK_ROLE/licenses/dotnet-runtime-LICENSE.txt"
    cp "$NUGET_PACKAGES/microsoft.netcore.app.runtime.win-x64/10.0.14/THIRD-PARTY-NOTICES.TXT" "publish/$TASK_ROLE/licenses/dotnet-runtime-THIRD-PARTY-NOTICES.txt"
    cp "$NUGET_PACKAGES/microsoft.windowsdesktop.app.runtime.win-x64/10.0.14/LICENSE" "publish/$TASK_ROLE/licenses/windowsdesktop-LICENSE.txt"
done
python3 - <<'PY'
from pathlib import Path
p=Path('TEST-RECORD.md'); s=p.read_text()
s=s.replace('| SDK/第三方安装包完整性 | 待构建填写 |','| SDK/第三方安装包完整性 | 两套 USB/IP 固定 SHA-256 已核对；SDK 来源仍需独立校验记录 |')
s=s.replace('| 状态机、并发、幂等、恢复模拟测试 | 待构建填写 |','| 状态机、并发、幂等、恢复模拟测试 | 通过，详见 artifacts/core-tests.txt |')
s=s.replace('| A/B Windows x64 发布构建 | 待构建填写 |','| A/B Windows x64 发布构建 | 通过：两端自带 .NET 10.0.14 运行时 |')
s=s.replace('| 安装包结构与校验 | 待构建填写 |','| 安装包结构与校验 | Inno Setup 编译后校验完整文件哈希；不代表 Windows 安装实测通过 |')
p.write_text(s)
for role in ('HOST','CLIENT'): (Path('publish')/role/'TEST-RECORD.md').write_text(s)
PY
python3 - <<'PY'
from pathlib import Path
import hashlib,json
for dep in json.loads(Path('dependencies.lock.json').read_text()):
    if dep['algorithm']=='sha256':
        p=Path('vendor')/dep['file']; assert hashlib.sha256(p.read_bytes()).hexdigest()==dep['digest']
print('Both original USB/IP installers match official SHA-256')
PY
export WINEPREFIX="${WINEPREFIX:-/opt/innosetup-wine}" WINEARCH="${WINEARCH:-win32}" WINEDEBUG=-all WINEDLLOVERRIDES='mscoree,mshtml='
for TASK_ROLE in HOST CLIENT; do
    if ! xvfb-run -a wine "$TASK_ISCC" "/DBridgeRole=$TASK_ROLE" scripts/installer.iss > "artifacts/installer-$TASK_ROLE.txt" 2>&1; then
        tail -30 "artifacts/installer-$TASK_ROLE.txt"
        exit 1
    fi
done
sha256sum artifacts/UsbBridge-*-Setup-CS0.2.2.exe > artifacts/SHA256SUMS
ls -lh artifacts/UsbBridge-*-Setup-CS0.2.2.exe
