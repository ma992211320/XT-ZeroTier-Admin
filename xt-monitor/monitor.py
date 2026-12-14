"""XT Monitor serves its interface and recordings only on the local PC."""
import argparse
import hmac
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from ipaddress import IPv4Address, IPv4Network
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import subprocess
import tempfile
import threading
import time
from urllib import request
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qs, urlsplit
import webbrowser

from onvif import Camera, NoRedirect
from onvif_discovery import camera_url, discover_lan, interface_addresses, trusted_camera
from recorder import Recorder, Store, WINDOWS, date_bounds, ffmpeg_process, stop_process, storage_path
from camera_tunnel import Listener
from recording_diagnostics import windows_route

ROOT = Path(__file__).resolve().parent
SITE = "https://zero.kj1001.top"
UI = {"": ("index.html", "text/html; charset=utf-8"), "ui.js": ("ui.js", "text/javascript; charset=utf-8"),
      "style.css": ("style.css", "text/css; charset=utf-8")}


def pick_folder():
    if not WINDOWS:
        raise ValueError("请直接填写磁盘目录")
    command = """$ErrorActionPreference = 'Stop'
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
    Add-Type -AssemblyName System.Windows.Forms
    $owner = New-Object System.Windows.Forms.Form
    $owner.TopMost = $true
    $dialog = New-Object System.Windows.Forms.FolderBrowserDialog
    $dialog.Description = 'Choose the XT Monitor folder'
    if ($dialog.ShowDialog($owner) -eq 'OK') { [Console]::Write($dialog.SelectedPath) }
    $dialog.Dispose()
    $owner.Dispose()
    """
    return subprocess.run(["powershell.exe", "-NoProfile", "-STA", "-Command", command],
                          capture_output=True, check=True, encoding="utf-8", timeout=180,
                          creationflags=subprocess.CREATE_NO_WINDOW).stdout


def connected_xt_networks():
    if not WINDOWS:
        return None
    try:
        interfaces = interface_addresses(None)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        raise ValueError("无法读取本机已连接的 ZeroTier 网络") from error
    result = set()
    for name, _ in interfaces:
        match = re.match(r"^ZeroTier[^\[]*\[([a-f0-9]{16})\]", name, re.IGNORECASE)
        if match:
            result.add(match[1].lower())
    return sorted(result)


def export_clip(ffmpeg, store, key, start, end, destination, *, show_console=True, camera_time=False):
    if not end > start or end - start > 3600:
        raise ValueError("请选择有效的时间段，单次最多导出 1 小时")
    target = storage_path(destination)
    segments = store.segments(key, start, end, camera_time=camera_time)
    if not segments:
        raise ValueError("这段时间没有录像")
    temp_output = target / f"XT-clip-{secrets.token_hex(8)}.tmp"
    output = temp_output.with_suffix(".mp4")
    with tempfile.TemporaryDirectory(prefix="xt-export-") as work:
        work = Path(work)
        pieces = []
        covered = start
        for segment in segments:
            begin = max(segment["start"], covered)
            stop = min(segment["end"], end)
            if stop - begin < 0.08:
                continue
            path = Path(segment["path"])
            if not path.is_file():
                raise ValueError("录像文件不可读，请重新连接存储磁盘")
            piece = f"{len(pieces):06d}.mp4"
            probe = ffmpeg_process([ffmpeg, "-v", "error", "-nostdin", "-i", str(path), "-map", "0:a:0",
                                    "-frames:a", "1", "-f", "null", "-"],
                                   stdout=subprocess.DEVNULL, show_console=show_console)
            try:
                has_audio = probe.wait(timeout=15) == 0
            finally:
                stop_process(probe)
            command = [ffmpeg, "-v", "error", "-nostdin", "-ss", str(begin - segment["start"]), "-i", str(path)]
            if not has_audio:
                command += ["-f", "lavfi", "-i", "anullsrc=r=24000:cl=mono"]
            command += ["-t", str(stop - begin), "-map", "0:v:0", "-map", "0:a:0" if has_audio else "1:a:0",
                       "-c:a", "aac", "-ac", "1", "-ar", "24000", "-af", "apad",
                       "-vf", "fps=20,scale=1280:720:force_original_aspect_ratio=decrease:force_divisible_by=2,"
                              "pad=1280:720:(ow-iw)/2:(oh-ih)/2,setsar=1",
                       "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", piece]
            proc = ffmpeg_process(command, cwd=work, stdout=subprocess.DEVNULL, show_console=show_console)
            try:
                if proc.wait(timeout=120) != 0:
                    raise ValueError("片段处理失败，请检查源录像和磁盘空间")
            except subprocess.TimeoutExpired as exc:
                raise ValueError("片段处理超时") from exc
            finally:
                stop_process(proc)
            if not (work / piece).is_file():
                continue
            pieces.append(piece)
            covered = stop
        if not pieces:
            raise ValueError("时间范围过短，未找到可以导出的帧")
        (work / "clips.txt").write_text("".join(f"file '{name}'\n" for name in pieces), encoding="ascii")
        command = [ffmpeg, "-v", "error", "-nostdin", "-f", "concat", "-i", "clips.txt", "-c", "copy",
                   "-movflags", "+faststart", "-f", "mp4", str(temp_output)]
        proc = ffmpeg_process(command, cwd=work, stdout=subprocess.DEVNULL, show_console=show_console)
        try:
            if proc.wait(timeout=240) != 0:
                raise ValueError("无法写入导出文件，请检查目标磁盘")
            temp_output.replace(output)
        finally:
            stop_process(proc)
            temp_output.unlink(missing_ok=True)
    return output


