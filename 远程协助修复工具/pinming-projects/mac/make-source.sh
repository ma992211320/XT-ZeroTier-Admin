#!/usr/bin/env bash
# 在服务器上打 Mac 版源码包（只含 Mac 版用到的代码），放到面板 downloads/：
#   downloads/XTRemotePrint-Mac-src-<版本>.zip
# 下载到 Mac 上解压后执行 ./mac/build-mac.sh 编译打包，见 mac/README.md。
# 下载中心只列 .exe，这个 zip 不会出现在下载中心，也不会被自动清理。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PANEL="$(cd "$ROOT/../.." && pwd)"
cd "$ROOT"
VER="${1:-$(sed -n 's/^var AppVersion = "\(.*\)"/\1/p' cmd/printd-mac/version.go)}"
NAME="XTRemotePrint-Mac-src"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
D="$TMP/$NAME"
mkdir -p "$D/internal" "$D/cmd" "$D/docs"
for p in rprint macprint winsys; do
	cp -R "internal/$p" "$D/internal/"
done
cp -R cmd/printd-mac "$D/cmd/"
cp -R mac "$D/"
rm -f "$D/mac/make-source.sh"
cp mac/go.mod "$D/go.mod"
cp mac/README.md "$D/README.md"
cp docs/printer-mac.md "$D/docs/"
sed -i "s/^var AppVersion = \".*\"/var AppVersion = \"$VER\"/" "$D/cmd/printd-mac/version.go"

OUT="$PANEL/downloads/$NAME-$VER.zip"
rm -f "$OUT"
(cd "$TMP" && zip -qr -X "$OUT" "$NAME")
echo "源码包：$OUT"
