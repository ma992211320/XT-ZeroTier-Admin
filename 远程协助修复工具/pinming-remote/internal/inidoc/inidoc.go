// Package inidoc 解析并回写 INI，只改指定键，保留注释、未知字段、顺序、换行和编码。
// 品茗 jencli.ini 多为 GBK，少数是 UTF-8。
package inidoc

import (
	"bytes"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Key 节+键（比较时大小写不敏感）。
type Key struct {
	Section string
	Name    string
}

// Document 一份可回写的 INI。
type Document struct {
	newline  string
	encoding encoding
	lines    []string // 不含换行，已解码为 UTF-8
}

type encoding int

const (
	encASCII encoding = iota
	encUTF8
	encUTF8BOM
	encGBK
)

// Load 读文件。路径不存在返回 (*Document, os.ErrNotExist)。
func Load(path string) (*Document, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b), nil
}

// Parse 从字节解析（供测试）。
func Parse(b []byte) *Document {
	d := &Document{newline: "\n", encoding: encASCII}
	if bytes.Contains(b, []byte("\r\n")) {
		d.newline = "\r\n"
	}
	raw := b
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		d.encoding = encUTF8BOM
		raw = b[3:]
	case isASCII(b):
		d.encoding = encASCII
	case utf8.Valid(b):
		d.encoding = encUTF8
	default:
		d.encoding = encGBK
		if dec, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
			raw = dec
		}
	}
	text := string(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	d.lines = strings.Split(text, "\n")
	if len(d.lines) > 0 && d.lines[len(d.lines)-1] == "" {
		d.lines = d.lines[:len(d.lines)-1]
	}
	return d
}

// Get 读节/键，找不到返回空串和 false。
func (d *Document) Get(section, key string) (string, bool) {
	sec := ""
	for _, ln := range d.lines {
		if s, ok := parseSection(ln); ok {
			sec = s
			continue
		}
		k, v, ok := parseKV(ln)
		if !ok || !eq(sec, section) || !eq(k, key) {
			continue
		}
		return v, true
	}
	return "", false
}

// Set 改或追加一个键。节或键不存在时追加，不产生重复键。
func (d *Document) Set(section, key, value string) {
	sec := ""
	secStart := -1
	lastInSec := -1
	for i, ln := range d.lines {
		if s, ok := parseSection(ln); ok {
			sec = s
			if eq(sec, section) {
				secStart = i
			}
			continue
		}
		k, _, ok := parseKV(ln)
		if !ok || !eq(sec, section) || !eq(k, key) {
			if eq(sec, section) && strings.TrimSpace(ln) != "" {
				lastInSec = i
			}
			continue
		}
		d.lines[i] = replaceValue(ln, k, value)
		return
	}
	newLine := key + "=" + value
	if secStart >= 0 {
		at := lastInSec
		if at < 0 {
			at = secStart
		}
		d.insert(at+1, newLine)
		return
	}
	if len(d.lines) > 0 && strings.TrimSpace(d.lines[len(d.lines)-1]) != "" {
		d.lines = append(d.lines, "")
	}
	d.lines = append(d.lines, "["+section+"]", newLine)
}

// SetAll 批量 Set。
func (d *Document) SetAll(values map[Key]string) {
	for k, v := range values {
		d.Set(k.Section, k.Name, v)
	}
}

// Bytes 按原编码和换行序列化。
func (d *Document) Bytes() ([]byte, error) {
	var b strings.Builder
	for i, ln := range d.lines {
		if i > 0 {
			b.WriteString(d.newline)
		}
		b.WriteString(ln)
	}
	if len(d.lines) > 0 {
		b.WriteString(d.newline)
	}
	utf := []byte(b.String())
	switch d.encoding {
	case encUTF8BOM:
		return append([]byte{0xEF, 0xBB, 0xBF}, utf...), nil
	case encGBK:
		return simplifiedchinese.GBK.NewEncoder().Bytes(utf)
	default:
		return utf, nil
	}
}

// WriteFile 原子写入：先写临时文件，成功后再替换目标。
func (d *Document) WriteFile(path string) error {
	body, err := d.Bytes()
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows 上目标已存在时 Rename 会失败，先删再替；失败则保留 tmp 供排查
		if err2 := os.Remove(path); err2 == nil {
			if err = os.Rename(tmp, path); err == nil {
				return nil
			}
		}
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (d *Document) insert(at int, line string) {
	d.lines = append(d.lines, "")
	copy(d.lines[at+1:], d.lines[at:])
	d.lines[at] = line
}

func parseSection(ln string) (string, bool) {
	s := strings.TrimSpace(ln)
	if len(s) < 3 || s[0] != '[' || s[len(s)-1] != ']' {
		return "", false
	}
	if strings.HasPrefix(s, ";") || strings.HasPrefix(s, "#") {
		return "", false
	}
	return strings.TrimSpace(s[1 : len(s)-1]), true
}

func parseKV(ln string) (key, value string, ok bool) {
	s := strings.TrimSpace(ln)
	if s == "" || s[0] == ';' || s[0] == '#' || s[0] == '[' {
		return "", "", false
	}
	i := strings.IndexByte(s, '=')
	if i <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
}

func replaceValue(ln, key, value string) string {
	i := strings.IndexByte(ln, '=')
	if i < 0 {
		return key + "=" + value
	}
	return ln[:i+1] + value
}

func eq(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func isASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