class MediaPaths:
    def __init__(self, site, open_ticket):
        self.site, self.open_ticket = site, open_ticket
        self.lock = threading.Lock()
        self.backup = set()
        self.listeners = {}

    def failed(self, key, backup):
        with self.lock:
            if backup:
                self.backup.discard(key)
            else:
                self.backup.add(key)

    def uri(self, camera, uri):
        channel = camera.get("media_channel")
        if not channel:
            return uri
        key = camera["id"]
        with self.lock:
            if key not in self.backup:
                return uri
            listener = self.listeners.get(channel)
            if listener is None:
                listener = self.listeners[channel] = Listener(self.site, lambda: self.open_ticket(channel))
            return urlsplit(uri)._replace(netloc=f"127.0.0.1:{listener.port}").geturl()

    def close(self):
        with self.lock:
            for listener in self.listeners.values():
                listener.close()
            self.listeners.clear()
            self.backup.clear()


def site_camera_ip(address, route):
    lan = IPv4Network(route["lan"])
    target = IPv4Network(route["target"])
    ip = IPv4Address(address)
    if ip not in lan or lan.prefixlen != target.prefixlen:
        raise ValueError("摄像机不在已下发的现场网段")
    return str(target.network_address + (int(ip) - int(lan.network_address)))


class MonitorCore:
    def __init__(self, data, ffmpeg, site, *, show_console=True, camera_time=False):
        self.ffmpeg = ffmpeg
        self.site = site
        self.show_console = show_console
        self.camera_time = camera_time
        self.token = None
        self.devices = {}
        self.store = Store(data)
        self.exports = threading.BoundedSemaphore(1)
        self.jobs = {}
        self.lock = threading.Lock()
        self.stopping = threading.Event()
        self.store.media_paths = MediaPaths(site, lambda channel:
                                     self.cloud("/api/monitor/channel/open", {"channel": channel})["ticket"])
        self.recorder = Recorder(self.store, ffmpeg, show_console=show_console, camera_time=camera_time)
        self.recorder.start()

    def cloud(self, path, body=None, *, bearer=None):
        token = self.token if bearer is None else bearer
        headers = {"Accept": "application/json", "User-Agent": "XTMonitor/1.0.13"}
        if token:
            headers["Authorization"] = f"Bearer {token}"
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        req = request.Request(self.site + path, data, headers)
        opener = request.build_opener(NoRedirect())
        try:
            with opener.open(req, timeout=12) as response:
                answer = json.loads(response.read(512 * 1024))
        except HTTPError as exc:
            try:
                message = json.loads(exc.read(2048)).get("message")
            except (ValueError, AttributeError):
                message = None
            finally:
                exc.close()
            if exc.code == 401 and bearer is None and self.token == token:
                self.token = None
            if exc.code == 404 and path.startswith("/api/monitor/") and not message:
                raise ValueError("站点尚未启用 XT 监控代搜接口") from None
            raise ValueError(message or f"XT 站点请求失败（HTTP {exc.code}）") from None
        except (URLError, OSError, ValueError):
            raise ValueError("无法连接 XT 站点，请检查网络") from None
        if not isinstance(answer, dict) or not answer.get("ok"):
            raise ValueError("XT 站点返回了无效响应")
        return answer["data"]

    def use_token(self, token):
        with self.lock:
            if token is None:
                self.store.media_paths.close()
            self.token = token
            self.devices.clear()

    def found(self, router=None, network=None):
        token = self.token
        job, route = None, None
        if router is None:
            results = discover_lan()
            source = "本机网络"
        else:
            if not token:
                raise ValueError("请先登录 XT 账号")
            if type(router) is not int or router < 1:
                raise ValueError("请选择现场路由器")
            request = {"router_id": router}
            if network is not None:
                connected = connected_xt_networks()
                if connected is not None and network not in connected:
                    raise ValueError("本机已断开该 XT 网络，请重新连接后搜索")
                request["network_id"] = network
            job = self.cloud("/api/monitor/discover", request)["job"]
            deadline = time.monotonic() + 28
            while time.monotonic() < deadline:
                data = self.cloud("/api/monitor/discover", {**request, "job": job})
                if "devices" in data:
                    results = data["devices"]
                    route = data.get("route")
                    if results and data.get("channel_expected") and not route:
                        raise ValueError("现场路由尚未发布，请在路由器显示同步完成后重新代搜")
                    break
                time.sleep(1)
            else:
                raise ValueError("路由器没有返回发现结果，请检查插件连接后重试")
            source = f"现场路由器 #{router}"
        clean = []
        with self.lock:
            if router is not None and self.token != token:
                raise ValueError("XT 登录已变化，请重新搜索")
            now = time.monotonic()
            self.devices = {key: value for key, value in self.devices.items() if value[0] > now}
            for value in results[:64]:
                try:
                    camera = trusted_camera(value)
                except (KeyError, TypeError, ValueError):
                    continue
                key = secrets.token_urlsafe(18)
                self.devices[key] = (now + 900, camera, router, network, job, route)
                clean.append({"key": key, "name": camera["name"], "ip": camera["reply_ip"], "source": source})
        return clean

    def add_camera(self, body):
        with self.lock:
            found = self.devices.get(body["key"])
        if not found or found[0] < time.monotonic():
            raise ValueError("搜索结果已过期，请重新搜索")
        _, camera, router, network, job, route = found
        if router is not None and not self.token:
            raise ValueError("请重新登录 XT 账号并搜索")
        user, password = body["user"], body["password"]
        if any(not isinstance(value, str) or not value or len(value) > 256 or any(ord(c) < 32 for c in value)
               for value in (user, password)):
            raise ValueError("请填写摄像机 ONVIF 账号和密码")
        physical_ip = camera["reply_ip"]
        ip = site_camera_ip(physical_ip, route) if route else physical_ip
        if route and WINDOWS:
            selected = windows_route(ip)
            expected = f"[{network}]"
            if expected not in (selected.get("interface") or "").lower() or selected.get("next_hop") != route["gateway"]:
                raise ValueError("电脑尚未应用该现场路由，请稍后重试或重新连接 XT 网络")
        error = ValueError("摄像机没有可用的 ONVIF 视频配置")
        for endpoint in camera["services"][:3]:
            try:
                if route:
                    endpoint = camera_url(endpoint, ip, pin=True)
                uri, encoding = Camera(endpoint, ip, user, password).stream(body.get("substream", True))
                break
            except ValueError as exc:
                error = exc
        else:
            raise error
        source = camera["id"] or f"{router or 'local'}:{endpoint}"
        channel = ""
        if route:
            result = self.cloud("/api/monitor/channel/bind",
                                {"network_id": network, "router_id": router, "job": job,
                                 "address": physical_ip, "port": urlsplit(uri).port or 554})
            channel = result["channel"]
            if not isinstance(channel, str) or not re.fullmatch(r"[a-f0-9]{32}", channel):
                raise ValueError("站点没有返回有效的摄像机备用通道")
            source = f"xt:{network}:{router}:{camera['id'] or physical_ip}"
        return self.store.add(source, camera["name"] or ip, ip, endpoint, uri, encoding, user, password, channel)

    def start_export(self, body, *, camera_time=None):
        camera = self.store.get_camera(body["id"])
        start, end = float(body["start"]), float(body["end"])
        if not end > start or end - start > 3600:
            raise ValueError("请选择有效的时间段，单次最多导出 1 小时")
        destination = str(storage_path(body["path"]))
        if not self.exports.acquire(blocking=False):
            raise ValueError("已有片段正在导出")
        key = secrets.token_urlsafe(18)
        self.jobs = {key: {"pending": True}}

        def run():
            try:
                path = export_clip(self.ffmpeg, self.store, camera["id"], start, end, destination,
                                   show_console=self.show_console,
                                   camera_time=self.camera_time if camera_time is None else camera_time)
                self.jobs[key] = {"path": str(path)}
            except ValueError as exc:
                self.jobs[key] = {"error": str(exc)}
            except (OSError, subprocess.SubprocessError):
                self.jobs[key] = {"error": "导出失败，请检查磁盘和 FFmpeg"}
            finally:
                self.exports.release()

        threading.Thread(target=run, daemon=True).start()
        return key


