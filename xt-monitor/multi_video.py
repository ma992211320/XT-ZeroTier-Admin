"""Video grid with independent decoders sampled against one playback position."""
from bisect import bisect_right
from dataclasses import dataclass
from pathlib import Path
import tkinter as tk

from native_video import FrameReader, REVERSE_SECONDS, decode_command, ppm_header

GRID_SHAPES = {4: (2, 2), 6: (2, 3), 9: (3, 3)}
GRID_FPS = 8
VIDEO_BG = "#080d14"


def merge_ranges(ranges):
    merged = []
    for start, end in sorted(ranges):
        if merged and start <= merged[-1][1] + 0.001:
            merged[-1] = (merged[-1][0], max(end, merged[-1][1]))
        else:
            merged.append((start, end))
    return merged


def snap_position(ranges, position, direction):
    """Keep the requested position when any camera has footage at that time."""
    for start, end in ranges if direction > 0 else reversed(ranges):
        if start <= position < end:
            return position
        if direction > 0 and position < start:
            return start
        if direction < 0 and end <= position:
            return max(start, end - 0.01)
    return None


@dataclass(frozen=True)
class Clip:
    start: float
    end: float
    file_start: float
    path: Path

    def inputs(self, start, end):
        return ["-ss", f"{max(0, start - self.file_start):.3f}", "-t", f"{max(0.02, end - start):.3f}",
                "-i", str(self.path)]


class Archive:
    def __init__(self, segments, bounds, clock_offset):
        self.clips = []
        lower, upper = bounds
        for segment in segments:
            file_start = segment["start"] + clock_offset
            start = max(lower, file_start)
            end = min(upper, segment["end"] + clock_offset)
            if self.clips:
                start = max(start, self.clips[-1].end)
            if start < end:
                self.clips.append(Clip(start, end, file_start, Path(segment["path"])))
        self.starts = [clip.start for clip in self.clips]

    def at(self, position):
        index = bisect_right(self.starts, position) - 1
        if index >= 0 and position < self.clips[index].end:
            return self.clips[index]
        return None


