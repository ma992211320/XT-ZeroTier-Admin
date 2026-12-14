"""Bounded local incident history for RTSP recording and preview."""
from datetime import datetime
from ipaddress import IPv4Address
import json
from pathlib import Path
import socket
import subprocess
import sys
import threading
import time
from urllib.parse import urlsplit

MAX_LOG_BYTES = 128 * 1024
PROBE_INTERVAL = 30
WINDOWS = sys.platform == "win32"


def windows_route(address):
    if not WINDOWS:
        return {}
    script = f"""
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$routes = Find-NetRoute -RemoteIPAddress '{address}' -ErrorAction SilentlyContinue
$route = $routes | Where-Object {{ $_.DestinationPrefix }} | Select-Object -First 1
$source = $routes | Where-Object {{ $_.IPAddress }} | Select-Object -First 1
$service = Get-Service ZeroTierOneService -ErrorAction SilentlyContinue
$neighbor = $null
$gateway_ping = $null
if ($route.NextHop -and $route.NextHop -ne '0.0.0.0') {{
    $neighbor = Get-NetNeighbor -InterfaceIndex $route.InterfaceIndex -IPAddress $route.NextHop -ErrorAction SilentlyContinue |
        Select-Object -First 1
    $ping = New-Object System.Net.NetworkInformation.Ping
    try {{ $gateway_ping = [string]$ping.Send([string]$route.NextHop, 700).Status }}
    catch {{ $gateway_ping = 'Unavailable' }}
    finally {{ $ping.Dispose() }}
}}
[PSCustomObject]@{{interface=$route.InterfaceAlias; prefix=$route.DestinationPrefix; next_hop=$route.NextHop;
    source=$source.IPAddress; neighbor=[string]$neighbor.State; gateway_ping=$gateway_ping;
    zerotier=[string]$service.Status}} | ConvertTo-Json -Compress
"""
    try:
        result = subprocess.run(["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script],
                                capture_output=True, encoding="utf-8-sig", errors="replace", timeout=5,
                                creationflags=subprocess.CREATE_NO_WINDOW, check=True)
        return json.loads(result.stdout)
    except (OSError, ValueError, subprocess.SubprocessError):
        return {"route_error": "无法读取 Windows 路由或 ZeroTier 服务"}


def probe_rtsp(address, port):
    evidence = {"tcp": False, "rtsp_status": None}
    started = time.monotonic()
    try:
        with socket.create_connection((address, port), timeout=2) as connection:
            evidence.update(tcp=True, tcp_ms=round((time.monotonic() - started) * 1000))
            # No credentials or stream URL from the camera database are sent or logged.
            connection.sendall(f"OPTIONS rtsp://{address}:{port}/ RTSP/1.0\r\nCSeq: 1\r\n\r\n".encode("ascii"))
            with connection.makefile("rb") as response:
                status = response.readline(256).split()
            if len(status) >= 2 and status[0] == b"RTSP/1.0" and len(status[1]) == 3 and status[1].isdigit():
                evidence["rtsp_status"] = int(status[1])
    except OSError as error:
        evidence["socket_error"] = type(error).__name__
        evidence["socket_code"] = getattr(error, "winerror", None) or error.errno
    return evidence


def summary(route, rtsp):
    if not rtsp["tcp"]:
        if route.get("prefix") == "0.0.0.0/0":
            return "摄像机 TCP 不通，Windows 只选中默认路由"
        if route.get("gateway_ping") == "Success":
            return "网关能回应，摄像机 TCP 不通"
        return "摄像机 TCP 不通，尚未进入 RTSP 认证或取流"
    if rtsp["rtsp_status"] is None:
        return "TCP 已连通，RTSP 服务未返回状态"
    return "RTSP 服务有响应，具体取流结果见录像或预览事件"


class ConnectionDiagnostics:
    def __init__(self, store):
        self.store = store
        self.path = store.db.parent / "connection-diagnostics.jsonl"
        self.backup = self.path.with_suffix(".jsonl.1")
        self.lock = threading.Lock()
        self.slots = threading.BoundedSemaphore(3)
        self.last_probe = {}

    def event(self, key, origin, event, **details):
        data = {"time": datetime.now().astimezone().isoformat(timespec="seconds"), "camera": key,
                "origin": origin, "event": event, **details}
        line = json.dumps(data, ensure_ascii=False, separators=(",", ":")) + "\n"
        with self.lock:
            try:
                if self.path.is_file() and self.path.stat().st_size >= MAX_LOG_BYTES:
                    self.path.replace(self.backup)
                with self.path.open("a", encoding="utf-8") as file:
                    file.write(line)
            except OSError:
                pass

    def check(self, key, origin):
        camera = self.store.get_camera(key)
        address = str(IPv4Address(camera["ip"]))
        try:
            port = urlsplit(self.store.credentials(camera)[0]).port or 554
        except (OSError, ValueError):
            port = 554
        sampled_at = datetime.now().astimezone().isoformat(timespec="seconds")
        route = windows_route(address)
        rtsp = probe_rtsp(address, port)
        result = summary(route, rtsp)
        self.event(key, origin, "网络检测", sampled_at=sampled_at, address=address, port=port,
                   route=route, rtsp=rtsp, result=result)
        return result

    def schedule(self, key, origin):
        now = time.monotonic()
        with self.lock:
            if now - self.last_probe.get(key, -PROBE_INTERVAL) < PROBE_INTERVAL or not self.slots.acquire(blocking=False):
                return
            self.last_probe[key] = now

        def run():
            try:
                self.check(key, origin)
            except (OSError, ValueError):
                self.event(key, origin, "网络检测未完成")
            finally:
                self.slots.release()

        threading.Thread(target=run, daemon=True).start()

    def export(self, path):
        with self.lock:
            contents = "".join(file.read_text(encoding="utf-8") for file in (self.backup, self.path) if file.is_file())
        if not contents:
            raise ValueError("暂无诊断记录，可以先点击「检测网络」")
        Path(path).write_text(contents, encoding="utf-8")
