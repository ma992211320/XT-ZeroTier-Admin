"""Native Windows interface for XT Monitor."""
import calendar
import ctypes
from datetime import date, datetime, timedelta
from http.client import HTTPConnection, HTTPException
import json
import os
from pathlib import Path
from queue import Empty, Queue
import sqlite3
import threading
import time
import tkinter as tk
from tkinter import filedialog, messagebox, ttk
from urllib.parse import urlsplit
import webbrowser

from account import Account
from launch import ffmpeg as locate_ffmpeg
from monitor import MonitorCore, SITE, connected_xt_networks
from multi_video import Archive, GRID_SHAPES, VideoGrid, merge_ranges, snap_position
from native_audio import AudioPlayer, audio_command
from native_video import FPS, HEIGHT, PPM, REVERSE_SECONDS, WIDTH, FrameReader, decode_command
from onvif import Camera
from onvif_discovery import camera_ip
from recorder import WINDOWS, camera_wall, date_bounds
from win_process import UpgradeEvent, WindowCaption, dark_caption, tie_children_to_app

VERSION = "1.0.13"
BG, PANEL, EDGE, TEXT, MUTED, ACCENT = "#202328", "#282d34", "#39414c", "#e0e9f4", "#9aa9bb", "#47b5ff"
CHROME, FIELD = "#1c1f24", "#242b34"
RATES = {"1×": 1, "2×": 2, "4×": 4, "8×": 8, "2× 倒放": -2, "4× 倒放": -4}
PTZ_KEYS = {"w": "上", "a": "左", "s": "下", "d": "右", "up": "上", "left": "左", "down": "下", "right": "右"}
# Windows Tk uses Mod1 (0x8) for Num Lock and a separate bit for Alt.
PTZ_SHORTCUT_MODIFIERS = (0x4 | 0x20000) if WINDOWS else (0x4 | 0x8 | 0x80 | 0x20000)


def legacy_running():
    """The original build keeps recording even after its browser tab closes."""
    connection = HTTPConnection("127.0.0.1", 17882, timeout=0.4)
    try:
        connection.request("GET", "/")
        response = connection.getresponse()
        return response.status == 404 and json.loads(response.read(1024)).get("error") == "文件或页面不可用"
    except (OSError, HTTPException, ValueError, AttributeError):
        return False
    finally:
        connection.close()


def device_label(camera):
    return (camera["nickname"] or camera["name"]) + " · " + camera["ip"]


