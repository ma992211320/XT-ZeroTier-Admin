package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestFileMenuOpenForFolders(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	i := strings.Index(src, `id="fileMenu"`)
	if i < 0 {
		t.Fatal("缺少 #fileMenu")
	}
	j := strings.Index(src[i:], "</div>")
	if j < 0 {
		t.Fatal("#fileMenu 未闭合")
	}
	block := src[i : i+j]
	re := regexp.MustCompile(`data-act="([^"]+)"`)
	acts := re.FindAllStringSubmatch(block, -1)
	got := make([]string, 0, len(acts))
	for _, m := range acts {
		got = append(got, m[1])
	}
	want := []string{"open", "open-local", "mkdir", "refresh", "zip", "sync", "open-local-file", "reveal-local-file", "preview", "rename", "download", "delete"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("fileMenu 顺序: got %v want %v", got, want)
	}
	if !strings.Contains(block, ">打开</button>") {
		t.Fatal("打开按钮文案不对")
	}

	code := string(js)
	need := []string{
		"S.enterDir = typeof opts.onEnter === 'function' ? opts.onEnter : null;",
		"show('open', kind === 'dir' && typeof S.enterDir === 'function');",
		"show('mkdir', kind === 'blank');",
		"show('preview', kind === 'file');",
		"show('rename', kind === 'file' || kind === 'dir');",
		"show('delete', kind === 'file' || kind === 'dir');",
		`querySelector('[data-act="open"]').onclick`,
	}
	for _, s := range need {
		if !strings.Contains(code, s) {
			t.Fatalf("app.js 缺少：%s", s)
		}
	}
}

func TestVersionDialogPreviewAndDownload(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`data-vprev=`,
		`data-vdown=`,
		`api().PreviewVersion`,
		`api().DownloadVersion`,
		`>在线查看</button>`,
		`>下载</button>`,
		`>还原为当前版本</button>`,
		`class="ver-time"`,
		`class="ver-ops"`,
		`function dirCountTag`,
		`dir-empty`,
		`dir-count`,
		`fileCount`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("历史版本弹窗缺少：%s", s)
		}
	}

	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `class="dialog versions-dlg"`) {
		t.Fatal("历史版本弹窗未使用 versions-dlg")
	}

	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	for _, s := range []string{
		`.dialog.versions-dlg {`,
		`width: 780px;`,
		`.dialog.versions-dlg table th,`,
		`white-space: nowrap;`,
		`.dialog.versions-dlg .ver-time {`,
		`.ftag.dir-empty {`,
		`.ftag.dir-count {`,
	} {
		if !strings.Contains(style, s) {
			t.Fatalf("历史版本弹窗样式缺少：%s", s)
		}
	}
}

func TestVersionSaveName(t *testing.T) {
	got := versionSaveName("协议.docx", "2026-09-18 13:53:43")
	if got != "协议_2026-09-18-13-53-43.docx" {
		t.Fatalf("versionSaveName = %q", got)
	}
}

func TestFileSearchSubtree(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`quiet(api().Files, S.project.id, S.category || '', S.catPath || '', S.fileQ || '')`,
		`quiet(api().ScanList, S.share.id, S.scanPath || '', q)`,
		`function driveSearchEntries(`,
		`function enterProjectDir(`,
		`function scheduleFileReload(`,
		`class="fpath"`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("下级搜索缺少：%s", s)
		}
	}
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `placeholder="搜索文件名（含下级）"`) {
		t.Fatal("搜索框未标明含下级")
	}
}

func TestDriveEntriesCountsNestedFiles(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	if !strings.Contains(code, `function driveEntries(`) {
		t.Fatal("缺少 driveEntries")
	}
	if strings.Contains(code, `p.slice(pre.length).indexOf('/') < 0) n++`) {
		t.Fatal("网盘文件夹计数仍只计本层")
	}
}

func TestConnPollOfflineAndUpdateDialog(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	if strings.Contains(code, `if (!S.state || S.state.status !== 'ok') refreshState()`) {
		t.Fatal("轮询仍跳过已连接状态")
	}
	for _, s := range []string{
		`setInterval(() => { refreshState(); }, 5000);`,
		`'储存端已下线'`,
		`if (force || first || leftOk)`,
		`if ($('dlgUpdate')) $('dlgUpdate').hidden = false`,
		`checkUpdate(true)`,
		`let updLaterVer = ''`,
		`setInterval(() => { checkUpdate(true).catch(() => {}); }, 60000)`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("连接轮询或更新弹窗缺少：%s", s)
		}
	}
	if strings.Contains(code, `parkPlaces();\n    if (!st.configured) openConn()`) {
		t.Fatal("非 ok 时仍无条件 parkPlaces")
	}

	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	if !strings.Contains(src, `id="dlgUpdate"`) {
		t.Fatal("缺少 #dlgUpdate")
	}
	if !strings.Contains(src, `>发现新版本</h2>`) {
		t.Fatal("更新弹窗标题不对")
	}
	if strings.Contains(src, `id="updateBanner"`) {
		t.Fatal("仍使用顶部更新横幅")
	}
}

func TestClientSetupLaunchUIAfterSilent(t *testing.T) {
	b, err := os.ReadFile("../../installer/client-setup.iss")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `Flags: nowait runasoriginaluser`) {
		t.Fatal("安装版静默升级应打开用户端")
	}
	if strings.Contains(src, `Flags: nowait skipifsilent runasoriginaluser`) {
		t.Fatal("打开界面仍带 skipifsilent，静默升级后窗口不会回来")
	}
}

