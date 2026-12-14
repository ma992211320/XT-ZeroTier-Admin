"""Read FFmpeg's RGB frames for the native window, without an HTTP server."""
from queue import Empty, Full, Queue
import subprocess
import threading

from recorder import StreamDiagnostics, ffmpeg_process, stop_process

WIDTH, HEIGHT, FPS = 640, 360, 12
PPM = f"P6\n{WIDTH} {HEIGHT}\n255\n".encode("ascii")
FILTER = (f"scale={WIDTH}:{HEIGHT}:force_original_aspect_ratio=decrease:force_divisible_by=2,"
          f"pad={WIDTH}:{HEIGHT}:(ow-iw)/2:(oh-ih)/2,setsar=1")
REVERSE_SECONDS = 2.0


def ppm_header(size):
    return f"P6\n{size[0]} {size[1]}\n255\n".encode("ascii")


def decode_command(ffmpeg, inputs, *, rate=1, reverse=False, single=False, size=None, fps=FPS, live=False):
    transform = FILTER
    options = []
    if size is not None:
        width, height = size
        transform = (f"scale={width}:{height}:force_original_aspect_ratio=decrease:force_divisible_by=2,"
                     f"pad={width}:{height}:(ow-iw)/2:(oh-ih)/2,setsar=1")
        options = ["-filter_threads", "1", "-threads", "2"]
    sampling = f"fps={fps / abs(rate):g}"
    if size is not None and not live:
        sampling += ":start_time=0:round=up"
    transform = f"{sampling},{transform}"
    if reverse:
        transform += ",reverse"
    command = [ffmpeg, "-hide_banner", "-v", "error", "-nostdin", *options, *inputs,
               "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", transform,
               "-c:v", "rawvideo", "-pix_fmt", "rgb24", "-threads", "1"]
    if single:
        command.extend(["-frames:v", "1"])
    return command + ["-f", "rawvideo", "pipe:1"]


class FrameReader:
    def __init__(self, command, *, live=False, size=(WIDTH, HEIGHT)):
        self.frames = Queue(maxsize=1 if live else 4)
        self.stop_event = threading.Event()
        self.finished = threading.Event()
        self.live = live
        self.frame_bytes = size[0] * size[1] * 3
        self.process = ffmpeg_process(command, stdout=subprocess.PIPE, show_console=False,
                                      stderr=subprocess.PIPE if live else subprocess.DEVNULL)
        self.diagnostics = StreamDiagnostics(self.process.stderr) if live else None
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        try:
            while not self.stop_event.is_set():
                frame = self.process.stdout.read(self.frame_bytes)
                if len(frame) != self.frame_bytes:
                    break
                while not self.stop_event.is_set():
                    try:
                        self.frames.put(frame, timeout=0 if self.live else 0.15)
                        break
                    except Full:
                        if self.live:
                            try:
                                self.frames.get_nowait()
                            except Empty:
                                pass
        except OSError:
            pass
        finally:
            stop_process(self.process)
            self.process.stdout.close()
            if self.diagnostics:
                self.diagnostics.thread.join(timeout=0.1)
            self.finished.set()

    def live_failure(self, now, deadline):
        if self.finished.is_set():
            return self.diagnostics.reason or "视频流中断"
        if now > deadline:
            return "预览未收到视频"
        return None

    def close(self):
        self.stop_event.set()
        try:
            if self.process.poll() is None:
                self.process.kill()
        except OSError:
            pass

    def next_frame(self):
        try:
            return self.frames.get_nowait()
        except Empty:
            return None
