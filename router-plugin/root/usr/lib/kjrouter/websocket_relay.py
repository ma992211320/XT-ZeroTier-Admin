"""Bounded RFC6455 client for the router's locally configured ttyd only."""
import base64
import hashlib
from http import client as http_client
import json
import ipaddress
import os
import re
import socket
import shutil
import ssl
import struct
import threading
import time
import urllib.parse

LIMIT = 262144
CHANNELS = {}
LOCK = threading.Lock()


def authorize(cookie, command):
    # Some QWRT LuCI releases do not expose a luci-base access-group ACL.
    # Prefer rpcd, then ask LuCI itself to validate the same cookie.
    if not isinstance(cookie, str) or re.search(r'[\r\n]', cookie):
        raise ValueError('路由器登录凭据格式不正确')
    tokens = re.findall(r'(?:^|;\s*)sysauth(?:_http|_https)?=([a-f0-9]{32})(?=;|$)', cookie)
    if not tokens:
        code = 'cookie-missing' if not re.search(r'(?:^|;\s*)sysauth(?:_http|_https)?=', cookie) else 'cookie-format'
        raise ValueError('远程后台没有取得有效的 LuCI 登录凭据 [' + code + ']；请从网站重新进入并登录')
    for token in tokens:
        result = command(['ubus', 'call', 'session', 'access', json.dumps({
            'ubus_rpc_session': token, 'scope': 'access-group',
            'object': 'luci-base', 'function': 'read'})], check=False)
        try:
            if json.loads(result).get('access') is True:
                return
        except (ValueError, AttributeError):
            pass
        # Query the session identity directly: ACL group names vary by firmware.
        result = command(['ubus', 'call', 'session', 'get', json.dumps({'ubus_rpc_session': token})], check=False)
        try:
            data = json.loads(result)
            if isinstance(data, dict) and isinstance(data.get('values'), dict) and data['values'].get('username') == 'root':
                return
        except ValueError:
            pass
        # Older Lua LuCI owns sessions independently of rpcd. Use its official
        # reader (which checks session expiry), never merely trust a cookie/file.
        lua = shutil.which('lua')
        if lua:
            code = "local ok,m=pcall(require,'luci.sauth');if not ok then return end;local ok,s=pcall(m.read,os.getenv('KJROUTER_LUCI_SESSION'));if ok and type(s)=='table' and (s.user=='root' or s.username=='root') then io.write('valid-root') end"
            result = command([lua, '-e', code], check=False, env=dict(os.environ, KJROUTER_LUCI_SESSION=token))
            if result == 'valid-root':
                return
    diagnostics = []
    if luci_authenticated(cookie, tokens, diagnostics):
        return
    raise ValueError('LuCI 登录会话校验未通过 [auth-v3; ' + ', '.join(diagnostics) + ']；请反馈此完整提示以继续排查')


def luci_authenticated(cookie, tokens, diagnostics=None):
    diagnostics = diagnostics if diagnostics is not None else []
    conn = http_client.HTTPConnection('127.0.0.1', 80, timeout=8)
    try:
        conn.request('GET', '/cgi-bin/luci/admin/status/overview', headers={
            'Host': '127.0.0.1', 'Cookie': cookie, 'Accept-Encoding': 'identity'})
        response = conn.getresponse()
        body = response.read(1048577)
        diagnostics.append('http=' + str(response.status))
        if response.status != 200 or response.getheader('X-LuCI-Login-Required') or len(body) > 1048576:
            diagnostics.append('login-required' if response.getheader('X-LuCI-Login-Required') else 'response-rejected')
            return False
        html = body.decode('utf-8', errors='replace')
        if re.search(r'name\s*=\s*[\x22\x27]luci_password[\x22\x27]', html, re.I):
            diagnostics.append('login-form')
            return False
        # Legacy Lua LuCI renders an authenticated logout link; newer LuCI
        # embeds the validated session id in its bootstrap configuration.
        if re.search(r'href\s*=\s*[\x22\x27]/cgi-bin/luci/(?:;stok=[a-f0-9]+/)?(?:admin/)?logout(?:[/?\x22\x27])', html, re.I):
            return True
        sessions = re.findall(r'[\x22\x27]?sessionid[\x22\x27]?\s*:\s*[\x22\x27]([a-f0-9]{32})[\x22\x27]', html)
        valid = any(token in sessions and token != '0' * 32 for token in tokens)
        if not valid:
            diagnostics.append('session-marker-missing')
        return valid
    except (OSError, http_client.HTTPException):
        diagnostics.append('luci-http-unavailable')
        return False
    finally:
        conn.close()


