"""Persistent camera settings, recording jobs, and the local video index."""
import calendar
import csv
import ctypes
from datetime import date, datetime, time as wall_time, timedelta, timezone
import json
from pathlib import Path
import re
import shutil
import sqlite3
import subprocess
import sys
import threading
import time
import uuid
from contextlib import contextmanager
from ctypes import wintypes
from urllib.parse import urlsplit

from onvif import Camera, authenticated_rtsp
from recording_diagnostics import ConnectionDiagnostics

SEGMENT_SECONDS = 60
RECORDING_STALL_SECONDS = 50
MIN_FREE = 512 * 1024 * 1024
WINDOWS = sys.platform == "win32"


class Blob(ctypes.Structure):
    _fields_ = [("size", wintypes.DWORD), ("data", ctypes.POINTER(ctypes.c_byte))]


def protect(value, decrypt=False):
    if not WINDOWS:
        raise ValueError("此版本的摄像机凭据只能在 Windows 用户账户下保存")
    source = (ctypes.c_byte * len(value)).from_buffer_copy(value)
    original, result = Blob(len(value), source), Blob()
    api = ctypes.windll.crypt32
    if decrypt:
        success = api.CryptUnprotectData(ctypes.byref(original), None, None, None, None, 1, ctypes.byref(result))
    else:
        success = api.CryptProtectData(ctypes.byref(original), None, None, None, None, 1, ctypes.byref(result))
    if not success:
        raise ValueError("Windows 无法读取凭据，请使用添加摄像机时的 Windows 用户")
    try:
        return ctypes.string_at(result.data, result.size)
    finally:
        ctypes.windll.kernel32.LocalFree(ctypes.cast(result.data, ctypes.c_void_p))


def active_schedule(schedule, now):
    days = schedule.get("days", [])
    if not days:
        return False
    start, end = schedule["start"], schedule["end"]
    current = now.strftime("%H:%M")
    today, yesterday = now.weekday(), (now.weekday() - 1) % 7
    if start == end:
        return today in days
    if start < end:
        return today in days and start <= current < end
    return (today in days and current >= start) or (yesterday in days and current < end)


def validate_schedule(value):
    if not isinstance(value, dict):
        raise ValueError("录像计划无效")
    days = value.get("days")
    start, end = value.get("start"), value.get("end")
    if (not isinstance(days, list) or any(type(day) is not int or not 0 <= day <= 6 for day in days)
            or any(not isinstance(s, str) or not re.fullmatch(r"(?:[01][0-9]|2[0-3]):[0-5][0-9]", s)
                   for s in (start, end))):
        raise ValueError("录像计划无效")
    return {"days": sorted(set(days)), "start": start, "end": end}


def date_bounds(day, *, camera_time=False):
    today = date.fromisoformat(day)
    zone = timezone.utc if camera_time else None
    return tuple(datetime.combine(d, wall_time(), tzinfo=zone).timestamp() for d in (today, today + timedelta(days=1)))


def camera_wall(epoch):
    return datetime.fromtimestamp(epoch, timezone.utc)


def storage_path(value):
    if not isinstance(value, str) or len(value) > 1024:
        raise ValueError("请选择本地磁盘上的目录")
    path = Path(value)
    if not path.is_absolute() or (WINDOWS and not re.fullmatch(r"[A-Za-z]:", path.drive)):
        raise ValueError("请选择本地磁盘上的目录")
    try:
        path = path.resolve(strict=True)
        if not path.is_dir() or (WINDOWS and not re.fullmatch(r"[A-Za-z]:", path.drive)):
            raise OSError
        return path
    except OSError:
        raise ValueError("目录不可用，请检查磁盘是否已连接") from None


def ffmpeg_process(command, *, show_console=True, stderr=subprocess.DEVNULL, **options):
    flags = subprocess.CREATE_NO_WINDOW if WINDOWS and not show_console else 0
    return subprocess.Popen(command, stderr=stderr, creationflags=flags, **options)


