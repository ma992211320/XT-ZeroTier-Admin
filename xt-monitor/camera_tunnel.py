"""Transport shared by the monitor and its site router."""
import re
import select
import socket
import ssl
import threading
import time
from urllib.parse import urlsplit

TICKET = re.compile(r'[a-f0-9]{32}\.(?:viewer|router)\.[0-9]{10}\.[a-f0-9]{64}')


def connect(site, ticket, timeout=40):
    origin = urlsplit(site)
    if not isinstance(ticket, str) or not TICKET.fullmatch(ticket) or not origin.hostname or (
        origin.scheme != 'https' and (origin.scheme != 'http' or origin.hostname != '127.0.0.1')
    ):
        raise ValueError('摄像机备用通道配置无效')
    connection = socket.create_connection((origin.hostname, origin.port or (443 if origin.scheme == 'https' else 80)),
                                          timeout=5)
    try:
        if origin.scheme == 'https':
            connection = ssl.create_default_context().wrap_socket(connection, server_hostname=origin.hostname)
        connection.settimeout(timeout)
        request = ('GET /xt-monitor-media HTTP/1.1\r\n'
                   f'Host: {origin.netloc}\r\n'
                   'Connection: Upgrade\r\nUpgrade: xt-rtsp\r\n'
                   f'Authorization: Bearer {ticket}\r\n\r\n')
        connection.sendall(request.encode('ascii'))
        # Avoid buffering media past the handshake terminator.
        header = bytearray()
        while not header.endswith(b'\r\n\r\n'):
            part = connection.recv(1)
            if not part or len(header) >= 4096:
                raise OSError('备用通道握手失败')
            header += part
        if header.split(b' ', 2)[1:2] != [b'101'] or b'\nupgrade: xt-rtsp\r\n' not in header.lower():
            raise OSError('备用通道暂不可用')
        connection.settimeout(15)
        return connection
    except BaseException:
        connection.close()
        raise


def pipe(first, second, stopped=None):
    left = {first: second, second: first}
    last = time.monotonic()
    for peer in left:
        peer.settimeout(15)
    while not (stopped and stopped.is_set()):
        pending = [peer for peer in left if isinstance(peer, ssl.SSLSocket) and peer.pending()]
        readable = pending or select.select(list(left), [], [], 2)[0]
        if not readable and time.monotonic() - last > 65:
            return
        for peer in readable:
            data = peer.recv(65536)
            if not data:
                return
            left[peer].sendall(data)
            last = time.monotonic()


class Listener:
    def __init__(self, site, open_ticket):
        self.site, self.open_ticket = site, open_ticket
        self.stop = threading.Event()
        self.listener = socket.socket()
        try:
            self.listener.bind(('127.0.0.1', 0))
            self.listener.listen(4)
            self.listener.settimeout(1)
        except OSError:
            self.listener.close()
            raise
        self.port = self.listener.getsockname()[1]
        self.slots = threading.BoundedSemaphore(4)
        threading.Thread(target=self.accept, daemon=True).start()

    def accept(self):
        while not self.stop.is_set():
            try:
                client, _ = self.listener.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            if self.slots.acquire(blocking=False):
                threading.Thread(target=self.relay, args=(client,), daemon=True).start()
            else:
                client.close()

    def relay(self, client):
        try:
            with client, connect(self.site, self.open_ticket()) as remote:
                pipe(client, remote, self.stop)
        except (OSError, ValueError):
            pass
        finally:
            self.slots.release()

    def close(self):
        self.stop.set()
        self.listener.close()
