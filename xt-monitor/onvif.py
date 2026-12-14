"""Authenticated ONVIF requests. All device traffic stays on the chosen IPv4."""
import base64
from copy import copy
from datetime import datetime, timedelta, timezone
import hashlib
from http.client import HTTPException
import os
import re
import time
import xml.etree.ElementTree as ET
from urllib import request
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlsplit
from uuid import uuid4
from xml.sax.saxutils import escape

from onvif_discovery import camera_url

DEVICE = "http://www.onvif.org/ver10/device/wsdl"
MEDIA = "http://www.onvif.org/ver10/media/wsdl"
MEDIA2 = "http://www.onvif.org/ver20/media/wsdl"
PTZ = "http://www.onvif.org/ver20/ptz/wsdl"
SCHEMA = "http://www.onvif.org/ver10/schema"
SOAP = "http://www.w3.org/2003/05/soap-envelope"
ADDRESSING = "http://www.w3.org/2005/08/addressing"


def clock_value(node):
    if node is None:
        return None
    fields = ("{*}Date/{*}Year", "{*}Date/{*}Month", "{*}Date/{*}Day",
              "{*}Time/{*}Hour", "{*}Time/{*}Minute", "{*}Time/{*}Second")
    try:
        return datetime(*(int(node.findtext(field)) for field in fields), tzinfo=timezone.utc)
    except (TypeError, ValueError):
        return None


def clock_values(response):
    """Represent the camera's local clock on a timezone-free timeline."""
    utc = clock_value(response.find(".//{*}UTCDateTime"))
    local = clock_value(response.find(".//{*}LocalDateTime"))
    if local is None and utc is not None:
        tz = (response.findtext(".//{*}TimeZone/{*}TZ") or "").strip()
        if tz in ("UTC", "GMT"):
            local = utc
        else:
            # ONVIF uses POSIX TZ signs, so CST-8 means UTC+08:00.
            fixed = re.fullmatch(r"(?:[A-Za-z]{3,}|<[A-Za-z0-9+\-]+>)([+-]?)([0-9]{1,2})(?::([0-5][0-9])(?::([0-5][0-9]))?)?", tz)
            if fixed and int(fixed[2]) <= 24:
                offset = timedelta(hours=int(fixed[2]), minutes=int(fixed[3] or 0), seconds=int(fixed[4] or 0))
                local = utc + (offset if fixed[1] == "-" else -offset)
    return utc, local


