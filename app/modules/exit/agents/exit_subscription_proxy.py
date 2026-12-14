#!/usr/bin/env python3
"""Authenticated HTTPS CONNECT exit with pinned TLS and cumulative accounting."""
import asyncio
import base64
import collections
import datetime
import hashlib
import hmac
import ipaddress
import json
import os
from pathlib import Path
import signal
import socket
import sqlite3
import ssl
import struct
import time
import urllib.parse
import urllib.request


CHINA = datetime.timezone(datetime.timedelta(hours=8))


def current_month():
    return datetime.datetime.now(CHINA).strftime('%Y-%m')


class WebSocketStream:
    def __init__(self, websocket):
        self.websocket = websocket
        self.buffer = bytearray()
        self.pending = []

    async def read(self, count):
        while not self.buffer:
            try:
                data = await self.websocket.recv()
            except Exception as error:
                raise OSError('WebSocket closed') from error
            if not isinstance(data, bytes):
                raise ValueError('Binary frames required')
            self.buffer.extend(data)
        data = bytes(self.buffer[:count])
        del self.buffer[:count]
        return data

    async def readexactly(self, count):
        data = bytearray()
        while len(data) < count:
            part = await self.read(count - len(data))
            if not part:
                raise OSError('Incomplete request')
            data.extend(part)
        return bytes(data)

    def write(self, data):
        self.pending.append(data)

    async def drain(self):
        data = b''.join(self.pending)
        self.pending.clear()
        try:
            await self.websocket.send(data)
        except Exception as error:
            raise OSError('WebSocket closed') from error

    def can_write_eof(self):
        return False

    def close(self):
        asyncio.create_task(self.websocket.close())


class Ledger:
    def __init__(self, path):
        self.db = sqlite3.connect(str(path))
        self.db.execute('PRAGMA journal_mode=WAL')
        self.db.execute('PRAGMA synchronous=FULL')
        self.db.execute('CREATE TABLE IF NOT EXISTS usage '
                        '(user_id INTEGER, month TEXT, up INTEGER, down INTEGER, '
                        'PRIMARY KEY(user_id, month))')
        self.totals = {(uid, month): [up, down] for uid, month, up, down in
                       self.db.execute('SELECT user_id, month, up, down FROM usage')}
        self.dirty = set()

    def add(self, uid, direction, count):
        key = (uid, current_month())
        self.totals.setdefault(key, [0, 0])[direction] += count
        self.dirty.add(key)

    def total(self, uid, month):
        return sum(self.totals.get((uid, month), [0, 0]))

    def snapshot(self):
        now = datetime.datetime.now(CHINA)
        previous = (now.replace(day=1) - datetime.timedelta(days=1)).strftime('%Y-%m')
        return [{'user_id': uid, 'month': month, 'up': values[0], 'down': values[1]}
                for (uid, month), values in self.totals.items()
                if month in (now.strftime('%Y-%m'), previous)]

    def flush(self):
        if not self.dirty:
            return
        with self.db:
            for uid, month in self.dirty:
                up, down = self.totals[(uid, month)]
                self.db.execute('INSERT OR REPLACE INTO usage VALUES (?, ?, ?, ?)',
                                (uid, month, up, down))
        self.dirty.clear()


