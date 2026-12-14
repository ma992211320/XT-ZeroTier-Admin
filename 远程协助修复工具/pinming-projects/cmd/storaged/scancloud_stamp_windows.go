package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"time"
	"unsafe"
)

func fastScanFileStamp(f *os.File, _ os.FileInfo) (scanStamp, bool) {
	// FILE_BASIC_INFO (4 LARGE_INTEGERs, file attributes and alignment).
	var basic struct {
		Created, Access, Write, Changed int64
		Attr, Pad                       uint32
	}
	h := windows.Handle(f.Fd())
	if windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))) != nil || basic.Changed <= 0 {
		return scanStamp{}, false
	}
	var id windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &id) != nil {
		return scanStamp{}, false
	}
	at := time.Unix(0, (basic.Changed-116444736000000000)*100) // FILETIME（1601 年起，100 纳秒）换成 1970 年起的纳秒
	return scanStamp{ID: fmt.Sprintf("%x:%x:%x:%x", id.VolumeSerialNumber, id.FileIndexHigh, id.FileIndexLow, basic.Changed), At: at}, true
}