class Tile(tk.Canvas):
    def __init__(self, parent, size, select):
        super().__init__(parent, bg=VIDEO_BG, width=1, height=1, highlightthickness=1,
                         highlightbackground="#39414c", highlightcolor="#47b5ff")
        self.key = None
        self.size = size
        self.header = ppm_header(size)
        self.picture = self.create_image(0, 0)
        self.caption = self.create_text(7, 5, anchor="nw", fill="#e0e9f4", font=("Microsoft YaHei UI", 9))
        self.caption_bg = self.create_rectangle(0, 0, 0, 0, fill="#1c1f24", width=0)
        self.tag_raise(self.caption)
        self.message = self.create_text(0, 0, fill="#9aa9bb", text="空闲画面", font=("Microsoft YaHei UI", 10))
        self.photo = None
        self.reader = None
        self.live_inputs = None
        self.clip = None
        self.failed_clip = None
        self.bind("<Configure>", self.position)
        self.bind("<Button-1>", lambda _: select(self.key))

    def position(self, _event=None):
        center = self.winfo_width() / 2, self.winfo_height() / 2
        self.coords(self.picture, *center)
        self.coords(self.message, *center)
        self.itemconfigure(self.caption, width=max(1, self.winfo_width() - 14))
        bounds = self.bbox(self.caption)
        if bounds:
            self.coords(self.caption_bg, 1, 1, bounds[2] + 7, bounds[3] + 3)
        else:
            self.coords(self.caption_bg, 0, 0, 0, 0)

    def show(self, message):
        if self.photo is not None:
            self.itemconfigure(self.picture, image="")
            self.photo = None
        if self.itemcget(self.message, "text") != message:
            self.itemconfigure(self.message, text=message)

    def draw(self, frame):
        if self.photo is None:
            self.photo = tk.PhotoImage(master=self, data=self.header + frame, format="PPM")
            self.itemconfigure(self.picture, image=self.photo)
            self.itemconfigure(self.message, text="")
        else:
            self.photo.configure(data=self.header + frame, format="PPM")

    def stop(self):
        if self.reader is not None:
            self.reader.close()
            self.reader = None
        self.live_inputs = None
        self.clip = None
        self.failed_clip = None

    def assign(self, key, label):
        if self.key != key:
            self.stop()
            self.show("" if key else "空闲画面")
            self.key = key
        self.itemconfigure(self.caption, text=label)
        self.position()

    def open_reader(self, ffmpeg, inputs, now, *, live=False, rate=1, single=False):
        self.reader = FrameReader(decode_command(ffmpeg, inputs, size=self.size, fps=GRID_FPS, rate=rate,
                                                 reverse=rate < 0, single=single, live=live), live=live, size=self.size)
        self.deadline = now + (24 if live else 5)

    def start_live(self, ffmpeg, inputs, now):
        self.stop()
        self.show("正在连接…")
        self.open_reader(ffmpeg, inputs, now, live=True)
        self.live_inputs = inputs

    def poll_live(self, now):
        frame = self.reader.next_frame()
        if frame is not None:
            self.draw(frame)
            self.deadline = now + 20
            return None
        return self.reader.live_failure(now, self.deadline)

    def play_at(self, ffmpeg, archive, epoch, rate, playing, now):
        clip = archive.at(epoch)
        if clip is None:
            if self.reader is not None or self.failed_clip is not None:
                self.stop()
            self.show("此时无录像")
            return True
        if self.failed_clip == clip:
            return True
        if self.clip != clip or not self.lower <= epoch < self.upper:
            self.stop()
            self.show("正在缓冲…")
            self.clip = clip
            self.origin = epoch
            self.frame_index = -1
            self.lower = max(clip.start, epoch - REVERSE_SECONDS * abs(rate)) if rate < 0 else epoch
            self.upper = min(clip.end, epoch + 0.001) if rate < 0 else clip.end
            try:
                if not clip.path.is_file():
                    raise OSError
                self.open_reader(ffmpeg, clip.inputs(self.lower, self.upper), now, rate=rate, single=not playing)
            except OSError:
                self.failed_clip = clip
                self.show("录像文件不可读")
                return True
        # An output frame represents GRID_FPS / abs(rate) samples per media second.
        # Drop old samples instead of letting a delayed decoder set the group's clock.
        target = max(0, int((epoch - self.origin) * GRID_FPS / rate + 0.0001))
        frame = None
        while self.frame_index < target:
            sample = self.reader.next_frame()
            if sample is None:
                break
            frame = sample
            self.frame_index += 1
        if frame is not None:
            self.deadline = now + 5
        if self.frame_index >= target:
            if frame is not None:
                self.draw(frame)
            return True
        if self.reader.finished.is_set():
            if self.frame_index >= 0 and target - self.frame_index <= 1:
                if frame is not None:
                    self.draw(frame)
                return True
            self.stop()
            self.failed_clip = clip
            self.show("无法解码录像")
            return True
        if now > self.deadline:
            self.stop()
            self.failed_clip = clip
            self.show("录像读取超时")
            return True
        if target - self.frame_index > 1:
            self.show("正在缓冲…")
        return False

    def audio_at(self, epoch, rate):
        if self.photo is None or self.reader is None:
            return None
        if self.live_inputs is not None:
            return self.live_inputs
        if self.clip is not None:
            return self.clip.inputs(self.lower, epoch) if rate < 0 else self.clip.inputs(epoch, self.upper)


class VideoGrid(tk.Frame):
    def __init__(self, parent, select):
        super().__init__(parent, bg="#39414c")
        self.select = select
        self.tiles = []

    def layout(self, count):
        for tile in self.tiles:
            tile.stop()
            tile.destroy()
        rows, cols = GRID_SHAPES[count]
        for index in range(3):
            self.rowconfigure(index, weight=int(index < rows), uniform="row")
            self.columnconfigure(index, weight=int(index < cols), uniform="col")
        size = (320, 180) if cols == 2 else (208, 116)
        self.tiles = []
        for index in range(count):
            tile = Tile(self, size, self.select)
            tile.grid(row=index // cols, column=index % cols, sticky="nsew", padx=1, pady=1)
            self.tiles.append(tile)

    def focus_camera(self, key, *, focus=False):
        for tile in self.tiles:
            tile.configure(highlightbackground="#47b5ff" if tile.key and tile.key == key else "#39414c")
            if focus and tile.key == key:
                tile.focus_set()

    def camera(self, key):
        return next((tile for tile in self.tiles if key and tile.key == key), None)

    def stop(self):
        for tile in self.tiles:
            tile.stop()
