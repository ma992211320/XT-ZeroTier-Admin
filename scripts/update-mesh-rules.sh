#!/bin/bash
# XT组网助手「智能分流」规则镜像：每天从 Loyalsoldier/clash-rules（与 Clash Verge 常用规则同源）
# 和 MetaCubeX/meta-rules-dat 拉一次，放到 downloads/mesh-rules/，客户端内核从本站自动更新。
# GitHub 直连失败时走 jsDelivr；整批校验通过后才更新镜像。
# 由 systemd 定时器 xt-mesh-rules.timer 每天运行，也可手动执行。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/downloads/mesh-rules"
DOMESTIC_DIRECT="$ROOT/远程协助修复工具/pinming-remote/internal/meshrule/domestic-direct.txt"
mkdir -p "$OUT"
exec 9>"$OUT/.update.lock"
flock -n 9
# Keep staging on the same filesystem so serving requests see whole files.
TMP="$(mktemp -d "$OUT/.update.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

RULES=(applications private icloud apple google proxy direct lancidr cncidr telegramcidr)

fetch() {
  local file="$1"
  if ! curl -fsSL --connect-timeout 15 --max-time 180 --max-filesize 33554432 -o "$TMP/$file" "$2" \
     && ! curl -fsSL --noproxy '*' --connect-timeout 15 --max-time 180 --max-filesize 33554432 -o "$TMP/$file" "$3"; then
    echo "$file 下载失败，保留上次通过校验的镜像" >&2
    exit 1
  fi
}

for name in "${RULES[@]}"; do
  fetch "$name.txt" "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/$name.txt" \
    "https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/$name.txt"
done

geo() {
  fetch "$1" "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/$2" \
    "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/$2"
}
geo Country.mmdb country-lite.mmdb
geo geosite.dat geosite.dat

python3 - "$TMP" "$DOMESTIC_DIRECT" "${RULES[@]}" <<'PY'
import ipaddress
import re
import sys
from pathlib import Path

import yaml


def read_payload(path):
    raw = path.read_bytes()
    try:
        document = yaml.load(raw, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))
    except yaml.YAMLError as error:
        raise ValueError(f"{path.name} YAML 格式错误：{error}") from error
    if not isinstance(document, dict) or document.keys() != {"payload"}:
        raise ValueError(f"{path.name} 缺少规则列表")
    payload = document["payload"]
    if not isinstance(payload, list) or len(payload) < 2 or any(
        not isinstance(rule, str) or not rule or rule != rule.strip() or "\n" in rule or "\r" in rule
        for rule in payload
    ):
        raise ValueError(f"{path.name} 包含无效规则")
    return raw, payload


def read_varint(data, offset):
    value = 0
    for shift in range(0, 64, 7):
        if offset >= len(data):
            break
        byte = data[offset]
        offset += 1
        value |= (byte & 127) << shift
        if byte < 128:
            return value, offset
    raise ValueError("geosite.dat 包含无效的记录长度")


def validate_geosite(path):
    data = path.read_bytes()
    if len(data) < 1000000:
        raise ValueError("geosite.dat 文件不完整")
    # GeoSiteList contains length-delimited entries, each starting with its code.
    required = {b"CN", b"GEOLOCATION-!CN"}
    offset = 0
    while offset < len(data):
        if data[offset] != 10:
            raise ValueError("geosite.dat 规则记录格式错误")
        size, start = read_varint(data, offset + 1)
        end = start + size
        if not size or end > len(data) or data[start] != 10:
            raise ValueError("geosite.dat 规则记录不完整")
        name_size, name_start = read_varint(data, start + 1)
        name_end = name_start + name_size
        if name_end >= end or data[name_end] != 18:
            raise ValueError("geosite.dat 缺少域名记录")
        required.discard(data[name_start:name_end])
        offset = end
    if required:
        raise ValueError("geosite.dat 缺少国内或境外域名分类")


def validate_and_merge(directory, override_file, names):
    domain_pattern = re.compile(r"(?:[a-z0-9_*+\-]+\.)*[a-z0-9_*+\-]+", re.ASCII | re.IGNORECASE)
    override_pattern = re.compile(r"(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}")
    overrides = [line.strip() for line in override_file.read_text(encoding="ascii").splitlines() if line.strip()]
    if not overrides or any(not override_pattern.fullmatch(suffix) for suffix in overrides):
        raise ValueError(f"{override_file.name} 含有无效的本地直连域名")

    for name in names:
        path = directory / f"{name}.txt"
        raw, payload = read_payload(path)
        if name in {"lancidr", "cncidr", "telegramcidr"}:
            for cidr in payload:
                if "/" not in cidr:
                    raise ValueError(f"{path.name} 包含无效的网段 {cidr!r}")
                try:
                    ipaddress.ip_network(cidr)
                except ValueError as error:
                    raise ValueError(f"{path.name} 包含无效的网段 {cidr!r}") from error
        elif name == "applications":
            if any(not rule.startswith("PROCESS-NAME,") or rule.count(",") != 1 or rule.endswith(",") for rule in payload):
                raise ValueError(f"{path.name} 包含无效的进程规则")
        elif any(not domain_pattern.fullmatch(rule) for rule in payload):
            raise ValueError(f"{path.name} 包含无效的域名规则")

        if name == "direct":
            seen = {rule.lower() for rule in payload}
            missing = [f"+.{suffix}" for suffix in dict.fromkeys(overrides) if f"+.{suffix}" not in seen]
            if missing:
                with path.open("ab") as output:
                    if not raw.endswith(b"\n"):
                        output.write(b"\n")
                    output.writelines(f"  - '{rule}'\n".encode("ascii") for rule in missing)
                if read_payload(path)[1] != payload + missing:
                    raise ValueError("直连规则合并后与下载的规则不一致")

    mmdb = (directory / "Country.mmdb").read_bytes()
    if len(mmdb) < 100000 or b"\xab\xcd\xefMaxMind.com" not in mmdb[-131072:]:
        raise ValueError("Country.mmdb 缺少 MaxMind 数据库元数据")
    validate_geosite(directory / "geosite.dat")


try:
    validate_and_merge(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3:])
except (OSError, ValueError) as error:
    sys.exit(f"规则校验失败，保留上次通过校验的镜像：{error}")
PY

files=(Country.mmdb geosite.dat)
for name in "${RULES[@]}"; do
  files+=("$name.txt")
done

date '+%F %T' > "$TMP/updated.txt"
for file in "${files[@]}" updated.txt; do
  chmod 644 "$TMP/$file"
  mv -fT "$TMP/$file" "$OUT/$file"
done
echo "规则镜像更新完成：${#files[@]} 个规则文件"
