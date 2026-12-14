package inidoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetKeepsCommentOrderAndUnknown(t *testing.T) {
	src := "; 头部注释\r\n[ComponentUrl]\r\nLoadNetUrl=http://1.2.3.4:7800\r\nOther=keep\r\n\r\n[EncryptTypeSet]\r\nZjLock=1\r\n; 中间注释\r\nOnline=0\r\n"
	d := Parse([]byte(src))
	d.Set("ComponentUrl", "LoadNetUrl", "http://192.168.42.41:7800")
	d.Set("EncryptTypeSet", "Online", "1")
	d.Set("OnlineParamSet", "AutoSearch", "0")
	out, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "; 头部注释") || !strings.Contains(s, "Other=keep") || !strings.Contains(s, "; 中间注释") {
		t.Fatalf("应保留注释和未知字段:\n%s", s)
	}
	if strings.Count(s, "Online=") != 1 {
		t.Fatalf("不应重复 Online 键:\n%s", s)
	}
	if v, ok := d.Get("encrypttypeset", "online"); !ok || v != "1" {
		t.Errorf("大小写不敏感 Get 失败: %v %q", ok, v)
	}
	if !strings.Contains(s, "\r\n") {
		t.Error("应保留 CRLF")
	}
}

func TestMissingKeyAndSectionAppend(t *testing.T) {
	d := Parse([]byte("[EncryptTypeSet]\nZjLock=1\n"))
	d.Set("EncryptTypeSet", "Online", "1")
	d.Set("ComponentUrl", "LoadNetUrl", "http://192.168.42.41:7800")
	if v, _ := d.Get("EncryptTypeSet", "Online"); v != "1" {
		t.Fatal(v)
	}
	if v, _ := d.Get("ComponentUrl", "LoadNetUrl"); !strings.Contains(v, "192.168.42.41") {
		t.Fatal(v)
	}
}

func TestWriteFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "jencli.ini")
	os.WriteFile(p, []byte("[EncryptTypeSet]\nOnline=0\n"), 0o644)
	d, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	d.Set("EncryptTypeSet", "Online", "1")
	if err := d.WriteFile(p); err != nil {
		t.Fatal(err)
	}
	d2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := d2.Get("EncryptTypeSet", "Online"); v != "1" {
		t.Fatal(v)
	}
}
