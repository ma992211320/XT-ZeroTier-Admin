// Package windrag 把用户端里的文件拖到 Windows 桌面或资源管理器。
//
// 描述符打包与路径规则是纯计算，Linux 上也能测；真正的 OLE 拖放
// 只在 Windows 实现。
package windrag

import (
	"encoding/binary"
	"sort"
	"strings"
	"unicode/utf16"
)

// Windows FILEDESCRIPTORW 的固定布局（不含分组头）。
const (
	maxPathW = 260
	fdSize   = 592

	fdAttributes = 0x00000004
	fdFileSize   = 0x00000040
	fdProgressUI = 0x00004000
	fdUnicode    = 0x80000000

	fileAttrDir    = 0x10
	fileAttrNormal = 0x80
)

// Item 拖出清单里的一项。RelPath 用反斜杠，相对落点目录。
type Item struct {
	RelPath string
	Size    int64
	Dir     bool
	FileID  string
}

// JoinRel 把若干段拼成合法的 Windows 相对路径。非法或超长返回 false。
func JoinRel(parts ...string) (string, bool) {
	var segs []string
	for _, p := range parts {
		p = strings.ReplaceAll(p, "/", `\`)
		for _, s := range strings.Split(p, `\`) {
			s = strings.TrimSpace(s)
			if s == "" || s == "." {
				continue
			}
			if s == ".." || strings.ContainsAny(s, `<>:"|?*`) {
				return "", false
			}
			s = strings.TrimRight(s, " .")
			if s == "" {
				return "", false
			}
			segs = append(segs, s)
		}
	}
	rel := strings.Join(segs, `\`)
	if rel == "" || utf16Len(rel) > maxPathW-1 {
		return "", false
	}
	return rel, true
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func parentRel(rel string) string {
	i := strings.LastIndex(rel, `\`)
	if i <= 0 {
		return ""
	}
	return rel[:i]
}

// Prepare 补齐父目录、去掉非法/超长项，目录在前、文件在后。
func Prepare(items []Item) (out []Item, skipped []string) {
	dirs := map[string]struct{}{}
	var files []Item

	addDir := func(rel string) {
		for rel != "" {
			dirs[rel] = struct{}{}
			rel = parentRel(rel)
		}
	}

	for _, it := range items {
		rel, ok := JoinRel(it.RelPath)
		if !ok {
			if it.RelPath != "" {
				skipped = append(skipped, it.RelPath)
			}
			continue
		}
		it.RelPath = rel
		if it.Dir {
			addDir(rel)
			continue
		}
		if it.FileID == "" {
			skipped = append(skipped, rel)
			continue
		}
		addDir(parentRel(rel))
		files = append(files, it)
	}

	var dirList []Item
	for d := range dirs {
		dirList = append(dirList, Item{RelPath: d, Dir: true})
	}
	sort.Slice(dirList, func(i, j int) bool { return dirList[i].RelPath < dirList[j].RelPath })
	out = append(out, dirList...)
	out = append(out, files...)
	return out, skipped
}

// PackDescriptors 打成 FILEGROUPDESCRIPTORW 的内存块。
func PackDescriptors(items []Item) []byte {
	buf := make([]byte, 4+len(items)*fdSize)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(items)))
	for i, it := range items {
		off := 4 + i*fdSize
		flags := uint32(fdAttributes | fdProgressUI | fdUnicode)
		attr := uint32(fileAttrNormal)
		if it.Dir {
			attr = fileAttrDir
		} else {
			flags |= fdFileSize
		}
		binary.LittleEndian.PutUint32(buf[off+0:], flags)
		binary.LittleEndian.PutUint32(buf[off+36:], attr)
		if !it.Dir {
			binary.LittleEndian.PutUint32(buf[off+64:], uint32(uint64(it.Size)>>32))
			binary.LittleEndian.PutUint32(buf[off+68:], uint32(it.Size))
		}
		writeUTF16(buf[off+72:off+72+520], it.RelPath)
	}
	return buf
}

func writeUTF16(dst []byte, s string) {
	u := utf16.Encode([]rune(s))
	if len(u) > maxPathW-1 {
		u = u[:maxPathW-1]
	}
	for i, w := range u {
		binary.LittleEndian.PutUint16(dst[i*2:], w)
	}
}

func countFiles(items []Item) int {
	n := 0
	for _, it := range items {
		if !it.Dir && it.FileID != "" {
			n++
		}
	}
	return n
}

func itemAt(items []Item, lindex int32) (Item, bool) {
	if lindex < 0 || int(lindex) >= len(items) {
		return Item{}, false
	}
	it := items[lindex]
	if it.Dir || it.FileID == "" {
		return Item{}, false
	}
	return it, true
}
