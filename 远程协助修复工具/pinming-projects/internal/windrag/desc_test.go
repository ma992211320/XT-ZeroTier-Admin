package windrag

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestJoinRelRejectsBadNames(t *testing.T) {
	if _, ok := JoinRel("..", "a.txt"); ok {
		t.Fatal("父目录穿越必须拒绝")
	}
	if _, ok := JoinRel("a<b>.txt"); ok {
		t.Fatal("非法字符必须拒绝")
	}
	if rel, ok := JoinRel("项目资料", "图/纸.dwg"); !ok || rel != `项目资料\图\纸.dwg` {
		t.Fatalf("正斜杠应拆成段: %q %v", rel, ok)
	}
}

func TestPrepareAddsParentDirs(t *testing.T) {
	out, skipped := Prepare([]Item{
		{RelPath: `测试项目\项目资料\资格.docx`, Size: 10, FileID: "f1"},
		{RelPath: `测试项目\初审`, Dir: true},
	})
	if len(skipped) != 0 {
		t.Fatalf("不应跳过: %v", skipped)
	}
	var dirs, files []string
	for _, it := range out {
		if it.Dir {
			dirs = append(dirs, it.RelPath)
		} else {
			files = append(files, it.RelPath)
		}
	}
	wantDirs := []string{`测试项目`, `测试项目\初审`, `测试项目\项目资料`}
	if strings.Join(dirs, "|") != strings.Join(wantDirs, "|") {
		t.Fatalf("目录项: %v", dirs)
	}
	if len(files) != 1 || files[0] != `测试项目\项目资料\资格.docx` {
		t.Fatalf("文件项: %v", files)
	}
}

func TestPrepareSkipsOverlongPath(t *testing.T) {
	long := strings.Repeat("啊", 260)
	_, skipped := Prepare([]Item{{RelPath: long, FileID: "x", Size: 1}})
	if len(skipped) != 1 {
		t.Fatalf("超长路径应跳过，得到 %v", skipped)
	}
}

func TestPackDescriptorsLayout(t *testing.T) {
	if fdSize != 592 {
		t.Fatalf("FILEDESCRIPTORW 大小应为 592，得到 %d", fdSize)
	}
	b := PackDescriptors([]Item{
		{RelPath: "资料", Dir: true},
		{RelPath: `资料\a.txt`, Size: 0x100000002, FileID: "f"},
	})
	if len(b) != 4+2*fdSize {
		t.Fatalf("分组大小 %d", len(b))
	}
	if binary.LittleEndian.Uint32(b[0:4]) != 2 {
		t.Fatal("cItems 应为 2")
	}
	dir := b[4 : 4+fdSize]
	if binary.LittleEndian.Uint32(dir[36:40]) != fileAttrDir {
		t.Fatal("目录项应带 FILE_ATTRIBUTE_DIRECTORY")
	}
	file := b[4+fdSize:]
	if binary.LittleEndian.Uint32(file[64:68]) != 1 || binary.LittleEndian.Uint32(file[68:72]) != 2 {
		t.Fatalf("文件大小高低位不对: %x %x", file[64:68], file[68:72])
	}
	name := readUTF16z(file[72:])
	if name != `资料\a.txt` {
		t.Fatalf("文件名 %q", name)
	}
	u := utf16.Encode([]rune(name))
	if len(u) == 0 {
		t.Fatal("UTF-16 不应为空")
	}
}

func TestItemAtSkipsDirs(t *testing.T) {
	items := []Item{
		{RelPath: "资料", Dir: true},
		{RelPath: `资料\a.txt`, FileID: "f", Size: 3},
	}
	if _, ok := itemAt(items, 0); ok {
		t.Fatal("目录不能当 FILECONTENTS")
	}
	it, ok := itemAt(items, 1)
	if !ok || it.FileID != "f" {
		t.Fatal("第 1 项应是文件")
	}
}

func readUTF16z(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		w := binary.LittleEndian.Uint16(b[i : i+2])
		if w == 0 {
			break
		}
		u = append(u, w)
	}
	return string(utf16.Decode(u))
}