class ExitProxy:
    def __init__(self, panel, server_id, agent_key, ledger, fingerprint, port=18443, transport='http'):
        self.url = panel.rstrip('/') + '/api/server-agent/exit-subscription?server_id=' + str(server_id)
        self.agent_key = agent_key
        self.ledger = ledger
        self.fingerprint = fingerprint
        self.port = port
        self.transport = transport
        self.listen_ports = []
        self.accounts = {}
        self.baseline = {}
        self.month = ''
        self.valid_until = 0
        self.last_attempt = 0
        self.peers = collections.Counter()
        self.connections = {}
        self.sync_lock = asyncio.Lock()
        self.stop = asyncio.Event()
        self.sync_calls = 0
        self.max_flush_ms = 0
        self.connection_limit_rejections = 0

    def health(self):
        congestion = set()
        rtt = []
        windows = []
        retransmits = 0
        for writer in self.connections:
            getter = getattr(writer, 'get_extra_info', None)
            sock = getter('socket') if getter else None
            if sock is None:
                continue
            try:
                congestion.add(sock.getsockopt(socket.IPPROTO_TCP, socket.TCP_CONGESTION, 32).rstrip(b'\0').decode('ascii'))
                info = sock.getsockopt(socket.IPPROTO_TCP, socket.TCP_INFO, 104)
                if len(info) >= 104:
                    rtt.append(struct.unpack_from('=I', info, 68)[0] / 1000)
                    windows.append(struct.unpack_from('=I', info, 80)[0] * struct.unpack_from('=I', info, 16)[0])
                    retransmits += struct.unpack_from('=I', info, 100)[0]
            except (OSError, AttributeError, UnicodeError):
                continue
        try:
            default_cc = Path('/proc/sys/net/ipv4/tcp_congestion_control').read_text().strip()
        except OSError:
            default_cc = ''
        return {'default_cc': default_cc, 'client_cc': ','.join(sorted(congestion)),
                'connections': len(self.connections), 'max_rtt_ms': round(max(rtt, default=0), 2),
                'min_cwnd_bytes': min(windows, default=0), 'retransmits': retransmits,
                'max_flush_ms': round(self.max_flush_ms, 2), 'sync_calls': self.sync_calls,
                'max_peer_connections': max(self.peers.values(), default=0),
                'connection_limit_rejections': self.connection_limit_rejections}

    def request(self, payload):
        request = urllib.request.Request(
            self.url, data=json.dumps(payload).encode(), method='POST',
            headers={'X-Agent-Key': self.agent_key, 'Content-Type': 'application/json'})
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with opener.open(request, timeout=8) as response:
            raw = response.read(2000001)
        if len(raw) > 2000000:
            raise ValueError('Oversized control response')
        return json.loads(raw)

    async def sync(self, force=False, required=None):
        async with self.sync_lock:
            # Other connections may already have refreshed this same peer while
            # this coroutine waited for the control request lock.
            if required is not None and self.permitted(*required):
                return
            delay = 1 - (time.monotonic() - self.last_attempt)
            if delay > 0:
                if not force:
                    return
                await asyncio.sleep(delay)
            self.last_attempt = time.monotonic()
            self.ledger.flush()
            snapshot = self.ledger.snapshot()
            payload = {'fingerprint': self.fingerprint, 'port': self.port, 'transport': self.transport, 'usage': snapshot,
                       'ports': self.listen_ports,
                       'health': self.health(),
                       'peers': [{'user_id': uid, 'ip': ip}
                                 for (uid, ip), count in self.peers.items() if count > 0]}
            started = time.monotonic()
            try:
                self.sync_calls += 1
                result = await asyncio.get_running_loop().run_in_executor(None, self.request, payload)
                if not isinstance(result.get('users'), list):
                    raise ValueError('Invalid control response')
                month = str(result.get('month', ''))
                self.baseline = {row['user_id']: row['up'] + row['down'] for row in snapshot if row['month'] == month}
                self.accounts = {int(row['id']): row for row in result['users']}
                self.month = month
                lease = min(30, max(0, int(result.get('lease_seconds', 0))))
                self.valid_until = started + lease if result.get('enabled') else 0
            except Exception as error:
                print('Subscription control sync failed: ' + type(error).__name__, flush=True)

    def remaining(self, uid):
        row = self.accounts.get(uid)
        if row is None:
            return 0
        remaining = row.get('remaining')
        if remaining is None:
            return None
        consumed = self.ledger.total(uid, self.month) - self.baseline.get(uid, 0)
        return max(0, int(remaining) - consumed)

    def permitted(self, uid, password, ip):
        if time.monotonic() >= self.valid_until or self.month != current_month():
            return False
        row = self.accounts.get(uid)
        if not row or not hmac.compare_digest(str(row.get('password', '')), password):
            return False
        if row.get('expires_at') and time.time() >= row['expires_at']:
            return False
        if ip not in row.get('allowed_peers', []):
            return False
        remaining = self.remaining(uid)
        return remaining is None or remaining > 0

    async def synchronize(self):
        while not self.stop.is_set():
            await self.sync()
            try:
                await asyncio.wait_for(self.stop.wait(), 10)
            except asyncio.TimeoutError:
                pass

    async def watch_connections(self):
        while not self.stop.is_set():
            started = time.monotonic()
            self.ledger.flush()
            self.max_flush_ms = max(self.max_flush_ms, (time.monotonic() - started) * 1000)
            for writer, (uid, password, ip, upstream) in list(self.connections.items()):
                if not self.permitted(uid, password, ip):
                    writer.close()
                    if upstream:
                        upstream.close()
            try:
                await asyncio.wait_for(self.stop.wait(), 1)
            except asyncio.TimeoutError:
                pass

    async def public_addresses(self, host, port):
        records = await asyncio.wait_for(asyncio.get_running_loop().getaddrinfo(
            host, port, type=socket.SOCK_STREAM), 10)
        addresses = []
        for family, _, _, _, address in records:
            ip = ipaddress.ip_address(address[0])
            if ip.is_global and (family, str(ip)) not in addresses:
                addresses.append((family, str(ip)))
        if not addresses:
            raise ValueError('Public destinations required')
        return addresses

    async def connect(self, host, port):
        for family, address in await self.public_addresses(host, port):
            try:
                return await asyncio.wait_for(asyncio.open_connection(address, port, family=family), 10)
            except (OSError, asyncio.TimeoutError):
                continue
        raise OSError('Destination unavailable')

    async def pump(self, reader, writer, uid, password, ip, direction):
        while self.permitted(uid, password, ip):
            data = await asyncio.wait_for(reader.read(32768), 600)
            if not self.permitted(uid, password, ip):
                return
            if not data:
                if writer.can_write_eof():
                    writer.write_eof()
                return
            remaining = self.remaining(uid)
            if remaining is not None:
                data = data[:remaining]
            if not data:
                return
            self.ledger.add(uid, direction, len(data))
            writer.write(data)
            await asyncio.wait_for(writer.drain(), 30)

    @staticmethod
    def parse_request(header):
        lines = header[:-4].split(b'\r\n')
        method, target, version = lines[0].decode('ascii').split(' ')
        if method != 'CONNECT' or version not in ('HTTP/1.0', 'HTTP/1.1'):
            raise ValueError('CONNECT required')
        parsed = urllib.parse.urlsplit('//' + target)
        host, port = parsed.hostname, parsed.port
        if not host or not port or not 1 <= port <= 65535 or parsed.username or parsed.password or parsed.path or parsed.query or parsed.fragment:
            raise ValueError('Invalid authority')
        headers = {}
        for line in lines[1:]:
            key, value = line.split(b':', 1)
            key = key.decode('ascii').lower()
            if key in headers:
                raise ValueError('Duplicate header')
            headers[key] = value.strip().decode('ascii')
        scheme, encoded = headers.get('proxy-authorization', '').split(' ', 1)
        if scheme.lower() != 'basic':
            raise ValueError('Authentication required')
        user, password = base64.b64decode(encoded, validate=True).decode('ascii').split(':', 1)
        if not user.isdigit() or len(user) > 10 or len(password) != 64:
            raise ValueError('Invalid credentials')
        return host, port, int(user), password

    async def handle(self, reader, writer):
        try:
            header = await asyncio.wait_for(reader.readuntil(b'\r\n\r\n'), 10)
            host, port, uid, password = self.parse_request(header)
        except (ValueError, OSError, asyncio.TimeoutError, asyncio.IncompleteReadError, asyncio.LimitOverrunError):
            writer.close()
            return
        await self.tunnel(reader, writer, host, port, uid, password,
                          writer.get_extra_info('peername')[0], True)

    async def handle_ws(self, websocket, path):
        if path != '/xt-clash':
            await websocket.close()
            return
        stream = WebSocketStream(websocket)
        try:
            ip = websocket.request_headers.get('X-Real-IP', '')
            ipaddress.ip_address(ip)
            header = await asyncio.wait_for(stream.readexactly(18), 10)
            if header[0] != 0:
                raise ValueError('Invalid VLESS version')
            identity = header[1:17].hex()
            if header[17]:
                await asyncio.wait_for(stream.readexactly(header[17]), 10)
            address = await asyncio.wait_for(stream.readexactly(4), 10)
            if address[0] != 1:
                raise ValueError('TCP required')
            port = int.from_bytes(address[1:3], 'big')
            if address[3] == 1:
                host = str(ipaddress.ip_address(await asyncio.wait_for(stream.readexactly(4), 10)))
            elif address[3] == 3:
                host = str(ipaddress.ip_address(await asyncio.wait_for(stream.readexactly(16), 10)))
            elif address[3] == 2:
                length = (await asyncio.wait_for(stream.readexactly(1), 10))[0]
                host = (await asyncio.wait_for(stream.readexactly(length), 10)).decode('ascii')
            else:
                raise ValueError('Invalid address')
            account = next((row for row in self.accounts.values() if hmac.compare_digest(row['password'][:32], identity)), None)
            if account is None:
                await self.sync()
                account = next((row for row in self.accounts.values() if hmac.compare_digest(row['password'][:32], identity)), None)
            if account is None:
                raise ValueError('Invalid identity')
            await self.tunnel(stream, stream, host, port, int(account['id']), account['password'], ip, False)
        except (ValueError, OSError, asyncio.TimeoutError):
            pass
        finally:
            await websocket.close()

    async def tunnel(self, reader, writer, host, port, uid, password, ip, http):
        registered = False
        upstream_writer = None
        tasks = []
        try:
            if len(self.connections) >= 512:
                self.connection_limit_rejections += 1
                return
            row = self.accounts.get(uid)
            if row is None:
                await self.sync()
                row = self.accounts.get(uid)
            if not row or not hmac.compare_digest(str(row.get('password', '')), password):
                if http:
                    writer.write(b'HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm="XT"\r\nContent-Length: 0\r\n\r\n')
                    await writer.drain()
                return
            self.peers[(uid, ip)] += 1
            registered = True
            if not self.permitted(uid, password, ip):
                await self.sync(force=True, required=(uid, password, ip))
            if not self.permitted(uid, password, ip):
                if http:
                    writer.write(b'HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n')
                    await writer.drain()
                return
            self.connections[writer] = (uid, password, ip, None)
            upstream_reader, upstream_writer = await self.connect(host, port)
            self.connections[writer] = (uid, password, ip, upstream_writer)
            writer.write(b'HTTP/1.1 200 Connection Established\r\n\r\n' if http else b'\x00\x00')
            await writer.drain()
            up = asyncio.create_task(self.pump(reader, upstream_writer, uid, password, ip, 0))
            down = asyncio.create_task(self.pump(upstream_reader, writer, uid, password, ip, 1))
            tasks = [up, down]
            done, _ = await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
            if up in done and up.exception() is None:
                await down
        except (ValueError, OSError, asyncio.TimeoutError, asyncio.IncompleteReadError, asyncio.LimitOverrunError):
            pass
        finally:
            for task in tasks:
                task.cancel()
            if tasks:
                await asyncio.gather(*tasks, return_exceptions=True)
            self.connections.pop(writer, None)
            if registered:
                self.peers[(uid, ip)] -= 1
                if self.peers[(uid, ip)] == 0:
                    del self.peers[(uid, ip)]
            if upstream_writer:
                upstream_writer.close()
            writer.close()