class StreamDiagnostics:
    # FFmpeg errors can contain authenticated URLs. Keep only these labels.
    CATEGORIES = (
        ("磁盘空间不足", (b"no space left on device", b"not enough space on the disk")),
        ("录像文件无法写入", (b"error opening output", b"error writing trailer", b"error writing header")),
        ("RTSP 认证失败", (b"401 unauthorized", b"403 forbidden")),
        ("RTSP 码流地址无效", (b"404 not found",)),
        ("网络不可达", (b"network is unreachable", b"no route to host", b"host is unreachable")),
        ("摄像机拒绝连接", (b"connection refused",)),
        ("RTSP 读取超时", (b"timed out", b"connection timeout", b"i/o timeout")),
        ("RTSP 连接中断", (b"connection reset", b"broken pipe", b"connection aborted")),
    )

    def __init__(self, pipe):
        self.reason = None
        self.thread = threading.Thread(target=self.read, args=(pipe,), daemon=True)
        self.thread.start()

    def read(self, pipe):
        priority = len(self.CATEGORIES)
        with pipe:
            for raw in iter(lambda: pipe.readline(4096), b""):
                line = raw.lower()
                for index, (reason, patterns) in enumerate(self.CATEGORIES[:priority]):
                    if any(pattern in line for pattern in patterns):
                        priority, self.reason = index, reason
                        break


class RecordingProgress:
    def __init__(self, pipe):
        self.last_write_at = time.monotonic()
        self.media_time = None
        self.reported = False
        threading.Thread(target=self.read, args=(pipe,), daemon=True).start()

    def read(self, pipe):
        with pipe:
            for line in iter(lambda: pipe.readline(256), b""):
                # The segment muxer reports output timestamps even with stream copy.
                if line.startswith(b"out_time_us="):
                    try:
                        timestamp = int(line[12:])
                    except ValueError:
                        continue
                    if self.media_time is None or timestamp > self.media_time:
                        self.last_write_at = time.monotonic()
                        self.media_time = timestamp


RECORDING_REASONS = {reason for reason, _ in StreamDiagnostics.CATEGORIES} | {
    "视频流中断", "录像长时间无数据", "磁盘剩余不足 512 MB，录像暂停",
    "目录不可用，请检查磁盘是否已连接", "请选择本地磁盘上的目录",
}
STREAM_INTERRUPTED = {
    "网络不可达", "摄像机拒绝连接", "RTSP 读取超时", "RTSP 连接中断",
    "视频流中断", "录像长时间无数据", "预览未收到视频",
}


def stop_process(proc):
    try:
        if proc.poll() is not None:
            return
        if proc.stdin:
            proc.stdin.write(b"q\n")
            proc.stdin.flush()
            proc.wait(timeout=4)
        else:
            proc.terminate()
            proc.wait(timeout=2)
    except (OSError, subprocess.TimeoutExpired):
        proc.kill()
        proc.wait()
    finally:
        if proc.stdin:
            try:
                proc.stdin.close()
            except OSError:
                pass


