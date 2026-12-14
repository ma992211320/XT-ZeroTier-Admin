// 把 icon.png 包装成 icon.ico（ICO 容器直接内嵌 256x256 PNG，Vista+ 支持）。
// 用法: go run ./build/mkico
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	dir := "build"
	png, err := os.ReadFile(filepath.Join(dir, "icon.png"))
	if err != nil {
		fmt.Println("read icon.png:", err)
		os.Exit(1)
	}
	out, err := os.Create(filepath.Join(dir, "icon.ico"))
	if err != nil {
		fmt.Println("create icon.ico:", err)
		os.Exit(1)
	}
	defer out.Close()

	le := binary.LittleEndian
	hdr := make([]byte, 6+16)
	le.PutUint16(hdr[2:], 1) // 类型 1 = ICO
	le.PutUint16(hdr[4:], 1) // 1 张图
	// ICONDIRENTRY：宽高 0 表示 256
	hdr[6+4] = 1 // 颜色平面
	le.PutUint16(hdr[6+6:], 32)
	le.PutUint32(hdr[6+8:], uint32(len(png)))
	le.PutUint32(hdr[6+12:], 22) // 数据偏移 = 6 + 16
	if _, err := out.Write(hdr); err != nil {
		fmt.Println("write:", err)
		os.Exit(1)
	}
	if _, err := out.Write(png); err != nil {
		fmt.Println("write:", err)
		os.Exit(1)
	}
	fmt.Println("icon.ico written,", len(png)+22, "bytes")
}