class NoRedirect(request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class OnvifConnectionError(ValueError):
    def __init__(self, address, operation, phase, error):
        reason = error.reason if isinstance(error, URLError) else error
        code = getattr(reason, "winerror", None) or getattr(reason, "errno", None)
        detail = type(reason).__name__ if not isinstance(reason, str) else type(error).__name__
        if isinstance(code, int):
            detail += f" {code}"
        super().__init__(f"ONVIF {operation} 无法连接 {address}（{phase}，{detail}）")


class OnvifXmlError(ValueError):
    def __init__(self, operation, raw, error):
        detail = f"，第 {error.position[0]} 行第 {error.position[1]} 列，错误码 {error.code}" if isinstance(error, ET.ParseError) else ""
        super().__init__(f"ONVIF {operation} 响应无法解析为 XML（{len(raw)} 字节{detail}）")
        self.person_hints = [
            name for name in ("PeopleDetector", "IsPeople")
            if operation == "GetEventProperties" and re.search(rb"\b" + name.encode("ascii") + rb"\b", raw)
        ]


class Camera:
    def __init__(self, endpoint, address, username, password):
        self.endpoint = endpoint
        self.address = address
        self.username = username
        self.password = password
        self.offset = timedelta()
        self.services = {}
        self.passwords = request.HTTPPasswordMgrWithDefaultRealm()
        self.http = request.build_opener(request.ProxyHandler({}), NoRedirect(),
                                         request.HTTPDigestAuthHandler(self.passwords))

    def soap(self, endpoint, namespace, operation, fields="", authenticate=True, *,
             action=None, reference_parameters=(), timeout=5):
        endpoint = camera_url(endpoint, self.address)
        header = ""
        if action:
            header = (f'<a:Action>{escape(action)}</a:Action><a:To>{escape(endpoint)}</a:To>'
                      f'<a:MessageID>urn:uuid:{uuid4()}</a:MessageID>')
            for parameter in reference_parameters:
                item = copy(parameter)
                item.set(f"{{{ADDRESSING}}}IsReferenceParameter", "true")
                header += ET.tostring(item, encoding="unicode")
        if authenticate:
            nonce = os.urandom(16)
            created = (datetime.now(timezone.utc) + self.offset).strftime("%Y-%m-%dT%H:%M:%SZ")
            digest = base64.b64encode(hashlib.sha1(nonce + created.encode() + self.password.encode()).digest()).decode()
            header += f"""<wsse:Security s:mustUnderstand="1"
            xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"
            xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">
            <wsse:UsernameToken><wsse:Username>{escape(self.username)}</wsse:Username>
            <wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">{digest}</wsse:Password>
            <wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">{base64.b64encode(nonce).decode()}</wsse:Nonce>
            <wsu:Created>{created}</wsu:Created></wsse:UsernameToken></wsse:Security>"""
            self.passwords.add_password(None, endpoint, self.username, self.password)
        if header:
            header = f"<s:Header>{header}</s:Header>"
        body = f"""<s:Envelope xmlns:s="{SOAP}" xmlns:m="{namespace}" xmlns:tt="{SCHEMA}" xmlns:a="{ADDRESSING}">
        {header}<s:Body><m:{operation}>{fields}</m:{operation}></s:Body></s:Envelope>"""
        action = action or f"{namespace}/{operation}"
        req = request.Request(endpoint, body.encode(), {
            "Content-Type": f'application/soap+xml; charset=utf-8; action="{action}"'})
        phase = "连接或等待响应头"
        try:
            with self.http.open(req, timeout=timeout) as response:
                phase = "读取响应正文"
                raw = response.read(1024 * 1024 + 1)
        except HTTPError as exc:
            exc.close()
            raise ValueError(f"ONVIF {operation} 请求失败（HTTP {exc.code}），请检查 ONVIF 账号和权限") from None
        except (URLError, OSError, HTTPException) as exc:
            raise OnvifConnectionError(self.address, operation, phase, exc) from None
        if len(raw) > 1024 * 1024:
            raise ValueError(f"ONVIF {operation} 响应超过 1 MiB")
        if b"\x00" in raw or b"<!DOCTYPE" in raw or b"<!ENTITY" in raw:
            raise ValueError(f"ONVIF {operation} 响应包含不支持的 XML 编码或文档类型声明")
        try:
            root = ET.fromstring(raw)
        except (ET.ParseError, LookupError) as exc:
            raise OnvifXmlError(operation, raw, exc) from None
        if root.find(f".//{{{SOAP}}}Fault") is not None:
            raise ValueError(f"ONVIF {operation} 被摄像机拒绝，请检查 ONVIF 账号和权限")
        return root

    def synchronize_clock(self):
        try:
            self.sample_clock()
        except ValueError:
            pass

    def sample_clock(self):
        for authenticated in (False, True):
            sent = time.time()
            try:
                result = self.soap(self.endpoint, DEVICE, "GetSystemDateAndTime", authenticate=authenticated)
            except ValueError:
                if not authenticated:
                    continue
                raise
            received = time.time()
            midpoint = (sent + received) / 2
            utc, local = clock_values(result)
            if utc is not None:
                self.offset = timedelta(seconds=utc.timestamp() + 0.5 - midpoint)
            if local is not None and 0 <= received - sent <= 5:
                return local.timestamp() + 0.5 - midpoint
        raise ValueError("摄像机未返回可用的本地时间")

    def profiles(self):
        self.synchronize_clock()
        services = {}
        try:
            result = self.soap(self.endpoint, DEVICE, "GetServices", "<m:IncludeCapability>false</m:IncludeCapability>")
            for service in result.findall(".//{*}Service"):
                namespace = service.findtext("{*}Namespace")
                if namespace in (MEDIA, MEDIA2, PTZ):
                    services[namespace] = camera_url(service.findtext("{*}XAddr"), self.address, pin=True)
        except ValueError:
            pass
        if MEDIA not in services:
            try:
                result = self.soap(self.endpoint, DEVICE, "GetCapabilities", "<m:Category>Media</m:Category>")
                endpoint = result.findtext(".//{*}Media/{*}XAddr")
                if endpoint:
                    services[MEDIA] = camera_url(endpoint, self.address, pin=True)
            except ValueError:
                if MEDIA2 not in services:
                    raise
        self.services = services
        last_error = ValueError("摄像机没有提供可用的 ONVIF 视频配置")
        for namespace in (MEDIA, MEDIA2):
            if namespace not in services:
                continue
            endpoint = services[namespace]
            try:
                result = self.soap(endpoint, namespace, "GetProfiles")
                profiles = [node for node in result.findall(".//{*}Profiles") if node.get("token")]
                if profiles:
                    return namespace, endpoint, profiles
            except ValueError as exc:
                last_error = exc
        raise last_error

    def stream(self, prefer_substream):
        namespace, endpoint, profiles = self.profiles()

        def resolution(profile):
            node = profile.find(".//{*}Resolution")
            try:
                return int(node.findtext("{*}Width")) * int(node.findtext("{*}Height"))
            except (AttributeError, TypeError, ValueError):
                return 0

        if any(map(resolution, profiles)):
            profiles.sort(key=resolution, reverse=not prefer_substream)
        elif prefer_substream and len(profiles) > 1:
            profiles = [profiles[1], profiles[0], *profiles[2:]]
        profile = profiles[0]
        token = escape(profile.get("token"))
        if namespace == MEDIA:
            fields = ("<m:StreamSetup><tt:Stream>RTP-Unicast</tt:Stream>"
                      "<tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport></m:StreamSetup>"
                      f"<m:ProfileToken>{token}</m:ProfileToken>")
        else:
            fields = f"<m:Protocol>RtspUnicast</m:Protocol><m:ProfileToken>{token}</m:ProfileToken>"
        result = self.soap(endpoint, namespace, "GetStreamUri", fields)
        value = result.findtext(".//{*}Uri")
        if value:
            parsed = urlsplit(value)
            value = parsed._replace(netloc=parsed.netloc.rsplit("@", 1)[-1]).geturl()
        uri = camera_url(value, self.address, ("rtsp",), pin=True)
        encoding = profile.findtext(".//{*}VideoEncoderConfiguration/{*}Encoding", "")
        return uri, encoding.lower()

    def ptz_profile(self):
        _, _, profiles = self.profiles()
        endpoint = self.services.get(PTZ)
        if endpoint is None:
            try:
                result = self.soap(self.endpoint, DEVICE, "GetCapabilities", "<m:Category>PTZ</m:Category>")
                url = result.findtext(".//{*}PTZ/{*}XAddr")
                if url:
                    endpoint = camera_url(url, self.address, pin=True)
            except ValueError:
                pass
        if not endpoint:
            raise ValueError("摄像机未开放 ONVIF 云台")
        for profile in profiles:
            config = profile.find(".//{*}PTZConfiguration")
            if config is None:
                config = profile.find(".//{*}Configurations/{*}PTZ")
            if config is not None:
                return endpoint, profile.get("token")
        raise ValueError("摄像机的 ONVIF 视频通道没有云台配置")

    def move(self, endpoint, token, direction):
        x, y = {"左": (-0.4, 0), "右": (0.4, 0), "上": (0, 0.4), "下": (0, -0.4)}[direction]
        profile = f"<m:ProfileToken>{escape(token)}</m:ProfileToken>"
        vector = f'<tt:PanTilt x="{x:g}" y="{y:g}"/>'
        try:
            self.soap(endpoint, PTZ, "ContinuousMove",
                      profile + f"<m:Velocity>{vector}</m:Velocity><m:Timeout>PT1S</m:Timeout>")
            time.sleep(0.28)
        finally:
            try:
                self.soap(endpoint, PTZ, "Stop", profile + "<m:PanTilt>true</m:PanTilt>")
            except ValueError:
                pass


def authenticated_rtsp(uri, username, password):
    url = urlsplit(uri)
    return url._replace(netloc=f"{quote(username, safe='')}:{quote(password, safe='')}@{url.netloc}").geturl()
