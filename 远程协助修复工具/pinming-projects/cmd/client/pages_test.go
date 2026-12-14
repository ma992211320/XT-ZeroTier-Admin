package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientPageMarkup(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	for _, s := range []string{
		`id="taskPage"`,
		`id="settingsPage"`,
		`id="set-conn"`,
		`id="projTypeFilter"`,
		`id="npTypeRow"`,
		`id="dlgSetType"`,
		`id="btnUploadMenu"`,
		`id="btnBackFiles"`,
		`data-act="type"`,
		`id="mtBody"`,
	} {
		if !strings.Contains(src, s) {
			t.Fatalf("用户端页面缺少：%s", s)
		}
	}
	for _, s := range []string{`id="dlgSettings"`, `id="dlgConn"`, `id="dlgMyTasks"`} {
		if strings.Contains(src, s) {
			t.Fatalf("旧对话框还在：%s", s)
		}
	}

	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function setView(name, tab)`,
		`view: 'files'`,
		`setView('settings', 'conn')`,
		`setView('files')`,
		`CreateProject, S.share.id, name, cats, typ`,
		`api().SetProjectType`,
		`请选择业务类型`,
		`function fillNpTypes(`,
		`function openSetType(`,
		`el.hidden = !on || S.view !== 'files'`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("用户端脚本缺少：%s", s)
		}
	}
}

func TestSettingsPageFillsWindow(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), `id="setBody"`) && strings.Contains(string(html), `class="set-body page-main"`) {
		t.Fatal("#setBody 不应再带弹窗 class set-body")
	}
	if !strings.Contains(string(html), `class="page-main" id="setBody"`) {
		t.Fatal("#setBody 应只用 page-main")
	}

	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	for _, s := range []string{
		`align-self: stretch;`,
		`height: 100%;`,
		`body.view-tasks #taskPage, body.view-settings #settingsPage { display: flex; height: 100%; min-height: 0; }`,
		`.page-main { flex: 1; min-height: 0; overflow: auto; padding: 16px 20px; }`,
	} {
		if !strings.Contains(style, s) {
			t.Fatalf("页面高度样式缺少：%s", s)
		}
	}
	block := style[strings.Index(style, ".set-body {"):]
	end := strings.Index(block, "}")
	if end < 0 || strings.Contains(block[:end], "max-height: 52vh") {
		t.Fatal("页面 .set-body 不得再锁 52vh")
	}
	if !strings.Contains(style, `.dialog.settings-dlg .set-body { max-height: 52vh; }`) {
		t.Fatal("52vh 只应留在旧弹窗选择器上")
	}
}

func TestClientCloudJSDOM(t *testing.T) {
	runJSDOM(t, "frontend/jsdom_cloud_test.js")
}

func TestClientCloudAvailabilityJSDOM(t *testing.T) {
	runJSDOM(t, "frontend/jsdom_cloud_availability_test.js")
}

func TestClientPagesJSDOM(t *testing.T) {
	runJSDOM(t, "frontend/jsdom_pages_test.js")
}

func TestClientScanFileStatusJSDOM(t *testing.T) {
	runJSDOM(t, "frontend/jsdom_scan_file_status_test.js")
}

func runJSDOM(t *testing.T, script string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mod := ensureJSDOM(t, root)
	cmd := exec.Command("node", script)
	cmd.Env = append(os.Environ(), "NODE_PATH="+mod)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jsdom 失败: %v\n%s", err, out)
	}
}

func ensureJSDOM(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "tools", "jsdom")
	mod := filepath.Join(dir, "node_modules")
	if _, err := os.Stat(filepath.Join(mod, "jsdom")); err == nil {
		return mod
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npm", "install", "jsdom@24", "--no-fund", "--no-audit", "--registry=https://registry.npmjs.org")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("安装 jsdom 失败: %v\n%s", err, out)
	}
	return mod
}
