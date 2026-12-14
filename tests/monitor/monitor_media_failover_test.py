"""Run with XT_MONITOR_TEST_FFMPEG and XT_MONITOR_TEST_MEDIAMTX in an isolated network."""
import hashlib
import hmac
import json
import os
from pathlib import Path
import socket
import socketserver
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "xt-monitor"))
from camera_tunnel import connect, pipe
from monitor import MonitorCore, site_camera_ip
from recorder import Store

FFMPEG = os.environ.get("XT_MONITOR_TEST_FFMPEG")
MEDIAMTX = os.environ.get("XT_MONITOR_TEST_MEDIAMTX")
NGINX = os.environ.get("XT_MONITOR_TEST_NGINX")
NGINX_LUA_PATH = os.environ.get("XT_MONITOR_TEST_NGINX_LUA_PATH")


def unused_port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


def wait_until(check, timeout=35):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(0.2)
    raise AssertionError("stream did not reach the expected state")


def wait_port(port, process):
    def connected():
        if process.poll() is not None:
            raise AssertionError("fixture process exited")
        try:
            with socket.create_connection(("127.0.0.1", port), 0.5):
                return True
        except OSError:
            return False
    wait_until(connected, 8)


@unittest.skipUnless(FFMPEG and MEDIAMTX, "RTSP integration fixture unavailable")
class MonitorMediaFailover(unittest.TestCase):
    def test_recording_switches_to_relay_after_cutting_the_direct_path(self):
        self.assertEqual(site_camera_ip("192.168.44.125", {"lan":"192.168.44.0/24","target":"10.224.2.0/24"}),
                         "10.224.2.125")
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            key = root / "relay-key"
            secret = b"42" * 32
            key.write_bytes(secret)
            camera_port, relay_port = unused_port(), unused_port()
            config = root / "mediamtx.yml"
            config.write_text(f"rtspAddress: 127.0.0.1:{camera_port}\nrtspTransports: [tcp]\n"
                              "rtmp: no\nhls: no\nwebrtc: no\nsrt: no\n"
                              "paths:\n  stream2:\n", encoding="utf-8")
            processes = []

            def start(args):
                process = subprocess.Popen(args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                processes.append(process)
                return process

            def cleanup():
                for process in reversed(processes):
                    if process.poll() is None:
                        process.terminate()
                        try:
                            process.wait(5)
                        except subprocess.TimeoutExpired:
                            process.kill()
                            process.wait()

            self.addCleanup(cleanup)
            camera_server = start([MEDIAMTX, str(config)])
            wait_port(camera_port, camera_server)
            relay = start([sys.executable, str(ROOT / "scripts/xt-monitor-media-relay.py"), "--port", str(relay_port),
                           "--key", str(key)])
            wait_port(relay_port, relay)
            source = f"rtsp://127.0.0.1:{camera_port}/stream2"
            publisher = start([FFMPEG, "-v", "error", "-re", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=8",
                               "-an", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast",
                               "-tune", "zerolatency", "-g", "8", "-f", "rtsp", "-rtsp_transport", "tcp", source])
            time.sleep(1)
            self.assertIsNone(publisher.poll())
            cut = threading.Event()

            class Direct(socketserver.BaseRequestHandler):
                def handle(self):
                    if not cut.is_set():
                        with socket.create_connection(("127.0.0.1", camera_port), 3) as camera:
                            pipe(self.request, camera, cut)

            direct = socketserver.ThreadingTCPServer(("127.0.0.2", 0), Direct)
            direct.daemon_threads = True
            direct_thread = threading.Thread(target=direct.serve_forever, daemon=True)
            direct_thread.start()
            self.addCleanup(direct.server_close)
            self.addCleanup(direct.shutdown)
            site = f"http://127.0.0.1:{relay_port}"
            if NGINX:
                (root / "logs").mkdir()
                certificate, private_key = root / "cert.pem", root / "key.pem"
                subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                                "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
                                "-keyout", str(private_key), "-out", str(certificate)],
                               check=True, capture_output=True, timeout=10)
                tls_port = unused_port()
                proxy = (ROOT / "scripts/xt-monitor-media-relay.nginx.conf").read_text().replace("17884", str(relay_port))
                lua = f'lua_package_path "{NGINX_LUA_PATH}";' if NGINX_LUA_PATH else ""
                nginx_config = root / "nginx.conf"
                nginx_config.write_text(
                    f"error_log {root / 'logs/error.log'}; pid {root / 'nginx.pid'}; events {{}} "
                    f"http {{ {lua} server {{ listen 127.0.0.1:{tls_port} ssl; ssl_certificate {certificate}; "
                    f"ssl_certificate_key {private_key}; {proxy} }} }}", encoding="utf-8")
                syntax = subprocess.run([NGINX, "-t", "-p", str(root) + "/", "-c", str(nginx_config)],
                                        capture_output=True, timeout=10, text=True)
                self.assertEqual(syntax.returncode, 0, syntax.stderr)
                startup_log = root / "nginx-startup.log"
                with startup_log.open("wb") as stderr:
                    nginx = subprocess.Popen([NGINX, "-p", str(root) + "/", "-c", str(nginx_config),
                                              "-g", "daemon off; master_process off;"],
                                             stdout=stderr, stderr=stderr)
                processes.append(nginx)
                try:
                    wait_port(tls_port, nginx)
                except AssertionError as error:
                    self.fail(f"{error}\n{startup_log.read_text()}\n{(root / 'logs/error.log').read_text()}")
                os.environ["SSL_CERT_FILE"] = str(certificate)
                self.addCleanup(os.environ.pop, "SSL_CERT_FILE", None)
                site = f"https://127.0.0.1:{tls_port}"
            self.assertRaises(OSError, connect, site, f"{'0' * 32}.viewer.{int(time.time())+30}.{'0'*64}")
            issued, errors = [], []

            def fake_cloud(path, payload=None):
                self.assertEqual(path, "/api/monitor/channel/open")
                self.assertEqual(payload, {"channel": "a" * 32})
                self.assertEqual(core.token, "fresh-account-session")
                session = os.urandom(16).hex()
                expiry = int(time.time()) + 35

                def ticket(role):
                    message = f"{session}.{role}.{expiry}"
                    return message + "." + hmac.new(secret, message.encode(), hashlib.sha256).hexdigest()

                def router():
                    try:
                        with socket.create_connection(("127.0.0.1", camera_port), 3) as camera:
                            with connect(site, ticket("router")) as endpoint:
                                pipe(camera, endpoint)
                    except (OSError, ValueError) as error:
                        errors.append(error)

                threading.Thread(target=router, daemon=True).start()
                issued.append(session)
                return {"ticket": ticket("viewer")}

            with patch("monitor.Store", side_effect=lambda folder: Store(folder, cipher=lambda value, decrypt=False: value)), \
                    patch("recorder.MIN_FREE", 0), patch("recorder.SEGMENT_SECONDS", 4):
                core = MonitorCore(root, FFMPEG, site, show_console=False)
                core.use_token("fresh-account-session")
                core.cloud = fake_cloud
                try:
                    camera = core.store.add("xt:new-account:site:device", "test camera", "127.0.0.2",
                                            "http://127.0.0.2/onvif", f"rtsp://127.0.0.2:{direct.server_address[1]}/stream2",
                                            "h264", "camera", "test-password", "a" * 32)
                    core.store.settings(camera, str(root), True, {"days": [], "start": "00:00", "end": "00:00"})
                    wait_until(lambda: core.recorder.states.get(camera) == "录像中")
                    first_attempt = core.recorder.jobs[camera][1]
                    cut_at = time.monotonic()
                    cut.set()
                    wait_until(lambda: core.recorder.states.get(camera) == "录像中 · 备用通道")
                    print(f"RTSP cut to resumed recording: {time.monotonic() - cut_at:.1f}s")
                    second_attempt = core.recorder.jobs[camera][1]
                    self.assertNotEqual(first_attempt, second_attempt)
                    self.assertTrue(issued)
                    file = wait_until(lambda: next((p for p in root.rglob(f"*{second_attempt[:8]}_000000.mp4")
                                                    if p.stat().st_size > 1024 and b"moov" in p.read_bytes()), None))
                    subprocess.run([FFMPEG, "-v", "error", "-i", str(file), "-frames:v", "1", "-f", "null", "-"],
                                   check=True, capture_output=True, timeout=10)
                    events = [json.loads(line) for line in core.recorder.diagnostics.path.read_text(encoding="utf-8").splitlines()]
                    self.assertTrue(any(event.get("path") == "备用通道" and event["event"] == "已开始写入" for event in events))
                    self.assertFalse(errors)
                finally:
                    core.recorder.stop_event.set()
                    core.recorder.join(10)
                    core.store.media_paths.close()


if __name__ == "__main__":
    unittest.main()
