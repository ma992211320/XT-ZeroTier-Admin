"""Run unit tests, or set XT_MONITOR_TEST_FFMPEG to exercise the full media path."""
import base64
from datetime import datetime
import importlib.util
import json
import os
from pathlib import Path
import py_compile
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import unittest
from unittest.mock import patch
from urllib.error import HTTPError
from urllib.request import Request, urlopen
import xml.etree.ElementTree as ET

from build_candidate import BASE_VERSION, ROUTER_VERSION, SITE, router_package
from monitor import Monitor, MonitorCore
from onvif import Camera, DEVICE, MEDIA, MEDIA2
from onvif_discovery import trusted_camera
from recorder import Store, active_schedule, date_bounds

FFMPEG = os.environ.get("XT_MONITOR_TEST_FFMPEG")
CAMERA = {"id": "uuid:test", "name": "XT fixture", "reply_ip": "192.168.45.125",
          "services": ["http://192.168.45.125:2020/onvif/device_service"]}


class MonitorTests(unittest.TestCase):
    def test_new_site_camera_automatically_binds_its_backup_channel(self):
        network = "0011223344556677"
        job, channel = "a" * 32, "b" * 32
        route = {"lan": "192.168.45.0/24", "target": "10.224.2.0/24", "gateway": "192.168.54.12"}
        with tempfile.TemporaryDirectory() as temporary, \
                patch("monitor.Store", side_effect=lambda folder: Store(folder, cipher=lambda value, decrypt=False: value)), \
                patch("monitor.WINDOWS", False):
            core = MonitorCore(Path(temporary), "unused", "https://invalid.example")
            try:
                core.use_token("new-test-account")
                results = {"devices": [CAMERA], "channel_expected": True, "route": route}
                with patch.object(core, "cloud", side_effect=[{"job": job}, results, {"channel": channel}]) as cloud, \
                        patch("monitor.Camera") as camera:
                    camera.return_value.stream.return_value = ("rtsp://10.224.2.125:554/stream2", "h264")
                    found = core.found(21, network)[0]
                    key = core.add_camera({"key": found["key"], "user": "test", "password": "camera-password"})
                    cloud.assert_called_with("/api/monitor/channel/bind", {"network_id": network, "router_id": 21,
                        "job": job, "address": "192.168.45.125", "port": 554})
                    camera.assert_called_once_with("http://10.224.2.125:2020/onvif/device_service",
                                                   "10.224.2.125", "test", "camera-password")
                    row = core.store.get_camera(key)
                    self.assertEqual((row["ip"], row["media_channel"]), ("10.224.2.125", channel))
                with patch.object(core, "cloud", side_effect=[{"job": job}, dict(results, route=None)]):
                    with self.assertRaisesRegex(ValueError, "现场路由尚未发布"):
                        core.found(21, network)
            finally:
                core.recorder.stop_event.set()
                core.recorder.join()
                core.store.media_paths.close()

    def test_schedule_wraps_and_date_uses_local_day(self):
        schedule = {"days": [0], "start": "22:00", "end": "07:00"}
        self.assertTrue(active_schedule(schedule, datetime(2026, 11, 9, 23, 0)))
        self.assertTrue(active_schedule(schedule, datetime(2026, 11, 10, 6, 59)))
        self.assertFalse(active_schedule(schedule, datetime(2026, 11, 10, 7, 0)))
        self.assertFalse(active_schedule(schedule, datetime(2026, 11, 10, 23, 0)))
        start, end = date_bounds("2026-11-09")
        self.assertEqual(datetime.fromtimestamp(start), datetime(2026, 11, 9))
        self.assertEqual(datetime.fromtimestamp(end), datetime(2026, 11, 10))

    def test_service_address_and_media_fallback(self):
        endpoint = CAMERA["services"][0]
        self.assertEqual(trusted_camera(CAMERA)["services"], [endpoint])
        for address in ("http://192.168.45.1/onvif/device_service", "http://user:pass@192.168.45.125/x"):
            with self.assertRaises(ValueError):
                trusted_camera(dict(CAMERA, services=[address]))

        cam = Camera(endpoint, CAMERA["reply_ip"], "local", "only")

        def soap(url, namespace, operation, *args, **kwargs):
            if operation == "GetSystemDateAndTime":
                return ET.fromstring("<empty/>")
            if namespace == DEVICE:
                return ET.fromstring(f"""<response>
                <Service><Namespace>{MEDIA}</Namespace><XAddr>http://10.0.0.1:2020/onvif/m</XAddr></Service>
                <Service><Namespace>{MEDIA2}</Namespace><XAddr>http://10.0.0.1:2020/onvif/m2</XAddr></Service>
                </response>""")
            self.assertEqual(namespace in (MEDIA, MEDIA2), True)
            self.assertTrue(url.startswith("http://192.168.45.125:2020/"))
            if namespace == MEDIA:
                raise ValueError("only Media2")
            if operation == "GetProfiles":
                return ET.fromstring("""<response><Profiles token="main"><Resolution><Width>1920</Width>
                <Height>1080</Height></Resolution></Profiles><Profiles token="sub"><VideoEncoderConfiguration>
                <Encoding>H264</Encoding><Resolution><Width>640</Width><Height>360</Height></Resolution>
                </VideoEncoderConfiguration></Profiles></response>""")
            self.assertEqual(operation, "GetStreamUri")
            self.assertIn("<m:ProfileToken>sub</m:ProfileToken>", args[0])
            return ET.fromstring("<response><Uri>rtsp://198.51.100.1:554/stream2</Uri></response>")

        with patch.object(cam, "soap", side_effect=soap):
            self.assertEqual(cam.stream(True), ("rtsp://192.168.45.125:554/stream2", "h264"))

    def test_router_package_dispatches_only_on_lan(self):
        base = SITE / "downloads/router" / f"luci-app-kjrouter_{BASE_VERSION}_all.ipk"
        if not base.is_file():
            self.skipTest("stable IPK not present")
        with tempfile.TemporaryDirectory() as tmp:
            tmp = Path(tmp)
            package = tmp / "router.ipk"
            router_package(base, package)
            with tarfile.open(package) as ipk:
                with tarfile.open(fileobj=ipk.extractfile("./data.tar.gz")) as tar:
                    prefix = "./usr/lib/kjrouter/"
                    for member in tar.getnames():
                        if member.startswith(prefix) and member.endswith(".py"):
                            (tmp / Path(member).name).write_bytes(tar.extractfile(member).read())
            spec = importlib.util.spec_from_file_location("test_router_agent", tmp / "agent.py")
            agent = importlib.util.module_from_spec(spec)
            with patch("sys.path", [str(tmp), *__import__("sys").path]):
                spec.loader.exec_module(agent)
            with patch.object(agent, "lan_device", return_value="br-lan"), patch(
                    "onvif_discovery.discover_lan", return_value=[CAMERA]) as scan:
                response = agent.relay({"kind": "onvif_discovery", "interface": "wan", "timeout": 900})
                scan.assert_called_once_with("br-lan", timeout=4)
            self.assertEqual(response["status"], 200)
            self.assertEqual(json.loads(base64.b64decode(response["body"])), [CAMERA])

    def test_router_upgrade_invalidates_bytecode_from_installed_version(self):
        base = SITE / "downloads/router" / f"luci-app-kjrouter_{BASE_VERSION}_all.ipk"
        if not base.is_file():
            self.skipTest("stable base IPK not present")
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            upgrade = root / "upgrade.ipk"
            router_package(base, upgrade)

            def install(package):
                with tarfile.open(package) as ipk, tarfile.open(fileobj=ipk.extractfile("./data.tar.gz")) as tar:
                    for item in tar.getmembers():
                        if item.name.startswith("./usr/lib/kjrouter/") and item.name.endswith(".py"):
                            path = root / Path(item.name).name
                            path.write_bytes(tar.extractfile(item).read())
                            os.utime(path, (item.mtime, item.mtime))

            install(base)
            cache = Path(py_compile.compile(str(root / "device_status.py"),
                                           invalidation_mode=py_compile.PycInvalidationMode.TIMESTAMP))
            self.assertTrue(cache.is_file())
            install(upgrade)
            subprocess.run([sys.executable, "-E", "-c",
                            "import sys, agent, websocket_relay; assert agent.VERSION == sys.argv[1]",
                            ROUTER_VERSION], cwd=root, check=True)

    @unittest.skipUnless(FFMPEG, "set XT_MONITOR_TEST_FFMPEG for media integration")
    def test_local_and_router_add_preview_record_recover_export(self):
        def wait_until(condition, seconds=15):
            end = time.monotonic() + seconds
            while time.monotonic() < end:
                if result := condition():
                    return result
                time.sleep(0.2)
            self.fail("condition timed out")

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            sample = root / "sample.mp4"
            subprocess.run([FFMPEG, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=12",
                            "-t", "4", "-c:v", "libx264", "-g", "12", str(sample)], check=True)
            data = root / "data"
            data.mkdir()
            disk = root / "other disk 录像"
            disk.mkdir()
            clip_dir = root / "export"
            clip_dir.mkdir()
            with patch("monitor.Store", side_effect=lambda folder: Store(folder, cipher=lambda value, decrypt=False: value)), \
                    patch("recorder.Store.input_args", return_value=["-re", "-stream_loop", "-1", "-i", str(sample)]), \
                    patch("recorder.SEGMENT_SECONDS", 7), patch("recorder.RECORDING_STALL_SECONDS", 5), \
                    patch("recorder.MIN_FREE", 0), \
                    patch("recording_diagnostics.probe_rtsp", return_value={"tcp": False, "rtsp_status": None}), \
                    patch("monitor.discover_lan", return_value=[CAMERA]), \
                    patch("monitor.Camera.stream", return_value=("rtsp://192.168.45.125/stream2", "h264")):
                server = Monitor(("127.0.0.1", 0), data, FFMPEG, "https://invalid.example")
                worker = threading.Thread(target=server.serve_forever, daemon=True)
                worker.start()
                base = f"http://127.0.0.1:{server.server_port}/{server.secret}/"

                def api(path, body=None):
                    data = json.dumps(body).encode() if body is not None else None
                    req = Request(base + "api/" + path, data, {"Content-Type": "application/json"})
                    with urlopen(req, timeout=15) as response:
                        return json.load(response)["data"]

                try:
                    with self.assertRaises(HTTPError) as unauthenticated:
                        urlopen(base.replace(server.secret, "missing"))
                    self.assertEqual(unauthenticated.exception.code, 404)
                    with self.assertRaises(HTTPError) as cross_origin:
                        urlopen(Request(base + "api/cameras", headers={"Origin": "https://invalid.example"}))
                    self.assertEqual(cross_origin.exception.code, 404)
                    local = api("discover", {"router": None})[0]
                    key = api("add", {"key": local["key"], "user": "camera", "password": "local-password"})["id"]
                    with patch.object(server, "cloud", side_effect=[
                        {"token": "fake-site-token"}, [{"id": 7, "name": "现场", "online": True, "onvif": True}],
                        {"job": "test"}, {"pending": True}, {"devices": [CAMERA]},
                    ]):
                        api("login", {"email": "test@invalid.example", "password": "site-password"})
                        self.assertEqual(api("routers")[0]["id"], 7)
                        remote = api("discover", {"router": 7})[0]
                        self.assertEqual(remote["source"], "现场路由器 #7")
                        self.assertEqual(api("add", {"key": remote["key"], "user": "camera", "password": "local-password"})["id"], key)
                    self.assertNotIn("local-password", json.dumps(api("cameras")))
                    with urlopen(base + "preview?id=" + key, timeout=12) as preview:
                        self.assertIn("boundary=xtframe", preview.headers["Content-Type"])
                        self.assertTrue(preview.read(256).startswith(b"--xtframe"))
                    schedule = {"days": [datetime.now().weekday()], "start": "00:00", "end": "00:00"}
                    api("settings", {"id": key, "disk": str(disk), "manual": False, "schedule": schedule})
                    original, attempt, *_ = wait_until(lambda: server.recorder.jobs.get(key))
                    query = f"segments?id={key}&date={datetime.now().date().isoformat()}"
                    first = wait_until(lambda: api(query)["segments"])[0]
                    self.assertGreaterEqual(first["end"] - first["start"], 7)
                    self.assertEqual(server.recorder.jobs[key][1], attempt)
                    media = Request(base + f"media?id={first['id']}", headers={"Range": "bytes=0-31"})
                    with urlopen(media) as response:
                        self.assertEqual(response.status, 206)
                        self.assertIn(b"ftyp", response.read())
                    original.kill()
                    wait_until(lambda: key in server.recorder.jobs and server.recorder.jobs[key][1] != attempt)
                    self.assertEqual(server.recorder.last_failure.get(key), "视频流中断")
                    diagnostics_file = root / "connection.jsonl"
                    server.recorder.diagnostics.export(diagnostics_file)
                    events = [json.loads(line) for line in diagnostics_file.read_text(encoding="utf-8").splitlines()]
                    self.assertTrue(any(event["event"] == "中断" and event["origin"] == "录像" for event in events))
                    self.assertTrue(any(event["event"] == "网络检测" and event["rtsp"]["tcp"] is False for event in events))
                    self.assertNotIn("local-password", diagnostics_file.read_text(encoding="utf-8"))
                    wait_until(lambda: any(seg["start"] > first["end"] + 2 for seg in api(query)["segments"]))
                    api("settings", {"id": key, "disk": str(disk), "manual": False, "schedule": dict(schedule, days=[])})
                    wait_until(lambda: key not in server.recorder.jobs)
                    resumed = next(seg for seg in api(query)["segments"] if seg["start"] > first["end"] + 2)
                    job = api("export", {"id": key, "start": first["start"] + 0.2, "end": resumed["end"] - 0.2,
                                         "path": str(clip_dir)})["job"]
                    def exported():
                        result = api("export?job=" + job)
                        return None if result.get("pending") else result

                    result = wait_until(exported, seconds=45)
                    self.assertNotIn("error", result)
                    self.assertEqual(list(clip_dir.iterdir()), [Path(result["path"])])
                    subprocess.run([FFMPEG, "-v", "error", "-i", result["path"], "-f", "null", "-"], check=True)
                    store = Store(data)
                    folder = store.latest_recording_folder(key)
                    self.assertEqual(folder, disk / "XT-Recordings" / f"XT fixture [{key[:8]}]")
                    recordings = sorted(folder.glob("*.mp4"))
                    self.assertGreaterEqual(len(recordings), 2)
                    self.assertRegex(recordings[0].name, r"^\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d_[0-9a-f]{8}_\d{6}\.mp4$")
                    subprocess.run([FFMPEG, "-v", "error", "-i", str(recordings[0]), "-f", "null", "-"], check=True)
                    self.assertFalse(list(folder.glob("*.csv")))
                    self.assertEqual(store.get_camera(key)["disk"], str(disk))
                finally:
                    server.stopping.set()
                    server.shutdown()
                    server.server_close()
                    server.recorder.stop_event.set()
                    server.recorder.join(timeout=8)


if __name__ == "__main__":
    unittest.main()
