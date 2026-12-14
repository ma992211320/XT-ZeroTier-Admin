import asyncio
import base64
import importlib.util
from pathlib import Path
import socket
import tempfile
import time
import unittest


spec = importlib.util.spec_from_file_location('exit_proxy', Path(__file__).resolve().parents[2] / 'app/modules/exit/agents/exit_subscription_proxy.py')
proxy_module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(proxy_module)


class ProxyTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.ledger = proxy_module.Ledger(Path(self.tmp.name) / 'usage.sqlite')
        self.proxy = proxy_module.ExitProxy('https://example.test', 7, 'key', self.ledger, 'a' * 64)
        self.password = 'b' * 64
        self.proxy.accounts = {2: {'id': 2, 'password': self.password, 'remaining': None,
                                  'allowed_peers': ['127.0.0.1'], 'expires_at': None}}
        self.proxy.month = proxy_module.current_month()
        self.proxy.valid_until = time.monotonic() + 30

        async def echo(reader, writer):
            try:
                while True:
                    data = await reader.read(4096)
                    if not data:
                        break
                    writer.write(data)
                    await writer.drain()
            finally:
                writer.close()

        self.echo = await asyncio.start_server(echo, '127.0.0.1', 0)
        self.port = self.echo.sockets[0].getsockname()[1]
        self.server = await asyncio.start_server(self.proxy.handle, '127.0.0.1', 0, limit=16384)
        self.proxy_port = self.server.sockets[0].getsockname()[1]

    async def asyncTearDown(self):
        self.proxy.stop.set()
        for writer in list(self.proxy.connections):
            writer.close()
        self.server.close()
        self.echo.close()
        await self.server.wait_closed()
        await self.echo.wait_closed()
        await asyncio.sleep(0.05)
        self.ledger.flush()
        self.ledger.db.close()
        self.tmp.cleanup()

    async def request(self, password=None):
        reader, writer = await asyncio.open_connection('127.0.0.1', self.proxy_port)
        password = self.password if password is None else password
        auth = base64.b64encode(('2:' + password).encode())
        writer.write(b'CONNECT example.test:' + str(self.port).encode() + b' HTTP/1.1\r\nHost: example.test\r\nProxy-Authorization: Basic ' + auth + b'\r\n\r\n')
        await writer.drain()
        return reader, writer

    def allow_loopback_in_test(self):
        async def addresses(host, port):
            return [(socket.AF_INET, '127.0.0.1')]
        self.proxy.public_addresses = addresses

    async def test_authenticated_tunnel_and_durable_usage(self):
        self.allow_loopback_in_test()
        reader, writer = await self.request()
        self.assertIn(b'200', await reader.readuntil(b'\r\n\r\n'))
        writer.write(b'test payload')
        await writer.drain()
        self.assertEqual(await reader.readexactly(12), b'test payload')
        writer.close()
        await asyncio.sleep(0.05)
        self.ledger.flush()
        second = proxy_module.Ledger(Path(self.tmp.name) / 'usage.sqlite')
        self.assertEqual(second.totals[(2, proxy_module.current_month())], [12, 12])
        second.db.close()

    async def test_invalid_password_rejected(self):
        reader, writer = await self.request('c' * 64)
        self.assertIn(b'407', await reader.readuntil(b'\r\n\r\n'))
        writer.close()
        self.assertEqual(self.ledger.total(2, self.proxy.month), 0)

    async def test_private_destinations_rejected(self):
        with self.assertRaises(ValueError):
            await self.proxy.public_addresses('127.0.0.1', 80)
        with self.assertRaises(ValueError):
            await self.proxy.public_addresses('169.254.169.254', 80)

    async def test_quota_enforced_before_forwarding(self):
        self.allow_loopback_in_test()
        self.proxy.accounts[2]['remaining'] = 8
        reader, writer = await self.request()
        await reader.readuntil(b'\r\n\r\n')
        writer.write(b'0123456789abcdef')
        await writer.drain()
        await asyncio.wait_for(reader.read(), 2)
        self.assertLessEqual(self.ledger.total(2, self.proxy.month), 8)
        writer.close()

    async def test_revocation_and_control_lease_close_connections(self):
        self.allow_loopback_in_test()
        reader, writer = await self.request()
        await reader.readuntil(b'\r\n\r\n')
        guard = asyncio.create_task(self.proxy.watch_connections())
        self.proxy.accounts[2]['password'] = 'd' * 64
        self.assertEqual(await asyncio.wait_for(reader.read(), 2), b'')
        guard.cancel()
        await asyncio.gather(guard, return_exceptions=True)
        writer.close()
        self.proxy.valid_until = time.monotonic() - 1
        self.assertFalse(self.proxy.permitted(2, 'd' * 64, '127.0.0.1'))

    async def test_control_ack_keeps_unreported_bytes_in_budget(self):
        self.ledger.add(2, 0, 10)
        def request(payload):
            return {'enabled': True, 'month': proxy_module.current_month(), 'lease_seconds': 30,
                    'users': [{'id': 2, 'password': self.password, 'remaining': 90, 'allowed_peers': ['127.0.0.1']}]}
        self.proxy.request = request
        await self.proxy.sync()
        self.assertEqual(self.proxy.remaining(2), 90)
        self.ledger.add(2, 1, 12)
        self.assertEqual(self.proxy.remaining(2), 78)

    async def test_parallel_new_connections_share_one_authorization_refresh(self):
        self.proxy.accounts[2]['allowed_peers'] = []
        calls = []
        def request(payload):
            calls.append(payload)
            time.sleep(0.03)
            return {'enabled': True, 'month': proxy_module.current_month(), 'lease_seconds': 30,
                    'users': [{'id': 2, 'password': self.password, 'remaining': None, 'allowed_peers': ['127.0.0.1']}]}
        self.proxy.request = request
        await asyncio.wait_for(asyncio.gather(*[
            self.proxy.sync(force=True, required=(2, self.password, '127.0.0.1'))
            for _ in range(32)
        ]), 2)
        self.assertEqual(len(calls), 1)

    async def test_one_peer_can_open_more_than_64_tunnels(self):
        self.allow_loopback_in_test()
        connections = await asyncio.gather(*[self.request() for _ in range(70)])
        try:
            responses = await asyncio.wait_for(asyncio.gather(*[
                reader.readuntil(b'\r\n\r\n') for reader, _ in connections
            ]), 5)
            self.assertTrue(all(b'200 Connection Established' in response for response in responses))
            self.assertEqual(self.proxy.peers[(2, '127.0.0.1')], 70)
        finally:
            for _, writer in connections:
                writer.close()

    async def test_vless_websocket_uses_shared_auth_and_accounting(self):
        self.allow_loopback_in_test()

        class WebSocket:
            request_headers = {'X-Real-IP': '127.0.0.1'}
            def __init__(self):
                self.incoming = asyncio.Queue()
                self.outgoing = asyncio.Queue()
                self.closed = False
            async def recv(self):
                data = await self.incoming.get()
                if data is None:
                    raise OSError('closed')
                return data
            async def send(self, data):
                await self.outgoing.put(data)
            async def close(self):
                if not self.closed:
                    self.closed = True
                    await self.incoming.put(None)

        websocket = WebSocket()
        host = b'example.test'
        request = b'\x00' + bytes.fromhex(self.password[:32]) + b'\x00\x01' + self.port.to_bytes(2, 'big') + b'\x02' + bytes([len(host)]) + host
        await websocket.incoming.put(request[:5])
        await websocket.incoming.put(request[5:])
        task = asyncio.create_task(self.proxy.handle_ws(websocket, '/xt-clash'))
        self.assertEqual(await asyncio.wait_for(websocket.outgoing.get(), 2), b'\x00\x00')
        await websocket.incoming.put(b'websocket payload')
        self.assertEqual(await asyncio.wait_for(websocket.outgoing.get(), 2), b'websocket payload')
        await websocket.close()
        await asyncio.wait_for(task, 2)
        self.assertEqual(self.ledger.totals[(2, self.proxy.month)], [17, 17])

    def test_strict_connect_parser(self):
        with self.assertRaises(ValueError):
            self.proxy.parse_request(b'GET / HTTP/1.1\r\n\r\n')
        with self.assertRaises(ValueError):
            self.proxy.parse_request(b'CONNECT user@host:80 HTTP/1.1\r\n\r\n')


if __name__ == '__main__':
    unittest.main()
