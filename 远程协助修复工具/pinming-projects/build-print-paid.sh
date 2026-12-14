#!/usr/bin/env bash
# 仅供收费打印安装候选入口调用，编译安装器内部程序，不导出完整 ZIP。
set -euo pipefail
[[ "${XT_INTERNAL_INSTALLER_BUILD:-}" == 1 ]] || { echo '收费打印完整 ZIP 已取消，请用 publish-print-paid.sh 或 publish-print-paid-beta.sh 生成安装包。' >&2; exit 1; }
TASK_ROOT="$(cd "$(dirname "$0")" && pwd)"
. "${XT_BUILD_SUPPORT:-$(cd "$TASK_ROOT/../.." && pwd)/scripts/windows-build-env.sh}"
xt_candidate_init "$TASK_ROOT" "build-print-paid.sh" "$@"
TASK_VERSION="${1:?必须显式指定版本}"
if [[ ! "$TASK_VERSION" =~ ^(CS)?[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo '版本号须形如 CS1.0.0（测试版）或 1.0.0（正式版）' >&2
    exit 1
fi
export PATH="/opt/gotc/go/bin:$PATH"
export GOCACHE="${GOCACHE:-/tmp/paid-print-go-cache}"
cd "$TASK_ROOT"
TESTS='TestPaid|TestFrontendIDsExist|TestHostAddrs|TestParsePDFOptions|TestSumatraSettings|OXPS'
go test -tags paidprint ./internal/rprint ./cmd/printd -run "$TESTS"
go test -tags paidprint,paidclient ./internal/rprint ./cmd/printd -run "$TESTS"
mkdir -p bin

build_program() {
    local tags="$1" exe="$2"
    GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -tags "$tags" \
        -ldflags="-w -s -H windowsgui -X main.AppVersion=$TASK_VERSION" -o "bin/$exe" ./cmd/printd
    if ! grep -aqF "$TASK_VERSION" "bin/$exe"; then
        echo "bin/$exe 里没有写进版本号 $TASK_VERSION" >&2
        exit 1
    fi
}
build_program 'desktop,production,paidprint' XTPaidPrint.exe
build_program 'desktop,production,paidprint,paidclient' XTPaidPrintClient.exe