def target(command):
    port = command(['uci', '-q', 'get', 'ttyd.@ttyd[0].port'], check=False) or '7681'
    secure = command(['uci', '-q', 'get', 'ttyd.@ttyd[0].ssl'], check=False) == '1'
    if not port.isdigit() or not 1 <= int(port) <= 65535:
        raise ValueError('TTYD 需要配置固定监听端口')
    interface = command(['uci', '-q', 'get', 'ttyd.@ttyd[0].interface'], check=False)
    if interface.startswith('@'):
        logical = interface[1:]
        if not re.fullmatch(r'[A-Za-z0-9_-]{1,32}', logical):
            raise ValueError('TTYD 监听接口不正确')
        status = json.loads(command(['ubus', 'call', 'network.interface.' + logical, 'status']))
        interface = status.get('l3_device') or status.get('device') or ''
        if not interface:
            raise ValueError('TTYD 监听接口尚未就绪')
    host = '127.0.0.1'
    if interface and interface not in ('lo', '127.0.0.1', '0.0.0.0'):
        addresses = json.loads(command(['ip', '-j', '-4', 'address', 'show']))
        candidates = [entry['local'] for item in addresses for entry in item.get('addr_info', [])
                      if (item.get('ifname') == interface or entry.get('local') == interface) and entry.get('family') == 'inet']
        if not candidates:
            raise ValueError('TTYD 监听接口没有本机 IPv4 地址')
        host = str(ipaddress.IPv4Address(candidates[0]))
    return host, int(port), secure


def valid_path(path):
    parsed = urllib.parse.urlsplit(path)
    decoded = urllib.parse.unquote(urllib.parse.unquote(path))
    if parsed.scheme or parsed.netloc or not path.startswith('/') or path.startswith('//') or '..' in decoded or '\\' in decoded or re.search(r'[\x00-\x20\x7f]', decoded):
        raise ValueError('终端路径不受支持')
    return path


