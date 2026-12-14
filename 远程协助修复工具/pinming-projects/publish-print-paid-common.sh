# Sourced only by the isolated paid-print candidate entry points.
[[ -n "${XT_CANDIDATE_SOURCE:-}" && "${ROOT:-}" == "$XT_CANDIDATE_SOURCE" ]] || { echo '需要独立候选上下文' >&2; return 2 2>/dev/null || exit 2; }
python3 "${XT_SITE_ROOT:?}/scripts/windows-candidate.py" --validate-worker "$ROOT" || { return 2 2>/dev/null || exit 2; }
FILEVER="${VER#CS}.0"
echo "=== XT远程打印收费版 ${PREFIX}$VER（服务端 + 用户端）==="

echo "=== 测试、编译安装器内部程序 ==="
(cd cmd/printd && go-winres make --product-version "$VER" --file-version "$FILEVER")
XT_INTERNAL_INSTALLER_BUILD=1 ./build-print-paid.sh "$VER"

echo "=== 安装包 ==="
# Inno 在独立候选副本中编译，说明文件也必须先固定在副本内。
cp "${XT_SITE_ROOT:?}/docs/paid-print/使用说明.txt" installer/paid-print-instructions.txt
sha256sum installer/paid-print-instructions.txt > "${XT_CANDIDATE_ROOT:?}/paid-print-instructions.sha256"
xvfb-run -a wine "$ISCC" "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" installer/print-paid-setup.iss
xvfb-run -a wine "$ISCC" "/DMyAppVersion=$VER" "/DMyFileVersion=$FILEVER" installer/print-paid-client-setup.iss

echo "=== 收集候选包 ==="
files=()
for name in XT远程打印收费版服务端 XT远程打印收费版用户端; do
	cp -f "installer/Output/$name-Setup-$VER.exe" "$DL/$PREFIX$name-Setup-$VER.exe"
	files+=("$DL/$PREFIX$name-Setup-$VER.exe")
done
chmod 644 "${files[@]}"
echo "候选已生成（未发布） XT远程打印收费版 ${PREFIX}$VER："
ls -lh "${files[@]}"
