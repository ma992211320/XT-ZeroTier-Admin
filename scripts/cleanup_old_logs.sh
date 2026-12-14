#!/bin/bash
# 清理站点 logs 目录中超过保留天数的日志文件
# 默认保留 30 天；可通过第一个参数覆盖，例如：cleanup_old_logs.sh 45

set -euo pipefail

LOG_DIR="$(cd "$(dirname "$0")/.." && pwd)/logs"
KEEP_DAYS="${1:-30}"
CLEANUP_LOG="${LOG_DIR}/cleanup.log"

if [[ ! -d "$LOG_DIR" ]]; then
  echo "$(date '+%Y-%m-%d %H:%M:%S') [ERROR] log dir not found: $LOG_DIR" >> "$CLEANUP_LOG"
  exit 1
fi

if ! [[ "$KEEP_DAYS" =~ ^[0-9]+$ ]] || [[ "$KEEP_DAYS" -lt 1 ]]; then
  echo "$(date '+%Y-%m-%d %H:%M:%S') [ERROR] invalid KEEP_DAYS: $KEEP_DAYS" >> "$CLEANUP_LOG"
  exit 1
fi

BEFORE_BYTES=$(du -sb "$LOG_DIR" | awk '{print $1}')
BEFORE_COUNT=$(find "$LOG_DIR" -maxdepth 1 -type f | wc -l)

# 只删 logs 根目录下的普通文件，保留近期文件；不动子目录
mapfile -t OLD_FILES < <(find "$LOG_DIR" -maxdepth 1 -type f -mtime "+${KEEP_DAYS}" ! -name 'cleanup.log' -print)

DELETED=0
for f in "${OLD_FILES[@]+"${OLD_FILES[@]}"}"; do
  rm -f -- "$f" && DELETED=$((DELETED + 1))
done

AFTER_BYTES=$(du -sb "$LOG_DIR" | awk '{print $1}')
FREED=$((BEFORE_BYTES - AFTER_BYTES))

printf '%s [INFO] keep=%sd deleted=%d freed=%dB before=%dB/%dfiles after=%dB\n' \
  "$(date '+%Y-%m-%d %H:%M:%S')" \
  "$KEEP_DAYS" \
  "$DELETED" \
  "$FREED" \
  "$BEFORE_BYTES" \
  "$BEFORE_COUNT" \
  "$AFTER_BYTES" >> "$CLEANUP_LOG"

# cleanup.log 自身也控制一下体积（超过 1MB 只留末尾）
if [[ -f "$CLEANUP_LOG" ]] && [[ $(stat -c%s "$CLEANUP_LOG") -gt 1048576 ]]; then
  tail -n 200 "$CLEANUP_LOG" > "${CLEANUP_LOG}.tmp" && mv "${CLEANUP_LOG}.tmp" "$CLEANUP_LOG"
fi
