"""Exercise the Windows desktop and FFmpeg together when a test binary is provided."""
from datetime import date
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch

from recorder import date_bounds

FFMPEG = os.environ.get("XT_MONITOR_TEST_FFMPEG")


@unittest.skipUnless(os.name == "nt" and FFMPEG, "requires Windows Tk and XT_MONITOR_TEST_FFMPEG")
class MultiviewTests(unittest.TestCase):
    def test_grid_preview_and_synchronized_playback(self):
        import tkinter as tk

        from desktop import Desktop
        from monitor import MonitorCore

        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            sample = folder / "sample.mp4"
            subprocess.run([FFMPEG, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=16",
                            "-t", "18", "-c:v", "libx264", "-preset", "ultrafast", "-g", "16", str(sample)],
                           check=True, timeout=45)
            with patch.dict(os.environ, {"APPDATA": str(folder)}), \
                    patch("recorder.Store.input_args", return_value=["-re", "-stream_loop", "-1", "-i", str(sample)]), \
                    patch("recorder.Recorder.request_clock"), \
                    patch("recording_diagnostics.windows_route", return_value={"prefix": "192.168.1.0/24"}), \
                    patch("recording_diagnostics.probe_rtsp", return_value={"tcp": False, "rtsp_status": None}), \
                    patch("desktop.Camera.ptz_profile", return_value=("http://192.168.1.1/ptz", "profile")):
                core = MonitorCore(folder, FFMPEG, "https://invalid.example", show_console=False, camera_time=True)
                root = tk.Tk()
                app = None
                try:
                    keys = []
                    selected_day = date(2026, 11, 8)
                    wall, _ = date_bounds(selected_day.isoformat(), camera_time=True)
                    raw = wall + 3600 - 28800
                    for index in range(10):
                        ip = f"192.168.1.{index + 1}"
                        key = core.store.add(str(index), f"通道 {index + 1:02d}", ip, f"http://{ip}/onvif",
                                             f"rtsp://{ip}/stream", "h264", "test", "fixture")
                        keys.append(key)
                        offset = 28800 if index == 0 else 32400
                        with core.store.connection() as con:
                            con.execute("INSERT INTO camera_clock VALUES(?,?,?)", (key, offset, offset))
                            if index < 9 and index != 8:
                                path = folder / f"recording-{index}.mp4"
                                shutil.copyfile(sample, path)
                                start = raw + 4 if index == 7 else raw
                                con.execute("INSERT INTO segment(camera,path,start,end,clock_offset) VALUES(?,?,?,?,?)",
                                            (key, str(path), start, start + 18, offset))

                    app = Desktop(root, folder, core=core)

                    def wait_until(condition, seconds=20):
                        deadline = time.monotonic() + seconds
                        while time.monotonic() < deadline:
                            root.update()
                            if condition():
                                return
                            time.sleep(0.015)
                        self.fail([(tile.key, tile.itemcget(tile.message, "text")) for tile in app.video_grid.tiles])

                    for count in (4, 6, 9):
                        app.layout_buttons[count].invoke()
                        self.assertEqual(len(app.video_grid.tiles), count)
                        wait_until(lambda: all(tile.photo for tile in app.video_grid.tiles))
                    root.geometry("975x670")
                    root.update()
                    self.assertTrue(all(tile.winfo_width() >= tile.size[0] for tile in app.video_grid.tiles))
                    app.video_grid.tiles[1].event_generate("<Button-1>")
                    root.update()
                    self.assertEqual(app.current, keys[1])
                    app.video_grid.tiles[0].event_generate("<Button-1>")
                    root.update()
                    self.assertEqual(app.current, keys[0])

                    app.set_mode("playback")
                    app.day.set(selected_day.isoformat())
                    app.load_day()
                    self.assertEqual(app.grid_offset, 28800)
                    first = app.cursor
                    self.assertEqual(first, raw + 28800)
                    self.assertEqual(app.grid_archives[keys[1]].clips[0].start, first)
                    self.assertEqual(app.grid_recorded_days(2026, 11), {8})
                    app.seek(first + 1, False)
                    wait_until(lambda: all(tile.photo for tile in app.video_grid.tiles[:7]))
                    self.assertEqual(app.video_grid.tiles[7].itemcget(app.video_grid.tiles[7].message, "text"), "此时无录像")
                    self.assertEqual(app.video_grid.tiles[8].itemcget(app.video_grid.tiles[8].message, "text"), "此时无录像")
                    self.assertEqual(app.video_grid.tiles[0].photo.get(80, 60), app.video_grid.tiles[1].photo.get(80, 60))

                    app.rate.set("4×")
                    app.toggle_play()
                    wait_until(lambda: app.cursor > first + 6 and all(tile.photo for tile in app.video_grid.tiles[:8]))
                    for tile in app.video_grid.tiles[:8]:
                        self.assertLessEqual(abs(tile.origin + tile.frame_index * 0.5 - app.cursor), 1)
                    app.rate.set("2× 倒放")
                    app.change_rate()
                    reverse = app.cursor
                    wait_until(lambda: app.cursor < reverse - 1 and app.video_grid.tiles[0].photo is not None)
                    app.toggle_play()
                    paused = app.cursor
                    app.jump(-30)
                    wait_until(lambda: app.cursor == first and app.video_grid.tiles[0].photo is not None)
                    self.assertLess(app.cursor, paused)
                    app.jump(30)
                    self.assertFalse(app.playing)
                    self.assertAlmostEqual(app.cursor, first + 22 - 0.01, places=5)

                    continuation = folder / "continuation.mp4"
                    shutil.copyfile(sample, continuation)
                    with core.store.connection() as con:
                        con.execute("INSERT INTO segment(camera,path,start,end,clock_offset) VALUES(?,?,?,?,?)",
                                    (keys[0], str(continuation), raw + 19, raw + 37, 28800))
                    app.load_day()
                    app.rate.set("4×")
                    app.seek(first + 16, True)
                    lead = app.video_grid.tiles[0]
                    wait_until(lambda: app.cursor > first + 20 and lead.photo is not None
                               and lead.clip.path == continuation)
                    self.assertEqual(app.video_grid.tiles[1].itemcget(app.video_grid.tiles[1].message, "text"),
                                     "此时无录像")

                    app.set_mode("live")
                    app.tree.selection_set(keys[9])
                    wait_until(lambda: app.current == keys[9] and app.video_grid.camera(keys[9]).photo is not None)
                    active = app.video_grid.camera(keys[9])
                    other = next(tile for tile in app.video_grid.tiles if tile is not active)
                    old, unaffected = active.reader, other.reader
                    old.process.kill()
                    wait_until(lambda: active.reader is None and keys[9] in app.preview_retries)
                    wait_until(lambda: active.reader is not old and active.photo is not None)
                    self.assertIs(other.reader, unaffected)
                    readers = [tile.reader for tile in app.video_grid.tiles]
                    app.layout_buttons[1].invoke()
                    wait_until(lambda: app.photo is not None)
                    self.assertTrue(all(reader is None or reader.stop_event.is_set() for reader in readers))
                    old = app.reader
                    old.process.kill()
                    wait_until(lambda: app.reader is None and keys[9] in app.preview_retries)
                    wait_until(lambda: app.reader is not old and app.photo is not None)
                    app.reader.process.kill()
                    wait_until(lambda: app.reader is None and keys[9] in app.preview_retries)
                    app.clear_video("预览已关闭")
                    app.poll_video()
                    self.assertFalse(app.preview_retries)
                    self.assertIsNone(app.reader)
                    app.network_check.invoke()
                    wait_until(lambda: "尚未进入 RTSP" in app.note.cget("text"))
                    exported = folder / "diag.jsonl"
                    with patch("desktop.filedialog.asksaveasfilename", return_value=str(exported)):
                        app.export_diagnostics()
                        wait_until(lambda: exported.is_file() and "已导出诊断" in app.note.cget("text"))
                    self.assertIn('"origin":"预览","event":"中断"', exported.read_text(encoding="utf-8"))
                    self.assertIn('"origin":"手动","event":"网络检测"', exported.read_text(encoding="utf-8"))
                finally:
                    if app is not None:
                        app.stop_reader()
                    core.recorder.stop_event.set()
                    core.recorder.join()
                    root.destroy()


if __name__ == "__main__":
    unittest.main()
