//go:build windows

package prodlock

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func processRunning(exe string) bool {
	want, err := filepath.Abs(exe)
	if err != nil {
		want = exe
	}
	base := filepath.Base(want)
	for _, p := range listProcessImages(base) {
		if strings.EqualFold(filepath.Clean(p), filepath.Clean(want)) {
			return true
		}
		if strings.EqualFold(filepath.Base(p), base) && sameDir(p, exe) {
			return true
		}
	}
	return false
}

func listProcessImages(wantBase string) []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	var out []string
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, wantBase) {
			if img := processImage(pe.ProcessID); img != "" {
				out = append(out, img)
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}

func processImage(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func productName(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return ""
	}
	var trans unsafe.Pointer
	var transLen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&trans), &transLen); err != nil || trans == nil || transLen < 4 {
		return queryProductName(buf, "040904B0")
	}
	b := (*[4]byte)(trans)
	lang := uint32(b[0]) | uint32(b[1])<<8
	cp := uint32(b[2]) | uint32(b[3])<<8
	key := `\StringFileInfo\` + hex4(lang) + hex4(cp) + `\ProductName`
	if s := queryProductNameKey(buf, key); s != "" {
		return s
	}
	return queryProductName(buf, "080404B0")
}

func queryProductName(buf []byte, langCP string) string {
	return queryProductNameKey(buf, `\StringFileInfo\`+langCP+`\ProductName`)
}

func queryProductNameKey(buf []byte, key string) string {
	var p unsafe.Pointer
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), key, unsafe.Pointer(&p), &n); err != nil || p == nil || n < 2 {
		return ""
	}
	u := unsafe.Slice((*uint16)(p), int(n/2))
	return strings.TrimRight(windows.UTF16ToString(u), "\x00")
}

func hex4(v uint32) string {
	const hex = "0123456789ABCDEF"
	var b [4]byte
	for i := 3; i >= 0; i-- {
		b[i] = hex[v&0xf]
		v >>= 4
	}
	return string(b[:])
}
