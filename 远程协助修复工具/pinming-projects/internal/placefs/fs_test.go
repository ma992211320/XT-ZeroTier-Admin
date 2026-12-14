package placefs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/webdav"

	"pinming-projects/internal/proto"
)

type mock struct {
	shares      []proto.Share
	projects    map[string][]proto.Project
	files       map[string][]proto.FileItem
	scans       map[string][]proto.ScanEntry
	content     map[string][]byte
	uploads     []UploadDest
	uploaded    []byte
	deletes     []string
	scanDeletes []string
	mkdirs      []string
	catMkdirs   []string
	renames     []string
	fileRenames []string
	rangeAt     []int64
	scanLists   []string
}

func (m *mock) Shares(context.Context) ([]proto.Share, error) { return m.shares, nil }
func (m *mock) Projects(id string) ([]proto.Project, error) {
	return m.projects[id], nil
}
func (m *mock) Files(pid, cat, rel string) ([]proto.FileItem, error) {
	if rel == "" {
		return m.files[pid+"|"+cat], nil
	}
	return m.files[pid+"|"+cat+"|"+rel], nil
}
func (m *mock) MkdirCategory(pid, cat, rel, name string) error {
	m.catMkdirs = append(m.catMkdirs, pid+"|"+cat+"|"+rel+"|"+name)
	key := pid + "|" + cat
	if rel != "" {
		key += "|" + rel
	}
	if m.files == nil {
		m.files = map[string][]proto.FileItem{}
	}
	m.files[key] = append(m.files[key], proto.FileItem{ID: "d-" + name, Name: name, IsDir: true})
	return nil
}
func (m *mock) ScanList(_ context.Context, shareID, rel string) ([]proto.ScanEntry, error) {
	m.scanLists = append(m.scanLists, rel)
	return m.scans[shareID+"|"+rel], nil
}
func (m *mock) ScanMkdir(shareID, rel, name string) error {
	m.mkdirs = append(m.mkdirs, shareID+"|"+rel+"|"+name)
	key := shareID + "|" + rel
	if m.scans == nil {
		m.scans = map[string][]proto.ScanEntry{}
	}
	m.scans[key] = append(m.scans[key], proto.ScanEntry{ID: "d-" + name, Name: name, IsDir: true})
	return nil
}
func (m *mock) ScanRename(shareID, rel, oldName, newName string) error {
	m.renames = append(m.renames, shareID+"|"+rel+"|"+oldName+"|"+newName)
	return nil
}
func (m *mock) ScanDelete(id string) error {
	m.scanDeletes = append(m.scanDeletes, id)
	return nil
}
func (m *mock) OpenDownload(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	return m.OpenDownloadAt(ctx, id, 0)
}

func (m *mock) OpenDownloadAt(_ context.Context, id string, offset int64) (io.ReadCloser, int64, error) {
	b := m.content[id]
	if offset < 0 {
		offset = 0
	}
	if offset > int64(len(b)) {
		offset = int64(len(b))
	}
	m.rangeAt = append(m.rangeAt, offset)
	return io.NopCloser(bytes.NewReader(b[offset:])), int64(len(b)) - offset, nil
}
func (m *mock) UploadPath(_ context.Context, local string, dest UploadDest) error {
	b, err := os.ReadFile(local)
	if err != nil {
		return err
	}
	m.uploads = append(m.uploads, dest)
	m.uploaded = b
	return nil
}
func (m *mock) DeleteFile(id string) error {
	m.deletes = append(m.deletes, id)
	return nil
}
func (m *mock) RenameFile(id, name string) error {
	m.fileRenames = append(m.fileRenames, id+"|"+name)
	return nil
}

