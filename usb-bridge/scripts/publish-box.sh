#!/usr/bin/env bash
# Export verified candidate artifacts only. Catalog registration is a separate action.
set -euo pipefail
TASK_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TASK_SUPPORT="${XT_BUILD_SUPPORT:-}"
if [[ -z "$TASK_SUPPORT" && -f "$TASK_ROOT/scripts/windows-build-env.sh" ]]; then
    TASK_SUPPORT="$TASK_ROOT/scripts/windows-build-env.sh"
fi
. "${TASK_SUPPORT:-$(cd "$TASK_ROOT/.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$TASK_ROOT" "scripts/publish-box.sh" "$@"
cd "$TASK_ROOT"
python3 scripts/verify-release.py
TASK_DEST="${XT_PACKAGE_DIR:?}"
for TASK_ROLE in Host Client; do
    cp "artifacts/UsbBridge-$TASK_ROLE-Setup-CS0.2.2.exe" "$TASK_DEST/测试版-UsbBridge-$TASK_ROLE-Setup-CS0.2.2.exe"
done
cp "artifacts/UsbBridge-Source-CS0.2.2.zip" "$TASK_DEST/"
cp README.zh-CN.md "$TASK_DEST/UsbBridge-CS0.2.2-使用说明.md"
cp TEST-RECORD.md "$TASK_DEST/UsbBridge-CS0.2.2-测试记录.md"
echo '候选已生成；未复制到 downloads，未修改软件目录数据库。'
