"""RFC6455 wire fixtures; no production router or database required."""
import base64
import hashlib
import json
import pathlib
import socket
import struct
import sys
import threading
import time
import unittest
from unittest.mock import patch

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT/'router-plugin/root/usr/lib/kjrouter'))
import websocket_relay as ws


def command(args, **kwargs):
    if args[:4] == ['ubus', 'call', 'session', 'access']:
        return '{"access":true}'
    return ''


def exact(reader, count):
    raw = reader.read(count)
    if len(raw) != count:
        raise EOFError()
    return raw


def read_frame(reader):
    first, second = exact(reader, 2)
    size = second & 127
    if size == 126:
        size = struct.unpack('!H', exact(reader, 2))[0]
    elif size == 127:
        size = struct.unpack('!Q', exact(reader, 8))[0]
    assert second & 128, 'client must mask frames'
    mask = exact(reader, 4)
    raw = exact(reader, size)
    return first & 15, bytes(v ^ mask[i % 4] for i, v in enumerate(raw))


class WebSocketTests(unittest.TestCase):
    def tearDown(self):
        for channel in list(ws.CHANNELS.values()):
            channel.close()
        ws.CHANNELS.clear()

    def test_local_auth_and_target(self):
        with self.assertRaisesRegex(ValueError, '登录'):
            ws.authorize('', command)
        with patch.object(ws, 'luci_authenticated', return_value=False), self.assertRaisesRegex(ValueError, '登录'):
            ws.authorize('sysauth='+'a'*32, lambda *a, **kw: '{"access":false}')
        ws.authorize('sysauth_http='+'a'*32, command)
        self.assertEqual(ws.target(command), ('127.0.0.1', 7681, False))
        def lan(args, **kw):
            if args[-1] == 'ttyd.@ttyd[0].interface': return '@lan'
            if args[:3] == ['ubus', 'call', 'network.interface.lan']: return '{"l3_device":"br-lan"}'
            if args[0] == 'ip': return '[{"ifname":"br-lan","addr_info":[{"family":"inet","local":"192.168.8.1"}]}]'
            return ''
        self.assertEqual(ws.target(lan), ('192.168.8.1', 7681, False))
        for path in ['http://evil/ws', '//evil/ws', '/%252e%252e/ws', '/ws\r\nHost:x']:
            with self.assertRaises(ValueError): ws.valid_path(path)

    def test_qwrt_luci_auth_fallback(self):
        token = 'a'*32
        with patch.object(ws.http_client, 'HTTPConnection') as connect:
            response = connect.return_value.getresponse.return_value
            response.status = 200
            response.getheader.return_value = None
            response.read.return_value = b'<a href="/cgi-bin/luci/admin/logout">Logout</a>'
            ws.authorize('sysauth='+token, lambda *a, **kw: '{"access":false}')
            self.assertEqual(connect.return_value.request.call_args.kwargs['headers']['Cookie'], 'sysauth='+token)
            response.read.return_value = ('<script>var env={"sessionid":"'+token+'"}</script>').encode()
            self.assertTrue(ws.luci_authenticated('sysauth='+token, [token]))
            response.read.return_value = b'<form><input name="luci_password"></form>'
            self.assertFalse(ws.luci_authenticated('sysauth='+token, [token]))
            response.read.return_value = b'<html>Public page</html>'
            self.assertFalse(ws.luci_authenticated('sysauth='+token, [token]))
            response.status = 403
            self.assertFalse(ws.luci_authenticated('sysauth='+token, [token]))
            response.status = 302
            self.assertFalse(ws.luci_authenticated('sysauth='+token, [token]))

    def test_direct_rpcd_identity_and_legacy_sauth(self):
        token='b'*32
        def rpcd(args, **kwargs):
            return '{"values":{"username":"root"}}' if args[:4]==['ubus','call','session','get'] else '{"access":false}'
        with patch.object(ws, 'luci_authenticated', side_effect=AssertionError('must use live session identity')):
            ws.authorize('sysauth='+token, rpcd)
        calls=[]
        def legacy(args, **kwargs):
            calls.append((args,kwargs))
            return 'valid-root' if args[0]=='/usr/bin/lua' else '{}'
        with patch.object(ws.shutil,'which',return_value='/usr/bin/lua'), patch.object(ws,'luci_authenticated',side_effect=AssertionError('must use official sauth reader')):
            ws.authorize('sysauth='+token, legacy)
        lua_call=next(item for item in calls if item[0][0]=='/usr/bin/lua')
        self.assertEqual(lua_call[1]['env']['KJROUTER_LUCI_SESSION'], token)
        self.assertNotIn(token, ' '.join(lua_call[0]))
        with self.assertRaisesRegex(ValueError,'cookie-missing'):
            ws.authorize('',rpcd)
        with self.assertRaisesRegex(ValueError,'cookie-format'):
            ws.authorize('sysauth=invalid',rpcd)

    def test_terminal_http_uses_local_configured_service(self):
        with patch.object(ws, 'authorize'), patch.object(ws, 'target', return_value=('192.168.8.1', 7681, False)), patch.object(ws.http_client, 'HTTPConnection') as connect:
            response=connect.return_value.getresponse.return_value
            response.status=200
            response.read.return_value=b'<html>terminal</html>'
            response.getheader.return_value='text/html'
            result=ws.http({'method':'GET','path':'/','cookie':'sysauth='+'a'*32},command)
            self.assertEqual(result['status'],200)
            self.assertEqual(base64.b64decode(result['body']),b'<html>terminal</html>')
            connect.assert_called_once_with('192.168.8.1',7681,timeout=15)

    def test_handshake_binary_fragmentation_input_and_ping(self):
        import io
        key = base64.b64encode(b'k'*16).decode()
        accept = base64.b64encode(hashlib.sha1((key+'258EAFA5-E914-47DA-95CA-C5AB0DC85B11').encode()).digest()).decode()
        response = ('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: '+accept+'\r\nSec-WebSocket-Protocol: tty\r\n\r\n').encode()
        class Socket:
            def __init__(self):
                self.reader = io.BytesIO(response+b'\x02\x02\x00A\x80\x02BC\x89\x01P\x88\x02\x03\xe8')
                self.sent = []
            def makefile(self,*args): return self.reader
            def sendall(self,data): self.sent.append(data)
            def settimeout(self,value): pass
            def shutdown(self,*args): pass
            def close(self): pass
        sock = Socket()
        payload = {'scope':'a'*64, 'channel':'b'*32, 'expires':time.time()+60, 'action':'open', 'path':'/ws', 'protocols':['tty'], 'cookie':'sysauth='+'c'*32}
        with patch.object(ws.socket,'create_connection',return_value=sock), patch.object(ws.os,'urandom',side_effect=lambda n:b'k'*n), patch.object(ws.threading,'Thread'):
            self.assertEqual(ws.handle(payload, command)['protocol'], 'tty')
        self.assertIn(b'Sec-WebSocket-Protocol: tty',sock.sent[0])
        messages = [{'type':'binary','data':base64.b64encode(b'0hello').decode()}, {'type':'text','data':base64.b64encode('中文'.encode()).decode()}]
        ws.handle(dict(payload, action='send', messages=messages), command)
        ws.CHANNELS[(payload['scope'],payload['channel'])].read_loop()
        got = [read_frame(io.BytesIO(frame)) for frame in sock.sent[1:]]
        self.assertIn((10,b'P'),got); self.assertIn((2,b'0hello'),got); self.assertIn((1,'中文'.encode()),got)
        output = ws.handle(dict(payload, action='poll'),command)
        self.assertEqual(output['events'], [{'type':'binary','data':base64.b64encode(b'\x00ABC').decode()}])
        self.assertTrue(output['closed'])
        with self.assertRaises(ValueError): ws.handle(dict(payload, action='poll', scope='d'*64),command)
        ws.handle(dict(payload,action='close'),command)
        self.assertFalse(ws.CHANNELS)

    def test_expiry_and_idle_cleanup(self):
        class Fake:
            expires=time.time()+100
            touched=time.monotonic()-36
            closed=False
            def close(self): self.closed=True
        channel=Fake(); ws.CHANNELS[('a','b')]=channel
        ws.reap(); self.assertTrue(channel.closed); self.assertFalse(ws.CHANNELS)
        with self.assertRaises(ValueError):
            ws.handle({'scope':'a'*64,'channel':'b'*32,'expires':time.time()-1,'action':'open'},command)

if __name__ == '__main__': unittest.main()