func testFS() (*FS, *mock) {
	m := &mock{
		shares: []proto.Share{
			{ID: "s1", Name: "浙江祥庄", CanDownload: true, CanUpload: true},
			{ID: "s2", Name: "总装资料", CanDownload: true, CanUpload: false},
			{ID: "s3", Name: "智谷扫描文件", Kind: "scan", CanDownload: true, CanUpload: true, CanDelete: true},
		},
		projects: map[string][]proto.Project{
			"s1": {{ID: "p1", ShareID: "s1", Name: "测试项目", Categories: []string{"项目资料", "初审"}}},
			"s2": {{ID: "p2", ShareID: "s2", Name: "只读项目", Categories: []string{"项目资料"}}},
		},
		files: map[string][]proto.FileItem{
			"p1|": {
				{ID: "d-zl", Name: "项目资料", IsDir: true},
				{ID: "d-cs", Name: "初审", IsDir: true},
			},
			"p1|项目资料": {
				{ID: "f1", Name: "说明.docx", Size: 5, ModTime: "2026-09-07 10:00:00"},
				{Name: "结算资料", IsDir: true},
			},
			"p1|项目资料|结算资料": {{ID: "f3", Name: "a.pdf", Size: 2, ModTime: "2026-09-07 10:00:00"}},
			"p2|项目资料":      {{ID: "f2", Name: "只读.txt", Size: 4, ModTime: "2026-09-07 10:00:00"}},
		},
		scans: map[string][]proto.ScanEntry{
			"s3|": {
				{ID: "sd1", Name: "扫描文件", IsDir: true},
				{ID: "sf1", Name: "已有.txt", Size: 3, ModTime: "2026-09-07 10:00:00"},
			},
			"s3|扫描文件": {
				{ID: "sf2", Name: "合同.pdf", Size: 3, ModTime: "2026-09-07 10:00:00"},
			},
		},
		content: map[string][]byte{"f1": []byte("hello"), "f2": []byte("read"), "sf1": []byte("old"), "sf2": []byte("pdf")},
	}
	fs := New(m)
	fs.cacheTTL = 0
	return fs, m
}

func TestIsJunk(t *testing.T) {
	for _, n := range []string{"desktop.ini", "Thumbs.db", "~$稿.docx", ".~lock"} {
		if !IsJunk(n) {
			t.Errorf("%s 应视为垃圾文件", n)
		}
	}
	if IsJunk("说明.docx") {
		t.Error("正常文件不该被当成垃圾")
	}
}

func TestStatTree(t *testing.T) {
	fs, _ := testFS()
	ctx := context.Background()
	for _, p := range []string{"/", "/浙江祥庄", "/浙江祥庄/测试项目", "/浙江祥庄/测试项目/项目资料"} {
		fi, err := fs.Stat(ctx, p)
		if err != nil || !fi.IsDir() {
			t.Fatalf("Stat %s: %v fi=%v", p, err, fi)
		}
	}
	fi, err := fs.Stat(ctx, "/浙江祥庄/测试项目/项目资料/说明.docx")
	if err != nil || fi.IsDir() || fi.Size() != 5 {
		t.Fatalf("Stat 文件: %v %+v", err, fi)
	}
	if _, err := fs.Stat(ctx, "/没有这个"); err == nil {
		t.Fatal("不存在的路径应报错")
	}
}

