package scansync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the already-open directory for a no-replace rename, including on file
// systems like exFAT that cannot publish by hard linking.
func publishNew(root *os.Root, temp, target string) error {
	dir, err := root.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer dir.Close()
	dirHandle := windows.Handle(dir.Fd())
	tempName, err := windows.NewNTUnicodeString(filepath.Base(temp))
	if err != nil {
		return err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: dirHandle,
		ObjectName:    tempName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &attrs, &windows.IO_STATUS_BLOCK{},
		nil, windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return windowsError(err)
	}
	defer windows.CloseHandle(handle)
	name, err := windows.UTF16FromString(filepath.Base(target))
	if err != nil {
		return err
	}
	type renameInformation struct {
		Replace        bool
		RootDirectory  windows.Handle
		FileNameLength uint32
		FileName       [256]uint16
	}
	info := renameInformation{RootDirectory: dirHandle, FileNameLength: uint32((len(name) - 1) * 2)}
	if len(name) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	copy(info.FileName[:], name)
	err = windows.NtSetInformationFile(handle, &windows.IO_STATUS_BLOCK{}, (*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	return windowsError(err)
}

func windowsError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}

func isDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}

func validateLocalVolume(dir string) error {
	volume := filepath.VolumeName(dir)
	if extended, ok := strings.CutPrefix(volume, `\\?\`); ok {
		volume = extended
	}
	// Reject UNC, extended UNC and device paths before probing the drive.
	if len(volume) != 2 || volume[1] != ':' {
		return fmt.Errorf("请选择本机磁盘上的同步文件夹")
	}
	root, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return err
	}
	if windows.GetDriveType(root) == windows.DRIVE_REMOTE {
		return fmt.Errorf("请选择本机磁盘上的同步文件夹")
	}
	return nil
}