class Store:
    def __init__(self, directory, cipher=protect):
        self.db = directory / "monitor.sqlite3"
        self.cipher = cipher
        self.media_paths = None
        with self.connection() as con:
            con.executescript("""
                PRAGMA journal_mode=WAL;
                CREATE TABLE IF NOT EXISTS camera(
                    id TEXT PRIMARY KEY, source TEXT NOT NULL UNIQUE, name TEXT NOT NULL,
                    ip TEXT NOT NULL, endpoint TEXT NOT NULL,
                    encoding TEXT NOT NULL, secret BLOB NOT NULL, disk TEXT NOT NULL DEFAULT '',
                    manual INTEGER NOT NULL DEFAULT 0, schedule TEXT NOT NULL DEFAULT '{}'
                );
                CREATE TABLE IF NOT EXISTS attempt(
                    id TEXT PRIMARY KEY, camera TEXT NOT NULL, folder TEXT NOT NULL,
                    anchor REAL, cursor INTEGER NOT NULL DEFAULT 0,
                    next_number INTEGER NOT NULL DEFAULT 0, closed INTEGER NOT NULL DEFAULT 0,
                    file_prefix TEXT NOT NULL DEFAULT ''
                );
                CREATE TABLE IF NOT EXISTS segment(
                    id INTEGER PRIMARY KEY, camera TEXT NOT NULL, path TEXT NOT NULL UNIQUE,
                    start REAL NOT NULL, end REAL NOT NULL
                );
                CREATE INDEX IF NOT EXISTS segment_camera_start ON segment(camera,start);
                CREATE TABLE IF NOT EXISTS camera_clock(
                    camera TEXT PRIMARY KEY, current_offset REAL NOT NULL, legacy_offset REAL NOT NULL
                );
            """)
            for table in ("attempt", "segment"):
                if not any(row["name"] == "clock_offset" for row in con.execute(f"PRAGMA table_info({table})")):
                    con.execute(f"ALTER TABLE {table} ADD COLUMN clock_offset REAL")
            if not any(row["name"] == "file_prefix" for row in con.execute("PRAGMA table_info(attempt)")):
                con.execute("ALTER TABLE attempt ADD COLUMN file_prefix TEXT NOT NULL DEFAULT ''")
            con.execute("""CREATE INDEX IF NOT EXISTS segment_camera_wall
                           ON segment(camera,start+clock_offset) WHERE clock_offset IS NOT NULL""")
            columns = {row["name"] for row in con.execute("PRAGMA table_info(camera)")}
            if "nickname" not in columns:
                con.execute("ALTER TABLE camera ADD COLUMN nickname TEXT NOT NULL DEFAULT ''")
            if "media_channel" not in columns:
                con.execute("ALTER TABLE camera ADD COLUMN media_channel TEXT NOT NULL DEFAULT ''")

    @contextmanager
    def connection(self):
        con = sqlite3.connect(self.db, timeout=10)
        con.row_factory = sqlite3.Row
        try:
            with con:
                yield con
        finally:
            con.close()

    def cameras(self):
        with self.connection() as con:
            return [dict(row) for row in con.execute("""
                SELECT camera.*,camera_clock.current_offset AS clock_offset
                FROM camera LEFT JOIN camera_clock ON camera_clock.camera=camera.id ORDER BY name,id
            """)]

    def clock(self, key):
        with self.connection() as con:
            return con.execute("SELECT current_offset,legacy_offset FROM camera_clock WHERE camera=?", (key,)).fetchone()

    def sample_clock(self, camera):
        _, username, password = self.credentials(camera)
        offset = Camera(camera["endpoint"], camera["ip"], username, password).sample_clock()
        with self.connection() as con:
            con.execute("""
                INSERT INTO camera_clock(camera,current_offset,legacy_offset)
                SELECT id,?,? FROM camera WHERE id=? AND endpoint=? AND secret=?
                ON CONFLICT(camera) DO UPDATE SET current_offset=excluded.current_offset
            """, (offset, offset, camera["id"], camera["endpoint"], camera["secret"]))

    def get_camera(self, key):
        with self.connection() as con:
            row = con.execute("SELECT * FROM camera WHERE id=?", (key,)).fetchone()
        if row is None:
            raise ValueError("摄像机不存在")
        return dict(row)

    def add(self, source, name, ip, endpoint, uri, encoding, username, password, media_channel=""):
        secret = self.cipher(json.dumps([uri, username, password]).encode("utf-8"))
        with self.connection() as con:
            row = con.execute("""
                INSERT INTO camera(id,source,name,ip,endpoint,encoding,secret,media_channel)
                VALUES(?,?,?,?,?,?,?,?)
                ON CONFLICT(source) DO UPDATE SET name=excluded.name,ip=excluded.ip,
                    endpoint=excluded.endpoint,
                    encoding=excluded.encoding,secret=excluded.secret,media_channel=excluded.media_channel
                RETURNING id
            """, (uuid.uuid4().hex, source, name, ip, endpoint, encoding, secret, media_channel)).fetchone()
        return row["id"]

    def settings(self, key, disk, manual, schedule):
        if type(manual) is not bool:
            raise ValueError("录像开关无效")
        existing = self.get_camera(key)
        if disk and disk != existing["disk"]:
            disk = str(storage_path(disk))
        schedule = validate_schedule(schedule)
        if (manual or schedule["days"]) and not disk:
            raise ValueError("请先选择录像存储目录")
        with self.connection() as con:
            con.execute("UPDATE camera SET disk=?,manual=?,schedule=? WHERE id=?",
                        (disk, bool(manual), json.dumps(schedule), key))

    def rename(self, key, name):
        name = name.strip()
        if len(name) > 60 or any(not char.isprintable() for char in name):
            raise ValueError("名称最多 60 个字符")
        with self.connection() as con:
            con.execute("UPDATE camera SET nickname=? WHERE id=?", (name, key))

    def credentials(self, camera):
        return json.loads(self.cipher(camera["secret"], decrypt=True))

    def input_args(self, camera):
        uri, username, password = self.credentials(camera)
        if self.media_paths is not None:
            uri = self.media_paths.uri(camera, uri)
        timeout = "40000000" if urlsplit(uri).hostname == "127.0.0.1" else "12000000"
        return ["-rtsp_transport", "tcp", "-timeout", timeout,
                "-i", authenticated_rtsp(uri, username, password)]

    @staticmethod
    def backup_input(inputs):
        return urlsplit(inputs[-1]).hostname == "127.0.0.1"

    def stream_failed(self, camera, reason, backup=False):
        if self.media_paths is not None and camera.get("media_channel") and reason in STREAM_INTERRUPTED:
            self.media_paths.failed(camera["id"], backup)

    def recording_index(self, attempt_id):
        return self.db.parent / "recording-index" / (attempt_id + ".csv")

    def attempt(self, key, folder, attempt_id, clock_offset=None, file_prefix=""):
        with self.connection() as con:
            con.execute("INSERT INTO attempt(id,camera,folder,clock_offset,file_prefix) VALUES(?,?,?,?,?)",
                        (attempt_id, key, str(folder), clock_offset, file_prefix))

    def index(self, attempt_id, close=False):
        with self.connection() as con:
            attempt = con.execute("SELECT * FROM attempt WHERE id=? AND closed=0", (attempt_id,)).fetchone()
            if attempt is None:
                return
            folder = Path(attempt["folder"])
            if not folder.is_dir():
                return attempt["next_number"]
            prefix = attempt["file_prefix"]
            index = self.recording_index(attempt_id) if prefix else folder / "index.csv"
            cursor = attempt["cursor"]
            entries = []
            try:
                with index.open("rb") as file:
                    file.seek(cursor)
                    while line := file.readline(1024):
                        if not line.endswith(b"\n"):
                            break
                        row = next(csv.reader([line.decode("ascii")]))
                        cursor = file.tell()
                        if len(row) == 3:
                            entries.append(row)
            except (OSError, UnicodeError, csv.Error):
                pass
            anchor = attempt["anchor"]
            next_number = attempt["next_number"]
            name_pattern = re.compile(re.escape(prefix) + r"([0-9]{6,})\.mp4")
            for name, start, end in entries:
                number = name_pattern.fullmatch(name)
                if number is None:
                    continue
                path = folder / name
                try:
                    start, end = float(start), float(end)
                    if not 0 <= start < end < 86400 * 32:
                        continue
                    stat = path.stat()
                    if stat.st_size == 0:
                        continue
                except (OSError, ValueError):
                    continue
                if anchor is None:
                    anchor = stat.st_mtime - end
                    con.execute("UPDATE attempt SET anchor=? WHERE id=?", (anchor, attempt_id))
                con.execute("INSERT OR IGNORE INTO segment(camera,path,start,end,clock_offset) VALUES(?,?,?,?,?)",
                            (attempt["camera"], str(path), anchor + start, anchor + end, attempt["clock_offset"]))
                next_number = int(number[1]) + 1
            if cursor != attempt["cursor"]:
                con.execute("UPDATE attempt SET cursor=?,next_number=? WHERE id=?", (cursor, next_number, attempt_id))
            closed = close and folder.is_dir()
            if closed:
                con.execute("UPDATE attempt SET closed=1 WHERE id=?", (attempt_id,))
        if closed and prefix:
            try:
                index.unlink(missing_ok=True)
            except OSError:
                pass
        return next_number

    def recover(self, active=()):
        with self.connection() as con:
            keys = [row["id"] for row in con.execute("SELECT id FROM attempt WHERE closed=0")]
        for key in keys:
            if key not in active:
                self.index(key, close=True)

    def segments(self, key, start, end, *, camera_time=False):
        if camera_time:
            legacy = self.legacy_clock_offset(key)
            with self.connection() as con:
                return [dict(row) for row in con.execute("""
                    SELECT id,path,start+clock_offset AS start,end+clock_offset AS end FROM segment
                    WHERE camera=? AND clock_offset IS NOT NULL AND start+clock_offset<? AND end+clock_offset>?
                    UNION ALL
                    SELECT id,path,start+?,end+? FROM segment
                    WHERE camera=? AND clock_offset IS NULL AND start<? AND end>?
                    ORDER BY start,id
                """, (key, end, start, legacy, legacy, key, end - legacy, start - legacy))]
        with self.connection() as con:
            return [dict(row) for row in con.execute(
                "SELECT id,path,start,end FROM segment WHERE camera=? AND end>? AND start<? ORDER BY start,id",
                (key, start, end))]

    def legacy_clock_offset(self, key):
        clock = self.clock(key)
        # Old recordings preserve their capture epochs and use the first measured offset.
        return clock["legacy_offset"] if clock else datetime.now().astimezone().utcoffset().total_seconds()

    def recorded_days(self, key, year, month):
        start = datetime(year, month, 1, tzinfo=timezone.utc).timestamp()
        length = calendar.monthrange(year, month)[1]
        legacy = self.legacy_clock_offset(key)
        with self.connection() as con:
            available = set()
            for day in range(1, length + 1):
                day_start = start + (day - 1) * 86400
                day_end = day_start + 86400
                found = con.execute("""
                    SELECT EXISTS (
                        SELECT 1 FROM segment WHERE camera=? AND clock_offset IS NOT NULL
                        AND start+clock_offset<? AND end+clock_offset>?
                    ) OR EXISTS (
                        SELECT 1 FROM segment WHERE camera=? AND clock_offset IS NULL AND start<? AND end>?
                    )
                """, (key, day_end, day_start, key, day_end - legacy, day_start - legacy)).fetchone()
                if found[0]:
                    available.add(day)
            return available

    def media(self, segment_id):
        with self.connection() as con:
            row = con.execute("SELECT path FROM segment WHERE id=?", (segment_id,)).fetchone()
        if row is None:
            raise FileNotFoundError
        return Path(row["path"])

    def latest_recording_folder(self, key):
        with self.connection() as con:
            row = con.execute("SELECT path FROM segment WHERE camera=? ORDER BY start DESC,id DESC LIMIT 1",
                              (key,)).fetchone()
        return Path(row["path"]).parent if row else None