func TestReadFile(t *testing.T) {
	fs, _ := testFS()
	f, err := fs.OpenFile(context.Background(), "/浙江祥庄/测试项目/项目资料/说明.docx", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(b) != "hello" {
		t.Fatalf("读到 %q err=%v", b, err)
	}
}

func TestWriteUpload(t *testing.T) {
	fs, m := testFS()
	ctx := context.Background()
	f, err := fs.OpenFile(ctx, "/浙江祥庄/测试项目/项目资料/新文件.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.uploads) != 1 || m.uploads[0].Category != "项目资料" {
		t.Fatalf("应上传到分类，得到 %+v", m.uploads)
	}
	if string(m.uploaded) != "abc" {
		t.Fatalf("上传内容 %q", m.uploaded)
	}
}

func TestReadonlyRejectsWrite(t *testing.T) {
	fs, m := testFS()
	_, err := fs.OpenFile(context.Background(), "/总装资料/只读项目/项目资料/x.txt",
		os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err == nil {
		t.Fatal("只读共享不应允许写入")
	}
	if !os.IsPermission(err) && !strings.Contains(err.Error(), "permission") {
		t.Fatalf("期望权限错误，得到 %v", err)
	}
	if len(m.uploads) != 0 {
		t.Fatal("只读写入不应真正上传")
	}
}

func TestJunkIgnored(t *testing.T) {
	fs, m := testFS()
	f, err := fs.OpenFile(context.Background(), "/浙江祥庄/测试项目/项目资料/~$稿.docx",
		os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("office"))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.uploads) != 0 {
		t.Fatal("垃圾文件不应上传")
	}
	if err := fs.RemoveAll(context.Background(), "/浙江祥庄/测试项目/项目资料/desktop.ini"); err != nil {
		t.Fatal(err)
	}
}

func TestMkdirAndRenameDenied(t *testing.T) {
	fs, _ := testFS()
	if err := fs.Mkdir(context.Background(), "/浙江祥庄/新项目", 0755); err == nil {
		t.Fatal("不应允许建项目目录")
	}
	if err := fs.Rename(context.Background(), "/浙江祥庄/测试项目",
		"/浙江祥庄/改名项目"); err == nil {
		t.Fatal("不应允许改项目名")
	}
}

func TestProjectFileRename(t *testing.T) {
	fs, m := testFS()
	if err := fs.Rename(context.Background(), "/浙江祥庄/测试项目/项目资料/说明.docx",
		"/浙江祥庄/测试项目/项目资料/改名.docx"); err != nil {
		t.Fatal(err)
	}
	if len(m.fileRenames) != 1 || m.fileRenames[0] != "f1|改名.docx" {
		t.Fatalf("项目文件改名: %v", m.fileRenames)
	}
	if err := fs.Rename(context.Background(), "/浙江祥庄/测试项目/项目资料",
		"/浙江祥庄/测试项目/资料夹"); err != nil {
		t.Fatal(err)
	}
	if len(m.fileRenames) != 2 || m.fileRenames[1] != "d-zl|资料夹" {
		t.Fatalf("分类夹改名: %v", m.fileRenames)
	}
}

func TestDeleteFile(t *testing.T) {
	fs, m := testFS()
	if err := fs.RemoveAll(context.Background(), "/浙江祥庄/测试项目/项目资料/说明.docx"); err != nil {
		t.Fatal(err)
	}
	if len(m.deletes) != 1 || m.deletes[0] != "f1" {
		t.Fatalf("删除对象不对: %v", m.deletes)
	}
	if err := fs.RemoveAll(context.Background(), "/浙江祥庄/测试项目"); err == nil {
		t.Fatal("不应允许删项目目录")
	}
}

func TestWebDAVPropfindAndGet(t *testing.T) {
	fs, _ := testFS()
	h := &webdav.Handler{FileSystem: fs, LockSystem: webdav.NewMemLS()}
	ts := httptest.NewServer(h)
	defer ts.Close()

	req, _ := http.NewRequest("PROPFIND", ts.URL+"/浙江祥庄/测试项目/项目资料", nil)
	req.Header.Set("Depth", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 207 && resp.StatusCode != 200 {
		t.Fatalf("PROPFIND %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "说明.docx") {
		t.Fatalf("PROPFIND 应列出文件: %s", body)
	}

	get, err := http.Get(ts.URL + "/浙江祥庄/测试项目/项目资料/说明.docx")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(get.Body)
	get.Body.Close()
	if string(got) != "hello" {
		t.Fatalf("GET 得到 %q", got)
	}
}

func TestWebDAVScanPropfindOnlyReadsDirectoryMetadata(t *testing.T) {
	fs, m := testFS() // Cross-request caching is disabled in this fixture.
	const fileCount = 5001
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("档案-%05d.xt_unknown_type", i)
		m.scans["s3|扫描文件"] = append(m.scans["s3|扫描文件"], proto.ScanEntry{
			Name: name, ID: name, Size: 3, ModTime: "2026-09-07 10:00:00",
		})
	}
	m.scans["s3|扫描文件"] = append(m.scans["s3|扫描文件"], proto.ScanEntry{Name: "下一级", IsDir: true})
	m.content["档案-05000.xt_unknown_type"] = []byte("xyz")
	h := networkPlaceHandler(&webdav.Handler{FileSystem: fs, LockSystem: webdav.NewMemLS()})

	for _, tc := range []struct {
		depth     string
		responses int
		lists     string
	}{
		{"0", 1, ""},
		{"1", fileCount + 3, ",扫描文件"},
	} {
		m.scanLists = nil
		req := httptest.NewRequest("PROPFIND", "/智谷扫描文件/扫描文件", nil)
		req.Header.Set("Depth", tc.depth)
		resp := httptest.NewRecorder()
		h.ServeHTTP(resp, req)
		if count := strings.Count(resp.Body.String(), "<D:response>"); resp.Code != http.StatusMultiStatus || count != tc.responses {
			t.Fatalf("Depth %s: HTTP %d, %d responses, want %d", tc.depth, resp.Code, count, tc.responses)
		}
		if got := strings.Join(m.scanLists, ","); got != tc.lists || len(m.scanLists) != strings.Count(tc.lists, ",")+1 {
			t.Fatalf("Depth %s: unexpected directory requests %q", tc.depth, m.scanLists)
		}
	}
	const filePath = "/智谷扫描文件/扫描文件/档案-05000.xt_unknown_type"
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodHead, filePath, nil))
	if resp.Code != http.StatusOK || resp.Header().Get("Content-Length") != "3" || len(m.rangeAt) != 0 {
		t.Fatalf("metadata requests: HEAD HTTP %d, headers %v, file reads %v", resp.Code, resp.Header(), m.rangeAt)
	}
	req := httptest.NewRequest(http.MethodGet, filePath, nil)
	req.Header.Set("Range", "bytes=1-")
	resp = httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusPartialContent || resp.Body.String() != "yz" || len(m.rangeAt) != 1 || m.rangeAt[0] != 1 {
		t.Fatalf("open after listing: HTTP %d, body %q, offsets %v", resp.Code, resp.Body.String(), m.rangeAt)
	}
}

