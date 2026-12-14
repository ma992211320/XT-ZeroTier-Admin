"""Tie desktop FFmpeg children to the lifetime of the native application."""
import ctypes
from ctypes import wintypes
import os


class UpgradeEvent:
    """Allow the installer in this Windows session to request a clean shutdown."""

    def __init__(self):
        kernel = ctypes.windll.kernel32
        kernel.CreateEventW.argtypes = [ctypes.c_void_p, wintypes.BOOL, wintypes.BOOL, wintypes.LPCWSTR]
        kernel.CreateEventW.restype = wintypes.HANDLE
        kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
        kernel.WaitForSingleObject.restype = wintypes.DWORD
        kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        self.kernel = kernel
        self.handle = kernel.CreateEventW(None, True, False, f"Local\\XTMonitor.Upgrade.{os.getpid()}")

    def requested(self):
        return self.handle and self.kernel.WaitForSingleObject(self.handle, 0) == 0

    def close(self):
        if self.handle:
            self.kernel.CloseHandle(self.handle)
            self.handle = None


class BasicLimits(ctypes.Structure):
    _fields_ = [("process_time", ctypes.c_int64), ("job_time", ctypes.c_int64),
                ("flags", wintypes.DWORD), ("min_working_set", ctypes.c_size_t),
                ("max_working_set", ctypes.c_size_t), ("active_processes", wintypes.DWORD),
                ("affinity", ctypes.c_size_t), ("priority_class", wintypes.DWORD),
                ("scheduling_class", wintypes.DWORD)]


class ExtendedLimits(ctypes.Structure):
    _fields_ = [("basic", BasicLimits), ("io", ctypes.c_uint64 * 6),
                ("process_memory", ctypes.c_size_t), ("job_memory", ctypes.c_size_t),
                ("peak_process_memory", ctypes.c_size_t), ("peak_job_memory", ctypes.c_size_t)]


def tie_children_to_app():
    kernel = ctypes.windll.kernel32
    kernel.CreateJobObjectW.argtypes = [ctypes.c_void_p, wintypes.LPCWSTR]
    kernel.CreateJobObjectW.restype = wintypes.HANDLE
    kernel.SetInformationJobObject.argtypes = [wintypes.HANDLE, ctypes.c_int, ctypes.c_void_p, wintypes.DWORD]
    kernel.GetCurrentProcess.restype = wintypes.HANDLE
    kernel.AssignProcessToJobObject.argtypes = [wintypes.HANDLE, wintypes.HANDLE]
    kernel.CloseHandle.argtypes = [wintypes.HANDLE]
    job = kernel.CreateJobObjectW(None, None)
    if not job:
        return False
    limits = ExtendedLimits()
    limits.basic.flags = 0x2000  # JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
    if (kernel.SetInformationJobObject(job, 9, ctypes.byref(limits), ctypes.sizeof(limits))
            and kernel.AssignProcessToJobObject(job, kernel.GetCurrentProcess())):
        # Retain the non-inheritable handle for this process's lifetime.
        return True
    kernel.CloseHandle(job)
    return False


def window_frame(window_id):
    user = ctypes.windll.user32
    user.GetAncestor.argtypes = [wintypes.HWND, wintypes.UINT]
    user.GetAncestor.restype = wintypes.HWND
    return user.GetAncestor(window_id, 2) or window_id


class WindowCaption:
    """Use a client-area caption while retaining the native resizing frame."""

    STYLE = -16
    CAPTION = 0x00C00000

    def __init__(self, window_id):
        self.window = window_frame(window_id)
        self.user = ctypes.windll.user32
        self.user.GetWindowLongPtrW.argtypes = [wintypes.HWND, ctypes.c_int]
        self.user.GetWindowLongPtrW.restype = ctypes.c_ssize_t
        self.user.SetWindowLongPtrW.argtypes = [wintypes.HWND, ctypes.c_int, ctypes.c_ssize_t]
        self.user.SetWindowLongPtrW.restype = ctypes.c_ssize_t
        self.user.SetWindowPos.argtypes = [wintypes.HWND, wintypes.HWND, *([ctypes.c_int] * 4), wintypes.UINT]
        self.user.IsZoomed.argtypes = [wintypes.HWND]
        self.user.ShowWindow.argtypes = [wintypes.HWND, ctypes.c_int]
        self.user.PostMessageW.argtypes = [wintypes.HWND, wintypes.UINT, wintypes.WPARAM, wintypes.LPARAM]

    def hide_system_caption(self):
        style = self.user.GetWindowLongPtrW(self.window, self.STYLE)
        if not style:
            return False
        if not style & self.CAPTION:
            return True
        if not self.user.SetWindowLongPtrW(self.window, self.STYLE, style & ~self.CAPTION):
            return False
        # Apply frame changes without moving, resizing, or activating the window.
        flags = 0x0020 | 0x0010 | 0x0004 | 0x0002 | 0x0001
        if self.user.SetWindowPos(self.window, None, 0, 0, 0, 0, flags):
            return True
        self.user.SetWindowLongPtrW(self.window, self.STYLE, style)
        self.user.SetWindowPos(self.window, None, 0, 0, 0, 0, flags)
        return False

    def drag(self, x, y):
        self.user.ReleaseCapture()
        position = (x & 0xFFFF) | ((y & 0xFFFF) << 16)
        self.user.PostMessageW(self.window, 0x00A1, 2, position)  # WM_NCLBUTTONDOWN, HTCAPTION

    def maximized(self):
        return bool(self.user.IsZoomed(self.window))

    def toggle_maximized(self):
        self.user.ShowWindow(self.window, 9 if self.maximized() else 3)  # SW_RESTORE / SW_MAXIMIZE

    def minimize(self):
        self.user.ShowWindow(self.window, 6)  # SW_MINIMIZE


def dark_caption(window_id, background, foreground, border):
    """Style the native caption on dialogs and on the main-window fallback."""
    window = window_frame(window_id)
    set_attribute = ctypes.windll.dwmapi.DwmSetWindowAttribute
    set_attribute.argtypes = [wintypes.HWND, wintypes.DWORD, ctypes.c_void_p, wintypes.DWORD]
    set_attribute.restype = ctypes.c_long

    def apply(attribute, value):
        return set_attribute(window, attribute, ctypes.byref(value), ctypes.sizeof(value))

    dark = wintypes.BOOL(1)
    if apply(20, dark):
        apply(19, dark)  # Older Windows 10 builds.
    for attribute, color in ((34, border), (35, background), (36, foreground)):
        rgb = bytes.fromhex(color.lstrip("#"))
        apply(attribute, wintypes.DWORD(int.from_bytes(rgb, "little")))
