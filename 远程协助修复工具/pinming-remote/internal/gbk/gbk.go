// Package gbk 处理品茗日志/配置的中文编码。
// 品茗的服务日志、error.log、ServerConfig.ini、NetBIOS 名字都是系统默认
// ANSI 编码（简体中文 Windows 即 GBK），必须显式解码，否则锁号/机器名乱码。
package gbk

import (
	"bytes"
	"os"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Decode 把 GBK 字节解码为 UTF-8 字符串。带 UTF-8 BOM 或本身是合法 UTF-8
// 且含非 ASCII 的内容按 UTF-8 处理（个别日志可能是 UTF-8 写出的）。
func Decode(b []byte) string {
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		return string(b[3:])
	}
	if isASCII(b) {
		return string(b)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	out, err := simplifiedchinese.GBK.NewDecoder().Bytes(b)
	if err != nil {
		return string(b)
	}
	return string(out)
}

func isASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// ReadFile 以共享方式读整个文件并解码。
// Go 在 Windows 上 os.Open 本身就带 FILE_SHARE_READ|WRITE|DELETE，
// 正被服务持写锁的当天日志也能读（对应 PS 版 Read-TextShared 的修复）。
func ReadFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Decode(b), nil
}

// ReadFileTail 只读文件末尾最多 n 字节并解码（error.log 可达几十 MB，
// 授权行在尾部时走快路径）。
func ReadFileTail(path string, n int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if st.Size() > n {
		if _, err := f.Seek(-n, 2); err != nil {
			return "", err
		}
	}
	b := make([]byte, 0, n)
	buf := make([]byte, 64*1024)
	for {
		m, err := f.Read(buf)
		if m > 0 {
			b = append(b, buf[:m]...)
		}
		if err != nil {
			break
		}
	}
	return Decode(b), nil
}

// ReadFileFrom 从 offset 起读到文件末尾并解码。
// Size 小于 offset（日志轮转）时从 0 读。offset<=0 等价于整文件。
func ReadFileFrom(path string, offset int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if offset < 0 || st.Size() < offset {
		offset = 0
	}
	if offset > 0 {
		if _, err := f.Seek(offset, 0); err != nil {
			return "", err
		}
	}
	remain := st.Size() - offset
	if remain < 0 {
		remain = 0
	}
	b := make([]byte, 0, remain)
	buf := make([]byte, 64*1024)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			b = append(b, buf[:n]...)
		}
		if err != nil {
			break
		}
	}
	return Decode(b), nil
}