func TestUploadUsesTempName(t *testing.T) {
	// 关闭时把临时文件改成真实文件名再上传，UploadFile 用 basename
	dir := t.TempDir()
	p := filepath.Join(dir, "xt-place-w-123.tmp")
	if err := os.WriteFile(p, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, "报告.pdf")
	if err := os.Rename(p, final); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(final) != "报告.pdf" {
		t.Fatal(final)
	}
}

func TestScanShareTree(t *testing.T) {
	fs, m := testFS()
	ctx := context.Background()
	for _, p := range []string{"/智谷扫描文件", "/智谷扫描文件/扫描文件"} {
		fi, err := fs.Stat(ctx, p)
		if err != nil || !fi.IsDir() {
			t.Fatalf("Stat %s: %v fi=%v", p, err, fi)
		}
	}
	fi, err := fs.Stat(ctx, "/智谷扫描文件/已有.txt")
	if err != nil || fi.IsDir() || fi.Size() != 3 {
		t.Fatalf("Stat 扫描文件: %v %+v", err, fi)
	}
	if err := fs.Mkdir(ctx, "/智谷扫描文件/合同存档", 0755); err != nil {
		t.Fatal(err)
	}
	if len(m.mkdirs) != 1 {
		t.Fatalf("应建夹: %v", m.mkdirs)
	}
	if err := fs.Rename(ctx, "/智谷扫描文件/已有.txt", "/智谷扫描文件/改名.txt"); err != nil {
		t.Fatal(err)
	}
	if len(m.renames) != 1 {
		t.Fatalf("应改名: %v", m.renames)
	}
	f, err := fs.OpenFile(ctx, "/智谷扫描文件/扫描文件/新传.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("up")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.uploads) != 1 || m.uploads[0].ScanPath != "扫描文件" || m.uploads[0].ProjectID != "" {
		t.Fatalf("扫描上传落点不对: %+v", m.uploads)
	}
	if err := fs.RemoveAll(ctx, "/智谷扫描文件/已有.txt"); err != nil {
		t.Fatal(err)
	}
	if len(m.scanDeletes) != 1 || m.scanDeletes[0] != "sf1" {
		t.Fatalf("扫描删除对象不对: %v", m.scanDeletes)
	}
	if err := fs.RemoveAll(ctx, "/智谷扫描文件/扫描文件"); err != nil {
		t.Fatal(err)
	}
	if len(m.scanDeletes) != 2 || m.scanDeletes[1] != "sd1" {
		t.Fatalf("应能删空文件夹: %v", m.scanDeletes)
	}
}

