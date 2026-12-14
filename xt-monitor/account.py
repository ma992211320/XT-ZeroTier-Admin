"""Remember an app-scoped XT session and exchange the existing XT Box login."""
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import tempfile
from urllib.parse import urlencode

from recorder import protect


def is_token(value):
    return isinstance(value, str) and re.fullmatch(r"[a-fA-F0-9]{32,128}", value) is not None


class Account:
    def __init__(self, core, directory, *, cipher=protect, box_file=None):
        self.core = core
        self.cipher = cipher
        appdata = os.environ.get("APPDATA")
        self.box_file = box_file or (Path(appdata) / "XTBox" / "token.bin" if appdata else None)
        self.path = directory / "account.bin"
        self.opt_out = directory / "boxsso-off"
        self.session = None

    def load(self, path):
        if path is None:
            return None
        try:
            with path.open("rb") as source:
                data = source.read(65537)
            if 0 < len(data) <= 65536:
                return self.cipher(data, decrypt=True)
        except (OSError, ValueError):
            pass
        return None

    def read_session(self):
        try:
            value = json.loads(self.load(self.path) or b"{}")
            if isinstance(value, dict) and is_token(value.get("token")):
                return value
        except ValueError:
            pass
        return None

    def save(self, data, box=""):
        token = data.get("token")
        if not is_token(token):
            raise ValueError("XT 站点未返回有效的登录会话")
        user = data.get("user") or {}
        session = {"token": token, "name": user.get("username") or user.get("email") or "XT 账号", "box": box}
        encrypted = self.cipher(json.dumps(session, ensure_ascii=False).encode())
        with tempfile.NamedTemporaryFile(dir=self.path.parent, delete=False) as file:
            scratch = Path(file.name)
            file.write(encrypted)
        try:
            scratch.replace(self.path)
        finally:
            scratch.unlink(missing_ok=True)
        self.use(session)
        return session

    def use(self, session):
        if self.session != session:
            self.core.use_token(session["token"] if session else None)
            self.session = session

    def box(self):
        if self.opt_out.exists():
            return None
        try:
            token = (self.load(self.box_file) or b"").decode("ascii").strip()
        except UnicodeDecodeError:
            return None
        return token if is_token(token) else None

    def restore(self):
        remembered = self.read_session()
        box = self.box()
        source = hashlib.sha256(box.encode()).hexdigest() if box else ""
        if box and (not remembered or remembered.get("box") != source):
            self.use(None)
            return self.handoff(box, source)
        self.use(remembered)
        return remembered

    def handoff(self, box, source):
        data = self.core.cloud("/api/box/handoff", {"app": "monitor", "device_name": socket.gethostname()},
                               bearer=box)
        return self.save(data, source)

    def routers(self, connected_networks=None):
        path = "/api/monitor/routers"
        if connected_networks is not None:
            path += "?" + urlencode({"connected_networks": ",".join(connected_networks)})
        self.restore()
        if not self.core.token:
            return []
        try:
            return self.core.cloud(path)
        except ValueError:
            if self.core.token:
                raise
        # An expired app session can be renewed from the still valid Box login.
        self.path.unlink(missing_ok=True)
        self.use(None)
        box = self.box()
        if box:
            self.handoff(box, hashlib.sha256(box.encode()).hexdigest())
            return self.core.cloud(path)
        return []

    def login(self, email, password):
        data = self.core.cloud("/api/desktop/login", {"email": email, "password": password,
                                                      "product": "client", "device_name": "XT 监控助手"},
                               bearer="")
        self.opt_out.unlink(missing_ok=True)
        box = self.box()
        return self.save(data, hashlib.sha256(box.encode()).hexdigest() if box else "")

    def logout(self):
        token = self.core.token
        self.opt_out.write_text("1", encoding="ascii")
        self.path.unlink(missing_ok=True)
        self.use(None)
        if token:
            self.core.cloud("/api/desktop/logout", {}, bearer=token)
