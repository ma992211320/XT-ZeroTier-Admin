"""Play decoded PCM through the Windows default sound device."""
from collections import deque
import ctypes
from ctypes import wintypes
import subprocess
import threading

from recorder import ffmpeg_process, stop_process

SAMPLE_RATE = 24000


class WaveFormat(ctypes.Structure):
    _pack_ = 1
    _fields_ = [("format", wintypes.WORD), ("channels", wintypes.WORD), ("rate", wintypes.DWORD),
                ("bytes_per_sec", wintypes.DWORD), ("block_align", wintypes.WORD),
                ("bits", wintypes.WORD), ("extra", wintypes.WORD)]


class WaveHeader(ctypes.Structure):
    _fields_ = [("data", ctypes.c_void_p), ("length", wintypes.DWORD), ("recorded", wintypes.DWORD),
                ("user", ctypes.c_size_t), ("flags", wintypes.DWORD), ("loops", wintypes.DWORD),
                ("next", ctypes.c_void_p), ("reserved", ctypes.c_size_t)]


def audio_command(ffmpeg, inputs, rate=1):
    filters = ["areverse"] if rate < 0 else []
    filters.extend(["atempo=2"] * {1: 0, 2: 1, 4: 2, 8: 3}[abs(rate)])
    command = [ffmpeg, "-hide_banner", "-v", "error", "-nostdin", *inputs,
               "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", str(SAMPLE_RATE)]
    if filters:
        command += ["-af", ",".join(filters)]
    return command + ["-c:a", "pcm_s16le", "-f", "s16le", "pipe:1"]


class WaveOutput:
    def __init__(self):
        self.api = ctypes.windll.winmm
        self.handle = wintypes.HANDLE()
        self.queue = deque()
        self.api.waveOutOpen.argtypes = [ctypes.POINTER(wintypes.HANDLE), wintypes.UINT,
                                         ctypes.POINTER(WaveFormat), ctypes.c_size_t, ctypes.c_size_t, wintypes.DWORD]
        for name in ("waveOutPrepareHeader", "waveOutWrite", "waveOutUnprepareHeader"):
            getattr(self.api, name).argtypes = [wintypes.HANDLE, ctypes.POINTER(WaveHeader), wintypes.UINT]
        self.api.waveOutReset.argtypes = [wintypes.HANDLE]
        self.api.waveOutClose.argtypes = [wintypes.HANDLE]
        fmt = WaveFormat(1, 1, SAMPLE_RATE, SAMPLE_RATE * 2, 2, 16, 0)
        if self.api.waveOutOpen(ctypes.byref(self.handle), 0xffffffff, ctypes.byref(fmt), 0, 0, 0):
            raise OSError("无法打开 Windows 声音输出")

    def reap(self):
        while self.queue and self.queue[0][0].flags & 1:  # WHDR_DONE
            header, _ = self.queue.popleft()
            self.api.waveOutUnprepareHeader(self.handle, ctypes.byref(header), ctypes.sizeof(header))

    def write(self, pcm, stop):
        self.reap()
        while len(self.queue) >= 4:
            if stop.wait(0.01):
                return
            self.reap()
        buffer = ctypes.create_string_buffer(pcm)
        header = WaveHeader(ctypes.addressof(buffer), len(pcm))
        size = ctypes.sizeof(header)
        if self.api.waveOutPrepareHeader(self.handle, ctypes.byref(header), size):
            raise OSError("声音缓冲区不可用")
        self.queue.append((header, buffer))
        if self.api.waveOutWrite(self.handle, ctypes.byref(header), size):
            raise OSError("无法播放声音")

    def drain(self, stop):
        while self.queue and not stop.wait(0.01):
            self.reap()

    def close(self):
        self.api.waveOutReset(self.handle)
        for header, _ in self.queue:
            self.api.waveOutUnprepareHeader(self.handle, ctypes.byref(header), ctypes.sizeof(header))
        self.queue.clear()
        self.api.waveOutClose(self.handle)


class AudioPlayer:
    def __init__(self, command):
        self.stop_event = threading.Event()
        self.finished = threading.Event()
        self.error = None
        self.proc = None
        self.lock = threading.Lock()
        threading.Thread(target=self.run, args=(command,), daemon=True).start()

    def run(self, command):
        output = None
        proc = None
        try:
            with self.lock:
                if self.stop_event.is_set():
                    return
                self.proc = proc = ffmpeg_process(command, stdout=subprocess.PIPE, show_console=False)
            while not self.stop_event.is_set():
                pcm = proc.stdout.read(2048)
                if not pcm:
                    break
                if output is None:
                    output = WaveOutput()
                output.write(pcm[:len(pcm) - len(pcm) % 2], self.stop_event)
            if output:
                output.drain(self.stop_event)
            elif not self.stop_event.is_set():
                self.error = "当前视频没有可播放的音轨"
        except (OSError, AttributeError):
            if not self.stop_event.is_set():
                self.error = "无法输出声音，请检查 Windows 播放设备"
        finally:
            if output:
                output.close()
            if proc:
                stop_process(proc)
                proc.stdout.close()
            self.finished.set()

    def close(self):
        self.stop_event.set()
        with self.lock:
            if self.proc and self.proc.poll() is None:
                try:
                    self.proc.kill()
                except OSError:
                    pass