class Recorder(threading.Thread):
    def __init__(self, store, ffmpeg, *, show_console=True, camera_time=False):
        super().__init__(daemon=True)
        self.store, self.ffmpeg = store, ffmpeg
        self.show_console = show_console
        self.camera_time = camera_time
        self.stop_event = threading.Event()
        self.states = {}
        self.jobs = {}
        self.retry = {}
        self.last_failure = {}
        self.clock_workers = {}
        self.clock_next = {}
        self.job_offsets = {}
        self.diagnostics = ConnectionDiagnostics(store)

    def request_clock(self, camera, now):
        key = camera["id"]
        if key in self.clock_workers or len(self.clock_workers) >= 4 or now < self.clock_next.get(key, 0):
            return

        def sample():
            try:
                self.store.sample_clock(camera)
            except (OSError, ValueError, sqlite3.Error):
                pass

        self.clock_next[key] = now + (30 if camera["clock_offset"] is None else 120)
        worker = threading.Thread(target=sample, daemon=True)
        self.clock_workers[key] = worker
        worker.start()

    def stop_job(self, key):
        proc, attempt_id, *_ = self.jobs.pop(key)
        self.job_offsets.pop(key, None)
        stop_process(proc)
        self.store.index(attempt_id, close=True)

    def start_job(self, camera, signature, offset=None):
        key = camera["id"]
        disk = storage_path(camera["disk"])
        if shutil.disk_usage(disk).free < MIN_FREE:
            raise ValueError("磁盘剩余不足 512 MB，录像暂停")
        attempt = uuid.uuid4().hex
        name = re.sub(r'[<>:"/\\|?*\x00-\x1f]', "_", camera["nickname"] or camera["name"])
        folder = disk / "XT-Recordings" / f"{name[:32].strip(' .') or '摄像机'} [{key[:8]}]"
        folder.mkdir(parents=True, exist_ok=True)
        wall = camera_wall(time.time() + offset) if offset is not None else datetime.now()
        prefix = f"{wall:%Y-%m-%d_%H-%M-%S}_{attempt[:8]}_"
        index = self.store.recording_index(attempt)
        index.parent.mkdir(parents=True, exist_ok=True)
        self.store.attempt(key, folder, attempt, offset, file_prefix=prefix)
        inputs = self.store.input_args(camera)
        command = [self.ffmpeg, "-hide_banner", "-loglevel", "error", "-stats_period", "2", "-progress", "pipe:1",
                   *inputs, "-map", "0:v:0"]
        if camera["encoding"] in ("h264", "avc"):
            command += ["-c:v", "copy"]
        else:
            command += ["-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
                        "-force_key_frames", f"expr:gte(t,n_forced*{SEGMENT_SECONDS})"]
        command += ["-map", "0:a:0?", "-c:a", "aac", "-ac", "1", "-ar", "24000",
                    "-sn", "-dn", "-f", "segment", "-segment_time", str(SEGMENT_SECONDS),
                    "-reset_timestamps", "1", "-segment_list", str(index), "-segment_list_type", "csv",
                    "-segment_format_options", "movflags=+faststart", prefix + "%06d.mp4"]
        proc = ffmpeg_process(command, cwd=folder, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE,
                              show_console=self.show_console)
        diagnostics = StreamDiagnostics(proc.stderr)
        diagnostics.backup = self.store.backup_input(inputs)
        progress = RecordingProgress(proc.stdout)
        self.jobs[key] = (proc, attempt, signature, folder, diagnostics, progress)
        self.job_offsets[key] = offset
        reason = self.last_failure.get(key)
        self.states[key] = f"录像重连中 · {reason}" if reason else "正在连接，首段录像完成后可回放"

    def tick(self):
        self.clock_workers = {key: worker for key, worker in self.clock_workers.items() if worker.is_alive()}
        wall, monotonic = time.time(), time.monotonic()
        for camera in self.store.cameras():
            key = camera["id"]
            schedule = json.loads(camera["schedule"])
            offset = camera["clock_offset"] if self.camera_time else None
            if self.camera_time:
                self.request_clock(camera, monotonic)
                scheduled = offset is not None and active_schedule(schedule, camera_wall(wall + offset))
            else:
                scheduled = active_schedule(schedule, datetime.fromtimestamp(wall))
            wanted = camera["manual"] or scheduled
            signature = tuple(camera[field] for field in ("disk", "encoding", "secret"))
            old_offset = self.job_offsets.get(key)
            clock_changed = offset is not None and (old_offset is None or abs(old_offset - offset) >= 5)
            if key in self.jobs and (not wanted or self.jobs[key][2] != signature or clock_changed):
                reason = ("录像计划结束或已关闭" if not wanted else
                          "录像设置变更" if self.jobs[key][2] != signature else "摄像机时间校准")
                self.diagnostics.event(key, "录像", "正常停止", reason=reason, address=camera["ip"])
                self.stop_job(key)
                self.retry.pop(key, None)
            if not wanted:
                waiting = self.camera_time and offset is None and schedule.get("days")
                self.states[key] = "等待摄像机时间 · 定时录像" if waiting else "待机"
                self.retry.pop(key, None)
                self.last_failure.pop(key, None)
                continue
            try:
                if key in self.jobs:
                    proc, attempt, _, folder, diagnostics, progress = self.jobs[key]
                    if shutil.disk_usage(folder).free < MIN_FREE:
                        raise ValueError("磁盘剩余不足 512 MB，录像暂停")
                    self.store.index(attempt)
                    if proc.poll() is not None:
                        diagnostics.thread.join(timeout=0.1)
                        raise ValueError(diagnostics.reason or "视频流中断")
                    if time.monotonic() - progress.last_write_at > RECORDING_STALL_SECONDS:
                        raise ValueError("录像长时间无数据")
                    if progress.media_time is not None:
                        if not progress.reported:
                            self.diagnostics.event(key, "录像", "已开始写入", address=camera["ip"],
                                                   path="备用通道" if diagnostics.backup else "直连")
                            progress.reported = True
                        status = "定时录像中" if scheduled and not camera["manual"] else "录像中"
                        if diagnostics.backup:
                            status += " · 备用通道"
                        self.states[key] = status + " · 待校准" if self.camera_time and offset is None else status
                elif time.monotonic() >= self.retry.get(key, 0):
                    self.start_job(camera, signature, offset)
            except (OSError, ValueError) as exc:
                reason = str(exc) if isinstance(exc, ValueError) else "磁盘或录像进程不可用"
                job = self.jobs.get(key)
                if job:
                    self.store.stream_failed(camera, reason, job[4].backup)
                self.diagnostics.event(key, "录像", "中断", address=camera["ip"],
                                       reason=reason if reason in RECORDING_REASONS else "录像进程不可用",
                                       path="备用通道" if job and job[4].backup else "直连",
                                       ffmpeg_exit=job[0].poll() if job else None)
                self.diagnostics.schedule(key, "录像")
                if job:
                    self.stop_job(key)
                self.last_failure[key] = reason
                self.states[key] = f"录像重连中 · {reason}"
                self.retry[key] = time.monotonic() + 5

    def run(self):
        try:
            self.store.recover()
            recover_at = time.monotonic() + 30
            while not self.stop_event.is_set():
                try:
                    self.tick()
                    if time.monotonic() >= recover_at:
                        self.store.recover({job[1] for job in self.jobs.values()})
                        recover_at = time.monotonic() + 30
                except (OSError, sqlite3.Error):
                    self.stop_event.wait(1)
                self.stop_event.wait(1)
        finally:
            for key in list(self.jobs):
                self.diagnostics.event(key, "录像", "正常停止", reason="监控助手已退出")
                self.stop_job(key)