func TestOfflineMaskAndConnDot(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function applyConnUI(`,
		`function setOfflineMask(`,
		`access === 'denied' ? 'offline' : 'wait'`,
		`储存端已下线（`,
		`setOfflineMask(true, '储存端已下线')`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("下线界面缺少：%s", s)
		}
	}

	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	i := strings.Index(src, `class="body"`)
	if i < 0 {
		t.Fatal("缺少 .body")
	}
	j := strings.Index(src[i:], `id="offlineMask"`)
	if j < 0 {
		t.Fatal("#offlineMask 不在 .body 内")
	}
	k := strings.Index(src[i+j:], `class="tray`)
	if k < 0 {
		t.Fatal("找不到传输条")
	}

	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	for _, s := range []string{
		`.dot.offline { background: #e8590c; }`,
		`#offlineMask {`,
		`position: absolute;`,
	} {
		if !strings.Contains(style, s) {
			t.Fatalf("下线样式缺少：%s", s)
		}
	}
	mask := style[strings.Index(style, `#offlineMask {`):]
	if strings.Contains(mask[:200], `position: fixed`) {
		t.Fatal("下线遮罩不能用全屏 fixed")
	}
}

func TestUploadQueuePauseAndBar(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`paused: '已暂停'`,
		`data-pause=`,
		`data-resume=`,
		`>暂停</button>`,
		`>继续</button>`,
		`api().PauseTransfer`,
		`api().ResumeTransfer`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("传输队列缺少：%s", s)
		}
	}
	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), `.job .pb { width: 140px; flex: none;`) {
		t.Fatal("进度条应固定短宽度")
	}
}

func TestProjectMoveUsesMovePerm(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function shareCanMove(s)`,
		`return !!s.canMove`,
		`moveBtn.disabled = !shareCanMove(S.share)`,
		`没有该共享的移动权限，不能移动项目`,
		`parts.push('可移动')`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("项目移动权限缺少：%s", s)
		}
	}
	if strings.Contains(code, `没有该共享的删除权限，不能移动项目`) {
		t.Fatal("移动项目不应再看删除权")
	}
}

func TestFileTypeIcons(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, name := range []string{"dir", "pdf", "word", "sheet", "slide", "image", "video", "zip", "other"} {
		if !strings.Contains(code, "icons/"+name+".svg") {
			t.Fatalf("前端未引用图标：icons/%s.svg", name)
		}
		if _, err := os.Stat("frontend/dist/icons/" + name + ".svg"); err != nil {
			t.Fatalf("缺少图标文件：%s", name)
		}
		b, err := os.ReadFile("frontend/dist/icons/" + name + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		svg := string(b)
		if !strings.Contains(svg, ">XT<") {
			t.Fatalf("%s 未带 XT 标记", name)
		}
		if strings.Contains(svg, `fill="#fff"`) && strings.Contains(svg, `width="64"`) {
			t.Fatal(name + " 不应铺满白底")
		}
	}
	if !strings.Contains(code, `class="ftype"`) {
		t.Fatal("文件图标应使用图片")
	}
	if strings.Contains(code, `tag: '夹'`) || strings.Contains(code, `>夹</span>`) || strings.Contains(code, `class="ftag dir"`) {
		t.Fatal("文件夹不应再显示「夹」或样式拼图")
	}
	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	sheet := string(css)
	if strings.Contains(sheet, `.ftag.dir::before`) || strings.Contains(sheet, `clip-path: polygon`) {
		t.Fatal("不应再保留样式拼出来的文件夹或播放钮")
	}
	if !strings.Contains(sheet, `.fname-text { overflow-wrap: break-word; word-break: normal; }`) {
		t.Fatal("文件名断行被改掉了")
	}
}

func TestQueueBatchAndOpenUpload(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(html)
	for _, s := range []string{`id="btnPauseAll"`, `id="btnCancelAll"`, `全部暂停`, `全部取消`} {
		if !strings.Contains(page, s) {
			t.Fatalf("队列标题栏缺少：%s", s)
		}
	}
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`function openUploadDest(`,
		`data-open-dest=`,
		`j.drivePath === '.'`,
		`S.catPath = j.relDir`,
		`S.scanPath = j.scanPath`,
		`btnPauseAll`,
		`不再自动续传`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("队列批量或打开缺少：%s", s)
		}
	}
}

func TestVideoWatchUI(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		`return 'video'`,
		`'mp4', 'm4v', 'mov', 'webm'`,
		`在线观看`,
		`function watchVideo(`,
		`xt.videoPos`,
		`api().VideoURL`,
		`从这里继续`,
		`从头播放`,
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("视频播放缺少：%s", s)
		}
	}
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(html)
	for _, s := range []string{
		`id="dlgVideo"`,
		`id="videoEl"`,
		`id="btnVideoBack"`,
		`id="btnVideoFwd"`,
		`id="btnVideoPlay"`,
	} {
		if !strings.Contains(src, s) {
			t.Fatalf("播放层缺少：%s", s)
		}
	}
	css, err := os.ReadFile("frontend/dist/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), `.dialog.video-dlg`) {
		t.Fatal("缺少视频播放层样式")
	}
	if !strings.Contains(code, `icons/video.svg`) {
		t.Fatal("缺少视频图标")
	}
}

func TestZipScopeMenuAndSize(t *testing.T) {
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	for _, s := range []string{
		"show('zip', kind === 'blank' || kind === 'dir');",
		"function zipByScope(only)",
		"S.catPath || '.'",
		"j.total > 0",
		"已下载",
		"v0 < 0",
		"startProjectZip",
	} {
		if !strings.Contains(code, s) {
			t.Fatalf("打包范围缺少：%s", s)
		}
	}
	if strings.Contains(code, "打包整个项目") {
		t.Fatal("不应再弹出打包整个项目的确认")
	}
	if strings.Contains(code, "show('zip', kind === 'blank');") {
		t.Fatal("文件夹右键也应出现打包下载")
	}
}