class Monitor(ThreadingHTTPServer, MonitorCore):
    def __init__(self, address, data, ffmpeg, site):
        ThreadingHTTPServer.__init__(self, address, Handler)
        MonitorCore.__init__(self, data, ffmpeg, site)
        self.secret = secrets.token_urlsafe(32)
        self.previews = threading.BoundedSemaphore(3)
        self.picker = threading.BoundedSemaphore(1)
        self.discovery = threading.BoundedSemaphore(2)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def setup(self):
        self.request.settimeout(15)
        super().setup()

    def response_headers(self, status, kind, length=None, extra=None):
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
        if length is not None:
            self.send_header("Content-Length", str(length))
        for name, value in (extra or {}).items():
            self.send_header(name, value)
        self.end_headers()

    def json(self, data, status=200):
        raw = json.dumps(data, ensure_ascii=False).encode()
        self.response_headers(status, "application/json; charset=utf-8", len(raw))
        self.wfile.write(raw)

    def local_path(self):
        host = f"127.0.0.1:{self.server.server_port}"
        url = urlsplit(self.path)
        key, _, path = url.path.lstrip("/").partition("/")
        origin = self.headers.get("Origin")
        if (self.headers.get("Host") != host or (origin and origin != f"http://{host}")
                or not hmac.compare_digest(key.encode(), self.server.secret.encode())):
            raise FileNotFoundError
        return path, {name: values[0] for name, values in parse_qs(url.query, max_num_fields=8).items()}

    def dispatch(self, post=False):
        try:
            path, query = self.local_path()
            if not post and path in UI:
                name, mime = UI[path]
                raw = (ROOT / "web" / name).read_bytes()
                self.response_headers(200, mime, len(raw))
                self.wfile.write(raw)
                return
            if not post and path == "media":
                self.media(self.server.store.media(int(query["id"])))
                return
            if not post and path == "preview":
                self.preview(query["id"])
                return
            if post:
                if self.headers.get_content_type() != "application/json":
                    raise ValueError("请求格式错误")
                length = int(self.headers.get("Content-Length", 0))
                if not 0 < length <= 16384:
                    raise ValueError("请求过大或为空")
                body = json.loads(self.rfile.read(length))
                if not isinstance(body, dict):
                    raise ValueError("请求格式错误")
                data = self.action(path, body)
            else:
                data = self.info(path, query)
            self.json({"data": data})
        except FileNotFoundError:
            self.json({"error": "文件或页面不可用"}, 404)
        except (BrokenPipeError, ConnectionResetError, socket.timeout):
            pass
        except ValueError as exc:
            self.json({"error": str(exc)}, 400)
        except (KeyError, TypeError):
            self.json({"error": "请求参数无效"}, 400)
        except (OSError, subprocess.SubprocessError):
            self.json({"error": "本机操作失败，请检查目录、FFmpeg 或网络"}, 503)

    def info(self, path, query):
        server = self.server
        if path == "api/cameras":
            return [{"id": cam["id"], "name": cam["name"], "ip": cam["ip"], "disk": cam["disk"],
                     "manual": bool(cam["manual"]), "schedule": json.loads(cam["schedule"]),
                     "status": server.recorder.states.get(cam["id"], "待机")} for cam in server.store.cameras()]
        if path == "api/routers":
            return server.cloud("/api/monitor/routers") if server.token else []
        if path == "api/segments":
            key = server.store.get_camera(query["id"])["id"]
            start, end = date_bounds(query["date"])
            segments = server.store.segments(key, start, end)
            return {"start": start, "end": end,
                    "segments": [{k: row[k] for k in ("id", "start", "end")} for row in segments]}
        if path == "api/export":
            return server.jobs[query["job"]]
        raise FileNotFoundError

    def action(self, path, body):
        server = self.server
        if path == "api/login":
            data = server.cloud("/api/desktop/login", {"email": body["email"], "password": body["password"],
                                                        "product": "client", "device_name": "XT 监控"})
            server.use_token(data["token"])
            return {"ok": True}
        if path == "api/discover":
            if not server.discovery.acquire(blocking=False):
                raise ValueError("正在搜索，请稍等")
            try:
                return server.found(body.get("router"))
            finally:
                server.discovery.release()
        if path == "api/add":
            return {"id": server.add_camera(body)}
        if path == "api/settings":
            key = server.store.get_camera(body["id"])["id"]
            server.store.settings(key, body["disk"], body["manual"], body["schedule"])
            return {"saved": True}
        if path == "api/folder":
            if not server.picker.acquire(blocking=False):
                raise ValueError("目录选择窗口已经打开")
            try:
                return {"path": pick_folder()}
            finally:
                server.picker.release()
        if path == "api/export":
            return {"job": server.start_export(body)}
        if path == "api/shutdown":
            server.stopping.set()
            threading.Thread(target=server.shutdown, daemon=True).start()
            return {"ok": True}
        raise FileNotFoundError

    def media(self, path):
        with path.open("rb") as file:
            size = os.fstat(file.fileno()).st_size
            start, end = 0, size - 1
            span = self.headers.get("Range")
            if span:
                match = re.fullmatch(r"bytes=([0-9]{0,20})-([0-9]{0,20})", span)
                if match:
                    lo, hi = match.groups()
                    if lo:
                        start, end = int(lo), min(int(hi), end) if hi else end
                    elif hi:
                        start = max(0, size - int(hi))
                if not match or not (lo or hi) or not 0 <= start <= end:
                    self.response_headers(416, "video/mp4", 0, {"Content-Range": f"bytes */{size}"})
                    return
            extra = {"Accept-Ranges": "bytes"}
            if span:
                extra["Content-Range"] = f"bytes {start}-{end}/{size}"
            remaining = end - start + 1
            self.response_headers(206 if span else 200, "video/mp4", remaining, extra)
            file.seek(start)
            while remaining:
                block = file.read(min(remaining, 65536))
                if not block:
                    break
                self.wfile.write(block)
                remaining -= len(block)

    def preview(self, key):
        server = self.server
        if not server.previews.acquire(blocking=False):
            raise ValueError("同时最多打开 3 个预览，请关闭闲置页面")
        proc = None
        try:
            camera = server.store.get_camera(key)
            proc = ffmpeg_process([server.ffmpeg, "-hide_banner", "-v", "error", "-nostdin",
                                   *server.store.input_args(camera), "-map", "0:v:0", "-an",
                                   "-vf", "fps=8,scale=min(960\\,iw):-2", "-c:v", "mjpeg", "-threads", "1",
                                   "-q:v", "7", "-f", "mpjpeg", "-boundary_tag", "xtframe", "pipe:1"],
                                  stdout=subprocess.PIPE)
            first = proc.stdout.read1(65536)
            if not first:
                raise ValueError("摄像机预览连接失败")
            self.response_headers(200, "multipart/x-mixed-replace; boundary=xtframe")
            block = first
            while block and not server.stopping.is_set():
                self.wfile.write(block)
                block = proc.stdout.read1(65536)
        finally:
            if proc:
                stop_process(proc)
                proc.stdout.close()
            server.previews.release()

    def do_GET(self):
        self.dispatch()

    def do_POST(self):
        self.dispatch(post=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    default = Path(os.environ.get("LOCALAPPDATA", Path.home())) / "XTMonitor"
    parser.add_argument("--data", type=Path, default=default)
    parser.add_argument("--ffmpeg", default=os.environ.get("XT_MONITOR_FFMPEG") or
                        shutil.which("ffmpeg") or shutil.which("ffmpeg", path=str(ROOT)))
    parser.add_argument("--port", type=int, default=17882)
    parser.add_argument("--no-browser", action="store_true")
    args = parser.parse_args()
    if not args.ffmpeg:
        parser.error("找不到 FFmpeg。请使用随包的 ffmpeg.exe，或把 FFmpeg 的 bin 目录加入 PATH。")
    ffmpeg = str(Path(args.ffmpeg).resolve())
    args.data.mkdir(parents=True, exist_ok=True)
    try:
        server = Monitor(("127.0.0.1", args.port), args.data, ffmpeg, SITE)
    except OSError:
        parser.error("XT 监控可能已经运行，请使用现有窗口或关闭占用端口的程序。")
    url = f"http://127.0.0.1:{server.server_port}/{server.secret}/"
    print(f"XT 监控正在运行。本机入口 {url}", flush=True)
    if not args.no_browser:
        webbrowser.open(url)
    try:
        with server:
            server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.stopping.set()
        server.recorder.stop_event.set()
        server.recorder.join()
        server.store.media_paths.close()


if __name__ == "__main__":
    main()
