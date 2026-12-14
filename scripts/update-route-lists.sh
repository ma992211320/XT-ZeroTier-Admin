#!/bin/bash
# 更新路由器智能分流用的两份列表：中国大陆 IP 段（直连）和国外域名（交给出口解析）。
# 结果放在 downloads/router/lists/，路由器插件通过 /api/router/routelists 拉取，版本号变了才重新下载。
# 先直连 GitHub，不通再走本机代理；下载内容逐行校验格式，条数明显不对就保留旧版本。
set -eu
SITE="$(cd "$(dirname "$0")/.." && pwd)"
DEST="$SITE/downloads/router/lists"
CHNROUTE_URL="https://raw.githubusercontent.com/misakaio/chnroutes2/master/chnroutes.txt"
DOMAINS_URL="https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/gfw.txt"
PROXY="${ROUTE_LISTS_PROXY:-http://127.0.0.1:7890}"
# DNS probes used by Aiip.si, ipnet.coffee, and IPPure. Subdomains inherit the DNS route.
EXIT_DNS_PROBE_DOMAINS=(
  aiip.si
  edns.ip-api.com
  dns-check.sneakproxy.com
  ipv4.surfsharkdns.com
  u.fastly-analytics.com
  dns4.browserleaks.net
  dns6.browserleaks.net
)

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

fetch() {
  curl -fsSL --noproxy '*' --connect-timeout 10 --max-time 90 -o "$2" "$1" 2>/dev/null \
    || curl -fsSL -x "$PROXY" --connect-timeout 10 --max-time 90 -o "$2" "$1"
}

fetch "$CHNROUTE_URL" "$TMP/chnroute.raw"
fetch "$DOMAINS_URL" "$TMP/domains.raw"

grep -E '^([0-9]{1,3}\.){3}[0-9]{1,3}/([89]|[12][0-9]|3[0-2])$' "$TMP/chnroute.raw" | sort -u > "$TMP/chnroute.txt" || true
{ cat "$TMP/domains.raw"; printf '\n'; printf '%s\n' "${EXIT_DNS_PROBE_DOMAINS[@]}"; } | tr 'A-Z' 'a-z' \
  | grep -E '^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$' | sort -u > "$TMP/domains.txt" || true

CN="$(wc -l < "$TMP/chnroute.txt")"
DM="$(wc -l < "$TMP/domains.txt")"
if [ "$CN" -lt 2000 ] || [ "$CN" -gt 20000 ] || [ "$DM" -lt 1000 ] || [ "$DM" -gt 50000 ]; then
  echo "列表条数异常（IP 段 $CN，域名 $DM），保留旧版本" >&2
  exit 1
fi

mkdir -p "$DEST"
VERSION="$(cat "$TMP/chnroute.txt" "$TMP/domains.txt" | sha256sum | cut -c1-16)"
if [ "$(cat "$DEST/version" 2>/dev/null)" = "$VERSION" ]; then
  echo "列表没有变化（$VERSION）"
  exit 0
fi
install -m 644 "$TMP/chnroute.txt" "$DEST/chnroute.txt.new" && mv "$DEST/chnroute.txt.new" "$DEST/chnroute.txt"
install -m 644 "$TMP/domains.txt" "$DEST/domains.txt.new" && mv "$DEST/domains.txt.new" "$DEST/domains.txt"
# 版本号最后写：路由器看到新版本时两份文件已经就位
echo "$VERSION" > "$DEST/version.new" && mv "$DEST/version.new" "$DEST/version"
echo "已更新列表 $VERSION：IP 段 $CN 条，域名 $DM 个"
