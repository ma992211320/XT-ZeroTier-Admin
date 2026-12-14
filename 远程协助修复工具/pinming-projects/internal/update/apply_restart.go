package update

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func quotePS(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func encodePSCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func isRestartASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return false
		}
	}
	return s != ""
}

// portableRestartCmdAt 用纯 ASCII 的 cmd 等旧 PID 退出再 start。
// exe/dir 必须是 8.3 短路径，避免中文代码页把 start 搞丢。
func portableRestartCmdAt(exe, dir string, pid int) string {
	return fmt.Sprintf(""+
		"@echo off\r\n"+
		"setlocal\r\n"+
		"set PID=%d\r\n"+
		"set EXE=%s\r\n"+
		"set DIR=%s\r\n"+
		"set I=0\r\n"+
		":wait\r\n"+
		"if %%I%% GEQ 60 goto run\r\n"+
		"tasklist /FI \"PID eq %%PID%%\" | findstr /C:\" %%PID%% \" >nul\r\n"+
		"if errorlevel 1 goto run\r\n"+
		"ping 127.0.0.1 -n 2 >nul\r\n"+
		"set /a I+=1\r\n"+
		"goto wait\r\n"+
		":run\r\n"+
		"ping 127.0.0.1 -n 2 >nul\r\n"+
		"start \"\" /D \"%%DIR%%\" \"%%EXE%%\"\r\n"+
		"del \"%%~f0\"\r\n",
		pid, exe, dir,
	)
}

// portableRestartPSAt 等旧 PID 退出（最多约 20 秒）再多留 0.8 秒放锁，然后 Start-Process。
func portableRestartPSAt(exe string, pid int) string {
	return fmt.Sprintf(
		`$p=%d; $exe=%s; $dir=Split-Path -LiteralPath $exe; for($i=0;$i -lt 100;$i++){ if(-not (Get-Process -Id $p -ErrorAction SilentlyContinue)){ break }; Start-Sleep -Milliseconds 200 }; Start-Sleep -Milliseconds 800; Start-Process -FilePath $exe -WorkingDirectory $dir`,
		pid, quotePS(exe),
	)
}

func portableRestartEncoded(exe string, pid int) (string, error) {
	abs, err := filepath.Abs(exe)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(abs) == "" {
		return "", fmt.Errorf("程序路径为空")
	}
	if pid <= 0 {
		return "", fmt.Errorf("进程号不合法")
	}
	return encodePSCommand(portableRestartPSAt(abs, pid)), nil
}

func utf16LEBOM(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2+len(u)*2)
	b[0], b[1] = 0xFF, 0xFE
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[2+i*2:], v)
	}
	return b
}
