#!/bin/bash
# XT组网助手「智能分流」规则镜像：每天从 Loyalsoldier/clash-rules（与 Clash Verge 常用规则同源）
# 和 MetaCubeX/meta-rules-dat 拉一次，放到 downloads/mesh-rules/，客户端内核从本站自动更新。
# GitHub 直连不稳时走 jsDelivr；下载内容不像规则文件就保留旧的，不覆盖。
# 由 systemd 定时器 xt-mesh-rules.timer 每天运行，也可手动执行。
set -u

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/downloads/mesh-rules"
TMP="$(mktemp -d /tmp/mesh-rules.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$OUT"

RULES="applications private icloud apple google proxy direct lancidr cncidr telegramcidr"
fail=0

fetch() { # 输出文件 原始地址 jsDelivr 地址
  curl -fsSL --connect-timeout 15 --max-time 180 -o "$1" "$2" 2>/dev/null \
    || curl -fsSL --noproxy '*' --connect-timeout 15 --max-time 180 -o "$1" "$3" 2>/dev/null
}

for name in $RULES; do
  f="$TMP/$name.txt"
  if fetch "$f" "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/$name.txt" \
           "https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/$name.txt" \
     && head -n 1 "$f" | grep -q '^payload:' && [ "$(wc -l < "$f")" -gt 2 ]; then
    mv -f "$f" "$OUT/$name.txt"
  else
    echo "规则 $name 下载失败，保留旧文件" >&2
    fail=1
  fi
done

# 地理数据：Country.mmdb 用只含中国段的精简版（几百 KB），geosite.dat 判断国内网站
geo() { # 本站文件名 发布文件名 最小字节数
  local f="$TMP/$1"
  if fetch "$f" "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/$2" \
           "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/$2" \
     && [ "$(stat -c %s "$f")" -gt "$3" ]; then
    mv -f "$f" "$OUT/$1"
  else
    echo "$1 下载失败，保留旧文件" >&2
    fail=1
  fi
}
geo Country.mmdb country-lite.mmdb 100000
geo geosite.dat geosite.dat 1000000

chmod 644 "$OUT"/* 2>/dev/null || true
date '+%F %T' > "$OUT/updated.txt"
echo "规则镜像更新完成：$(ls "$OUT" | wc -l) 个文件"
exit $fail
