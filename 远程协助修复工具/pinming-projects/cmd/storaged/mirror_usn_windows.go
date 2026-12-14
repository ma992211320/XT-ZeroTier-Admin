package main

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"strconv"
	"strings"
)

func mirrorDirectoryID(f *os.File, _ os.FileInfo) (uint64, bool) {
	var stat windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &stat) != nil {
		return 0, false
	}
	return (uint64(stat.FileIndexHigh) << 32) | uint64(stat.FileIndexLow), true
}

func mirrorVolume(root string) (string, error) {
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", err
	}
	mount := make([]uint16, 32768)
	if err = windows.GetVolumePathName(path, &mount[0], uint32(len(mount))); err != nil {
		return "", err
	}
	var volume [80]uint16
	if err = windows.GetVolumeNameForVolumeMountPoint(&mount[0], &volume[0], uint32(len(volume))); err != nil {
		return "", err
	}
	return strings.TrimSuffix(windows.UTF16ToString(volume[:]), "\\"), nil
}

// Query an existing journal only. No privileges, volume flags or journal settings
// are changed. A reset, missing journal or unsupported format falls back to a scan.
func mirrorJournalChanges(root, previous string, visit func(uint64, uint64, string, bool) error) (string, bool, error) {
	volume, err := mirrorVolume(root)
	if err != nil {
		return "", false, nil
	}
	path, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return "", false, nil
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return "", false, nil
	}
	defer windows.CloseHandle(h)
	const query = 0x000900f4
	const read = 0x000900bb
	var n uint32
	var info [128]byte
	if windows.DeviceIoControl(h, query, nil, 0, &info[0], uint32(len(info)), &n, nil) != nil || n < 32 {
		return "", false, nil
	}
	le := binary.LittleEndian
	id, first, end := le.Uint64(info[:]), le.Uint64(info[8:]), le.Uint64(info[16:])
	first = max(first, le.Uint64(info[24:]))
	prefix := fmt.Sprintf("%s/%x/", volume, id)
	next := prefix + strconv.FormatUint(end, 10)
	if !strings.HasPrefix(previous, prefix) {
		return next, false, nil
	}
	start, err := strconv.ParseUint(strings.TrimPrefix(previous, prefix), 10, 64)
	if err != nil || start < first || start > end {
		return next, false, nil
	}
	if visit == nil {
		return next, start == end, nil
	}
	var req [40]byte
	// File changes, create/delete/rename, metadata, reparse and hard-link changes.
	// Exclude close-only records. Open/close without writing need not wake a project.
	le.PutUint32(req[8:], 0x7fffffff)
	le.PutUint64(req[32:], id)
	buf := make([]byte, 64<<10)
	for pages := 0; start < end; pages++ {
		// A machine can generate a large volume-wide journal while the service is
		// offline. Bound the work in one poll and use a local scan on long gaps.
		if pages >= 256 {
			return next, false, nil
		}
		le.PutUint64(req[:], start)
		err = windows.DeviceIoControl(h, read, &req[0], uint32(len(req)), &buf[0], uint32(len(buf)), &n, nil)
		if err != nil || n < 8 {
			return next, false, nil
		}
		advanced := le.Uint64(buf)
		if advanced <= start {
			return next, false, nil
		}
		ok, err := consumeMirrorUSNRecords(buf[8:n], start, end, visit)
		if !ok || err != nil {
			return next, false, err
		}
		start = advanced
	}
	return next, true, nil
}