class Desktop:
    def __init__(self, root, directory, *, core=None, upgrade_event=None):
        self.root, self.directory = root, directory
        self.core = core
        self.upgrade_event = upgrade_event
        self.caption = None
        self.account = Account(core, directory) if core else None
        self.tasks = Queue()
        self.account_busy = False
        self.cameras = []
        self.current = None
        self.layout_count = 1
        self.grid_archives = {}
        self.grid_ranges = []
        self.grid_offset = None
        self.grid_reference = ""
        self.grid_started = None
        self.grid_origin = None
        self.grid_audio_reader = None
        self.clock_ready = False
        self.reader = None
        self.preview_retries = {}
        self.sound_on = False
        self.audio = None
        self.audio_inputs = None
        self.audio_tried = False
        self.audio_rate = 1
        self.ptz = {}
        self.ptz_pending = set()
        self.ptz_busy = False
        self.ptz_key = None
        self.photo = None
        self.mode = "live"
        self.playing = False
        self.segments = []
        self.segment = None
        self.bounds = None
        self.cursor = None
        self.decode_start = 0
        self.decode_end = 0
        self.frames = 0
        self.deadline = 0
        self.dragging = False
        self.closing = False
        self.closed = False
        self.discovery_panel = None
        self.calendar_panel = None
        self.export_job = None
        self.export_open = False
        self.export_range = None
        self.export_drag = None
        self.timeline_focus = None
        self.build()
        if core:
            self.ready(core)
        else:
            self.async_task(self.prepare, self.ready, self.start_failed)
        root.after(30, self.poll)
        root.after(1000, self.refresh_status)

    def build(self):
        root = self.root
        root.title("XT 监控助手")
        root.geometry("1140x750")
        root.minsize(975, 670)
        root.configure(bg=BG)
        icon = Path(__file__).with_name("monitor.ico")
        if WINDOWS and icon.is_file():
            root.iconbitmap(default=str(icon))
        root.protocol("WM_DELETE_WINDOW", self.close)
        root.bind("<Button-1>", self.dismiss_calendar, add="+")
        root.bind("<Escape>", self.dismiss_panel, add="+")
        root.bind("<KeyPress>", self.keyboard_ptz, add="+")
        style = ttk.Style(root)
        style.theme_use("clam")
        style.configure(".", font=("Microsoft YaHei UI", 10), background=PANEL, foreground=TEXT,
                        bordercolor=EDGE, lightcolor=PANEL, darkcolor=PANEL, fieldbackground=FIELD)
        style.configure("TButton", background="#303842", bordercolor="#46515f", padding=(10, 5))
        style.map("TButton", background=[("active", "#3b4857")], foreground=[("disabled", MUTED)])
        style.configure("Accent.TButton", background=ACCENT, bordercolor=ACCENT, foreground="#102638")
        style.map("Accent.TButton", background=[("active", "#71c7ff")])
        style.configure("Nav.TButton", background=PANEL, bordercolor=PANEL, foreground=MUTED)
        style.configure("Caption.TButton", font=("Segoe UI", 11), background=CHROME, bordercolor=CHROME,
                        lightcolor=CHROME, darkcolor=CHROME, padding=(5, 3))
        style.map("Caption.TButton", background=[("active", "#344354")])
        style.map("Close.Caption.TButton", background=[("active", "#bc2939")])
        style.map("Nav.TButton", background=[("active", "#303944")])
        style.configure("Selected.Nav.TButton", background="#28455d", bordercolor="#28455d", foreground="#a3d9ff")
        style.map("Selected.Nav.TButton", background=[("active", "#344c63")])
        style.configure("Calendar.TButton", padding=(4, 3))
        style.configure("CalendarRecorded.TButton", background="#28455d", foreground="#b6e2ff",
                        bordercolor="#47b5ff", padding=(4, 3))
        style.map("CalendarRecorded.TButton", background=[("active", "#344c63")])
        style.configure("CalendarSelected.TButton", background=ACCENT, foreground="#102638",
                        bordercolor=ACCENT, padding=(4, 3))
        style.map("CalendarSelected.TButton", background=[("active", "#71c7ff")])
        style.configure("TEntry", insertcolor=TEXT, padding=6)
        style.configure("TCombobox", padding=5)
        style.map("TCombobox", fieldbackground=[("readonly", FIELD)], foreground=[("readonly", TEXT)])
        style.configure("Treeview", background=CHROME, fieldbackground=CHROME, foreground=TEXT, rowheight=36)
        style.map("Treeview", background=[("selected", "#28455d")], foreground=[("selected", "#a3d9ff")])
        style.configure("TLabelframe", background=PANEL, padding=10)
        style.configure("TLabelframe.Label", background=PANEL, foreground=TEXT)
        root.option_add("*TCombobox*Listbox.background", PANEL)
        root.option_add("*TCombobox*Listbox.foreground", TEXT)
        root.option_add("*TCombobox*Listbox.selectBackground", "#294969")
        root.option_add("*TCombobox*Listbox.font", ("Microsoft YaHei UI", 10))

        header = tk.Frame(root, bg=CHROME, padx=15, pady=5)
        header.pack(fill="x")
        caption_name = self.label(header, "监控工作台", size=11, bold=True, bg=CHROME)
        caption_name.pack(side="left")
        caption_version = self.label(header, "v" + VERSION, color=MUTED, bg=CHROME, size=9)
        caption_version.pack(side="left", padx=8)
        profile = tk.Frame(header, bg=CHROME, cursor="hand2")
        profile.pack(side="right", padx=(0, 5))
        avatar = tk.Canvas(profile, width=22, height=22, bg=CHROME, highlightthickness=0, cursor="hand2")
        avatar.pack(side="left", padx=(0, 7))
        avatar.create_oval(1, 1, 21, 21, fill="#344354", width=0)
        self.avatar_text = avatar.create_text(11, 11, text="XT", fill="#b5dcff", font=("Segoe UI", 8, "bold"))
        self.avatar = avatar
        self.account_label = self.label(profile, "正在准备…", color=TEXT, bg=CHROME, size=9)
        self.account_label.pack(side="left")
        for widget in (profile, avatar, self.account_label):
            widget.bind("<Button-1>", lambda _: self.account_dialog())
        self.button(header, "导出诊断", self.export_diagnostics).pack(side="right", padx=(0, 8))
        self.network_check = self.button(header, "检测网络", self.check_camera_network)
        self.network_check.pack(side="right", padx=(0, 6))
        if WINDOWS:
            self.build_window_caption(header, caption_name, caption_version, profile)
        tk.Frame(root, bg=EDGE, height=1).pack(fill="x")
        body = tk.Frame(root, bg=BG, padx=14, pady=14)
        body.pack(fill="both", expand=True)
        body.rowconfigure(0, weight=1)
        body.columnconfigure(1, weight=1)
        side = tk.Frame(body, bg=CHROME, width=235, padx=12, pady=12, highlightthickness=1,
                        highlightbackground=EDGE)
        side.grid(row=0, column=0, sticky="ns", padx=(0, 12))
        side.pack_propagate(False)
        self.label(side, "摄像机", size=13, bold=True, bg=CHROME).pack(anchor="w", pady=(0, 6))
        self.device_count = self.label(side, "0 台设备", color=MUTED, bg=CHROME)
        self.device_count.pack(anchor="w", pady=(0, 10))
        self.tree = ttk.Treeview(side, show="tree", selectmode="browse")
        self.tree.column("#0", width=180, stretch=True)
        self.tree.pack(fill="both", expand=True)
        self.tree.bind("<<TreeviewSelect>>", self.select_camera)
        self.tree.bind("<ButtonRelease-1>", self.open_clicked_camera)
        self.tree.bind("<Button-3>", self.camera_menu)
        self.discover_button = self.button(side, "＋ 发现并添加设备", self.discovery, accent=True)
        self.discover_button.pack(fill="x", pady=(12, 4))
        self.label(side, "支持局域网和 ZeroTier 路由器代搜", color=MUTED, bg=CHROME, wrap=200).pack(anchor="w")

        self.workspace = tk.Frame(body, bg=PANEL, highlightthickness=1, highlightbackground=EDGE)
        self.workspace.grid(row=0, column=1, sticky="nsew")
        main = self.monitor_panel = tk.Frame(self.workspace, bg=PANEL, padx=15, pady=12)
        main.pack(fill="both", expand=True)
        main.columnconfigure(0, weight=1)
        main.rowconfigure(2, weight=1)
        headline = tk.Frame(main, bg=PANEL)
        headline.grid(row=0, column=0, sticky="ew", pady=(0, 8))
        self.title = self.label(headline, "监控工作台", size=16, bold=True)
        self.title.pack(side="left")
        self.rec_state = self.label(headline, "", color=ACCENT)
        self.rec_state.pack(side="right")
        modes = tk.Frame(main, bg=PANEL)
        modes.grid(row=1, column=0, sticky="ew", pady=(0, 10))
        self.mode_buttons = {}
        for key, name in (("live", "实时观看"), ("playback", "录像回放"), ("settings", "录像设置")):
            button = self.button(modes, name, lambda mode=key: self.set_mode(mode))
            button.pack(side="left", padx=(0, 8))
            self.mode_buttons[key] = button
        layouts = tk.Frame(modes, bg=PANEL)
        layouts.pack(side="right")
        self.layout_buttons = {}
        for count in (1, *GRID_SHAPES):
            button = self.button(layouts, f"{count} 路", lambda n=count: self.set_layout(n), width=4)
            button.pack(side="left", padx=(3, 0))
            self.layout_buttons[count] = button
        self.layout_buttons[1].configure(style="Selected.Nav.TButton")
        self.video = tk.Canvas(main, bg="#080d14", highlightthickness=0, width=WIDTH, height=HEIGHT)
        self.video.grid(row=2, column=0, sticky="nsew")
        self.video.bind("<Configure>", self.position_video)
        self.video.bind("<Button-1>", lambda _: self.video.focus_set())
        self.image_item = self.video.create_image(0, 0)
        self.empty_item = self.video.create_text(0, 0, text="添加一台摄像机开始预览",
                                                 fill=MUTED, font=("Microsoft YaHei UI", 14))
        self.video_grid = VideoGrid(main, self.focus_grid_camera)
        self.video_grid.grid(row=2, column=0, sticky="nsew")
        self.video_grid.grid_remove()
        self.controls = tk.Frame(main, bg=PANEL)
        self.controls.grid(row=3, column=0, sticky="ew", pady=(8, 0))
        self.live_controls = tk.Frame(self.controls, bg=PANEL)
        self.button(self.live_controls, "重新连接", self.start_live).pack(side="left", padx=(0, 8))
        self.button(self.live_controls, "关闭画面", lambda: self.clear_video("预览已关闭")).pack(side="left")
        self.live_sound = self.button(self.live_controls, "打开声音", self.toggle_sound)
        self.live_sound.pack(side="left", padx=7)
        self.ptz_buttons = []
        for arrow, direction in reversed((("←", "左"), ("↑", "上"), ("↓", "下"), ("→", "右"))):
            button = self.button(self.live_controls, arrow, lambda d=direction: self.move_camera(d))
            button.configure(width=2)
            button.state(["disabled"])
            button.pack(side="right", padx=(3, 0))
            self.ptz_buttons.append(button)
        self.ptz_status = self.label(self.live_controls, "云台", size=9, color=MUTED)
        self.ptz_status.pack(side="right", padx=5)
        self.build_playback(self.controls)
        self.build_settings(main)
        self.note = self.label(root, "正在准备本机录像环境…", color=MUTED, bg=BG)
        self.note.pack(fill="x", padx=16, pady=(0, 10))
        self.set_mode("live")

    def label(self, parent, text, *, color=TEXT, bg=PANEL, size=10, bold=False, wrap=0):
        return tk.Label(parent, text=text, bg=bg, fg=color, justify="left", wraplength=wrap,
                        font=("Microsoft YaHei UI", size, "bold" if bold else "normal"))

    def button(self, parent, text, command, *, accent=False, width=None):
        button = ttk.Button(parent, text=text, command=command, style="Accent.TButton" if accent else "TButton")
        if width is not None:
            button.configure(width=width)
        return button

    def style_caption(self, window):
        try:
            if window.winfo_exists():
                dark_caption(window.winfo_id(), CHROME, TEXT, EDGE)
        except (OSError, AttributeError, tk.TclError):
            pass

    def build_window_caption(self, header, name, version, profile):
        controls = tk.Frame(header, bg=CHROME)
        ttk.Button(controls, text="—", width=3, style="Caption.TButton",
                   command=lambda: self.caption.minimize()).pack(side="left")
        self.caption_maximize = ttk.Button(controls, text="□", width=3, style="Caption.TButton",
                                          command=self.toggle_caption_size)
        self.caption_maximize.pack(side="left")
        ttk.Button(controls, text="×", width=3, style="Close.Caption.TButton",
                   command=self.close).pack(side="left")

        def apply(event=None):
            if (event is not None and event.widget is not self.root) or not self.root.winfo_ismapped():
                return
            try:
                caption = WindowCaption(self.root.winfo_id())
                if caption.hide_system_caption():
                    self.caption = caption
                    controls.pack(side="right", padx=(4, 0), before=profile)
                    self.update_caption_size()
                    return
            except (OSError, AttributeError):
                pass
            self.caption = None
            controls.pack_forget()
            self.style_caption(self.root)

        for widget in (header, name, version):
            widget.bind("<ButtonPress-1>", self.drag_caption)
            widget.bind("<Double-Button-1>", self.toggle_caption_size)
        self.root.bind("<Map>", apply, add="+")
        self.root.bind("<Configure>", self.update_caption_size, add="+")
        self.root.after_idle(apply)

    def drag_caption(self, event):
        if self.caption:
            self.caption.drag(event.x_root, event.y_root)

    def toggle_caption_size(self, _event=None):
        if self.caption:
            self.caption.toggle_maximized()
            self.update_caption_size()

    def update_caption_size(self, event=None):
        if self.caption and (event is None or event.widget is self.root):
            symbol = "❐" if self.caption.maximized() else "□"
            if self.caption_maximize.cget("text") != symbol:
                self.caption_maximize.configure(text=symbol)

    def show_account_name(self, name):
        self.account_label.configure(text=name)
        self.avatar.itemconfigure(self.avatar_text, text=name[0].upper() if name and name != "XT 未登录" else "XT")

    def build_playback(self, parent):
        self.play_controls = tk.Frame(parent, bg=PANEL)
        row = tk.Frame(self.play_controls, bg=PANEL)
        row.pack(fill="x", pady=(0, 5))
        self.day = tk.StringVar(value=date.today().isoformat())
        self.label(row, "录像日期").pack(side="left", padx=(0, 6))
        self.button(row, "‹", lambda: self.step_day(-1), width=3).pack(side="left")
        entry = ttk.Entry(row, textvariable=self.day, width=13)
        entry.pack(side="left", padx=4)
        entry.bind("<Return>", lambda _: self.load_day())
        self.button(row, "›", lambda: self.step_day(1), width=3).pack(side="left")
        self.calendar_button = self.button(row, "日历", self.pick_date, width=6)
        self.calendar_button.pack(side="left", padx=5)
        self.button(row, "刷新", self.load_day, width=6).pack(side="left")
        self.zoom = tk.StringVar(value="录像时段")
        zoom_box = ttk.Combobox(row, values=("录像时段", "全天", "近 10 分钟"), state="readonly", width=10,
                                textvariable=self.zoom)
        zoom_box.pack(side="left", padx=6)
        zoom_box.bind("<<ComboboxSelected>>", self.zoom_timeline)
        self.count_label = self.label(row, "", color=MUTED)
        self.count_label.pack(side="right")
        self.timeline = tk.Canvas(self.play_controls, height=36, bg="#121a25", highlightthickness=0)
        self.timeline.pack(fill="x", pady=(0, 6))
        self.timeline.bind("<Configure>", lambda _: self.draw_timeline())
        self.timeline.bind("<ButtonPress-1>", self.drag_start)
        self.timeline.bind("<B1-Motion>", self.drag_move)
        self.timeline.bind("<ButtonRelease-1>", self.drag_end)
        row = tk.Frame(self.play_controls, bg=PANEL)
        row.pack(fill="x")
        self.button(row, "−30 秒", lambda: self.jump(-30), width=7).pack(side="left", padx=(0, 5))
        self.play_button = self.button(row, "播放", self.toggle_play, accent=True, width=7)
        self.play_button.pack(side="left", padx=(0, 5))
        self.button(row, "+30 秒", lambda: self.jump(30), width=7).pack(side="left", padx=(0, 8))
        self.rate = tk.StringVar(value="1×")
        rate_box = ttk.Combobox(row, values=list(RATES), textvariable=self.rate, state="readonly", width=8)
        rate_box.pack(side="left", padx=(0, 8))
        rate_box.bind("<<ComboboxSelected>>", lambda _: self.change_rate())
        self.clock = self.label(row, "--:--:--", color=ACCENT, bold=True)
        self.clock.pack(side="left")
        self.button(row, "选择导出时段", self.open_export, width=11).pack(side="right")
        self.play_sound = self.button(row, "打开声音", self.toggle_sound, width=9)
        self.play_sound.pack(side="right", padx=5)
        self.build_export_controls()

    def build_export_controls(self):
        self.export_panel = tk.Frame(self.play_controls, bg=CHROME, padx=8, pady=7)
        controls = tk.Frame(self.export_panel, bg=CHROME)
        controls.pack(fill="x")
        self.export_start = tk.StringVar()
        self.export_end = tk.StringVar()
        self.export_folder = tk.StringVar()
        for title, value in (("起点", self.export_start), ("终点", self.export_end)):
            self.label(controls, title, bg=CHROME).pack(side="left", padx=(0, 5))
            entry = ttk.Entry(controls, textvariable=value, width=10)
            entry.pack(side="left", padx=(0, 8))
            entry.bind("<Return>", self.zoom_export_range)
            value.trace_add("write", self.update_export_range)
        self.button(controls, "从播放点取 5 分钟", lambda: self.preset_export(300)).pack(side="left")
        self.button(controls, "取消", self.close_export, width=5).pack(side="right")
        self.export_button = self.button(controls, "导出 1 个 MP4", self.submit_export, accent=True)
        self.export_button.pack(side="right", padx=5)
        self.export_info = self.label(self.export_panel, "", color=MUTED, size=9, bg=CHROME)
        self.export_info.pack(anchor="w", pady=(6, 4))
        destination = tk.Frame(self.export_panel, bg=CHROME)
        destination.pack(fill="x")
        self.label(destination, "保存目录", bg=CHROME).pack(side="left", padx=(0, 6))
        ttk.Entry(destination, textvariable=self.export_folder).pack(side="left", fill="x", expand=True)
        self.button(destination, "选择目录", lambda: self.folder(self.export_folder)).pack(side="left", padx=(5, 0))

    def build_settings(self, parent):
        self.settings_panel = tk.Frame(parent, bg=PANEL, padx=10, pady=10)
        self.settings_panel.columnconfigure(0, weight=1)
        self.disk = tk.StringVar()
        self.manual = tk.BooleanVar()
        self.start = tk.StringVar(value="00:00")
        self.end = tk.StringVar(value="00:00")
        self.weekdays = [tk.BooleanVar() for _ in range(7)]
        storage = ttk.Labelframe(self.settings_panel, text="录像存储")
        storage.grid(sticky="ew", pady=(0, 14))
        row = ttk.Frame(storage)
        row.pack(fill="x", pady=(0, 8))
        ttk.Entry(row, textvariable=self.disk).pack(side="left", fill="x", expand=True, padx=(0, 8))
        self.button(row, "选择硬盘或文件夹", lambda: self.folder(self.disk)).pack(side="right")
        ttk.Checkbutton(storage, text="持续录像", variable=self.manual).pack(anchor="w")
        schedule = ttk.Labelframe(self.settings_panel, text="每周定时录像")
        schedule.grid(sticky="ew", pady=(0, 14))
        row = ttk.Frame(schedule)
        row.pack(fill="x")
        for text, value in zip(("周一", "周二", "周三", "周四", "周五", "周六", "周日"), self.weekdays):
            ttk.Checkbutton(row, text=text, variable=value).pack(side="left", padx=(0, 10))
        row = ttk.Frame(schedule)
        row.pack(anchor="w", pady=10)
        ttk.Label(row, text="开始").pack(side="left", padx=(0, 6))
        ttk.Entry(row, textvariable=self.start, width=8).pack(side="left", padx=(0, 18))
        ttk.Label(row, text="结束").pack(side="left", padx=(0, 6))
        ttk.Entry(row, textvariable=self.end, width=8).pack(side="left")
        self.label(schedule, "使用摄像机时间。支持跨午夜，起止相同表示全天。", color=MUTED).pack(anchor="w")
        self.button(self.settings_panel, "保存录像设置", self.save_settings, accent=True).grid(sticky="w")

    def prepare(self):
        if legacy_running():
            raise ValueError("网页版助手仍在运行。请在旧页面点「退出助手」，再重试。")
        return MonitorCore(self.directory, locate_ffmpeg(), SITE, show_console=False, camera_time=True)

    def ready(self, core):
        self.core = core
        self.account = Account(core, self.directory)
        self.refresh_cameras()
        self.note.configure(text="就绪 · 录像保存在所选本地磁盘")
        self.load_account()

    def start_failed(self, error):
        message = (str(error) if isinstance(error, ValueError) else
                   "无法准备 FFmpeg。请检查网络，或将 ffmpeg.exe 放到安装目录后重试。")
        self.note.configure(text=message)
        retry = messagebox.askretrycancel("XT 监控助手", message, parent=self.root)
        if retry:
            self.async_task(self.prepare, self.ready, self.start_failed)

    def async_task(self, work, success, failure=None):
        def run():
            try:
                self.tasks.put((success, work()))
            except Exception as error:
                self.tasks.put((failure or self.show_error, error))
        threading.Thread(target=run, daemon=True).start()

    def poll(self):
        while not self.closed:
            try:
                callback, value = self.tasks.get_nowait()
            except Empty:
                break
            try:
                callback(value)
            except (OSError, ValueError, sqlite3.Error, tk.TclError) as error:
                self.show_error(error)
        if not self.closing:
            self.poll_video()
            self.poll_audio()
            self.poll_export()
            if self.upgrade_event and self.upgrade_event.requested() and not self.export_job:
                self.close(updating=True)
        if not self.closed:
            self.root.after(25, self.poll)

    def show_error(self, error):
        text = str(error) if isinstance(error, ValueError) else "操作失败，请检查网络、磁盘或摄像机连接"
        self.note.configure(text=text)

    def require_core(self):
        if self.core is None:
            self.note.configure(text="请等本机录像环境准备完成")
            return False
        return True

    def refresh_cameras(self, select=None):
        if not self.core:
            return
        self.cameras = self.core.store.cameras()
        selected = select or self.current or (self.cameras[0]["id"] if self.cameras else None)
        for item in self.tree.get_children():
            self.tree.delete(item)
        for cam in self.cameras:
            self.tree.insert("", "end", iid=cam["id"], text=device_label(cam))
        self.device_count.configure(text=f"{len(self.cameras)} 台设备")
        if selected and self.tree.exists(selected):
            self.tree.selection_set(selected)
            self.select_camera()
        if self.layout_count > 1 and self.populate_grid():
            self.refresh_grid()

    def open_clicked_camera(self, event):
        if self.tree.identify_row(event.y):
            self.close_discovery()
        if self.layout_count > 1 and self.mode != "settings":
            tile = self.video_grid.camera(self.tree.identify_row(event.y))
            if tile is not None:
                self.focus_grid_camera(tile.key)
                if self.mode == "live" and tile.reader is None:
                    self.start_grid_camera(tile)
                    self.refresh_ptz()
            return
        if self.tree.identify_row(event.y) == self.current:
            if self.mode != "live" or self.reader is None:
                self.set_mode("live")
            else:
                self.video.focus_set()

    def camera_menu(self, event):
        key = self.tree.identify_row(event.y)
        if not self.core or not key:
            return
        menu = tk.Menu(self.root, tearoff=False, bg=PANEL, fg=TEXT, activebackground="#344c63",
                       activeforeground=TEXT, relief="flat")
        menu.add_command(label="设置名称", command=lambda: self.rename_camera(key))
        menu.add_command(label="打开摄像头设置", command=lambda: self.open_camera_settings(key))
        menu.add_command(label="打开录像目录", command=lambda: self.open_recording_folder(key))
        try:
            menu.tk_popup(event.x_root, event.y_root)
        finally:
            menu.grab_release()

    def rename_camera(self, key):
        camera = self.core.store.get_camera(key)
        win = self.dialog("设置摄像机名称")
        name = tk.StringVar(value=camera["nickname"] or camera["name"])
        self.label(win, "留空时显示摄像机原名称", color=MUTED).pack(anchor="w")
        entry = ttk.Entry(win, textvariable=name, width=34)
        entry.pack(fill="x", pady=8)
        entry.selection_range(0, "end")
        entry.focus_set()

        def save():
            try:
                self.core.store.rename(key, name.get())
            except ValueError as error:
                messagebox.showerror("设置名称", str(error), parent=win)
                return
            updated = device_label(self.core.store.get_camera(key))
            if self.tree.exists(key):
                self.tree.item(key, text=updated)
            if self.current == key:
                self.title.configure(text=updated)
            tile = self.video_grid.camera(key)
            if tile is not None:
                tile.assign(key, updated)
            win.destroy()

        self.button(win, "保存", save, accent=True).pack(anchor="e")
        win.bind("<Return>", lambda _: save())

    def open_camera_settings(self, key):
        try:
            camera = self.core.store.get_camera(key)
            address = camera_ip(camera["ip"])
            scheme = urlsplit(camera["endpoint"]).scheme
            webbrowser.open(f"{'https' if scheme == 'https' else 'http'}://{address}/")
        except ValueError as error:
            self.show_error(error)

    def open_recording_folder(self, key):
        try:
            folder = self.core.store.latest_recording_folder(key)
            if folder is None or not folder.is_dir():
                camera = self.core.store.get_camera(key)
                folder = Path(camera["disk"]) / "XT-Recordings" if camera["disk"] else None
            if folder is None or not folder.is_dir():
                raise ValueError("录像目录尚未生成，或原存储硬盘未连接")
            os.startfile(folder)
        except (OSError, ValueError) as error:
            self.show_error(error)

    def select_camera(self, _event=None):
        selection = self.tree.selection()
        if not selection or selection[0] == self.current or not self.core:
            return
        if self.layout_count > 1 and self.mode != "settings":
            self.focus_grid_camera(selection[0])
            return
        self.activate_camera(selection[0])
        self.day.set(self.camera_today().isoformat())
        self.set_mode("live")

    def activate_camera(self, key):
        self.close_export()
        self.current = key
        self.clock_ready = self.core.store.clock(self.current) is not None
        camera = self.core.store.get_camera(self.current)
        self.title.configure(text=device_label(camera))
        self.load_settings(camera)
        self.refresh_status(again=False)

    def refresh_status(self, again=True):
        if self.current and self.core:
            state = self.core.recorder.states.get(self.current, "待机")
            reason = self.core.recorder.last_failure.get(self.current)
            if reason and state.startswith(("录像中", "定时录像中")):
                state += f" · 上次 {reason}"
            self.rec_state.configure(text=state)
            if not self.clock_ready and self.core.store.clock(self.current) is not None:
                self.clock_ready = True
                if self.layout_count == 1 and self.day.get() == date.today().isoformat():
                    self.day.set(self.camera_today().isoformat())
                if self.mode == "playback" and self.layout_count == 1:
                    self.load_day()
        if again and not self.closing:
            self.root.after(1000, self.refresh_status)

    def set_mode(self, mode):
        self.close_calendar()
        self.close_export()
        self.clear_video()
        if mode != self.mode:
            self.grid_offset = None
        self.mode = mode
        for key, button in self.mode_buttons.items():
            button.configure(style="Selected.Nav.TButton" if key == mode else "Nav.TButton")
        self.settings_panel.grid_remove()
        self.video.grid_remove()
        self.video_grid.grid_remove()
        self.controls.grid()
        self.live_controls.pack_forget()
        self.play_controls.pack_forget()
        for button in self.layout_buttons.values():
            button.state(["disabled" if mode == "settings" else "!disabled"])
        if mode == "settings":
            self.controls.grid_remove()
            self.settings_panel.grid(row=2, column=0, sticky="nsew")
        else:
            if self.layout_count > 1:
                self.populate_grid()
                self.video_grid.grid()
            else:
                self.video.grid()
            if mode == "playback":
                self.play_controls.pack(fill="x")
                self.load_day()
            else:
                self.live_controls.pack(fill="x")
                if self.current:
                    self.start_live()
                else:
                    self.clear_video("添加一台摄像机开始预览")

    def set_layout(self, count):
        if count == self.layout_count or self.mode == "settings":
            return
        cursor, playing = self.cursor, self.playing
        previous = [tile.key for tile in self.video_grid.tiles if tile.key]
        self.layout_count = count
        if count > 1:
            self.video_grid.layout(count)
            self.populate_grid(previous)
        for key, button in self.layout_buttons.items():
            button.configure(style="Selected.Nav.TButton" if key == count else "Nav.TButton")
        self.set_mode(self.mode)
        if self.mode == "playback" and cursor is not None and self.segments:
            self.seek(cursor, playing)

    def populate_grid(self, previous=None):
        if previous is None:
            previous = [tile.key for tile in self.video_grid.tiles if tile.key]
        labels = {key: self.tree.item(key, "text") for key in self.tree.get_children()}
        ordered = list(dict.fromkeys(key for key in [*previous, self.current, *labels] if key in labels))
        keys = ordered[:self.layout_count]
        if self.current in labels and self.current not in keys:
            keys[-1] = self.current
        changed = False
        for index, tile in enumerate(self.video_grid.tiles):
            key = keys[index] if index < len(keys) else None
            changed |= tile.key != key
            tile.assign(key, labels.get(key, ""))
        self.video_grid.focus_camera(self.current)
        return changed

    def focus_grid_camera(self, key):
        if not key or not self.core or not self.tree.exists(key):
            return
        tile = self.video_grid.camera(key)
        changed = tile is None
        if changed:
            tile = next((tile for tile in self.video_grid.tiles if not tile.key), None) or self.video_grid.camera(self.current)
            if tile is None:
                tile = self.video_grid.tiles[0]
            self.preview_retries.pop(tile.key, None)
            tile.assign(key, self.tree.item(key, "text"))
        if key != self.current:
            self.activate_camera(key)
            self.tree.selection_set(key)
            if self.mode == "live":
                self.load_ptz(self.core.store.get_camera(key))
        if changed:
            if self.mode == "live":
                self.start_grid_camera(tile)
            else:
                self.refresh_grid()
        self.video_grid.focus_camera(key, focus=True)
        self.refresh_ptz()

    def refresh_grid(self):
        if self.mode == "live":
            for tile in self.video_grid.tiles:
                if tile.key and tile.reader is None:
                    self.start_grid_camera(tile)
            self.refresh_ptz()
        elif self.mode == "playback":
            cursor, playing = self.cursor, self.playing
            self.load_day()
            if cursor is not None and self.segments:
                self.seek(cursor, playing)

    def start_grid_camera(self, tile):
        try:
            inputs = self.core.store.input_args(self.core.store.get_camera(tile.key))
            tile.start_live(self.core.ffmpeg, inputs, time.monotonic())
            tile.reader.backup = self.core.store.backup_input(inputs)
            if tile.reader.backup:
                tile.deadline = time.monotonic() + 48
        except (OSError, ValueError):
            self.preview_failed("无法启动预览", time.monotonic(), tile)

    def position_video(self, _event=None):
        center = self.video.winfo_width() / 2, self.video.winfo_height() / 2
        self.video.coords(self.image_item, *center)
        self.video.coords(self.empty_item, *center)

    def stop_reader(self):
        self.preview_retries.clear()
        self.stop_audio()
        self.audio_inputs = None
        self.audio_tried = False
        self.grid_audio_reader = None
        self.video_grid.stop()
        self.grid_origin = None
        if self.reader:
            self.reader.close()
            self.reader = None

    def clear_video(self, text=""):
        self.stop_reader()
        self.playing = False
        self.photo = None
        self.video.itemconfigure(self.image_item, image="")
        self.video.itemconfigure(self.empty_item, text=text)
        for tile in self.video_grid.tiles:
            tile.show(text if tile.key else "空闲画面")
        self.play_button.configure(text="播放")
        self.refresh_ptz()

    def start_live(self):
        if not self.require_core() or not self.current:
            return
        if self.layout_count > 1:
            self.clear_video()
            self.refresh_grid()
            self.video_grid.focus_camera(self.current, focus=True)
            self.load_ptz(self.core.store.get_camera(self.current))
            return
        self.clear_video("正在连接摄像机…")
        self.open_live_reader()
        self.video.focus_set()

    def open_live_reader(self):
        self.video.itemconfigure(self.empty_item, text="正在连接摄像机…")
        try:
            camera = self.core.store.get_camera(self.current)
            inputs = self.core.store.input_args(camera)
            self.reader = FrameReader(decode_command(self.core.ffmpeg, inputs, live=True), live=True)
            self.reader.backup = self.core.store.backup_input(inputs)
            self.audio_inputs, self.audio_rate = inputs, 1
            self.frames = 0
            self.deadline = time.monotonic() + (48 if self.reader.backup else 24)
            self.load_ptz(camera)
        except (ValueError, OSError):
            self.preview_failed("无法启动预览", time.monotonic())

    def preview_failed(self, reason, now, tile=None):
        key = tile.key if tile is not None else self.current
        attempt, _ = self.preview_retries.get(key, (0, 0))
        diagnostics = self.core.recorder.diagnostics
        reader = tile.reader if tile is not None else self.reader
        if reader:
            self.core.store.stream_failed(self.core.store.get_camera(key), reason, reader.backup)
        diagnostics.event(key, "预览", "中断", reason=reason, path="备用通道" if reader and reader.backup else "直连",
                          ffmpeg_exit=reader.process.poll() if reader else None)
        diagnostics.schedule(key, "预览")
        delay = min(20, 2 << min(attempt, 4))
        label = f"{reason} · {delay} 秒后重连"
        if tile is not None:
            tile.stop()
            tile.show(label)
        else:
            self.clear_video(label)
        self.preview_retries[key] = (attempt + 1, now + delay)

    def retry_preview(self, key, now):
        pending = self.preview_retries.get(key)
        return pending is not None and now >= pending[1]

    def check_camera_network(self):
        if not self.require_core() or not self.current:
            self.note.configure(text="请先选择要检测的摄像机")
            return
        key = self.current
        diagnostics = self.core.recorder.diagnostics
        self.network_check.state(["disabled"])
        self.note.configure(text="正在检测 Windows 路由和摄像机 RTSP 端口…")

        def done(message):
            self.network_check.state(["!disabled"])
            self.note.configure(text=message)

        self.async_task(lambda: diagnostics.check(key, "手动"), done,
                        lambda _: done("网络检测未完成"))

    def export_diagnostics(self):
        if not self.require_core():
            return
        path = filedialog.asksaveasfilename(parent=self.root, title="导出诊断记录", defaultextension=".jsonl",
                                            initialfile="XT-监控诊断.jsonl", filetypes=[("诊断记录", "*.jsonl")])
        if path:
            self.async_task(lambda: self.core.recorder.diagnostics.export(path),
                            lambda _: self.note.configure(text=f"已导出诊断记录到 {path}"))

    def load_ptz(self, camera):
        key = (camera["id"], camera["secret"])
        self.ptz_key = key
        if key in self.ptz:
            self.refresh_ptz()
            return
        self.refresh_ptz("正在检查云台")
        if key in self.ptz_pending:
            return
        self.ptz_pending.add(key)

        def discover():
            _, user, password = self.core.store.credentials(camera)
            client = Camera(camera["endpoint"], camera["ip"], user, password)
            return client, *client.ptz_profile()

        def ready(result):
            self.ptz_pending.discard(key)
            self.ptz[key] = result
            if self.ptz_key == key:
                self.refresh_ptz()

        def failed(_error):
            self.ptz_pending.discard(key)
            if self.ptz_key == key:
                self.refresh_ptz("云台不可用")

        self.async_task(discover, ready, failed)

    def active_reader(self):
        if self.layout_count > 1:
            tile = self.video_grid.camera(self.current)
            return tile.reader if tile is not None else None
        return self.reader

    def refresh_ptz(self, label="云台"):
        available = self.mode == "live" and self.active_reader() is not None and not self.ptz_busy and self.ptz_key in self.ptz
        for button in self.ptz_buttons:
            button.state(["!disabled" if available else "disabled"])
        self.ptz_status.configure(text="云台 · WASD / 方向键" if available and label == "云台" else label)

    def keyboard_ptz(self, event):
        direction = PTZ_KEYS.get(event.keysym.lower())
        # Leave editing, device-list navigation, and application shortcuts alone.
        if (not direction or event.state & PTZ_SHORTCUT_MODIFIERS
                or self.discovery_panel is not None
                or self.mode != "live" or self.active_reader() is None or self.ptz_key not in self.ptz
                or event.widget.winfo_toplevel() is not self.root
                or isinstance(event.widget, (tk.Entry, tk.Text, ttk.Entry, tk.Listbox, ttk.Treeview))):
            return
        self.move_camera(direction)
        return "break"

    def move_camera(self, direction):
        if self.mode != "live" or self.active_reader() is None or self.ptz_busy or self.ptz_key not in self.ptz:
            return
        client, endpoint, profile = self.ptz[self.ptz_key]
        self.ptz_busy = True
        self.refresh_ptz("正在转动")

        def done(_=None):
            self.ptz_busy = False
            self.refresh_ptz()

        def failed(error):
            done()
            self.show_error(error)

        self.async_task(lambda: client.move(endpoint, profile, direction), done, failed)

    def toggle_sound(self):
        self.sound_on = not self.sound_on
        text = "静音" if self.sound_on else "打开声音"
        for button in (self.live_sound, self.play_sound):
            button.configure(text=text)
        if not self.sound_on:
            self.stop_audio()
            self.audio_tried = False
            self.grid_audio_reader = None
        elif self.layout_count > 1:
            self.update_grid_audio()
        elif self.mode == "playback" and self.playing and self.cursor is not None:
            self.seek(self.cursor, True)
        elif self.mode == "live" and self.frames:
            self.start_audio()

    def start_audio(self):
        if self.sound_on and self.audio_inputs and not self.audio_tried:
            self.audio_tried = True
            self.audio = AudioPlayer(audio_command(self.core.ffmpeg, self.audio_inputs, self.audio_rate))

    def stop_audio(self):
        if self.audio:
            self.audio.close()
            self.audio = None

    def poll_audio(self):
        if self.audio and self.audio.finished.is_set():
            if self.audio.error:
                self.note.configure(text=self.audio.error)
            self.audio = None

    def load_settings(self, camera):
        schedule = json.loads(camera["schedule"])
        self.disk.set(camera["disk"])
        self.manual.set(bool(camera["manual"]))
        self.start.set(schedule.get("start", "00:00"))
        self.end.set(schedule.get("end", "00:00"))
        for day, value in enumerate(self.weekdays):
            value.set(day in schedule.get("days", []))

    def save_settings(self):
        if not self.current or not self.require_core():
            return
        schedule = {"days": [i for i, var in enumerate(self.weekdays) if var.get()],
                    "start": self.start.get(), "end": self.end.get()}
        try:
            self.core.store.settings(self.current, self.disk.get().strip(), self.manual.get(), schedule)
            self.note.configure(text="录像设置已保存")
        except (ValueError, OSError, sqlite3.Error) as error:
            self.show_error(error)

    def folder(self, var, parent=None):
        path = filedialog.askdirectory(parent=parent or self.root, initialdir=var.get() or None, mustexist=True)
        if path:
            var.set(os.path.normpath(path))

    def camera_today(self):
        if self.layout_count > 1 and self.mode == "playback" and self.grid_offset is not None:
            return camera_wall(time.time() + self.grid_offset).date()
        clock = self.core.store.clock(self.current) if self.core and self.current else None
        return camera_wall(time.time() + clock["current_offset"]).date() if clock else date.today()

    def step_day(self, direction):
        try:
            day = date.fromisoformat(self.day.get()) + timedelta(days=direction)
        except (ValueError, OverflowError):
            day = self.camera_today()
        self.day.set(day.isoformat())
        self.load_day()

    def pick_date(self):
        if self.calendar_panel is not None:
            self.close_calendar()
            return
        try:
            current = date.fromisoformat(self.day.get())
        except ValueError:
            current = self.camera_today()
        selected = current
        today = self.camera_today()
        panel = tk.Frame(self.root, bg=PANEL, padx=8, pady=8, highlightthickness=1, highlightbackground=EDGE)
        self.calendar_panel = panel
        nav = tk.Frame(panel, bg=PANEL)
        nav.pack(fill="x", pady=(0, 4))
        title = self.label(nav, "", size=10, bold=True)
        grid = tk.Frame(panel, bg=PANEL)
        grid.pack()
        hint = self.label(panel, "蓝色日期有录像", size=9, color=MUTED)
        hint.pack(anchor="w", pady=(5, 0))
        for col, label in enumerate("一二三四五六日"):
            self.label(grid, label, color=MUTED, size=9).grid(row=0, column=col, pady=2)
        day_buttons = []

        def choose(day):
            try:
                bounds = date_bounds(day.isoformat(), camera_time=True)
                if self.layout_count > 1:
                    available = any(segments for _, segments in self.grid_segments(*bounds))
                else:
                    available = self.current and self.core and self.core.store.segments(
                        self.current, *bounds, camera_time=True)
                if not available:
                    hint.configure(text=f"{day:%m-%d} 无录像", fg="#f0c885")
                    return
            except (OverflowError, sqlite3.Error, ValueError):
                hint.configure(text="无法读取当天录像", fg="#f0c885")
                return
            self.day.set(day.isoformat())
            self.close_calendar()
            self.load_day()

        def draw():
            title.configure(text=f"{current.year} 年 {current.month} 月")
            hint.configure(text="蓝色日期有录像", fg=MUTED)
            try:
                if self.layout_count > 1:
                    recorded = self.grid_recorded_days(current.year, current.month)
                else:
                    recorded = self.core.store.recorded_days(self.current, current.year, current.month) if self.current and self.core else set()
            except (OverflowError, sqlite3.Error, ValueError):
                recorded = set()
                hint.configure(text="无法读取录像日期", fg="#f0c885")
            while day_buttons:
                day_buttons.pop().destroy()
            for row, week in enumerate(calendar.Calendar().monthdayscalendar(current.year, current.month)):
                for col, day in enumerate(week):
                    if day:
                        picked = date(current.year, current.month, day)
                        style = "Calendar.TButton"
                        if day in recorded:
                            style = "CalendarSelected.TButton" if picked == selected else "CalendarRecorded.TButton"
                        button = ttk.Button(grid, text=str(day), width=3, command=lambda d=picked: choose(d), style=style)
                        button.grid(row=row + 1, column=col, padx=1, pady=1)
                        day_buttons.append(button)

        def move(delta):
            nonlocal current
            month = current.year * 12 + current.month - 1 + delta
            year, index = divmod(month, 12)
            if 1 <= year <= 9999:
                current = date(year, index + 1, 1)
                draw()

        ttk.Button(nav, text="‹", width=3, style="Calendar.TButton", command=lambda: move(-1)).pack(side="left")
        ttk.Button(nav, text="›", width=3, style="Calendar.TButton", command=lambda: move(1)).pack(side="right")
        title.pack(side="left", fill="x", expand=True)
        ttk.Button(panel, text="今天", width=6, style="Calendar.TButton", command=lambda: choose(today)).pack(
            anchor="e", pady=(5, 0))
        draw()
        panel.update_idletasks()
        anchor = self.calendar_button
        x = anchor.winfo_rootx() - self.root.winfo_rootx()
        y = anchor.winfo_rooty() - self.root.winfo_rooty()
        x = max(4, min(x, self.root.winfo_width() - panel.winfo_reqwidth() - 4))
        below = y + anchor.winfo_height() + 4
        y = below if below + panel.winfo_reqheight() < self.root.winfo_height() else max(4, y - panel.winfo_reqheight() - 4)
        panel.place(x=x, y=y)
        panel.lift()

    def close_calendar(self):
        if self.calendar_panel is not None:
            self.calendar_panel.destroy()
            self.calendar_panel = None

    def dismiss_panel(self, _event):
        if self.discovery_panel is not None:
            self.close_discovery()
        elif self.export_open and self.calendar_panel is None:
            self.close_export()
        else:
            self.close_calendar()

    def dismiss_calendar(self, event):
        panel = self.calendar_panel
        if panel is None or event.widget is self.calendar_button:
            return
        widget = event.widget
        while widget is not None:
            if widget is panel:
                return
            widget = getattr(widget, "master", None)
        self.close_calendar()

    def load_day(self):
        self.close_export()
        self.clear_video("当天暂无录像")
        self.bounds = None
        self.segments = []
        self.cursor = None
        self.timeline_focus = None
        self.segment = None
        self.grid_archives = {}
        self.grid_ranges = []
        basis = "摄像机时间" if self.clock_ready else "电脑时间参考"
        if self.current and self.core:
            try:
                self.bounds = date_bounds(self.day.get().strip(), camera_time=True)
                if self.layout_count > 1:
                    self.load_grid_archive()
                    basis = f"同步 · {sum(bool(archive.clips) for archive in self.grid_archives.values())} 路有录像"
                else:
                    self.segments = self.core.store.segments(self.current, *self.bounds, camera_time=True)
            except (ValueError, OverflowError):
                self.note.configure(text="请按 YYYY-MM-DD 输入录像日期")
            if self.segments:
                self.cursor = max(self.bounds[0], self.segments[0]["start"])
                self.timeline_focus = self.cursor
                if self.layout_count > 1:
                    for tile in self.video_grid.tiles:
                        archive = self.grid_archives.get(tile.key)
                        if archive and archive.clips:
                            tile.show("选择时间或点击播放")
                else:
                    self.video.itemconfigure(self.empty_item, text="选择时间或点击播放")
        self.count_label.configure(text=basis if self.layout_count > 1 else f"{basis} · {len(self.segments)} 段")
        self.draw_timeline()
        self.draw_cursor()

    def grid_segments(self, start, end):
        if not self.core or self.grid_offset is None:
            return
        for tile in self.video_grid.tiles:
            if tile.key:
                yield tile.key, self.core.store.segments(tile.key, start - self.grid_offset, end - self.grid_offset)

    def load_grid_archive(self):
        if self.grid_offset is None:
            clock = self.core.store.clock(self.current)
            self.grid_offset = clock["current_offset"] if clock else self.core.store.legacy_clock_offset(self.current)
            self.grid_reference = self.tree.item(self.current, "text") if clock else "本机时间"
        self.grid_archives = {key: Archive(segments, self.bounds, self.grid_offset)
                              for key, segments in self.grid_segments(*self.bounds)}
        self.grid_ranges = merge_ranges((clip.start, clip.end) for archive in self.grid_archives.values()
                                        for clip in archive.clips)
        self.segments = [{"start": start, "end": end} for start, end in self.grid_ranges]
        self.note.configure(text=f"同步时间参考 {self.grid_reference} · 点击画面切换声音和导出通道")

    def grid_recorded_days(self, year, month):
        start, _ = date_bounds(date(year, month, 1).isoformat(), camera_time=True)
        days = calendar.monthrange(year, month)[1]
        end = start + days * 86400
        found = set()
        for _, segments in self.grid_segments(start, end):
            for segment in segments:
                first = max(start, segment["start"] + self.grid_offset)
                last = min(end, segment["end"] + self.grid_offset)
                if first < last:
                    first_day = int((first - start) // 86400) + 1
                    last_day = int((last - start - 0.00001) // 86400) + 1
                    found.update(range(first_day, last_day + 1))
            if len(found) == days:
                break
        return found

    def draw_timeline(self):
        c = self.timeline
        c.delete("all")
        width = max(1, c.winfo_width() - 16)
        c.create_rectangle(8, 7, width + 8, 18, fill="#25374b", width=0)
        limits = self.timeline_bounds()
        for tick in range(5):
            if limits and self.zoom.get() != "全天":
                epoch = limits[0] + (limits[1] - limits[0]) * tick / 4
                label = "24:00:00" if epoch == self.bounds[1] else camera_wall(epoch).strftime("%H:%M:%S")
            else:
                label = f"{tick * 6:02d}:00"
            c.create_text(8 + width * tick / 4, 27, anchor="w" if tick == 0 else "e" if tick == 4 else "center",
                          text=label, fill=MUTED)
        if limits:
            start, end = limits
            ranges = self.export_recordings() if self.export_open else ((s["start"], s["end"]) for s in self.segments)
            for lower, upper in ranges:
                if upper <= start or lower >= end:
                    continue
                x1 = 8 + width * (max(start, lower) - start) / (end - start)
                x2 = 8 + width * (min(end, upper) - start) / (end - start)
                c.create_rectangle(x1, 7, min(width + 8, max(x1 + 3, x2)), 18, fill=ACCENT, width=0)
        self.draw_export_range()
        self.draw_cursor()

    def draw_cursor(self):
        c = self.timeline
        c.delete("cursor")
        if self.bounds and self.cursor is not None:
            start, end = self.timeline_bounds()
            fraction = min(1, max(0, (self.cursor - start) / (end - start)))
            x = 8 + (c.winfo_width() - 16) * fraction
            c.create_line(x, 3, x, 22, fill="#ffcf78", width=2, tags="cursor")
            self.clock.configure(text=camera_wall(self.cursor).strftime("%H:%M:%S"))
        else:
            self.clock.configure(text="--:--:--")

    def timeline_bounds(self):
        if self.bounds and self.timeline_focus is not None and self.zoom.get() == "近 10 分钟":
            day_start, day_end = self.bounds
            start = max(day_start, min(self.timeline_focus - 300, day_end - 600))
            return start, start + 600
        if self.bounds and self.segments and self.zoom.get() == "录像时段":
            start, end = self.bounds
            return max(start, self.segments[0]["start"] - 4), min(end, max(s["end"] for s in self.segments) + 4)
        return self.bounds

    def zoom_timeline(self, _event=None):
        if self.zoom.get() == "近 10 分钟":
            self.timeline_focus = self.cursor
        self.draw_timeline()

    def cursor_at(self, x):
        start, end = self.timeline_bounds()
        fraction = min(1, max(0, (x - 8) / max(1, self.timeline.winfo_width() - 16)))
        return min(end - 0.01, start + (end - start) * fraction)

    def drag_start(self, event):
        if self.export_open:
            self.start_export_drag(event.x)
            return
        if not self.segments:
            return
        self.dragging = True
        self.stop_reader()
        self.drag_move(event)

    def drag_move(self, event):
        if self.export_open:
            self.move_export_drag(event.x)
            return
        if self.dragging:
            self.cursor = self.cursor_at(event.x)
            self.draw_cursor()

    def drag_end(self, event):
        if self.export_open:
            self.move_export_drag(event.x)
            self.export_drag = None
            return
        if self.dragging:
            self.dragging = False
            self.seek(self.cursor_at(event.x), self.playing)

    def jump(self, seconds):
        if self.cursor is not None:
            self.seek(self.cursor + seconds, self.playing, direction=1 if seconds > 0 else -1)

    def toggle_play(self):
        if self.cursor is None:
            return
        if self.playing:
            self.stop_reader()
            self.playing = False
            self.play_button.configure(text="播放")
        else:
            self.seek(self.cursor, True)

    def change_rate(self):
        if self.playing and self.cursor is not None:
            self.seek(self.cursor, True)

    def seek(self, epoch, playing, direction=None):
        if self.layout_count > 1:
            self.seek_grid(epoch, playing, direction)
            return
        self.stop_reader()
        if not self.segments:
            return
        rate = RATES[self.rate.get()]
        direction = direction or (-1 if rate < 0 else 1)
        start, end = self.bounds
        epoch = max(start, min(epoch, end - 0.01))
        hit = next((s for s in self.segments if s["start"] <= epoch < s["end"]), None)
        if hit is None:
            if direction > 0:
                hit = next((s for s in self.segments if s["start"] >= epoch), None)
                if hit:
                    epoch = max(start, hit["start"])
            else:
                hit = next((s for s in reversed(self.segments) if s["end"] <= epoch), None)
                if hit:
                    epoch = max(start, hit["start"], hit["end"] - 0.06)
        if hit is None:
            self.playing = False
            self.play_button.configure(text="播放")
            self.note.configure(text="这个方向暂无更多录像")
            return
        self.cursor, self.segment, self.playing = epoch, hit, playing
        self.play_button.configure(text="暂停" if playing else "播放")
        self.draw_cursor()
        path = Path(hit["path"])
        if not path.is_file():
            self.clear_video("录像文件不可读，请检查原存储硬盘")
            return
        lower = max(start, hit["start"])
        upper = min(end, hit["end"])
        self.decode_start, self.decode_end = epoch, upper
        reverse = playing and rate < 0
        if reverse:
            self.decode_start = max(lower, min(epoch, upper) - REVERSE_SECONDS * abs(rate))
            self.decode_end = min(epoch, upper)
            if self.decode_end - self.decode_start < 0.15:
                self.advance_reverse()
                return
        inputs = ["-ss", f"{max(0, self.decode_start - hit['start']):.3f}"]
        inputs += ["-t", f"{max(0.02, self.decode_end - self.decode_start):.3f}"]
        inputs += ["-i", str(path)]
        if playing:
            self.audio_inputs, self.audio_rate = inputs, rate
        self.frames = 0
        self.deadline = time.monotonic()
        try:
            self.reader = FrameReader(decode_command(self.core.ffmpeg, inputs, rate=rate if playing else 1,
                                                     reverse=reverse, single=not playing))
        except OSError:
            self.clear_video("无法打开录像文件")

    def advance_reverse(self):
        if not self.segment:
            return
        boundary = max(self.bounds[0], self.segment["start"])
        if boundary <= self.bounds[0] or not any(s["end"] <= boundary + 0.005 for s in self.segments if s != self.segment):
            self.playing = False
            self.play_button.configure(text="播放")
            self.note.configure(text="已到当天第一段录像")
            return
        self.seek(boundary - 0.005, True, -1)

    def poll_video(self):
        now = time.monotonic()
        if self.layout_count > 1:
            self.poll_grid_video(now)
            return
        live = self.mode == "live"
        if self.reader is None:
            if live and self.retry_preview(self.current, now):
                self.open_live_reader()
            return
        if live or now >= self.deadline:
            frame = self.reader.next_frame()
            if frame is not None:
                self.photo = tk.PhotoImage(data=PPM + frame, format="PPM")
                self.video.itemconfigure(self.image_item, image=self.photo)
                self.video.itemconfigure(self.empty_item, text="")
                self.start_audio()
                if live:
                    if self.preview_retries.pop(self.current, None) is not None:
                        self.core.recorder.diagnostics.event(self.current, "预览", "已恢复")
                    self.deadline = now + 20
                else:
                    rate = RATES[self.rate.get()]
                    if self.playing:
                        elapsed = self.frames * abs(rate) / FPS
                        pos = self.decode_end - elapsed if rate < 0 else self.decode_start + elapsed
                        self.cursor = min(self.bounds[1] - 0.001, self.segment["end"], max(self.bounds[0], self.segment["start"], pos))
                        self.draw_cursor()
                    self.deadline = (self.deadline if now - self.deadline <= 2 / FPS else now) + 1 / FPS
                self.frames += 1
                return
            if live:
                reason = self.reader.live_failure(now, self.deadline)
                if reason:
                    self.preview_failed(reason, now)
            elif self.reader.finished.is_set():
                self.stop_reader()
                if not self.frames:
                    self.clear_video("视频连接中断或暂无可用画面")
                elif self.playing:
                    rate = RATES[self.rate.get()]
                    if rate < 0:
                        if self.decode_start <= max(self.bounds[0], self.segment["start"]) + 0.01:
                            self.advance_reverse()
                        else:
                            self.seek(self.decode_start, True, -1)
                    elif self.decode_end >= self.bounds[1] or not any(
                            s["start"] >= self.segment["end"] - 0.01 for s in self.segments if s != self.segment):
                        self.playing = False
                        self.play_button.configure(text="播放")
                        self.note.configure(text="已播完当天录像")
                    else:
                        self.seek(self.decode_end + 0.005, True, 1)

    def seek_grid(self, epoch, playing, direction=None):
        self.stop_reader()
        if not self.grid_ranges:
            return
        rate = RATES[self.rate.get()]
        lower, upper = self.grid_ranges[0][0], self.grid_ranges[-1][1]
        epoch = min(upper - 0.01, max(lower, epoch))
        position = snap_position(self.grid_ranges, epoch, direction or (1 if rate > 0 else -1))
        if position is None:
            self.playing = False
            self.play_button.configure(text="播放")
            self.note.configure(text="这个方向暂无更多录像")
            return
        self.cursor = self.grid_origin = position
        self.playing = playing
        self.grid_started = None
        self.grid_prime_by = time.monotonic() + 1.5
        self.play_button.configure(text="暂停" if playing else "播放")
        self.draw_cursor()

    def poll_grid_video(self, now):
        if self.mode == "live":
            active = self.active_reader()
            for tile in self.video_grid.tiles:
                if tile.reader is None:
                    if self.retry_preview(tile.key, now):
                        self.start_grid_camera(tile)
                    continue
                reason = tile.poll_live(now)
                if reason:
                    self.preview_failed(reason, now, tile)
                elif tile.photo is not None:
                    if self.preview_retries.pop(tile.key, None) is not None:
                        self.core.recorder.diagnostics.event(tile.key, "预览", "已恢复")
            if active is not self.active_reader():
                self.refresh_ptz()
        elif self.mode == "playback" and self.grid_origin is not None:
            self.poll_grid_playback(now)
        self.update_grid_audio()

    def poll_grid_playback(self, now):
        rate = RATES[self.rate.get()] if self.playing else 1
        if self.grid_started is not None:
            epoch = self.grid_origin + (now - self.grid_started) * rate
            direction = 1 if rate > 0 else -1
            position = snap_position(self.grid_ranges, epoch, direction)
            if position is None:
                self.stop_reader()
                self.playing = False
                self.play_button.configure(text="播放")
                self.note.configure(text="已播完当天录像" if rate > 0 else "已到当天第一段录像")
                return
            if position != epoch:
                self.seek_grid(position, True, direction)
                return
            self.cursor = position
            self.draw_cursor()
        ready = True
        for tile in self.video_grid.tiles:
            archive = self.grid_archives.get(tile.key)
            if archive is not None:
                ready &= tile.play_at(self.core.ffmpeg, archive, self.cursor, rate, self.playing, now)
        if not self.playing and ready:
            self.grid_origin = None
        elif self.playing and self.grid_started is None and (ready or now >= self.grid_prime_by):
            self.grid_started = time.monotonic()

    def update_grid_audio(self):
        if not self.sound_on:
            return
        tile = self.video_grid.camera(self.current)
        reader = None
        if tile is not None and (self.mode == "live" or self.mode == "playback" and self.playing):
            if tile.photo is not None:
                reader = tile.reader
        if reader is not self.grid_audio_reader:
            self.stop_audio()
            self.grid_audio_reader = reader
            self.audio_tried = False
            self.audio_rate = 1 if self.mode == "live" else RATES[self.rate.get()]
            self.audio_inputs = tile.audio_at(self.cursor, self.audio_rate) if reader is not None else None
            self.start_audio()

    def dialog(self, title):
        win = tk.Toplevel(self.root, bg=PANEL, padx=15, pady=12)
        win.title(title)
        win.transient(self.root)
        win.resizable(False, False)
        if WINDOWS:
            win.after(100, lambda: self.style_caption(win))
        return win

    def credential_fields(self, parent, user_label, password_label):
        user, password = tk.StringVar(master=parent), tk.StringVar(master=parent)
        entries = []
        for name, value, hide in ((user_label, user, ""), (password_label, password, "●")):
            self.label(parent, name).pack(anchor="w", pady=(4, 2))
            entry = ttk.Entry(parent, width=36, textvariable=value, show=hide)
            entry.pack(fill="x", pady=(0, 4))
            entries.append(entry)
        entries[0].focus_set()
        return user, password, entries

    def credentials(self, title, on_submit):
        win = self.dialog(title)
        user, password, _ = self.credential_fields(win, "XT 邮箱", "XT 密码")

        def submit():
            if not user.get().strip() or not password.get():
                return
            result = user.get().strip(), password.get()
            password.set("")
            win.destroy()
            on_submit(*result)

        self.button(win, "登录", submit, accent=True).pack(anchor="e", pady=(8, 0))
        win.bind("<Return>", lambda _: submit())
        return win

    def load_account(self):
        if not self.account or self.account_busy:
            return
        self.account_busy = True
        self.show_account_name("正在检查 XT 登录…")

        def done(_value=None):
            self.account_busy = False
            session = self.account.session
            self.show_account_name(session["name"] if session else "XT 未登录")

        def failed(error):
            done()
            self.show_error(error)

        self.async_task(self.account.routers, done, failed)

    def account_dialog(self):
        if not self.require_core() or self.account_busy:
            return
        win = self.dialog("XT 账号")
        session = self.account.session
        self.label(win, session["name"] if session else "当前未登录", bold=True, size=14).pack(anchor="w")
        self.label(win, "使用同一 Windows 用户登录 XT 盒子后，可自动登录监控助手。",
                   color=MUTED, wrap=360).pack(anchor="w", pady=8)
        row = ttk.Frame(win)
        row.pack(fill="x")
        self.button(row, "检查登录状态", lambda: (win.destroy(), self.load_account())).pack(side="left")
        if session:
            self.button(row, "退出登录", lambda: (win.destroy(), self.logout())).pack(side="right")
        else:
            self.button(row, "使用 XT 账号登录", lambda: (win.destroy(), self.login()), accent=True).pack(side="right")

    def login(self):
        def submit(email, password):
            self.account_busy = True

            def done(session):
                self.account_busy = False
                self.show_account_name(session["name"])

            def failed(error):
                self.account_busy = False
                self.show_error(error)

            self.async_task(lambda: self.account.login(email, password), done, failed)

        self.credentials("登录 XT 账号", submit)

    def logout(self):
        self.account_busy = True

        def done(_value=None):
            self.account_busy = False
            self.show_account_name("XT 未登录")

        def failed(error):
            done()
            self.show_error(error)

        self.async_task(self.account.logout, done, failed)

    def close_discovery(self):
        if self.discovery_panel is not None:
            self.discovery_panel.destroy()
            self.discovery_panel = None
            self.monitor_panel.pack(fill="both", expand=True)
            self.discover_button.focus_set()

    def discovery(self):
        if not self.require_core():
            return
        if self.discovery_panel is not None:
            return
        self.close_calendar()
        panel = self.discovery_panel = tk.Frame(self.workspace, bg=PANEL, padx=15, pady=12)
        self.monitor_panel.pack_forget()
        panel.pack(fill="both", expand=True)
        heading = tk.Frame(panel, bg=PANEL)
        heading.pack(fill="x", pady=(0, 8))
        self.label(heading, "发现并添加摄像机", size=16, bold=True).pack(side="left")
        self.button(heading, "返回工作台", self.close_discovery).pack(side="right")
        results = tk.Frame(panel, bg=PANEL)
        results.pack(fill="both", expand=True)
        toolbar = ttk.Frame(results)
        toolbar.pack(fill="x", pady=(8, 5))
        remote_row = ttk.Frame(results)
        remote_row.pack(fill="x", pady=(0, 8))
        network = tk.StringVar()
        router = tk.StringVar()
        choices = {}
        ttk.Label(remote_row, text="XT 网络").pack(side="left", padx=(0, 6))
        network_box = ttk.Combobox(remote_row, state="readonly", textvariable=network, width=19)
        network_box.pack(side="left", padx=(0, 9))
        ttk.Label(remote_row, text="现场路由器").pack(side="left", padx=(0, 6))
        combo = ttk.Combobox(remote_row, state="readonly", textvariable=router, width=18)
        combo.pack(side="left", padx=(0, 7))
        message = self.label(results, "可搜索本机局域网，或选择已连接的 XT 网络和现场路由器。", color=MUTED, wrap=560)
        device_list = ttk.Frame(results)
        devices = ttk.Treeview(device_list, columns=("ip", "source"), show="tree headings", height=7, selectmode="browse")
        scrollbar = ttk.Scrollbar(device_list, orient="vertical", command=devices.yview)
        devices.configure(yscrollcommand=scrollbar.set)
        scrollbar.pack(side="right", fill="y")
        devices.pack(side="left", fill="both", expand=True)
        devices.heading("#0", text="摄像机")
        devices.heading("ip", text="地址")
        devices.heading("source", text="发现来源")
        devices.column("#0", width=190)
        devices.column("ip", width=130)
        devices.column("source", width=170)
        candidates = {}

        def clear_results():
            for key in devices.get_children():
                devices.delete(key)
            candidates.clear()

        def select_network(_event=None):
            clear_results()
            router_names = list(choices.get(network.get(), {}))
            combo.configure(values=router_names)
            router.set(router_names[0] if router_names else "")

        def scan(router_id=None, network_id=None):
            clear_results()
            message.configure(text="正在搜索，请稍候…")
            local_button.state(["disabled"])
            remote_button.state(["disabled"])
            routers_button.state(["disabled"])
            for box in (network_box, combo):
                box.state(["disabled"])

            def complete():
                local_button.state(["!disabled"])
                remote_button.state(["!disabled"])
                routers_button.state(["!disabled"])
                for box in (network_box, combo):
                    box.state(["!disabled"])

            def done(result):
                if self.discovery_panel is not panel:
                    return
                complete()
                for device in result:
                    key = device["key"]
                    candidates[key] = device
                    devices.insert("", "end", iid=key, text=device["name"] or "ONVIF 摄像机",
                                   values=(device["ip"], device["source"]))
                message.configure(text=f"找到 {len(result)} 台摄像机" if result else "未发现摄像机，请检查 ONVIF 和网络")

            def failed(error):
                if self.discovery_panel is panel:
                    complete()
                    message.configure(text=str(error) if isinstance(error, ValueError) else "搜索失败，请检查网络")

            self.async_task(lambda: self.core.found(router_id, network_id), done, failed)

        def load_routers():
            if self.account_busy:
                message.configure(text="正在检查 XT 登录，请稍后刷新路由器")
                return
            self.account_busy = True
            routers_button.state(["disabled"])
            message.configure(text="正在加载现场路由器…")

            def done(values):
                self.account_busy = False
                session = self.account.session
                self.show_account_name(session["name"] if session else "XT 未登录")
                if self.discovery_panel is not panel:
                    return
                routers_button.state(["!disabled"])
                choices.clear()
                for item in values:
                    if not item["online"] or not item["onvif"]:
                        continue
                    for entry in item.get("networks", []):
                        label = f"{entry['name']} · {entry['id'][-6:]}"
                        choices.setdefault(label, {})[f"{item['name']} #{item['id']}"] = (item["id"], entry["id"])
                network_box.configure(values=list(choices))
                network.set(next(iter(choices), ""))
                select_network()
                message.configure(text="选择 XT 网络和现场路由器后点「代搜」" if choices else
                                  "请先登录 XT 盒子或 XT 账号" if not session else
                                  "当前已连接的 XT 网络中暂无可代搜的路由器，请检查网络和现场路由器绑定")

            def failed(error):
                done([])
                if self.discovery_panel is panel:
                    message.configure(text=str(error))

            self.async_task(lambda: self.account.routers(connected_xt_networks()), done, failed)

        def search_router():
            selected = choices.get(network.get(), {}).get(router.get())
            if selected:
                scan(*selected)
            else:
                message.configure(text="请先选择 XT 网络和现场路由器")

        def add():
            selected = devices.selection()
            if not selected:
                return
            key = selected[0]
            camera = candidates[key]
            results.pack_forget()
            form = tk.Frame(panel, bg=PANEL)
            form.pack(anchor="nw", pady=(10, 0))
            self.label(form, camera["name"] or camera["ip"], size=13, bold=True).pack(anchor="w", pady=(0, 6))
            user, password, entries = self.credential_fields(form, "ONVIF 用户名", "摄像机密码")
            substream = tk.BooleanVar(master=form, value=True)
            stream_option = ttk.Checkbutton(form, text="优先使用子码流", variable=substream)
            stream_option.pack(anchor="w")
            hint = self.label(form, "", color=MUTED, wrap=500)
            hint.pack(anchor="w", pady=(6, 0))
            actions = ttk.Frame(form)
            actions.pack(fill="x", pady=(6, 0))

            def back():
                password.set("")
                form.destroy()
                results.pack(fill="both", expand=True)
                devices.focus_set()

            def submit(_event=None):
                if confirm.instate(["disabled"]):
                    return
                name, secret, prefer_substream = user.get().strip(), password.get(), substream.get()
                if not name or not secret:
                    hint.configure(text="请输入摄像机的 ONVIF 账号和密码")
                    return
                password.set("")
                hint.configure(text="正在验证摄像机…")
                for widget in (*entries, stream_option, back_button, confirm):
                    widget.state(["disabled"])

                def done(saved):
                    active = self.discovery_panel is panel
                    if active:
                        self.close_discovery()
                    self.refresh_cameras(saved if active else None)
                    self.note.configure(text="摄像机已添加")

                def failed(error):
                    if self.discovery_panel is panel:
                        for widget in (*entries, stream_option, back_button, confirm):
                            widget.state(["!disabled"])
                        hint.configure(text=str(error) if isinstance(error, ValueError) else "添加失败，请检查网络")
                        entries[1].focus_set()

                self.async_task(lambda: self.core.add_camera({"key": key, "user": name, "password": secret,
                                                              "substream": prefer_substream}), done, failed)

            back_button = self.button(actions, "返回搜索结果", back)
            back_button.pack(side="left", padx=(0, 8))
            confirm = self.button(actions, "验证并添加", submit, accent=True)
            confirm.pack(side="right")
            for entry in entries:
                entry.bind("<Return>", submit)

        local_button = self.button(toolbar, "搜索本机网络", scan, accent=True)
        local_button.pack(side="left", padx=(0, 7))
        routers_button = self.button(toolbar, "加载现场路由器", load_routers)
        routers_button.pack(side="left", padx=(0, 7))
        self.button(toolbar, "管理路由器", lambda: webbrowser.open(self.core.site + "/user/routers")).pack(side="left")
        remote_button = self.button(remote_row, "代搜", search_router)
        remote_button.pack(side="left")
        network_box.bind("<<ComboboxSelected>>", select_network)
        combo.bind("<<ComboboxSelected>>", lambda _: clear_results())
        message.pack(anchor="w", pady=(0, 8))
        self.button(results, "添加选中的摄像机", add, accent=True).pack(side="bottom", anchor="e", pady=(10, 0))
        device_list.pack(fill="both", expand=True)
        devices.bind("<Double-1>", lambda _: add())
        devices.bind("<Return>", lambda _: add())
        local_button.focus_set()
        if self.account.session and not self.account_busy:
            load_routers()

    def open_export(self):
        if self.export_open:
            self.close_export()
            return
        if self.cursor is None:
            self.note.configure(text="请选择有录像的日期")
            return
        if self.export_job:
            self.note.configure(text="已有片段正在导出")
            return
        self.export_previous_zoom = self.zoom.get()
        self.export_open = True
        self.export_folder.set(self.disk.get())
        self.export_panel.pack(fill="x", pady=(6, 0))
        self.timeline.configure(cursor="crosshair")
        self.preset_export(30)

    def close_export(self):
        if not self.export_open:
            return
        self.export_open = False
        self.export_range = None
        self.export_drag = None
        self.export_panel.pack_forget()
        self.timeline.configure(cursor="")
        self.zoom.set(self.export_previous_zoom)
        self.zoom_timeline()

    def export_recordings(self):
        if self.layout_count > 1:
            archive = self.grid_archives.get(self.current)
            return [(clip.start, clip.end) for clip in archive.clips] if archive else []
        return [(segment["start"], segment["end"]) for segment in self.segments]

    def preset_export(self, seconds):
        first = min(int(self.cursor), self.bounds[1] - 1)
        last = min(self.bounds[1], first + seconds)
        self.timeline_focus = (first + last) / 2
        self.zoom.set("近 10 分钟")
        self.set_export_range(first, last)
        self.draw_timeline()

    def set_export_range(self, first, last):
        self.export_start.set(camera_wall(first).strftime("%H:%M:%S"))
        self.export_end.set("24:00:00" if last == self.bounds[1] else camera_wall(last).strftime("%H:%M:%S"))

    def zoom_export_range(self, _event=None):
        if self.export_range and self.export_range[1] - self.export_range[0] <= 600:
            self.timeline_focus = sum(self.export_range) / 2
            self.zoom.set("近 10 分钟")
            self.draw_timeline()

    def update_export_range(self, *_):
        if not self.export_open:
            return
        self.export_range = None
        enabled = False

        def position(text):
            clock = datetime.strptime(text, "%H:%M:%S").time()
            return self.bounds[0] + clock.hour * 3600 + clock.minute * 60 + clock.second

        try:
            first = position(self.export_start.get().strip())
            end_text = self.export_end.get().strip()
            last = self.bounds[1] if end_text == "24:00:00" else position(end_text)
        except ValueError:
            hint = "请输入时:分:秒，例如 14:28:18"
        else:
            if last <= first:
                hint = "终点必须晚于起点"
            else:
                self.export_range = first, last
                duration = last - first
                recorded = sum(end - start for start, end in merge_ranges(
                    (max(first, start), min(last, end)) for start, end in self.export_recordings()
                    if end > first and start < last))
                if duration > 3600:
                    hint = "单次最多导出 1 小时"
                elif recorded < 0.08:
                    hint = "选中时段内无录像"
                else:
                    enabled = True
                    minutes, seconds = divmod(int(duration), 60)
                    hint = f"已选 {minutes:02d}:{seconds:02d} · 1 个 MP4 · 拖动时间轴或两端手柄可调整"
                    if duration - recorded >= 1:
                        hint += " · 跳过无录像时段"
        self.export_button.state(["!disabled" if enabled else "disabled"])
        self.export_info.configure(text=hint, fg=MUTED if enabled else "#f0c885")
        self.draw_export_range()

    def draw_export_range(self):
        c = self.timeline
        c.delete("export-range")
        if not self.export_open or not self.export_range:
            return
        start, end = self.timeline_bounds()
        first, last = self.export_range
        if last <= start or first >= end:
            return
        scale = max(1, c.winfo_width() - 16) / (end - start)
        x1, x2 = 8 + (max(start, first) - start) * scale, 8 + (min(end, last) - start) * scale
        c.create_rectangle(x1, 6, x2, 20, fill="#e3ae51", stipple="gray50", outline="#ffe19d", tags="export-range")
        for value, x in ((first, x1), (last, x2)):
            if start <= value <= end:
                c.create_rectangle(x - 2, 3, x + 2, 22, fill="#ffe19d", width=0, tags="export-range")
        c.tag_raise("cursor")

    def start_export_drag(self, x):
        start, end = self.timeline_bounds()
        if self.export_range:
            scale = max(1, self.timeline.winfo_width() - 16) / (end - start)
            handles = [(abs(x - 8 - (value - start) * scale), index)
                       for index, value in enumerate(self.export_range) if start <= value <= end]
            if handles:
                distance, index = min(handles)
                if distance <= 8:
                    self.export_drag = (index, self.export_range[1 - index])
                    return
        self.export_drag = (None, min(round(self.cursor_at(x)), self.bounds[1] - 1))

    def move_export_drag(self, x):
        if self.export_drag is None:
            return
        handle, fixed = self.export_drag
        value = round(self.cursor_at(x))
        if handle == 0:
            first, last = min(value, fixed - 1), fixed
        elif handle == 1:
            first, last = fixed, max(value, fixed + 1)
        else:
            first, last = sorted((fixed, value))
            last = max(first + 1, last)
        self.set_export_range(first, last)

    def submit_export(self):
        if not self.export_range or self.export_button.instate(["disabled"]):
            return
        first, last = self.export_range
        offset = self.grid_offset if self.layout_count > 1 else None
        try:
            self.export_job = self.core.start_export(
                {"id": self.current, "start": first - (offset or 0), "end": last - (offset or 0),
                 "path": self.export_folder.get().strip()},
                camera_time=offset is None)
        except (ValueError, OSError) as error:
            self.export_info.configure(text=str(error), fg="#f0c885")
            return
        self.close_export()
        self.note.configure(text="正在合并导出 1 个 MP4…")

    def poll_export(self):
        if not self.export_job:
            return
        result = self.core.jobs.get(self.export_job, {})
        if result.get("pending"):
            return
        self.export_job = None
        if path := result.get("path"):
            message = "已导出到 " + path
            if WINDOWS:
                try:
                    os.startfile(Path(path).parent)
                except OSError:
                    message += " · 无法自动打开目录"
            self.note.configure(text=message)
        else:
            self.note.configure(text=result.get("error", "导出失败"))

    def close(self, *, updating=False):
        if self.closing:
            return
        if not updating and self.export_job and not messagebox.askyesno(
                "退出 XT 监控助手", "片段仍在导出。确定退出？", parent=self.root):
            return
        if not updating and self.core and self.core.recorder.jobs and not messagebox.askyesno(
                "退出 XT 监控助手", "退出会停止本机录像。可最小化窗口继续录像。确定退出？", parent=self.root):
            return
        if self.closing:
            return
        self.closing = True
        self.stop_reader()
        if not self.core:
            self.destroy()
            return
        self.note.configure(text="正在保存最后一段录像…")
        self.core.recorder.stop_event.set()

        def finish():
            self.core.recorder.join()
            self.core.store.media_paths.close()

        self.async_task(finish, lambda _: self.destroy())

    def destroy(self):
        self.closed = True
        self.root.destroy()


def main():
    if WINDOWS:
        tie_children_to_app()
        try:
            ctypes.windll.shcore.SetProcessDpiAwareness(1)
        except OSError:
            pass
    directory = Path(os.environ.get("LOCALAPPDATA", Path.home())) / "XTMonitor"
    directory.mkdir(parents=True, exist_ok=True)
    root = tk.Tk()
    with (directory / "desktop.lock").open("a+b") as lock:
        if WINDOWS:
            import msvcrt
            try:
                lock.seek(0)
                msvcrt.locking(lock.fileno(), msvcrt.LK_NBLCK, 1)
            except OSError:
                window = ctypes.windll.user32.FindWindowW(None, "XT 监控助手")
                if window:
                    ctypes.windll.user32.ShowWindow(window, 9)
                    ctypes.windll.user32.SetForegroundWindow(window)
                root.destroy()
                return
        upgrade_event = UpgradeEvent() if WINDOWS else None
        try:
            Desktop(root, directory, upgrade_event=upgrade_event)
            root.mainloop()
        finally:
            if upgrade_event:
                upgrade_event.close()


if __name__ == "__main__":
    main()
