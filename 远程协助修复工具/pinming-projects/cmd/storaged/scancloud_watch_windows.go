package main

import "golang.org/x/sys/windows"

type scanWindowsWatch windows.Handle

func openScanChangeWatch(path string) scanChangeWatch {
	filter := uint32(windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
		windows.FILE_NOTIFY_CHANGE_CREATION | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SECURITY)
	h, err := windows.FindFirstChangeNotification(path, true, filter)
	if err != nil {
		return nil
	}
	return scanWindowsWatch(h)
}

// Windows coalesces changes into a signalled handle; a notification always requests a full comparison.
// Monitoring last access would make the scanner wake itself by reading the files.
func (w scanWindowsWatch) changed() (bool, error) {
	state, err := windows.WaitForSingleObject(windows.Handle(w), 0)
	if err != nil {
		return true, err
	}
	if state == uint32(windows.WAIT_TIMEOUT) {
		return false, nil
	}
	if state != windows.WAIT_OBJECT_0 {
		return true, windows.ERROR_INVALID_HANDLE
	}
	return true, windows.FindNextChangeNotification(windows.Handle(w))
}
func (w scanWindowsWatch) close() { _ = windows.FindCloseChangeNotification(windows.Handle(w)) }