class Channel:
    def __init__(self, path, protocols, cookie, expires, command):
        authorize(cookie, command)
        host, port, secure = target(command)
        self.expires = min(float(expires), time.time() + 1200)
        self.touched = time.monotonic()
        self.events, self.size, self.closed = [], 0, False
        self.guard, self.writer = threading.Lock(), threading.Lock()
        self.sock = socket.create_connection((host, port), timeout=8)
        try:
            if secure:
                # Fixed loopback target; ttyd often uses the router's self-signed cert.
                self.sock = ssl._create_unverified_context().wrap_socket(self.sock, server_hostname='localhost')
            self.reader = self.sock.makefile('rb')
            key = base64.b64encode(os.urandom(16)).decode()
            if not isinstance(protocols, list) or len(protocols) > 8 or any(not isinstance(p, str) or not re.fullmatch(r'[!#$%&\x27*+.^_`|~0-9A-Za-z-]{1,80}', p) for p in protocols):
                raise ValueError('WebSocket 子协议不正确')
            headers = [f'GET {valid_path(path)} HTTP/1.1', f'Host: {host}:{port}',
                       'Upgrade: websocket', 'Connection: Upgrade', 'Sec-WebSocket-Version: 13',
                       'Sec-WebSocket-Key: ' + key, f'Origin: {"https" if secure else "http"}://{host}:{port}']
            if protocols:
                headers.append('Sec-WebSocket-Protocol: ' + ', '.join(protocols))
            self.sock.sendall(('\r\n'.join(headers) + '\r\n\r\n').encode())
            status = self.reader.readline(4096)
            response, total = {}, len(status)
            while True:
                line = self.reader.readline(4096)
                total += len(line)
                if total > 16384 or not line:
                    raise ValueError('TTYD 握手响应不正确')
                if line == b'\r\n':
                    break
                k, v = line.decode('latin1').split(':', 1)
                response[k.lower()] = v.strip()
            accept = base64.b64encode(hashlib.sha1((key + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').encode()).digest()).decode()
            if status.split()[1:2] != [b'101'] or response.get('sec-websocket-accept') != accept or response.get('upgrade', '').lower() != 'websocket' or 'upgrade' not in response.get('connection', '').lower():
                raise ValueError('TTYD WebSocket 握手失败，请检查终端服务是否启用')
            self.protocol = response.get('sec-websocket-protocol', '')
            if self.protocol and self.protocol not in protocols:
                raise ValueError('TTYD 返回了未请求的子协议')
            self.sock.settimeout(None)
            threading.Thread(target=self.read_loop, daemon=True).start()
        except Exception:
            self.close()
            raise

    def exact(self, count):
        data = self.reader.read(count)
        if len(data) != count:
            raise EOFError()
        return data

    def frame(self, opcode, data):
        if len(data) > LIMIT:
            raise ValueError('终端单条消息过大')
        mask = os.urandom(4)
        size = len(data)
        head = bytes([0x80 | opcode, 0x80 | size]) if size < 126 else bytes([0x80 | opcode, 0x80 | 126]) + struct.pack('!H', size) if size < 65536 else bytes([0x80 | opcode, 0x80 | 127]) + struct.pack('!Q', size)
        with self.writer:
            self.sock.sendall(head + mask + bytes(v ^ mask[i % 4] for i, v in enumerate(data)))

    def read_loop(self):
        fragmented, kind = bytearray(), None
        try:
            while not self.closed:
                first, second = self.exact(2)
                opcode, final, size = first & 15, first & 128, second & 127
                if first & 112 or second & 128:
                    raise ValueError('Invalid frame')
                if size == 126:
                    size = struct.unpack('!H', self.exact(2))[0]
                elif size == 127:
                    size = struct.unpack('!Q', self.exact(8))[0]
                if size > LIMIT or (opcode >= 8 and (not final or size > 125)):
                    raise ValueError('Frame too large')
                data = self.exact(size)
                if opcode == 8:
                    self.frame(8, data)
                    break
                if opcode == 9:
                    self.frame(10, data)
                    continue
                if opcode == 10:
                    continue
                if opcode in (1, 2) and kind is None:
                    kind = opcode
                elif opcode != 0 or kind is None:
                    raise ValueError('Unexpected continuation')
                fragmented.extend(data)
                if len(fragmented) > LIMIT:
                    raise ValueError('Message too large')
                if final:
                    if kind == 1:
                        fragmented.decode('utf-8')
                    with self.guard:
                        if self.size + len(fragmented) > LIMIT or len(self.events) >= 256:
                            raise ValueError('Terminal output buffer full')
                        self.events.append({'type': 'text' if kind == 1 else 'binary', 'data': base64.b64encode(fragmented).decode()})
                        self.size += len(fragmented)
                    fragmented, kind = bytearray(), None
        except Exception:
            pass
        finally:
            self.close()

    def close(self):
        self.closed = True
        try:
            self.sock.shutdown(socket.SHUT_RDWR)
        except (OSError, AttributeError):
            pass
        try:
            self.sock.close()
        except AttributeError:
            pass
        if hasattr(self, 'reader'):
            self.reader.close()

    def poll(self):
        with self.guard:
            result = {'events': self.events, 'closed': self.closed}
            self.events, self.size = [], 0
            return result


def reap():
    with LOCK:
        for key, channel in list(CHANNELS.items()):
            if channel.expires <= time.time() or time.monotonic() - channel.touched > 35:
                channel.close()
                del CHANNELS[key]


def handle(request, command):
    reap()
    scope, channel_id = request.get('scope', ''), request.get('channel', '')
    if not re.fullmatch('[a-f0-9]{64}', scope) or not re.fullmatch('[a-f0-9]{32}', channel_id):
        raise ValueError('终端会话不正确')
    expires = float(request.get('expires', 0))
    if expires <= time.time():
        raise ValueError('远程后台会话已过期')
    key, action = (scope, channel_id), request.get('action')
    if action == 'open':
        with LOCK:
            if key in CHANNELS or len(CHANNELS) >= 4:
                raise ValueError('终端连接数量已达上限，请关闭旧终端后重试')
            channel = Channel(request.get('path', '/ws'), request.get('protocols', []), request.get('cookie', ''), expires, command)
            CHANNELS[key] = channel
        return {'protocol': channel.protocol}
    with LOCK:
        channel = CHANNELS.get(key)
    if not channel:
        if action == 'close':
            return {'closed': True}
        raise ValueError('终端连接已断开，请重新打开终端')
    channel.touched = time.monotonic()
    if action == 'close':
        with LOCK:
            CHANNELS.pop(key, None)
        channel.close()
        return {'closed': True}
    if action == 'send':
        messages = request.get('messages', [])
        if not isinstance(messages, list) or len(messages) > 64:
            raise ValueError('终端消息数量过多')
        total = 0
        for message in messages:
            data = base64.b64decode(message['data'], validate=True)
            total += len(data)
            if total > LIMIT or message.get('type') not in ('text', 'binary'):
                raise ValueError('终端消息不正确')
            if message['type'] == 'text':
                data.decode('utf-8')
            channel.frame(1 if message['type'] == 'text' else 2, data)
    elif action != 'poll':
        raise ValueError('终端操作不受支持')
    return channel.poll()


def http(request, command):
    authorize(request.get('cookie', ''), command)
    host, port, secure = target(command)
    conn = (http_client.HTTPSConnection(host, port, timeout=15, context=ssl._create_unverified_context())
            if secure else http_client.HTTPConnection(host, port, timeout=15))
    try:
        if request.get('method') != 'GET':
            raise ValueError('终端页面只支持 GET')
        conn.request('GET', valid_path(request['path']), headers={'Accept-Encoding': 'identity'})
        result = conn.getresponse()
        data = result.read(4 * 1024 * 1024 + 1)
        if len(data) > 4 * 1024 * 1024:
            raise ValueError('终端页面过大')
        return {'status': result.status, 'body': base64.b64encode(data).decode(), 'content_type': result.getheader('Content-Type', 'application/octet-stream')}
    finally:
        conn.close()