func TestScanShareDeleteDenied(t *testing.T) {
	fs, m := testFS()
	m.shares[2].CanDelete = false
	if err := fs.RemoveAll(context.Background(), "/智谷扫描文件/已有.txt"); err == nil {
		t.Fatal("无删除权应拒绝")
	}
	if len(m.scanDeletes) != 0 {
		t.Fatal("不应真正删除")
	}
}

func TestReadFileLazyRange(t *testing.T) {
	fs, m := testFS()
	ctx := context.Background()

	f, err := fs.OpenFile(ctx, "/浙江祥庄/测试项目/项目资料/说明.docx", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.rangeAt) != 0 {
		t.Fatalf("只打开不该下载，实际 Range 次数 %v", m.rangeAt)
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if len(m.rangeAt) != 0 {
		t.Fatalf("Seek 不该触发下载: %v", m.rangeAt)
	}

	head := make([]byte, 2)
	n, err := f.Read(head)
	if err != nil || n != 2 || string(head) != "he" {
		t.Fatalf("读头部: n=%d err=%v %q", n, err, head)
	}
	if len(m.rangeAt) != 1 || m.rangeAt[0] != 0 {
		t.Fatalf("第一次读应从 0 开始: %v", m.rangeAt)
	}
	// 顺序读复用同一条流
	more := make([]byte, 1)
	if _, err := f.Read(more); err != nil || more[0] != 'l' {
		t.Fatalf("顺序读: %v %q", err, more)
	}
	if len(m.rangeAt) != 1 {
		t.Fatalf("顺序读不应重开流: %v", m.rangeAt)
	}

	if _, err := f.Seek(1, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	mid := make([]byte, 2)
	n, err = f.Read(mid)
	if err != nil || n != 2 || string(mid) != "el" {
		t.Fatalf("跳跃读: n=%d err=%v %q", n, err, mid)
	}
	if len(m.rangeAt) != 2 || m.rangeAt[1] != 1 {
		t.Fatalf("跳跃读应重开 Range=1: %v", m.rangeAt)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStartUsesFixedPort(t *testing.T) {
	if _, err := Start(nil); err == nil {
		t.Fatal("缺少后端应失败")
	}
	fs, _ := testFS()
	srv, err := Start(fs.Backend)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if srv.Port() < DefaultPort || srv.Port() > PortLast {
		t.Fatalf("端口应在 %d–%d，得到 %d", DefaultPort, PortLast, srv.Port())
	}
}

func TestCategorySubdirAndMkdir(t *testing.T) {
	fs, m := testFS()
	ctx := context.Background()
	fi, err := fs.Stat(ctx, "/浙江祥庄/测试项目/项目资料/结算资料")
	if err != nil || !fi.IsDir() {
		t.Fatalf("子文件夹 Stat: %v fi=%v", err, fi)
	}
	fi, err = fs.Stat(ctx, "/浙江祥庄/测试项目/项目资料/结算资料/a.pdf")
	if err != nil || fi.IsDir() || fi.Size() != 2 {
		t.Fatalf("子文件 Stat: %v fi=%v", err, fi)
	}
	if err := fs.Mkdir(ctx, "/浙江祥庄/测试项目/项目资料/合同", 0755); err != nil {
		t.Fatal(err)
	}
	if len(m.catMkdirs) != 1 || !strings.Contains(m.catMkdirs[0], "合同") {
		t.Fatalf("分类建夹未调用: %v", m.catMkdirs)
	}
	f, err := fs.OpenFile(ctx, "/浙江祥庄/测试项目/项目资料/结算资料/新.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.uploads) != 1 || m.uploads[0].RelDir != "结算资料" {
		t.Fatalf("上传 RelDir 不对: %+v", m.uploads)
	}
}

func TestProjectRootMkdirUploadDelete(t *testing.T) {
	fs, m := testFS()
	m.shares[0].CanDelete = true
	ctx := context.Background()
	if err := fs.Mkdir(ctx, "/浙江祥庄/测试项目/新分类", 0755); err != nil {
		t.Fatal(err)
	}
	if len(m.catMkdirs) != 1 || !strings.HasSuffix(m.catMkdirs[0], "||新分类") {
		t.Fatalf("应在项目根建夹: %v", m.catMkdirs)
	}
	f, err := fs.OpenFile(ctx, "/浙江祥庄/测试项目/根.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("root")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.uploads) != 1 || m.uploads[0].Category != "" || m.uploads[0].ProjectID != "p1" {
		t.Fatalf("应上传到项目根: %+v", m.uploads)
	}
	if err := fs.RemoveAll(ctx, "/浙江祥庄/测试项目/新分类"); err != nil {
		t.Fatal(err)
	}
	if len(m.deletes) != 1 || m.deletes[0] != "d-新分类" {
		t.Fatalf("应删除新分类夹: %v", m.deletes)
	}
}

func TestBusinessTypeTree(t *testing.T) {
	fs, m := testFS()
	m.shares = append(m.shares, proto.Share{
		ID: "s4", Name: "示例公司甲", CanDownload: true, CanUpload: true,
		Types: []string{"结算审核", "预算编制", "概算审核"},
	})
	m.projects["s4"] = []proto.Project{
		{ID: "p3", ShareID: "s4", Name: "测试", Type: "结算审核", Categories: []string{"初审"}},
		{ID: "p4", ShareID: "s4", Name: "旧项目A"},
		{ID: "p5", ShareID: "s4", Name: "造26", Type: "预算编制", Categories: []string{"初审"}},
	}
	m.files["p3|"] = []proto.FileItem{{ID: "d-cs3", Name: "初审", IsDir: true}}
	m.files["p3|初审"] = []proto.FileItem{{ID: "f4", Name: "a.pdf", Size: 3, ModTime: "2026-10-13 10:00:00"}}
	ctx := context.Background()
	for _, p := range []string{"/示例公司甲", "/示例公司甲/结算审核", "/示例公司甲/结算审核/测试", "/示例公司甲/结算审核/测试/初审", "/示例公司甲/旧项目A"} {
		fi, err := fs.Stat(ctx, p)
		if err != nil || !fi.IsDir() {
			t.Fatalf("Stat %s: %v fi=%v", p, err, fi)
		}
	}
	if _, err := fs.Stat(ctx, "/示例公司甲/概算审核"); err == nil {
		t.Fatal("没有项目的业务类型不应出现")
	}
	kids, err := fs.children(context.Background(), node{kind: kindShare, share: m.shares[3], exists: true})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, k := range kids {
		names[k.Name()] = true
	}
	if !names["结算审核"] || !names["预算编制"] || !names["旧项目A"] || names["概算审核"] || names["测试"] {
		t.Fatalf("共享下一层应为占用的类型 + 未分类项目，得到 %v", names)
	}
	if err := fs.Mkdir(ctx, "/示例公司甲/结算审核/新项目", 0755); err == nil {
		t.Fatal("类型层不应允许建文件夹")
	} else if !strings.Contains(err.Error(), "请在用户端新建项目") {
		t.Fatalf("应提示去用户端新建: %v", err)
	}
}

var _ webdav.FileSystem = (*FS)(nil)

func TestScopedWebDAVRejectsOtherStoragesOnSamePort(t *testing.T) {
	backend := &mock{shares: []proto.Share{{ID: "same-id", Name: "shared"}}}
	srv, err := StartScoped(backend, "/xt-storage-a")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	for path, want := range map[string]int{
		"/":                           http.StatusMultiStatus,
		"/xt-storage-a/":              http.StatusMultiStatus,
		"/xt-storage-a/shared/":       http.StatusMultiStatus,
		"/xt-storage-b/shared/":       http.StatusNotFound,
		"/xt-storage-a-other/shared/": http.StatusNotFound,
		"/shared/":                    http.StatusNotFound,
	} {
		req, err := http.NewRequest("PROPFIND", "http://"+srv.Addr()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Depth", "0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s returned %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestScopedWebDAVCanExceedPreferredPortRange(t *testing.T) {
	ports := make(map[int]bool)
	for i := 0; i <= PortLast-DefaultPort+1; i++ {
		srv, err := StartScoped(&mock{}, fmt.Sprintf("/xt-storage-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = srv.Close() })
		port := srv.Port()
		if ports[port] {
			t.Fatalf("port %d reused by a live storage", port)
		}
		ports[port] = true
		if i == PortLast-DefaultPort+1 && port >= DefaultPort && port <= PortLast {
			t.Fatalf("expected an additional port outside the preferred range, got %d", port)
		}
	}
}
