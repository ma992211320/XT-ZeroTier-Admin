//go:build !windows && !linux

package main

import "os"

func fastScanFileStamp(_ *os.File, _ os.FileInfo) (scanStamp, bool) { return scanStamp{}, false }