async def main():
    directory = Path('/etc/xt-exit-subscription')
    certificate = (directory / 'server.crt').read_text()
    fingerprint = hashlib.sha256(ssl.PEM_cert_to_DER_cert(certificate)).hexdigest()
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_cert_chain(str(directory / 'server.crt'), str(directory / 'server.key'))
    ledger = Ledger(Path('/var/lib/xt-exit-subscription/usage.sqlite'))
    proxy = ExitProxy(os.environ['PANEL_BASE'], int(os.environ['SERVER_ID']),
                      os.environ['AGENT_KEY'], ledger, fingerprint,
                      port=int(os.environ.get('EXIT_PORT', '18443')),
                      transport=os.environ.get('EXIT_TRANSPORT', 'http'))
    for sig in (signal.SIGTERM, signal.SIGINT):
        asyncio.get_running_loop().add_signal_handler(sig, proxy.stop.set)
    servers = []
    if proxy.transport == 'vless-ws':
        from websockets.legacy.server import serve
        servers.append(await serve(proxy.handle_ws, '127.0.0.1', 18444,
                                   max_size=262144, max_queue=8))
    for port in dict.fromkeys([proxy.port, 443, 80, 18443]):
        try:
            servers.append(await asyncio.start_server(proxy.handle, '0.0.0.0', port, ssl=context,
                                                      ssl_handshake_timeout=10, limit=16384))
            proxy.listen_ports.append(port)
        except OSError:
            pass
    if not servers:
        raise OSError('No subscription listener could be started')
    await proxy.sync()
    workers = [asyncio.create_task(proxy.synchronize()), asyncio.create_task(proxy.watch_connections())]
    print('XT subscription TLS exit listening on ' + str(proxy.port), flush=True)
    try:
        await proxy.stop.wait()
    finally:
        for server in servers:
            server.close()
        for server in servers:
            await server.wait_closed()
        for writer, (_, _, _, upstream) in list(proxy.connections.items()):
            writer.close()
            if upstream:
                upstream.close()
        for worker in workers:
            worker.cancel()
        await asyncio.gather(*workers, return_exceptions=True)
        ledger.flush()
        await proxy.sync()
        ledger.db.close()


if __name__ == '__main__':
    asyncio.run(main())
