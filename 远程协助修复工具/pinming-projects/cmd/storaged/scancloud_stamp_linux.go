package main

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

func fastScanFileStamp(_ *os.File, st os.FileInfo) (scanStamp, bool) {
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return scanStamp{}, false
	}
	at := time.Unix(s.Ctim.Sec, s.Ctim.Nsec)
	return scanStamp{ID: fmt.Sprintf("%x:%x:%x:%x", s.Dev, s.Ino, s.Ctim.Sec, s.Ctim.Nsec), At: at}, true
}
