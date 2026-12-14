#!/usr/bin/env python3
"""Pair two short-lived, authenticated HTTP upgrades and stream camera TCP bytes."""
import argparse
import asyncio
from dataclasses import dataclass, field
import hashlib
import hmac
from pathlib import Path
import re
import time

HEADER_LIMIT = 4096
MAX_STREAMS = 128
UPGRADE = b'HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: xt-rtsp\r\n\r\n'
TICKET = re.compile(rb'([a-f0-9]{32})\.(viewer|router)\.([0-9]{10})\.([a-f0-9]{64})')


def ticket_payload(value, key, now):
    match = TICKET.fullmatch(value)
    if not match:
        return None
    session, role, expires, signature = match.groups()
    expires = int(expires)
    if not now < expires <= now + 40:
        return None
    expected = hmac.new(key, value.rsplit(b'.', 1)[0], hashlib.sha256).hexdigest().encode('ascii')
    if not hmac.compare_digest(signature, expected):
        return None
    return session, role, expires


@dataclass
class Stream:
    expires: int
    peers: dict = field(default_factory=dict)
    complete: asyncio.Event = field(default_factory=asyncio.Event)


class Broker:
    def __init__(self, key):
        self.key = key
        self.streams = {}
        self.used = {}
        self.handshakes = 0

    async def reject(self, writer, status):
        writer.write(b'HTTP/1.1 ' + status + b'\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')
        await asyncio.wait_for(writer.drain(), 2)

    async def accept(self, reader, writer):
        if self.handshakes >= MAX_STREAMS * 2:
            writer.close()
            return
        self.handshakes += 1
        try:
            await self.handshake(reader, writer)
        except (asyncio.TimeoutError, OSError, ValueError, EOFError, asyncio.LimitOverrunError):
            pass
        finally:
            self.handshakes -= 1
            writer.close()
            try:
                await asyncio.wait_for(writer.wait_closed(), 2)
            except (asyncio.TimeoutError, OSError):
                pass

    async def handshake(self, reader, writer):
        headers = await asyncio.wait_for(reader.readuntil(b'\r\n\r\n'), 4)
        if len(headers) > HEADER_LIMIT:
            return
        request, *lines = headers[:-4].split(b'\r\n')
        if request != b'GET /xt-monitor-media HTTP/1.1':
            await self.reject(writer, b'404 Not Found')
            return
        values = {}
        for line in lines:
            name, value = line.split(b':', 1)
            name = name.lower()
            if name in values:
                return
            values[name] = value.strip()
        token = values.get(b'authorization', b'').split()
        now = int(time.time())
        payload = ticket_payload(token[1], self.key, now) if len(token) == 2 and token[0] == b'Bearer' else None
        if not payload or values.get(b'upgrade') != b'xt-rtsp':
            await self.reject(writer, b'403 Forbidden')
            return
        session, role, expires = payload
        self.used = {sid: exp for sid, exp in self.used.items() if exp > now}
        stream = self.streams.get(session)
        if session in self.used or (stream and role in stream.peers):
            await self.reject(writer, b'409 Conflict')
            return
        if not stream:
            if len(self.streams) >= MAX_STREAMS:
                await self.reject(writer, b'503 Service Unavailable')
                return
            stream = self.streams[session] = Stream(expires)
        stream.peers[role] = (reader, writer)
        if len(stream.peers) == 2:
            self.used[session] = expires
            try:
                await self.pipe(stream)
            finally:
                stream.complete.set()
                self.streams.pop(session, None)
        else:
            try:
                await asyncio.wait_for(stream.complete.wait(), max(1, expires - now) + 1)
            except asyncio.TimeoutError:
                if len(stream.peers) == 1:
                    self.streams.pop(session, None)
                    self.used[session] = expires
                    await self.reject(writer, b'504 Gateway Timeout')
                else:
                    await stream.complete.wait()

    async def pipe(self, stream):
        peers = list(stream.peers.values())
        for _, writer in peers:
            writer.write(UPGRADE)
        await asyncio.wait_for(asyncio.gather(*(writer.drain() for _, writer in peers)), 5)
        last = time.monotonic()

        async def copy(reader, writer):
            nonlocal last
            while True:
                try:
                    data = await asyncio.wait_for(reader.read(65536), 30)
                except asyncio.TimeoutError:
                    if time.monotonic() - last > 60:
                        break
                    continue
                if not data:
                    break
                last = time.monotonic()
                writer.write(data)
                await asyncio.wait_for(writer.drain(), 20)

        tasks = [asyncio.create_task(copy(peers[i][0], peers[1-i][1])) for i in range(2)]
        try:
            await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
        finally:
            for task in tasks:
                task.cancel()
            await asyncio.gather(*tasks, return_exceptions=True)


async def serve(key, port):
    server = await asyncio.start_server(Broker(key).accept, '127.0.0.1', port, limit=HEADER_LIMIT)
    async with server:
        await server.serve_forever()


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--key', type=Path, default=Path('/etc/xt-monitor-relay/secret'))
    parser.add_argument('--port', type=int, default=17884)
    args = parser.parse_args()
    key = args.key.read_bytes().strip()
    if not re.fullmatch(rb'[a-f0-9]{64}', key):
        parser.error('invalid relay key')
    asyncio.run(serve(key, args.port))
