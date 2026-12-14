package pminstall

import (
	"encoding/binary"
	"errors"
	"os"
	"unicode/utf16"
)

// parseLnkFile 读取 .lnk 的本地目标路径。不解析网络共享。
func parseLnkFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return parseLnkTarget(data)
}

func parseLnkTarget(data []byte) (string, error) {
	if len(data) < 0x4C {
		return "", errors.New("lnk 太短")
	}
	if binary.LittleEndian.Uint32(data[0:4]) != 0x4C {
		return "", errors.New("不是 shell link")
	}
	flags := binary.LittleEndian.Uint32(data[0x14:0x18])
	off := 0x4C
	if flags&0x01 != 0 { // HasLinkTargetIDList
		if off+2 > len(data) {
			return "", errors.New("lnk IDList 截断")
		}
		idLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2 + idLen
	}
	if flags&0x02 == 0 { // no LinkInfo
		return "", errors.New("lnk 无 LinkInfo")
	}
	if off+0x10 > len(data) {
		return "", errors.New("lnk LinkInfo 截断")
	}
	infoSize := int(binary.LittleEndian.Uint32(data[off : off+4]))
	if infoSize < 0x10 || off+infoSize > len(data) {
		return "", errors.New("lnk LinkInfo 大小无效")
	}
	info := data[off : off+infoSize]
	hdrSize := int(binary.LittleEndian.Uint32(info[4:8]))
	infoFlags := binary.LittleEndian.Uint32(info[8:12])
	if infoFlags&0x01 == 0 { // no VolumeIDAndLocalBasePath
		return "", errors.New("lnk 不是本地路径")
	}
	if hdrSize >= 0x24 && 0x1C+4 <= len(info) {
		uniOff := int(binary.LittleEndian.Uint32(info[0x1C:0x20]))
		if uniOff > 0 && uniOff < len(info) {
			if s := decodeUTF16z(info[uniOff:]); s != "" {
				return s, nil
			}
		}
	}
	localOff := int(binary.LittleEndian.Uint32(info[16:20]))
	if localOff <= 0 || localOff >= len(info) {
		return "", errors.New("lnk LocalBasePath 无效")
	}
	s := decodeASCIIz(info[localOff:])
	if s == "" {
		return "", errors.New("lnk 目标为空")
	}
	return s, nil
}

func decodeASCIIz(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

func decodeUTF16z(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i : i+2])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}
