from datetime import datetime, timezone
from io import BytesIO
import os
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch
import xml.etree.ElementTree as ET

from onvif import Camera, PTZ, clock_values
from recorder import Recorder, Store, StreamDiagnostics, camera_wall, date_bounds


def xml_time(name, hour, day=9):
    return f"""<{name}><Date><Year>2026</Year><Month>11</Month><Day>{day}</Day></Date>
    <Time><Hour>{hour}</Hour><Minute>58</Minute><Second>16</Second></Time></{name}>"""


class CameraTimeTests(unittest.TestCase):
    def test_onvif_local_clock_and_posix_fallback(self):
        utc = xml_time("UTCDateTime", 3)
        wall = xml_time("LocalDateTime", 11)
        for local in (wall, ""):
            data = ET.fromstring(f"<clock>{utc}{local}<TimeZone><TZ>CST-8</TZ></TimeZone></clock>")
            self.assertEqual(clock_values(data), (
                datetime(2026, 11, 9, 3, 58, 16, tzinfo=timezone.utc),
                datetime(2026, 11, 9, 11, 58, 16, tzinfo=timezone.utc),
            ))

    def test_legacy_and_new_segments_keep_separate_clock_offsets(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            with sqlite3.connect(folder / "monitor.sqlite3") as con:
                con.execute("CREATE TABLE segment(id INTEGER PRIMARY KEY,camera TEXT,path TEXT UNIQUE,start REAL,end REAL)")
            store = Store(folder, cipher=lambda value, decrypt=False: value)
            key = store.add("cam", "TP-IPC", "192.168.1.5", "http://192.168.1.5/onvif",
                            "rtsp://192.168.1.5/test", "h264", "user", "password")
            camera = store.get_camera(key)
            raw = datetime(2026, 11, 9, 15, 58, 16, tzinfo=timezone.utc).timestamp()
            with store.connection() as con:
                con.execute("INSERT INTO segment(camera,path,start,end) VALUES(?,?,?,?)", (key, "old", raw, raw + 10))
            with patch("recorder.Camera.sample_clock", side_effect=[28800, 36000]):
                store.sample_clock(camera)
                store.sample_clock(camera)
            attempt = folder / "attempt"
            attempt.mkdir()
            (attempt / "000000.mp4").write_bytes(b"recording")
            os.utime(attempt / "000000.mp4", (raw + 10, raw + 10))
            (attempt / "index.csv").write_text("000000.mp4,0,10\n", encoding="ascii")
            store.attempt(key, attempt, "new", 36000)
            store.index("new")
            old, = store.segments(key, *date_bounds("2026-11-09", camera_time=True), camera_time=True)
            new, = store.segments(key, *date_bounds("2026-11-10", camera_time=True), camera_time=True)
            self.assertEqual(camera_wall(old["start"]).strftime("%d %H:%M:%S"), "09 23:58:16")
            self.assertEqual(camera_wall(new["start"]).strftime("%d %H:%M:%S"), "10 01:58:16")
            self.assertEqual(store.recorded_days(key, 2026, 11), {9, 10})
            self.assertEqual(store.recorded_days(key, 2026, 10), set())
            self.assertEqual(store.recorded_days("another-camera", 2026, 11), set())
            self.assertEqual(store.segments(key, raw - 1, raw + 11)[0]["start"], raw)
            store.rename(key, "厂房东门")
            self.assertEqual(store.add("cam", "TP-LINK", "192.168.1.5", "http://192.168.1.5/onvif",
                                       "rtsp://192.168.1.5/test", "h264", "user", "password"), key)
            self.assertEqual(store.get_camera(key)["nickname"], "厂房东门")

    def test_schedule_uses_camera_day_around_midnight(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            store = Store(folder, cipher=lambda value, decrypt=False: value)
            key = store.add("cam", "TP-IPC", "192.168.1.5", "http://192.168.1.5/onvif",
                            "rtsp://192.168.1.5/test", "h264", "user", "password")
            store.settings(key, str(folder), False, {"days": [0], "start": "23:00", "end": "23:59"})
            recorder = Recorder(store, "ffmpeg", camera_time=True)
            now = datetime(2026, 11, 9, 15, 30, tzinfo=timezone.utc).timestamp()
            with patch("recorder.time.time", return_value=now), patch.object(recorder, "request_clock"), \
                 patch.object(recorder, "start_job") as start:
                recorder.tick()
                start.assert_not_called()
                with patch("recorder.Camera.sample_clock", return_value=28800):
                    store.sample_clock(store.get_camera(key))
                recorder.tick()
                self.assertEqual(start.call_args.args[-1], 28800)

    def test_calendar_marks_a_segment_on_both_sides_of_month_end(self):
        with tempfile.TemporaryDirectory() as tmp:
            store = Store(Path(tmp))
            raw = datetime(2026, 11, 30, 15, 59, 50, tzinfo=timezone.utc).timestamp()
            with store.connection() as con:
                con.execute("INSERT INTO segment(camera,path,start,end,clock_offset) VALUES(?,?,?,?,?)",
                            ("camera", "cross-midnight", raw, raw + 20, 28800))
            self.assertEqual(store.recorded_days("camera", 2026, 11), {30})
            self.assertEqual(store.recorded_days("camera", 2026, 12), {1})


class StreamTests(unittest.TestCase):
    def test_ffmpeg_diagnostics_keep_only_a_classified_reason(self):
        for detail, expected in (
            (b"Connection timed out", "RTSP 读取超时"),
            (b"method DESCRIBE failed: 401 Unauthorized", "RTSP 认证失败"),
            (b"Error writing trailer: No space left on device", "磁盘空间不足"),
            (b"Network is unreachable", "网络不可达"),
        ):
            with self.subTest(detail=detail):
                pipe = BytesIO(b"rtsp://user:secret@127.0.0.1/stream: " + detail + b"\n")
                diagnostics = StreamDiagnostics(pipe)
                diagnostics.thread.join(timeout=2)
                self.assertTrue(pipe.closed)
                self.assertEqual(diagnostics.reason, expected)


class PTZTests(unittest.TestCase):
    def test_uses_profile_and_stops_after_movement(self):
        cam = Camera("http://192.168.1.5/onvif", "192.168.1.5", "u", "p")
        cam.services[PTZ] = "http://192.168.1.5/ptz"
        profiles = [ET.fromstring('<Profile token="fixed"/>'),
                    ET.fromstring('<Profile token="move&amp;x"><PTZConfiguration token="cfg"/></Profile>')]
        with patch.object(cam, "profiles", return_value=(None, None, profiles)):
            endpoint, token = cam.ptz_profile()
        with patch.object(cam, "soap") as soap, patch("onvif.time.sleep"):
            cam.move(endpoint, token, "左")
        self.assertEqual([c.args[2] for c in soap.call_args_list], ["ContinuousMove", "Stop"])
        self.assertIn('x="-0.4"', soap.call_args_list[0].args[3])
        self.assertIn("move&amp;x", soap.call_args_list[0].args[3])


if __name__ == "__main__":
    unittest.main()
