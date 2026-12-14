#!/usr/bin/env bash
# 编译并发布 XT组网助手 Linux 版（xtmesh，无桌面服务器用）到 downloads/xtmesh/。
# 产物：xtmesh-linux-{amd64,arm64}（静态编译，不依赖系统库）、分流内核 xtmesh-core-linux-*.gz（mihomo 官方包原样）、
# 首次使用的规则与地理数据（取本站镜像 downloads/mesh-rules 的最新一份），以及 SHA256SUMS（安装脚本校验）和
# manifest.json（已装的服务器每 6 小时据此自动更新）。版本号在 xtmesh-version.txt。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
PANEL="$(cd "$ROOT/../.." && pwd)"
VER="$(tr -d ' \r\n' < "$ROOT/xtmesh-version.txt")"
[[ "$VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '版本号格式错误' >&2; exit 1; }
GO_BIN="${GO_BIN:-/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/bin/go}"
export GOCACHE="${GOCACHE:-/tmp/assist-go-cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-buildvcs=false' CGO_ENABLED=0
CORE_SRC="$ROOT/installer/redist/meshcore-linux"
RULES="$PANEL/downloads/mesh-rules"
OUT="$PANEL/downloads/xtmesh"
STAGE="$(mktemp -d /tmp/xtmesh-build.XXXXXX)"
trap 'rm -rf "$STAGE"' EXIT

cd "$ROOT"
"$GO_BIN" test ./internal/meshagent ./internal/meshrule ./internal/meshroute ./internal/unlock ./cmd/xtmesh
for arch in amd64 arm64; do
  GOOS=linux GOARCH=$arch "$GO_BIN" build -trimpath -ldflags="-s -w -X main.AppVersion=$VER" -o "$STAGE/xtmesh-linux-$arch" ./cmd/xtmesh
done
cp "$CORE_SRC/mihomo-linux-amd64-compatible-v1.19.32.gz" "$STAGE/xtmesh-core-linux-amd64.gz"
cp "$CORE_SRC/mihomo-linux-arm64-v1.19.32.gz" "$STAGE/xtmesh-core-linux-arm64.gz"
cp "$RULES/Country.mmdb" "$RULES/geosite.dat" "$STAGE/"
for n in applications private icloud apple google proxy direct lancidr cncidr telegramcidr; do cp "$RULES/$n.txt" "$STAGE/"; done

(cd "$STAGE" && sha256sum -- * > SHA256SUMS)
python3 - "$STAGE" "$VER" <<'PY'
import json, os, sys
stage, ver = sys.argv[1], sys.argv[2]
files = {}
for line in open(os.path.join(stage, 'SHA256SUMS')):
    sha, name = line.split()
    files[name] = {'sha256': sha, 'size': os.path.getsize(os.path.join(stage, name))}
json.dump({'version': ver, 'files': files}, open(os.path.join(stage, 'manifest.json'), 'w'), ensure_ascii=False, indent=1)
PY

# 先放数据文件，最后换清单：正在安装的服务器不会拿到新清单配旧文件
mkdir -p "$OUT"
for f in "$STAGE"/*; do
  name="$(basename "$f")"
  [ "$name" = manifest.json ] || [ "$name" = SHA256SUMS ] && continue
  cp "$f" "$OUT/$name.part" && chmod 644 "$OUT/$name.part" && mv -f "$OUT/$name.part" "$OUT/$name"
done
for name in SHA256SUMS manifest.json; do
  cp "$STAGE/$name" "$OUT/$name.part" && chmod 644 "$OUT/$name.part" && mv -f "$OUT/$name.part" "$OUT/$name"
done
echo "已发布: XT组网助手 Linux 版 $VER（downloads/xtmesh）"
