package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareReorderButtons(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`data-act="up"`,
		`data-act="down"`,
		`>↑</button>`,
		`>↓</button>`,
		`api().ReorderShares`,
		`function moveShare(`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("共享排序界面缺少：%s", s)
		}
	}
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "上移/下移") {
		t.Fatal("共享页未说明可用上移下移")
	}
}

func TestSidecarCapPage(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function loadSidecarCaps(`,
		`api().SidecarCaps`,
		`打开所在目录`,
		`api().OpenUnderRoot`,
		`function refreshCapBadge(`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("上传上限页缺少：%s", s)
		}
	}
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	for _, s := range []string{
		`data-page="caps"`,
		`id="capBadge"`,
		`id="page-caps"`,
		`id="btnReloadCaps"`,
	} {
		if !strings.Contains(src, s) {
			t.Fatalf("上传上限页缺少：%s", s)
		}
	}
}

func TestPermColumnSelectAll(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function wirePermColumnToggles(`,
		`function syncPermColumn(`,
		`data-perm-all="download"`,
		`data-perm-all="upload"`,
		`data-perm-all="delete"`,
		`data-perm-all="move"`,
		`data-kind="move"`,
		`s.kind === 'scan'`,
		`'<td></td>'`,
		`move: false`,
		`input[data-share][data-kind`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("权限列全选缺少：%s", s)
		}
	}
}

func TestUpdatePollWhileOpen(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`let updLaterVer = ''`,
		`checkUpdate(true)`,
		`setInterval(() => { api().CheckUpdate && checkUpdate(true).catch(() => {}); }, 60000)`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("开着时检查更新缺少：%s", s)
		}
	}
}

func TestSetupLaunchUIAfterSilent(t *testing.T) {
	b, err := os.ReadFile("../../installer/storage-setup.iss")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `Flags: nowait runasoriginaluser`) {
		t.Fatal("安装版静默升级应打开设置界面")
	}
	if strings.Contains(src, `Flags: nowait skipifsilent runasoriginaluser`) {
		t.Fatal("打开界面仍带 skipifsilent，静默升级后窗口不会回来")
	}
}

func TestWebsiteKeepsMovePerm(t *testing.T) {
	root := filepath.Clean("../../../../app")
	acl, err := os.ReadFile(filepath.Join(root, "helpers/StoragedAcl.php"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(acl), `$item['download'] || $item['upload'] || $item['delete'] || $item['move']`) < 2 {
		t.Fatal("下发和快照归一都应保留只勾了移动的权限")
	}
	view, err := os.ReadFile(filepath.Join(root, "views/user/partials/storaged_members_table.php"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(view)
	for _, s := range []string{
		`data-perm-all="move"`,
		`data-kind="move"`,
		`!== 'scan'`,
		`['download', 'upload', 'delete', 'move', 'cloud']`,
		`data-perm-all="cloud"`,
		`data-kind="cloud"`,
	} {
		if !strings.Contains(page, s) {
			t.Fatalf("网站权限表缺少：%s", s)
		}
	}

	script := `require_once ` + phpQuote(filepath.Join(root, "helpers/StoragedAcl.php")) + `;
$out = \App\Helpers\StoragedAcl::permsFromPost([
  'onlymove' => ['move' => '1'],
  'plain' => ['download' => '1'],
]);
echo json_encode($out, JSON_UNESCAPED_UNICODE);`
	php := "/www/server/php/82/bin/php" // 站点用 PHP 8.2；-n 免得加载服务器上的扩展配置
	if _, err := os.Stat(php); err != nil {
		t.Skip("本机没有 PHP 8.2")
	}
	cmd := exec.Command(php, "-n", "-r", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("解析表单权限失败: %v %s", err, out)
	}
	var got map[string]map[string]bool
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("返回不是 JSON: %v %s", err, out)
	}
	if !got["onlymove"]["move"] || got["onlymove"]["delete"] || got["onlymove"]["download"] {
		t.Fatalf("只勾移动应保留且不带删除: %+v", got["onlymove"])
	}
	if got["plain"]["move"] || !got["plain"]["download"] {
		t.Fatalf("未勾移动应为关: %+v", got["plain"])
	}
}

func TestStorageShareLayout(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	for _, s := range []string{
		`id="typeRow"`,
		`id="typeChips"`,
		`id="projTypeSel"`,
		`id="projTaskCard"`,
		`id="btnBackProjList"`,
		`业务类型`,
	} {
		if !strings.Contains(src, s) {
			t.Fatalf("储存端共享页缺少：%s", s)
		}
	}

	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`td class="act-cell"`,
		`function renderProjectTable(`,
		`function editShareTypes(`,
		`function showProjTaskPage(`,
		`api().CreateShare, name, state.categories.slice()`,
		`state.types.slice()`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("储存端脚本缺少：%s", s)
		}
	}
	if strings.Contains(code, `btnBatchType`) || strings.Contains(src, `id="projAll"`) {
		t.Fatal("项目列表的批量设置业务类型已取消，不该再出现")
	}
	if strings.Contains(code, `<td class="acts">`) {
		t.Fatal("操作列仍用 td.acts，会和 div.acts 抢样式")
	}

	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	if !strings.Contains(style, `div.acts {`) {
		t.Fatal("CSS 应只把 flex 套在 div.acts")
	}
	if strings.Contains(style, "\n.acts {") || strings.Contains(style, "td.acts {") {
		t.Fatal("CSS 不应再直接给 .acts / td.acts 套 flex")
	}
}

func TestStoragePagesJSDOM(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(root, "tools", "jsdom", "node_modules")
	if _, err := os.Stat(filepath.Join(mod, "jsdom")); err != nil {
		dir := filepath.Join(root, "tools", "jsdom")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("npm", "install", "jsdom@24", "--no-fund", "--no-audit", "--registry=https://registry.npmjs.org")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("安装 jsdom 失败: %v\n%s", err, out)
		}
	}
	cmd := exec.Command("node", "frontend/jsdom_pages_test.js")
	cmd.Env = append(os.Environ(), "NODE_PATH="+mod)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jsdom 失败: %v\n%s", err, out)
	}
}

func phpQuote(path string) string {
	return "'" + strings.ReplaceAll(path, `\`, `\\`) + "'"
}
