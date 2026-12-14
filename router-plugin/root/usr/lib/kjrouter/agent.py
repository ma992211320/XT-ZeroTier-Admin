#!/usr/bin/python3
"""QWRT device agent. All subprocesses use argv arrays; no remote shell execution."""
import base64
import fcntl
import hashlib
import http.client
import ipaddress
import json
import os
import pathlib
import re
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

from device_status import VERSION, read_status
API = 'https://zero.kj1001.top/api/router/'
DOWNLOAD_HOST = 'zero.kj1001.top'
HOME = pathlib.Path('/etc/kjrouter')
RUNTIME = pathlib.Path('/tmp/kjrouter')
ZT_HOME = HOME / 'zerotier'
CONF = HOME / 'device.json'
STATE = RUNTIME / 'state.json'
PUBLIC_KEY = HOME / 'release-public.pem'
ID = re.compile(r'^[0-9a-f]{16}$')
GUARD = HOME / 'guard'
LAST_ROLLBACK = HOME / 'last_rollback'
CRASH = HOME / 'crash'
GUARD_SECONDS = 600
RELAY_LOCK = threading.Lock()
# The updater sets RELAY_PAUSE so the relay stops taking the lock, then waits for the poll in flight.
# One poll can hold the lock for a 10 s long-poll plus a 25 s direct timeout on networks that drop
# packets, so waiting only for a short gap between polls is not enough.
RELAY_PAUSE = threading.Event()
RELAY_WAIT_SECONDS = 60
AUTHORIZE_INTERVAL = 300
_TLS_CONTEXT = None
_TLS_LOCK = threading.Lock()

class AgentError(Exception):
    pass

class AgentBusy(AgentError):
    pass

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise AgentError('服务器返回了非预期跳转')

def load(path, default=None):
    try:
        return json.loads(path.read_text())
    except (OSError, ValueError):
        return {} if default is None else default

def store(path, data):
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, temp = tempfile.mkstemp(dir=str(path.parent), prefix='.kjrouter-')
    try:
        with os.fdopen(fd, 'w') as output:
            json.dump(data, output, ensure_ascii=False, separators=(',', ':'))
        os.chmod(temp, 0o600)
        os.replace(temp, str(path))
    finally:
        if os.path.exists(temp):
            os.unlink(temp)

def command(args, check=True, timeout=30, env=None):
    result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            timeout=timeout, universal_newlines=True, env=env)
    if check and result.returncode:
        raise AgentError('命令执行失败：' + pathlib.Path(args[0]).name)
    return result.stdout.strip()

def guard_begin(kind, files, **detail):
    """Snapshot files before a risky change; guard.sh restores them unless guard_commit() runs in time.
    An open guard keeps its older (known-good) copies and only gains files it did not have yet."""
    files_root = GUARD / 'files'
    fresh = not (GUARD / 'deadline').is_file()
    if fresh:
        shutil.rmtree(str(GUARD), ignore_errors=True)
    for item in files:
        item = pathlib.Path(item)
        target = files_root / str(item).lstrip('/')
        if item.is_file() and not item.is_symlink() and not target.exists():
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(str(item), str(target))
    GUARD.mkdir(parents=True, exist_ok=True, mode=0o700)
    kinds = set((GUARD / 'kind').read_text().split()) if (GUARD / 'kind').is_file() else set()
    (GUARD / 'kind').write_text('\n'.join(sorted(kinds | {kind})) + '\n')
    for key, value in detail.items():
        (GUARD / key).write_text(str(value))
    if fresh:
        (GUARD / 'started').write_text(time.strftime('%Y-%m-%d %H:%M:%S'))
        (GUARD / 'boot_id').write_text(pathlib.Path('/proc/sys/kernel/random/boot_id').read_text().strip())
        uptime = int(float(pathlib.Path('/proc/uptime').read_text().split()[0]))
        # Written last: guard.sh only acts once the deadline exists.
        (GUARD / 'deadline').write_text(str(uptime + GUARD_SECONDS))

def guard_commit():
    """The website answered, so the change did not cut the router off; drop the snapshot."""
    if not (GUARD / 'deadline').is_file():
        return
    kinds = (GUARD / 'kind').read_text().split() if (GUARD / 'kind').is_file() else []
    if 'update' in kinds and ((GUARD / 'version').read_text().strip() if (GUARD / 'version').is_file() else '') != VERSION:
        return  # wait until the upgraded code itself reaches the website
    shutil.rmtree(str(GUARD), ignore_errors=True)

def guard_drop(kind):
    """A change failed and was undone in place; forget it unless other changes share the guard."""
    kinds = (GUARD / 'kind').read_text().split() if (GUARD / 'kind').is_file() else []
    if kinds == [kind]:
        shutil.rmtree(str(GUARD), ignore_errors=True)

def take_rollback_note(state):
    """Pick up what guard.sh recorded after an automatic rollback."""
    try:
        text = LAST_ROLLBACK.read_text()
    except OSError:
        return
    note = dict(line.split('=', 1) for line in text.splitlines() if '=' in line)
    if CRASH.is_dir():
        note['crash_files'] = ' '.join(sorted(p.name for p in CRASH.iterdir()))
    state['rollback'] = note
    state['rollback_at'] = time.time()
    if 'firewall' in note.get('kind', '').split() and note.get('exit_signature'):
        state['exit_blocked'] = note['exit_signature']
    LAST_ROLLBACK.unlink()

def rollback_message(state):
    note = state.get('rollback')
    if not isinstance(note, dict) or time.time() - float(state.get('rollback_at', 0)) > 86400:
        return ''
    text = '上次自动回滚（' + note.get('time', '') + '）：' + note.get('reason', '')
    if note.get('crash_files'):
        text += '，已保存内核崩溃日志'
    return text

def tls_context():
    # Share the read-only trust store, not mutable request/opener handlers.
    global _TLS_CONTEXT
    if _TLS_CONTEXT is None:
        with _TLS_LOCK:
            if _TLS_CONTEXT is None:
                _TLS_CONTEXT = ssl.create_default_context()
    return _TLS_CONTEXT

def request_body(action, payload):
    # Base64 needs no JSON escaping. Stream large console bodies with a fixed length
    # instead of materializing another full JSON string and UTF-8 byte buffer.
    response = payload.get('response') if isinstance(payload, dict) else None
    body = response.get('body') if isinstance(response, dict) else None
    if (action == 'relayResult' and isinstance(payload, dict) and set(payload) == {'id', 'response'} and
            isinstance(body, str) and len(body) >= 65536 and re.fullmatch(r'[A-Za-z0-9+/]*={0,2}', body)):
        metadata = dict(response)
        metadata.pop('body')
        prefix = (b'{"id":' + json.dumps(payload['id']).encode() + b',"response":' +
                  json.dumps(metadata, separators=(',', ':')).encode()[:-1] +
                  (b',' if metadata else b'') + b'"body":"')
        suffix = b'"}}'
        def chunks():
            yield prefix
            for offset in range(0, len(body), 65536):
                yield body[offset:offset + 65536].encode('ascii')
            yield suffix
        return chunks(), len(prefix) + len(body) + len(suffix)
    raw = json.dumps(payload, separators=(',', ':')).encode()
    return raw, len(raw)

class RelayHTTPSConnection(http.client.HTTPSConnection):
    """Connect to a relay server's port but verify the certificate of the website's own name."""
    relay = None
    def connect(self):
        sock = socket.create_connection(self.relay, self.timeout)
        self.sock = self._context.wrap_socket(sock, server_hostname=self.host)

class RelayHandler(urllib.request.HTTPSHandler):
    def __init__(self, relay):
        super().__init__(context=tls_context())
        self.relay = relay
    def https_open(self, req):
        def factory(host, **kwargs):
            connection = RelayHTTPSConnection(host, **kwargs)
            connection.relay = self.relay
            return connection
        return self.do_open(factory, req, context=self._context)

API_RELAYS = HOME / 'api_relays.json'
DIRECT_RETRY_SECONDS = 600
_ROUTE = {'relay': None, 'direct_retry_at': 0.0, 'seen': {}}

def note_route(relay, ok):
    """Remember which routes worked for the website's relay ranking ('direct' or 'ip:port')."""
    key = '%s:%d' % relay if relay else 'direct'
    _ROUTE['seen'][key] = bool(ok)

def route_report():
    """Reachability since the last heartbeat; cleared once sent."""
    seen, _ROUTE['seen'] = _ROUTE['seen'], {}
    return seen

def valid_relay(value):
    """'1.2.3.4:29443' -> ('1.2.3.4', 29443); anything else None."""
    if not isinstance(value, str) or not re.fullmatch(r'[0-9.]{7,15}:[0-9]{1,5}', value):
        return None
    host, port = value.rsplit(':', 1)
    try:
        address = ipaddress.IPv4Address(host)
    except ValueError:
        return None
    if not address.is_global or not 1 <= int(port) <= 65535:
        return None
    return str(address), int(port)

def store_api_relays(values):
    """Remember the website's relay servers so they still work after a reboot when the website itself is unreachable."""
    relays = [r for r in map(valid_relay, values if isinstance(values, list) else []) if r][:16]
    text = ['%s:%d' % r for r in relays]
    if text != load(API_RELAYS, []):
        store(API_RELAYS, text)

def routes():
    """Direct first; once a relay has worked, keep using it and only retry direct every 10 minutes."""
    relays = [r for r in map(valid_relay, load(API_RELAYS, [])) if r]
    current = _ROUTE['relay']
    if current in relays and time.monotonic() < _ROUTE['direct_retry_at']:
        return [current] + [r for r in relays if r != current] + [None]
    return [None] + relays

def open_url(req, timeout, retry=True):
    """Open an https request to the website directly or, when the website's IP is blocked, through a relay server.
    An HTTP error means the website answered, so it is never retried elsewhere."""
    last = None
    for relay in routes() if retry else routes()[:1]:
        handler = RelayHandler(relay) if relay else urllib.request.HTTPSHandler(context=tls_context())
        try:
            response = urllib.request.build_opener(NoRedirect, handler).open(req, timeout=timeout)
        except urllib.error.HTTPError:
            use_route(relay)
            raise
        except (urllib.error.URLError, OSError, http.client.HTTPException) as error:
            note_route(relay, False)
            last = error
            continue
        use_route(relay)
        return response
    raise last if last else urllib.error.URLError('no route')

def use_route(relay):
    note_route(relay, True)
    # Restart the 10-minute window after a failed direct retry too, otherwise every request
    # would wait for the direct timeout again once the first window has passed.
    if relay and (_ROUTE['relay'] != relay or time.monotonic() >= _ROUTE['direct_retry_at']):
        _ROUTE['direct_retry_at'] = time.monotonic() + DIRECT_RETRY_SECONDS
    _ROUTE['relay'] = relay

def api(action, payload=None, token=None):
    if token is None:
        token = load(CONF).get('token', '')
    headers = {'Accept': 'application/json', 'User-Agent': 'KJRouter/' + VERSION}
    if token:
        if not re.fullmatch(r'[0-9a-f]{64}', token):
            raise AgentError('设备凭据格式不正确')
        headers['Authorization'] = 'Bearer ' + token
    raw = None
    if payload is not None:
        raw, length = request_body(action, payload)
        headers['Content-Type'] = 'application/json'
        headers['Content-Length'] = str(length)
    req = urllib.request.Request(API + action, data=raw, headers=headers)
    try:
        # A streamed body can only be sent once, so it is not retried on another route.
        with open_url(req, 25, retry=raw is None or isinstance(raw, bytes)) as response:
            data = json.loads(response.read(6500000))
    except urllib.error.HTTPError as error:
        try:
            message = json.loads(error.read(4096)).get('message', '网站请求失败')
        except (ValueError, AttributeError):
            message = '网站请求失败'
        if error.code == 401:
            raise AgentError('设备登录已失效，请重新登录')
        raise AgentError(message)
    if not data.get('ok'):
        raise AgentError(data.get('message', '网站请求失败'))
    return data.get('data', {})

def zt(*args):
    binary = shutil.which('zerotier-cli')
    if not binary:
        raise AgentError('ZeroTier 未安装，请通过 QWRT 软件包管理安装依赖')
    output = command([binary, '-D' + str(ZT_HOME), '-j'] + list(args))
    if args and args[0] in ('info', 'listnetworks', 'listmoons'):
        return json.loads(output)
    return output

def moon_id(value):
    if isinstance(value, int) and not isinstance(value, bool) and value >= 0:
        value = format(value, 'x').zfill(10)
    if not isinstance(value, str):
        return None
    value = value.lower()
    if re.fullmatch(r'[0-9a-f]{16}', value) and value.startswith('000000'):
        value = value[-10:]
    return value if re.fullmatch(r'[0-9a-f]{10}', value) else None

def current_moon_ids():
    listed = zt('listmoons')
    if isinstance(listed, dict):
        listed = listed.get('moons')
    if not isinstance(listed, list):
        raise AgentError('无法读取 Moon 状态')
    known = set()
    for moon in listed:
        value = (moon.get('id') or moon.get('worldId')) if isinstance(moon, dict) else moon
        normalized = moon_id(value)
        if normalized:
            known.add(normalized)
    return known

def ensure_moon_orbits(network_ids):
    """Orbit each selected controller's Moon once on this isolated ZT instance."""
    desired = {nwid[:10] for nwid in network_ids}
    if not desired:
        return
    known = current_moon_ids()
    state = load(STATE)
    requested = set()
    for item in state.get('moon_orbits_requested', []):
        mid = moon_id(item)
        if mid:
            requested.add(mid)
    for mid in sorted(desired - known - requested):
        zt('orbit', mid, mid)
        requested.add(mid)
        state['moon_orbits_requested'] = sorted(requested)
        store(STATE, state)

def moon_world(data, mid):
    """(timestamp, signing key) of a Moon file for this id, None if it is not one."""
    if not isinstance(data, bytes) or not 81 <= len(data) <= 4096 or data[0] != 0x7f:
        return None
    if data[1:9] != bytes.fromhex('000000' + mid):
        return None
    return int.from_bytes(data[9:17], 'big'), data[17:81]

def sync_moon_files(network_ids, moons):
    """Replace a cached Moon with the website's newer copy after a controller moves to a new IP.
    ZeroTier only reads moons.d at start and fetches updates through the old address, which is gone.
    Only a newer timestamp signed by the same key is accepted, like ZeroTier's own update rule."""
    desired = {nwid[:10] for nwid in network_ids}
    changed = False
    for item in moons if isinstance(moons, list) else []:
        if not isinstance(item, dict):
            continue
        mid = moon_id(item.get('id'))
        if not mid or mid not in desired:
            continue
        try:
            data = base64.b64decode(str(item.get('world', '')), validate=True)
        except ValueError:
            continue
        remote = moon_world(data, mid)
        path = ZT_HOME / 'moons.d' / ('000000' + mid + '.moon')
        try:
            local = moon_world(path.read_bytes(), mid)
        except OSError:
            continue  # Not orbited yet; ensure_moon_orbits fetches it.
        if not remote or not local or remote[1] != local[1] or remote[0] <= local[0]:
            continue
        fd, temp = tempfile.mkstemp(dir=str(path.parent), prefix='.kjrouter-')
        try:
            with os.fdopen(fd, 'wb') as output:
                output.write(data)
            os.chmod(temp, 0o644)
            os.replace(temp, str(path))
        finally:
            if os.path.exists(temp):
                os.unlink(temp)
        changed = True
    if changed:
        restart_zerotier()
    return changed

def restart_zerotier():
    """Stop this plugin's ZeroTier instance; procd respawns it within seconds and it reloads moons.d."""
    try:
        pid = int((ZT_HOME / 'zerotier-one.pid').read_text().strip())
        cmdline = pathlib.Path('/proc/%d/cmdline' % pid).read_bytes().split(b'\0')
    except (OSError, ValueError):
        return
    if str(ZT_HOME).encode() in cmdline:
        os.kill(pid, 15)

def board_info():
    cached = load(RUNTIME / 'board.json')
    if isinstance(cached, dict) and set(cached) == {'model', 'board', 'firmware', 'architecture'}:
        return cached
    try:
        board = json.loads(command(['ubus', 'call', 'system', 'board']))
    except (ValueError, OSError, AgentError):
        board = {}
    release = board.get('release', {})
    info = {'model': board.get('model', ''), 'board': board.get('board_name', ''),
            'firmware': release.get('description', ''), 'architecture': release.get('target', '')}
    if info['model'] and info['architecture']:
        store(RUNTIME / 'board.json', info)
    return info

def valid_config(data):
    if data.get('mode') not in ('main', 'bypass'):
        raise AgentError('工作模式不正确')
    ids = data.get('networks', [])
    if not isinstance(ids, list) or len(ids) > 16 or any(not isinstance(n, str) or not ID.fullmatch(n) for n in ids):
        raise AgentError('网络列表不正确')
    return {'mode': data['mode'], 'networks': list(dict.fromkeys(ids)), 'exit_mode': 'all' if data.get('exit_mode') == 'all' else 'smart'}

def joined():
    networks = zt('listnetworks')
    if not isinstance(networks, list):
        raise AgentError('无法读取 ZeroTier 网络状态')
    return networks

def managed_prefixes(network):
    """Controller addresses and applicable import routes, with their provenance."""
    own = {str(ipaddress.ip_interface(value).ip) for value in network.get('assignedAddresses', [])}
    prefixes = []
    for value in network.get('assignedAddresses', []):
        address = ipaddress.ip_interface(value)
        if address.version == 4:
            prefixes.append({'net': address.network, 'source': 'assigned_address', 'via': None})
    for route in network.get('routes', []):
        if not isinstance(route, dict) or not route.get('target'):
            continue
        target = ipaddress.ip_network(route['target'], strict=False)
        if target.version != 4 or target.prefixlen == 0 or (not target.is_private and not network.get('allowGlobal', False)):
            continue
        via = route.get('via')
        if via and str(ipaddress.ip_address(via)) in own:
            # A LAN export route via this router is for peers; do not import it locally.
            continue
        prefixes.append({'net': target, 'source': 'managed_route', 'via': via})
    return prefixes

def conflict_plan(networks, preferred=()):
    local = json.loads(command(['ip', '-j', '-4', 'address', 'show']) or '[]')
    if not isinstance(local, list):
        raise AgentError('无法读取本地 IPv4 网段')
    local_nets = []
    for device in local:
        if device.get('ifname', '').startswith('zt'):
            continue
        for item in device.get('addr_info', []):
            if item.get('scope') == 'global':
                address = ipaddress.ip_interface(str(item['local']) + '/' + str(item['prefixlen']))
                local_nets.append((address.network, device.get('ifname', 'unknown')))
    allowed, blocked, accepted = [], {}, []
    ordered = sorted(enumerate(networks), key=lambda pair: (pair[1]['id'] not in preferred, pair[0]))
    for _, network in ordered:
        nwid = network['id']
        try:
            candidates = managed_prefixes(network)
        except (ValueError, KeyError, TypeError):
            blocked[nwid] = {'state': 'paused', 'reason': '网络 ' + nwid + ' 的下发地址或路由格式无效', 'source': 'invalid_config'}
            continue
        reason = None
        skipped = []
        for candidate in candidates:
            net = candidate['net']
            for other, interface in local_nets:
                if not net.overlaps(other):
                    continue
                if candidate['source'] == 'managed_route' and net != other and other.subnet_of(net):
                    # A broader route does not override a more-specific connected LAN route.
                    continue
                origin = '分配地址网段' if candidate['source'] == 'assigned_address' else '下发路由'
                reason = {'state': 'paused', 'source': candidate['source'], 'cidr': str(net), 'local_interface': interface,
                          'reason': '网络 ' + nwid + ' 的' + origin + ' ' + str(net) + ' 与本地接口 ' + interface + ' 的 ' + str(other) + ' 重叠' + ('（下一跳 ' + str(candidate['via']) + '）' if candidate['via'] else '')}
                break
            if reason:
                if candidate['source'] == 'managed_route':
                    skipped.append(reason)
                    reason = None
                    continue
                break
            for other, owner, source in accepted:
                if not net.overlaps(other):
                    continue
                if candidate['source'] == 'managed_route' and net != other and other.subnet_of(net):
                    continue
                if source == 'managed_route' and net != other and net.subnet_of(other):
                    continue
                reason = {'state': 'paused', 'source': candidate['source'], 'cidr': str(net), 'conflict_network': owner,
                          'reason': '网络 ' + nwid + ' 的 ' + str(net) + ' 与已保留网络 ' + owner + ' 的 ' + str(other) + ' 重叠'}
                break
            if reason:
                if candidate['source'] == 'managed_route':
                    skipped.append(reason)
                    reason = None
                    continue
                break
        if reason:
            blocked[nwid] = reason
        else:
            ignored = {item['cidr'] for item in skipped}
            filtered = dict(network)
            filtered['routes'] = [route for route in network.get('routes', []) if str(ipaddress.ip_network(route['target'], strict=False)) not in ignored]
            if skipped:
                filtered['_ignored_routes'] = sorted(ignored)
                blocked[nwid] = {'state': 'partial', 'source': 'managed_route', 'ignored_routes': sorted(ignored),
                                 'reason': '仅本机忽略冲突路由：' + '; '.join(item['reason'] for item in skipped)}
            allowed.append(filtered)
            accepted.extend((candidate['net'], nwid, candidate['source']) for candidate in candidates if not (candidate['source'] == 'managed_route' and str(candidate['net']) in ignored))
    return allowed, blocked

def check_conflicts(networks):
    # Compatibility wrapper used by diagnostics/tests.
    _, blocked = conflict_plan(networks)
    failures = [detail for detail in blocked.values() if detail['state'] == 'paused']
    if failures:
        raise AgentError(failures[0]['reason'])

def prepare_imports(network, manual=False, cleanup=False):
    """Filter only this router's imports; never edit the shared controller network."""
    nwid, dev = network['id'], network.get('portDeviceName', '')
    if not ID.fullmatch(nwid) or not re.fullmatch(r'zt[a-zA-Z0-9]{1,20}', dev):
        raise AgentError('ZeroTier 网卡无效')
    if network.get('allowManaged') is not (not manual):
        zt('set', nwid, 'allowManaged=0' if manual else 'allowManaged=1')
    if not (manual or cleanup):
        return
    wanted = {str(item['net']) for item in managed_prefixes(network)}
    current = json.loads(command(['ip', '-j', '-4', 'route', 'show', 'table', 'main', 'dev', dev]) or '[]')
    for route in current:
        target = route.get('dst', '')
        if route.get('dev') != dev or not target or target in wanted:
            continue
        if target != 'default':
            target = str(ipaddress.IPv4Network(target, strict=False))
        args = ['ip', '-4', 'route', 'del', target, 'dev', dev]
        if route.get('gateway'):
            args += ['via', str(ipaddress.IPv4Address(route['gateway']))]
        command(args)

def suspend_network(network):
    """Pause only this instance's affected ZT device; never touch LAN/WAN/Wi-Fi."""
    dev = network.get('portDeviceName', '')
    if not re.fullmatch(r'zt[a-zA-Z0-9]{1,20}', dev) or not ID.fullmatch(network.get('id', '')):
        raise AgentError('无法暂停无效的 ZeroTier 网卡')
    zt('set', network['id'], 'allowManaged=0')
    command(['ip', '-4', 'route', 'flush', 'dev', dev])
    command(['ip', '-4', 'address', 'flush', 'dev', dev])

def retire_legacy_interfaces():
    legacy = []
    for line in uci('show', 'network', check=False).splitlines():
        match = re.match(r'network\.(kjr_[a-f0-9]{16})=interface$', line)
        if match:
            legacy.append(match[1])
    for section in legacy:
        # Retire only the old plugin interface; never reload the whole network service.
        command(['ifdown', section], check=False)
        uci('-q', 'delete', 'network.' + section)
    if legacy:
        uci('commit', 'network')
    return legacy

def uci(*args, **kwargs):
    return command(['uci'] + list(args), **kwargs)

def kernel_ipv4(network):
    """Reconcile controller-assigned IPv4 state on this instance's own ZT device."""
    dev = network.get('portDeviceName', '')
    if not re.fullmatch(r'zt[a-zA-Z0-9]{1,20}', dev):
        raise AgentError('ZeroTier 网卡名称无效')
    expected = []
    for value in network.get('assignedAddresses', []):
        address = ipaddress.ip_interface(value)
        if address.version == 4:
            expected.append(address)
    if not expected:
        raise AgentError('ZeroTier 尚未分配 IPv4 地址')
    command(['ip', 'link', 'set', 'dev', dev, 'up'])
    current = json.loads(command(['ip', '-j', '-4', 'address', 'show', 'dev', dev]) or '[]')
    present = {str(item.get('local')) + '/' + str(item.get('prefixlen')) for device in current for item in device.get('addr_info', [])}
    for address in expected:
        if str(address) not in present:
            command(['ip', '-4', 'address', 'replace', str(address), 'dev', dev])
    routes = {str(address.network): None for address in expected}
    for candidate in managed_prefixes(network):
        if candidate['source'] == 'managed_route':
            routes[str(candidate['net'])] = str(ipaddress.IPv4Address(candidate['via'])) if candidate['via'] else None
    current_routes = json.loads(command(['ip', '-j', '-4', 'route', 'show', 'table', 'main']) or '[]')
    for target, via in routes.items():
        same = [r for r in current_routes if r.get('dst') == target]
        if any(r.get('dev') != dev for r in same):
            raise AgentError('目标网段已有其他接口路由：' + target)
        if any(r.get('dev') == dev and r.get('gateway') == via for r in same):
            continue
        args = ['ip', '-4', 'route', 'replace', target]
        if via:
            args += ['via', via]
        args += ['dev', dev, 'src', str(expected[0].ip)]
        command(args)
    # Confirm kernel state rather than trusting the controller's assignedAddresses alone.
    verified = json.loads(command(['ip', '-j', '-4', 'address', 'show', 'dev', dev]) or '[]')
    assigned = {str(item.get('local')) + '/' + str(item.get('prefixlen')) for device in verified for item in device.get('addr_info', [])}
    verified_routes = json.loads(command(['ip', '-j', '-4', 'route', 'show', 'table', 'main']) or '[]')
    if any(str(address) not in assigned for address in expected) or any(not any(r.get('dst') == target and r.get('dev') == dev and r.get('gateway') == via for r in verified_routes) for target, via in routes.items()):
        raise AgentError('ZeroTier 内核地址或路由未生效，请检查网卡状态')

def firewall_snapshot():
    import shlex
    values = {}
    for line in uci('show', 'firewall').splitlines():
        if not line.startswith('firewall.kjr_') or '=' not in line:
            continue
        key, raw = line.split('=', 1)
        try:
            values[key] = ' '.join(shlex.split(raw))
        except ValueError:
            raise AgentError('无法解析插件防火墙配置')
    return values

def forwarding(networks, verify=True, legacy=None):
    # Bind firewall directly to ZT devices; netifd proto=none must not clear ZT addresses.
    desired = []
    for network in networks:
        dev = network.get('portDeviceName', '')
        if not re.fullmatch(r'zt[a-zA-Z0-9]{1,20}', dev):
            raise AgentError('ZeroTier 网卡名称无效')
        desired.append(dev)
    desired = sorted(set(desired))
    signature = json.dumps({'device_binding': 6, 'devices': desired}, sort_keys=True)
    state = load(STATE)
    if legacy is None:
        legacy = retire_legacy_interfaces()
    values = firewall_snapshot()
    # Kernel state is verified per network before a grouped firewall update in sync().
    if verify:
        for network in networks:
            kernel_ipv4(network)
    configured = values.get('firewall.kjr_zone.device', '').split()
    zone_ready = not desired or all(
        values.get('firewall.kjr_zone.' + key, '') == value
        for key, value in {'input': 'REJECT', 'output': 'ACCEPT', 'forward': 'REJECT',
                           'masq': '1', 'mtu_fix': '1', 'family': 'ipv4'}.items())
    outbound_ready = not desired or (
        values.get('firewall.kjr_forward.src', '') == 'lan' and
        values.get('firewall.kjr_forward.dest', '') == 'kjrouter')
    inbound_ready = not desired or (
        values.get('firewall.kjr_inbound.src', '') == 'kjrouter' and
        values.get('firewall.kjr_inbound.dest', '') == 'lan')
    ping_ready = not desired or all(
        values.get('firewall.kjr_ping.' + key, '') == value
        for key, value in {'src': 'kjrouter', 'proto': 'icmp', 'icmp_type': 'echo-request',
                           'family': 'ipv4', 'target': 'ACCEPT'}.items())
    web_ready = not desired or all(
        values.get('firewall.kjr_web.' + key, '') == value
        for key, value in {'src': 'kjrouter', 'proto': 'tcp', 'dest_port': '80 443',
                           'family': 'ipv4', 'target': 'ACCEPT'}.items())
    if (not legacy and state.get('forwarding_signature') == signature and
            sorted(configured) == desired and zone_ready and outbound_ready and inbound_ready and ping_ready and web_ready):
        return
    for section in ('kjr_zone', 'kjr_forward', 'kjr_inbound', 'kjr_ping', 'kjr_web'):
        uci('-q', 'delete', 'firewall.' + section, check=False)
    if desired:
        uci('set', 'firewall.kjr_zone=zone')
        for key, value in {'name': 'kjrouter', 'input': 'REJECT', 'output': 'ACCEPT', 'forward': 'REJECT', 'masq': '1', 'mtu_fix': '1', 'family': 'ipv4'}.items():
            uci('set', 'firewall.kjr_zone.' + key + '=' + value)
        for dev in desired:
            uci('add_list', 'firewall.kjr_zone.device=' + dev)
        uci('set', 'firewall.kjr_forward=forwarding')
        uci('set', 'firewall.kjr_forward.src=lan')
        uci('set', 'firewall.kjr_forward.dest=kjrouter')
        # A peer's managed route reaches this ZT interface, then must be allowed
        # into the LAN. Existing LAN->ZT masquerading supplies the source return
        # path; the destination LAN host still uses its normal gateway.
        uci('set', 'firewall.kjr_inbound=forwarding')
        uci('set', 'firewall.kjr_inbound.src=kjrouter')
        uci('set', 'firewall.kjr_inbound.dest=lan')
        # Permit diagnostics to the router. Forwarded LAN traffic is handled separately above.
        uci('set', 'firewall.kjr_ping=rule')
        for key, value in {'name': 'KJRouter-Allow-Ping', 'src': 'kjrouter',
                           'proto': 'icmp', 'icmp_type': 'echo-request',
                           'family': 'ipv4', 'target': 'ACCEPT'}.items():
            uci('set', 'firewall.kjr_ping.' + key + '=' + value)
        # LuCI's standard HTTP/HTTPS ports are reachable only from the plugin's
        # ZeroTier zone; all other router input remains rejected.
        uci('set', 'firewall.kjr_web=rule')
        for key, value in {'name': 'KJRouter-Allow-LuCI', 'src': 'kjrouter',
                           'proto': 'tcp', 'dest_port': '80 443',
                           'family': 'ipv4', 'target': 'ACCEPT'}.items():
            uci('set', 'firewall.kjr_web.' + key + '=' + value)
    uci('commit', 'firewall')
    command(['/etc/init.d/firewall', 'reload'])
    state['forwarding_signature'] = signature
    store(STATE, state)

# Exit members may only reach the public internet, never upstream private or reserved ranges
# (including the 198.18 fake IPs used by client proxy software).
EXIT_RESERVED = ('100.64.0.0/10', '169.254.0.0/16', '198.18.0.0/15', '224.0.0.0/3')
EXIT_PRIVATE = ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')

def valid_exits(items):
    tasks = []
    for item in items if isinstance(items, list) else []:
        if not isinstance(item, dict) or not ID.fullmatch(str(item.get('network_id', ''))):
            continue
        try:
            exit_id = int(item.get('exit_id'))
            sources = sorted({str(ipaddress.IPv4Address(value)) for value in item.get('sources', [])})
        except (TypeError, ValueError):
            continue
        if exit_id > 0:
            tasks.append({'exit_id': exit_id, 'network_id': item['network_id'], 'sources': sources[:250]})
    return tasks[:16]

def egress_zone():
    """Firewall zone holding the device of this router's IPv4 default route."""
    routes = json.loads(command(['ip', '-j', '-4', 'route', 'show', 'default']) or '[]')
    dev = next((r.get('dev') for r in routes if isinstance(r, dict) and r.get('dev')), '')
    if not dev or dev.startswith('zt'):
        raise AgentError('找不到本机上网出口（没有默认路由）')
    try:
        dump = json.loads(command(['ubus', 'call', 'network.interface', 'dump']))
    except (AgentError, ValueError):
        dump = {}
    names = {i.get('interface') for i in dump.get('interface', []) if dev in (i.get('l3_device'), i.get('device'))}
    for section in re.findall(r'^firewall\.(\S+?)=zone$', uci('show', 'firewall', check=False), re.M):
        networks = uci('-q', 'get', 'firewall.' + section + '.network', check=False).split()
        devices = uci('-q', 'get', 'firewall.' + section + '.device', check=False).split()
        if names & set(networks) or dev in devices:
            name = uci('-q', 'get', 'firewall.' + section + '.name', check=False)
            if name != 'kjrouter' and re.fullmatch(r'[A-Za-z0-9_-]{1,20}', name):
                return name, dev
    raise AgentError('上网出口 ' + dev + ' 不在任何防火墙区域')

def exit_rules(tasks, networks):
    """Let only members that chose this router as exit go out its internet uplink, masqueraded."""
    active = {n['id'] for n in networks}
    results, sources, zone = {}, set(), ''
    if tasks:
        try:
            zone, _ = egress_zone()
        except (AgentError, ValueError, KeyError, TypeError) as error:
            for task in tasks:
                results[task['exit_id']] = (False, str(error))
    for task in tasks:
        if task['exit_id'] in results:
            continue
        if task['network_id'] not in active:
            results[task['exit_id']] = (False, '路由器未正常连接网络 ' + task['network_id'])
            continue
        results[task['exit_id']] = (True, '')
        sources.update(task['sources'])
    sources = sorted(sources)
    # Bypass mode leaves through LAN, which kjr_inbound already reaches; block private ranges only for a real WAN.
    blocked = list(EXIT_RESERVED) + ([] if zone == 'lan' else list(EXIT_PRIVATE))
    signature = json.dumps({'exit_rules': 1, 'zone': zone, 'sources': sources}, sort_keys=True)
    state = load(STATE)
    if sources and state.get('exit_blocked') == signature:
        # This exact rule set made the router lose contact and was rolled back; retry once members change.
        for key, (ok, _) in list(results.items()):
            if ok:
                results[key] = (False, '上次写入出口规则后路由器断网或重启，已自动撤销；选这个出口的成员变动后会重试')
        sources, signature = [], json.dumps({'exit_rules': 1, 'zone': zone, 'sources': []}, sort_keys=True)
    present = re.findall(r'^firewall\.(kjr_exit\w*)=', uci('show', 'firewall', check=False), re.M)
    if (state.get('exit_signature') == signature and len(present) == (1 + 2 * len(sources) if sources else 0)) or (not present and not sources):
        state['exit_signature'] = signature
        store(STATE, state)
        return results
    if sources:
        # Only adding forwarding can cut the router off; removing rules (also while offline) is not guarded.
        guard_begin('firewall', ['/etc/config/firewall'], exit_signature=signature)
    for section in present:
        uci('-q', 'delete', 'firewall.' + section, check=False)
    if sources:
        uci('set', 'firewall.kjr_exit_drop=rule')
        for key, value in {'name': 'KJRouter-Exit-Block', 'src': 'kjrouter', 'dest': zone, 'proto': 'all',
                           'family': 'ipv4', 'target': 'DROP'}.items():
            uci('set', 'firewall.kjr_exit_drop.' + key + '=' + value)
        for net in blocked:
            uci('add_list', 'firewall.kjr_exit_drop.dest_ip=' + net)
        for index, source in enumerate(sources):
            allow, nat = 'firewall.kjr_exit_a' + str(index), 'firewall.kjr_exit_n' + str(index)
            uci('set', allow + '=rule')
            for key, value in {'name': 'KJRouter-Exit', 'src': 'kjrouter', 'dest': zone, 'src_ip': source,
                               'proto': 'all', 'family': 'ipv4', 'target': 'ACCEPT'}.items():
                uci('set', allow + '.' + key + '=' + value)
            # For NAT sections "src" is the zone the traffic leaves through.
            uci('set', nat + '=nat')
            for key, value in {'name': 'KJRouter-Exit-NAT', 'src': zone, 'src_ip': source,
                               'proto': 'all', 'family': 'ipv4', 'target': 'MASQUERADE'}.items():
                uci('set', nat + '.' + key + '=' + value)
    uci('commit', 'firewall')
    command(['/etc/init.d/firewall', 'reload'])
    state = load(STATE)
    state['exit_signature'] = signature
    store(STATE, state)
    return results

def acct_rules(ips, dev):
    """Per-member byte counters for exit traffic, kept apart from the firewall config so a
    firewall reload never loses them for long. Returns {ip: [up, down]} cumulative bytes."""
    state = load(STATE)
    signature = json.dumps({'acct': 1, 'dev': dev, 'ips': sorted(ips)}, sort_keys=True)
    use_nft = os.path.exists('/sbin/fw4') or not shutil.which('iptables-save')
    if use_nft:
        listed = subprocess.run(['nft', '-j', 'list', 'table', 'inet', 'kjr_acct'], stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, universal_newlines=True, timeout=15)
        present = listed.returncode == 0
        if not ips:
            if present:
                command(['nft', 'delete', 'table', 'inet', 'kjr_acct'])
            return {}
        if not present or state.get('acct_signature') != signature:
            lines = ['table inet kjr_acct', 'delete table inet kjr_acct', 'table inet kjr_acct {',
                     ' chain fwd {', '  type filter hook forward priority -5; policy accept;']
            for ip in sorted(ips):
                lines += ['  ip saddr %s oifname "%s" counter' % (ip, dev), '  ip daddr %s iifname "%s" counter' % (ip, dev)]
            lines += [' }', '}']
            subprocess.run(['nft', '-f', '-'], input='\n'.join(lines) + '\n', check=True, timeout=15,
                           stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, universal_newlines=True)
            state = load(STATE)
            state.update(acct_signature=signature, acct_last={})
            store(STATE, state)
            listed = subprocess.run(['nft', '-j', 'list', 'table', 'inet', 'kjr_acct'], stdout=subprocess.PIPE,
                                    stderr=subprocess.DEVNULL, universal_newlines=True, timeout=15)
        counters = {}
        for item in json.loads(listed.stdout or '{}').get('nftables', []):
            exprs = item.get('rule', {}).get('expr', []) if isinstance(item, dict) else []
            ip = direction = None
            size = 0
            for expr in exprs:
                match = expr.get('match', {}) if isinstance(expr, dict) else {}
                field = match.get('left', {}).get('payload', {}).get('field') if isinstance(match.get('left'), dict) else None
                if field in ('saddr', 'daddr') and isinstance(match.get('right'), str):
                    ip, direction = match['right'], 0 if field == 'saddr' else 1
                if isinstance(expr, dict) and isinstance(expr.get('counter'), dict):
                    size = int(expr['counter'].get('bytes', 0))
            if ip in ips:
                counters.setdefault(ip, [0, 0])[direction] += size
        return counters
    save = command(['iptables-save', '-c', '-t', 'filter'], check=False)
    rows = [line for line in save.splitlines() if ' -A KJR_ACCT ' in line]
    jumped = any(re.match(r'^\[\d+:\d+\] -A FORWARD -j KJR_ACCT$', line) for line in save.splitlines())
    if not ips:
        if jumped:
            command(['iptables', '-w', '-D', 'FORWARD', '-j', 'KJR_ACCT'], check=False)
        if rows or ':KJR_ACCT ' in save:
            command(['iptables', '-w', '-F', 'KJR_ACCT'], check=False)
            command(['iptables', '-w', '-X', 'KJR_ACCT'], check=False)
        return {}
    if not jumped or len(rows) != 2 * len(ips) or state.get('acct_signature') != signature:
        command(['iptables', '-w', '-N', 'KJR_ACCT'], check=False)
        command(['iptables', '-w', '-F', 'KJR_ACCT'])
        for ip in sorted(ips):
            # Rules without a target only count; the packet carries on to the real firewall.
            command(['iptables', '-w', '-A', 'KJR_ACCT', '-s', ip, '-o', dev])
            command(['iptables', '-w', '-A', 'KJR_ACCT', '-d', ip, '-i', dev])
        if not jumped:
            command(['iptables', '-w', '-I', 'FORWARD', '1', '-j', 'KJR_ACCT'])
        state = load(STATE)
        state.update(acct_signature=signature, acct_last={})
        store(STATE, state)
        return {}
    counters = {}
    for line in rows:
        match = re.match(r'^\[\d+:(\d+)\] -A KJR_ACCT (.*)$', line)
        if not match:
            continue
        args = match[2].split()
        opts = {args[i]: args[i + 1] for i in range(len(args) - 1) if args[i].startswith('-')}
        source, dest = opts.get('-s', '').replace('/32', ''), opts.get('-d', '').replace('/32', '')
        if source in ips and opts.get('-o') == dev:
            counters.setdefault(source, [0, 0])[0] += int(match[1])
        elif dest in ips and opts.get('-i') == dev:
            counters.setdefault(dest, [0, 0])[1] += int(match[1])
    return counters

def account_exits(ip_exit, dev):
    """Add byte deltas since the last reading to the pending report (sent with the next heartbeat)."""
    counters = acct_rules(set(ip_exit), dev)
    state = load(STATE)
    last = state.get('acct_last', {}) if isinstance(state.get('acct_last'), dict) else {}
    pending = state.get('acct_pending', {}) if isinstance(state.get('acct_pending'), dict) else {}
    for ip, (up, down) in counters.items():
        before = last.get(ip, [0, 0])
        du, dd = up - before[0], down - before[1]
        du, dd = (up if du < 0 else du), (down if dd < 0 else dd)  # counters were reset
        if du or dd:
            entry = pending.get(ip, [ip_exit[ip], 0, 0])
            pending[ip] = [ip_exit[ip], entry[1] + du, entry[2] + dd]
    state['acct_last'] = counters
    state['acct_pending'] = dict(list(pending.items())[:500])
    store(STATE, state)

def traffic_report(state):
    """Freeze a report before sending it; retries must carry the same stream and sequence."""
    if state.get('traffic_report'):
        return state['traffic_report']
    pending = state.get('acct_pending') or {}
    if not pending:
        return None
    state.setdefault('acct_stream', os.urandom(16).hex())
    state['acct_sequence'] = int(state.get('acct_sequence', 0)) + 1
    report = {'stream': state['acct_stream'], 'sequence': state['acct_sequence'],
              'rows': [{'exit_id': v[0], 'ip': ip, 'up': v[1], 'down': v[2]}
                       for ip, v in sorted(pending.items())]}
    state['traffic_report'] = report
    state['acct_pending'] = {}
    store(STATE, state)
    return report

# Using an exit (this router as a client): LAN traffic leaves through the chosen exit's ZeroTier IP.
# Pure policy routing, no firewall changes: table EXIT_TABLE defaults to the exit and "throws" private
# ranges (and, in smart mode, mainland China ranges) back to the main table. Nothing is persisted, so a
# reboot always comes back direct; the router's own traffic (website, ZeroTier) never uses the table.
EXIT_TABLE = '1777'
EXIT_DNS = '8.8.8.8'
EXIT_LOCAL = ('0.0.0.0/8', '10.0.0.0/8', '100.64.0.0/10', '127.0.0.0/8', '169.254.0.0/16',
              '172.16.0.0/12', '192.168.0.0/16', '224.0.0.0/4', '240.0.0.0/4')
LISTS = RUNTIME / 'route-lists.json'
DNS_FILE = 'kjrouter-exit.conf'

def valid_exit_route(item):
    if not isinstance(item, dict) or not ID.fullmatch(str(item.get('network_id', ''))):
        return None
    try:
        gateway = str(ipaddress.IPv4Address(item.get('gateway', '')))
    except ValueError:
        return None
    return {'network_id': item['network_id'], 'gateway': gateway, 'label': str(item.get('label', ''))[:60],
            'ready': bool(item.get('ready')), 'mode': 'all' if item.get('mode') == 'all' else 'smart'}

def route_lists(version):
    """Cached China ranges and foreign domains; refetched only when the website's version changes."""
    cached = load(LISTS)
    if not re.fullmatch(r'[a-f0-9]{16}', version or ''):
        return cached if cached.get('version') else None
    if cached.get('version') == version:
        return cached
    data = api('routeLists')
    nets = [line for line in str(data.get('chnroute', '')).split('\n')
            if re.fullmatch(r'(\d{1,3}\.){3}\d{1,3}/([89]|[12]\d|3[0-2])', line)]
    domains = [line for line in str(data.get('domains', '')).split('\n')
               if re.fullmatch(r'([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}', line)]
    if len(nets) < 1000 or len(domains) < 500:
        raise AgentError('分流列表不完整')
    lists = {'version': version, 'chnroute': nets[:20000], 'domains': domains[:50000]}
    store(LISTS, lists)
    return lists

def lan_device():
    try:
        status = json.loads(command(['ubus', 'call', 'network.interface.lan', 'status']))
        dev = status.get('l3_device') or status.get('device') or ''
    except (AgentError, ValueError):
        dev = ''
    return dev if re.fullmatch(r'[A-Za-z0-9_.@-]{1,20}', dev) else 'br-lan'

def dnsmasq_dir():
    """The conf-dir the running dnsmasq reads (per-instance on newer OpenWrt)."""
    for conf in sorted(pathlib.Path('/var/etc').glob('dnsmasq.conf*')):
        try:
            for line in conf.read_text().splitlines():
                if line.startswith('conf-dir='):
                    return pathlib.Path(line.split('=', 1)[1].split(',')[0].strip())
        except OSError:
            continue
    return pathlib.Path('/tmp/dnsmasq.d')

def clear_exit_client():
    # Keep the marker until every cleanup step has succeeded, including DNS reload.
    state = load(STATE)
    dns = dnsmasq_dir() / DNS_FILE
    reload_dns = dns.exists() or state.get('exit_client_dirty', False)
    state['exit_client_dirty'] = True
    store(STATE, state)
    failures = []
    for priority in ('1776', '1777'):
        try:
            for _ in range(8):
                result = subprocess.run(['ip', '-4', 'rule', 'del', 'priority', priority],
                                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=10)
                if result.returncode:
                    break
            else:
                failures.append(AgentError('出口策略规则过多，下次继续清理'))
        except (OSError, subprocess.SubprocessError) as error:
            failures.append(error)
    try:
        result = subprocess.run(['ip', '-4', 'route', 'flush', 'table', EXIT_TABLE],
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30, universal_newlines=True)
        # An unused table can be absent on a freshly booted router; that is already clean.
        if result.returncode and 'FIB table does not exist' not in (result.stderr or ''):
            raise AgentError('无法清理出口路由表')
    except (AgentError, OSError, subprocess.SubprocessError) as error:
        failures.append(error)
    try:
        if dns.exists():
            dns.unlink()
        # Also retry a failed restart after a previous attempt removed the file.
        if reload_dns:
            command(['/etc/init.d/dnsmasq', 'restart'], timeout=60)
    except (AgentError, OSError, subprocess.SubprocessError) as error:
        failures.append(error)
    if failures:
        raise AgentError('出口清理未完成，将自动重试') from failures[0]
    state = load(STATE)
    state.pop('exit_client_signature', None)
    state.pop('exit_client_gw', None)
    state.pop('exit_client_dirty', None)
    store(STATE, state)

def exit_client_ready(route, gateway_dev, lists, lan, throws):
    """'ok' when everything is live, 'default' when only the default route via the exit is gone, else ''."""
    rules = command(['ip', '-4', 'rule', 'show'], check=False)
    def rule(priority, selector):
        return re.search(r'^%s:\s+from all %s lookup %s\s*$' %
                         (priority, re.escape(selector), EXIT_TABLE), rules, re.M) is not None
    if not rule('1777', 'iif ' + lan):
        return ''
    if lists and not rule('1776', 'to ' + EXIT_DNS):
        # iproute2 may print the host prefix explicitly.
        if not rule('1776', 'to ' + EXIT_DNS + '/32'):
            return ''
    if not lists and re.search(r'^1776:', rules, re.M):
        return ''
    table = command(['ip', '-4', 'route', 'show', 'table', EXIT_TABLE], check=False)
    default = 'default via %s dev %s' % (route['gateway'], gateway_dev)
    result = 'ok' if re.search(r'^' + re.escape(default) + r'(?:\s|$)', table, re.M) else 'default'
    actual_throws = set(re.findall(r'^throw (\S+)', table, re.M))
    if actual_throws != set(throws):
        return ''
    dns = dnsmasq_dir() / DNS_FILE
    try:
        if not lists:
            return '' if dns.exists() else result
        with dns.open() as source:
            for domain in lists['domains']:
                if source.readline() != 'server=/%s/%s\n' % (domain, EXIT_DNS):
                    return ''
            return result if source.read(1) == '' else ''
    except OSError:
        return ''

def exit_client_rules(route, gateway_dev, lists, lan):
    """Install the policy routing and DNS split; skipped when the same set is already live."""
    signature = json.dumps({'exit_client': 1, 'gw': route['gateway'], 'dev': gateway_dev, 'mode': route['mode'],
                            'lists': (lists or {}).get('version', ''), 'lan': lan}, sort_keys=True)
    state = load(STATE)
    throws = list(EXIT_LOCAL) + (lists['chnroute'] if route['mode'] == 'smart' and lists else [])
    if not state.get('exit_client_dirty') and state.get('exit_client_signature') == signature:
        ready = exit_client_ready(route, gateway_dev, lists, lan, throws)
        if ready == 'ok':
            return
        if ready == 'default':
            # The kernel drops routes via the gateway whenever ZeroTier re-adds the interface address.
            # Put back just that route instead of rebuilding thousands of routes and restarting dnsmasq.
            command(['ip', '-4', 'route', 'replace', 'default', 'via', route['gateway'], 'dev', gateway_dev, 'table', EXIT_TABLE])
            return
    clear_exit_client()
    state = load(STATE)
    state['exit_client_dirty'] = True
    store(STATE, state)
    with tempfile.NamedTemporaryFile('w', dir=str(RUNTIME), prefix='.exit-routes-', delete=False) as batch:
        batch.write('route replace default via %s dev %s table %s\n' % (route['gateway'], gateway_dev, EXIT_TABLE))
        batch.writelines('route replace throw %s table %s\n' % (net, EXIT_TABLE) for net in throws)
    try:
        command(['ip', '-4', '-batch', batch.name], timeout=120)
    finally:
        os.unlink(batch.name)
    if lists:
        # Foreign domains resolve at the exit (queries to EXIT_DNS use the table too), avoiding poisoned answers.
        command(['ip', '-4', 'rule', 'add', 'to', EXIT_DNS + '/32', 'lookup', EXIT_TABLE, 'priority', '1776'])
        folder = dnsmasq_dir()
        folder.mkdir(parents=True, exist_ok=True)
        fd, temporary = tempfile.mkstemp(dir=str(folder), prefix='.kjrouter-dns-')
        try:
            with os.fdopen(fd, 'w') as output:
                output.writelines('server=/%s/%s\n' % (d, EXIT_DNS) for d in lists['domains'])
            os.replace(temporary, str(folder / DNS_FILE))
        finally:
            if os.path.exists(temporary):
                os.unlink(temporary)
        command(['/etc/init.d/dnsmasq', 'restart'], timeout=60)
    command(['ip', '-4', 'rule', 'add', 'iif', lan, 'lookup', EXIT_TABLE, 'priority', '1777'])
    state = load(STATE)
    state['exit_client_signature'] = signature
    state.pop('exit_client_dirty', None)
    store(STATE, state)

def ping_alive(ip):
    return subprocess.run(['ping', '-c', '1', '-W', '2', ip], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=6).returncode == 0

def exit_client(routes, networks, lists_version):
    """Apply the website's exit choice for this router. Returns (report for the website, status text).

    routes: the main line first, then fallback lines (the same exit machine reached through this
    router's other networks). The first line that answers is used; when none answers the current
    line is kept for up to three rounds before dropping to direct."""
    if isinstance(routes, dict):
        routes = [routes]
    state = load(STATE)
    if not routes:
        if state.get('exit_client_signature') or state.get('exit_client_dirty') or (dnsmasq_dir() / DNS_FILE).exists():
            clear_exit_client()
        return None, ''
    route = routes[0]
    report = {'network_id': route['network_id'], 'ok': False, 'message': '', 'ip': ''}
    try:
        lines = [r for r in routes if r['ready'] and any(n['id'] == r['network_id'] for n in networks)]
        if not lines:
            if not any(n['id'] == route['network_id'] for n in networks):
                raise AgentError('路由器没有正常连接出口所在的网络')
            raise AgentError('出口「' + route['label'] + '」还没就绪')
        current = state.get('exit_client_gw', '')
        alive = next((r for r in lines if ping_alive(r['gateway'])), None)
        fails = 0 if alive else int(state.get('exit_client_fails', 0)) + 1
        route = alive or next((r for r in lines if r['gateway'] == current), lines[0])
        report['network_id'] = route['network_id']
        network = next(n for n in networks if n['id'] == route['network_id'])
        own = [str(ipaddress.ip_interface(a).ip) for a in network.get('assignedAddresses', []) if ipaddress.ip_interface(a).version == 4]
        report['ip'] = own[0] if own else ''
        state = load(STATE)
        state['exit_client_fails'] = fails
        store(STATE, state)
        # Keep routing through short blips; drop to direct after three misses, and only start once it answers.
        if fails >= 3 or (fails and not state.get('exit_client_signature')):
            raise AgentError('出口「' + route['label'] + '」连不上，已恢复直连')
        try:
            lists = route_lists(lists_version)
        except AgentError:
            lists = load(LISTS) or None
        if route['mode'] == 'smart' and not lists:
            raise AgentError('分流列表还没下载到，暂不走出口')
        exit_client_rules(route, network['portDeviceName'], lists, lan_device())
        state = load(STATE)
        state['exit_client_gw'] = route['gateway']
        store(STATE, state)
        report['ok'] = True
        text = ('智能分流' if route['mode'] == 'smart' else '全部') + '走出口「' + route['label'] + '」'
        if route is not routes[0] and route['network_id'] != routes[0]['network_id']:
            text += '（主线路不通，走备用线路）'
        return report, text
    except (AgentError, ValueError, OSError, subprocess.SubprocessError) as error:
        report['message'] = (str(error) if isinstance(error, AgentError) else '设置出口路由失败')[:200]
        dirty = load(STATE)
        if dirty.get('exit_client_signature') or dirty.get('exit_client_dirty'):
            try:
                clear_exit_client()
            except (AgentError, OSError, subprocess.SubprocessError):
                report['message'] += '；出口清理未完成，将自动重试'
        return report, report['message']

def valid_latency_targets(items):
    targets = []
    for item in items if isinstance(items, list) else []:
        try:
            targets.append({'exit_id': int(item['exit_id']), 'network_id': item['network_id'], 'gateway': str(ipaddress.IPv4Address(item['gateway']))})
        except (KeyError, TypeError, ValueError):
            continue
        if not ID.fullmatch(str(targets[-1]['network_id'])) or targets[-1]['exit_id'] <= 0:
            targets.pop()
    return targets[:32]

def ping_ms(ip):
    """Average ICMP round trip in ms, -1 when nothing answered."""
    try:
        out = subprocess.run(['ping', '-c', '2', '-W', '1', ip], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=6).stdout.decode('utf-8', 'replace')
    except (OSError, subprocess.SubprocessError):
        return -1
    times = [1.0 if sign == '<' else float(value) for sign, value in re.findall(r'time([=<])\s*([\d.]+)\s*ms', out)]
    return int(round(sum(times) / len(times))) if times else -1

def measure_latency(targets):
    """Ping each exit gateway in parallel (only while the website asks, i.e. an admin has the page open)."""
    results = {}
    def probe(gateway):
        results[gateway] = (ping_ms(gateway), time.monotonic())
    threads = [threading.Thread(target=probe, args=(gw,), daemon=True) for gw in {t['gateway'] for t in targets}]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join(8)
    now = time.monotonic()
    return [dict(t, latency_ms=results[t['gateway']][0], age_ms=int((now - results[t['gateway']][1]) * 1000))
            for t in targets if t['gateway'] in results]

def exit_snapshot():
    """Fixed read-only commands for remote debugging of exit forwarding; nothing comes from the server."""
    out = {}
    for name, args in (('default_route', ['ip', '-4', 'route', 'show', 'default']),
                       ('routes', ['ip', '-4', 'route', 'show', 'table', 'main']),
                       ('addresses', ['ip', '-4', '-br', 'address', 'show']),
                       ('ip_forward', ['cat', '/proc/sys/net/ipv4/ip_forward']),
                       ('firewall_uci', ['uci', 'show', 'firewall']),
                       ('nft', ['nft', 'list', 'ruleset']),
                       ('iptables_filter', ['iptables-save', '-t', 'filter']),
                       ('iptables_nat', ['iptables-save', '-t', 'nat']),
                       ('interfaces', ['ubus', 'call', 'network.interface', 'dump'])):
        if not shutil.which(args[0]):
            continue
        try:
            out[name] = command(args, check=False, timeout=10)[:60000]
        except (OSError, subprocess.TimeoutExpired):
            out[name] = '执行失败'
    try:
        out['egress_zone'] = '%s %s' % egress_zone()
    except (AgentError, ValueError, KeyError, TypeError) as error:
        out['egress_zone'] = '错误：' + str(error)
    state = load(STATE)
    out['exits'] = state.get('exits', [])
    out['exit_results'] = state.get('exit_results', [])
    out['exit_blocked'] = state.get('exit_blocked', '')
    out['exit_client'] = {'report': state.get('exit_client_report'), 'text': state.get('exit_text', ''), 'fails': state.get('exit_client_fails', 0),
                          'lists': load(LISTS).get('version', ''), 'lan': lan_device(),
                          'rules': command(['ip', '-4', 'rule', 'show'], check=False),
                          'table_head': '\n'.join(command(['ip', '-4', 'route', 'show', 'table', EXIT_TABLE], check=False).splitlines()[:15]),
                          'dns_file': str(dnsmasq_dir() / DNS_FILE), 'dns_lines': len((dnsmasq_dir() / DNS_FILE).read_text().splitlines()) if (dnsmasq_dir() / DNS_FILE).exists() else 0}
    out['acct'] = {'last': state.get('acct_last', {}), 'pending': state.get('acct_pending', {}), 'error': state.get('acct_error', '')}
    out['acct_rules'] = command(['iptables-save', '-c', '-t', 'filter'], check=False)[:20000] if shutil.which('iptables-save') else ''
    # Hardware NAT acceleration (NSS/ECM, flow offload) can bypass the counters.
    out['modules'] = '\n'.join(l for l in command(['cat', '/proc/modules'], check=False).splitlines() if re.match(r'(ecm|qca_nss|nss|flow|nft_flow|xt_FLOWOFFLOAD)', l))
    out['rollback'] = state.get('rollback', {})
    out['guard_open'] = sorted(p.name for p in GUARD.iterdir()) if GUARD.is_dir() else []
    if CRASH.is_dir():
        out['crash'] = {p.name: p.read_text(errors='replace')[-20000:] for p in sorted(CRASH.iterdir()) if p.is_file()}
    if shutil.which('logread'):
        out['log'] = command(['logread', '-l', '300'], check=False, timeout=10)[-60000:]
    return out

def disconnect():
    try:
        for network in joined():
            if ID.fullmatch(network.get('id', '')):
                zt('leave', network['id'])
    finally:
        try:
            exit_rules([], [])
            acct_rules(set(), '')
            clear_exit_client()
        finally:
            forwarding([])

def sync():
    conf = load(CONF)
    if not conf.get('token'):
        raise AgentError('请先登录网站账号')
    info = zt('info')
    if info.get('address') != conf.get('address'):
        disconnect()
        raise AgentError('ZeroTier 身份发生变化，请重新登录绑定')
    current = joined()
    state = load(STATE)
    take_rollback_note(state)
    store(STATE, state)
    payload = dict(board_info(), version=VERSION, applied_rev=state.get('applied_rev', 0),
                   message=state.get('message', ''), update_state=state.get('update_state', ''),
                   networks=[{'id': n.get('id', ''), 'status': n.get('status', ''),
                              'ip': ', '.join(n.get('assignedAddresses', [])),
                              'forwarding': state.get('network_diagnostics', {}).get(n.get('id'), {}).get('state', 'pending'),
                              'reason': state.get('network_diagnostics', {}).get(n.get('id'), {}).get('reason', '')} for n in current],
                   exit_results=state.get('exit_results', []),
                   traffic_report=traffic_report(state),
                   exit_client=state.get('exit_client_report'), exit_text=state.get('exit_text', ''),
                   exit_latency=measure_latency(state.get('latency_targets') or []),
                   memory=memory_report(), routes=route_report())
    reply = api('heartbeat', payload)
    guard_commit()
    store_api_relays(reply.get('api_relays'))
    cfg = valid_config(reply['config'])
    exits = valid_exits(reply.get('exits', []))
    # Main line first, then fallback lines; an older website only sends exit_route.
    exit_routes = [r for r in map(valid_exit_route, reply.get('exit_routes') or [reply.get('exit_route')])][:8]
    exit_routes = [r for r in exit_routes if r]
    # Lease is persisted before configuration work, never extends on failed requests.
    report = state.get('traffic_report')
    if report and reply.get('traffic_ack') == {'stream': report['stream'], 'sequence': report['sequence']}:
        state.pop('traffic_report', None)
    state.update({'last_sync': time.monotonic(), 'config': cfg, 'available_networks': reply.get('networks', []), 'exits': exits,
                  'latency_targets': valid_latency_targets(reply.get('latency_targets'))})
    store(STATE, state)
    if sync_moon_files(cfg['networks'], reply.get('moons')):
        raise AgentError('Moon 地址已更新，ZeroTier 正在重启，稍后自动重新同步')
    moon_error = ''
    try:
        ensure_moon_orbits(cfg['networks'])
    except (AgentError, ValueError, TypeError) as error:
        moon_error = 'Moon 自动加入失败：' + str(error)
    for network in current:
        if network['id'] not in cfg['networks']:
            zt('leave', network['id'])
    by_id = {n['id']: n for n in current}
    for nwid in cfg['networks']:
        if nwid not in by_id:
            zt('join', nwid)
        network = by_id.get(nwid, {})
        previous = state.get('network_diagnostics', {}).get(nwid, {}).get('state')
        for option, value in (('allowManaged', '0' if previous in ('paused', 'error', 'partial') else '1'), ('allowGlobal', '0'), ('allowDefault', '0'), ('allowDNS', '0')):
            if network.get(option) is not (value == '1'):
                zt('set', nwid, option + '=' + value)
    errors = []
    checked = state.get('authorization_checked', {})
    checked = {nwid: checked[nwid] for nwid in cfg['networks'] if nwid in checked}
    for nwid in cfg['networks']:
        if (by_id.get(nwid, {}).get('status') == 'OK' and
                state.get('applied_rev') == reply['config_rev'] and
                time.monotonic() - float(checked.get(nwid, 0)) < AUTHORIZE_INTERVAL):
            continue
        try:
            api('authorize', {'network_id': nwid})
            checked[nwid] = time.monotonic()
        except AgentError as error:
            errors.append(str(error))
    state = load(STATE)
    state['authorization_checked'] = checked
    store(STATE, state)
    current = [n for n in joined() if n['id'] in cfg['networks']]
    candidates = [n for n in current if n.get('status') == 'OK']
    try:
        allowed, diagnostics = conflict_plan(candidates, state.get('active_networks', []))
    except (AgentError, ValueError, KeyError, TypeError) as error:
        allowed = []
        diagnostics = {n['id']: {'state': 'paused', 'source': 'inspection_error', 'reason': '无法安全检测本地网段：' + str(error)} for n in candidates}
    legacy = retire_legacy_interfaces()
    working = []
    for network in allowed:
        try:
            detail = diagnostics.get(network['id'], {})
            previous = state.get('network_diagnostics', {}).get(network['id'], {}).get('state')
            prepare_imports(network, manual=detail.get('state') == 'partial', cleanup=previous == 'partial')
            kernel_ipv4(network)
            working.append(network)
            if detail.get('state') != 'partial':
                diagnostics[network['id']] = {'state': 'active', 'reason': ''}
        except (AgentError, ValueError, KeyError) as error:
            diagnostics[network['id']] = {'state': 'error', 'reason': str(error)}
    for network in candidates:
        detail = diagnostics.get(network['id'], {})
        if detail.get('state') in ('paused', 'error'):
            try:
                suspend_network(network)
            except (AgentError, ValueError) as error:
                detail['reason'] += '；暂停处理未完成：' + str(error)
                errors.append(detail['reason'])
    forwarding(working, verify=False, legacy=legacy)
    try:
        exit_results = exit_rules(exits, working)
    except (AgentError, ValueError, OSError, subprocess.TimeoutExpired) as error:
        exit_results = {task['exit_id']: (False, '写入出口防火墙规则失败：' + str(error)) for task in exits}
    ip_exit = {ip: task['exit_id'] for task in exits if exit_results.get(task['exit_id'], (False,))[0] for ip in task['sources']}
    acct_error = ''
    try:
        account_exits(ip_exit, egress_zone()[1] if ip_exit else '')
    except (AgentError, ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError) as error:
        acct_error = '流量统计未生效：' + (str(error) or '命令执行失败')
    try:
        client_report, exit_text = exit_client(exit_routes, working, str(reply.get('route_lists', '')))
    except Exception:
        client_report, exit_text = None, '设置出口路由失败'
    state = load(STATE)
    state['exit_client_report'] = client_report
    state['exit_text'] = exit_text
    state['acct_error'] = acct_error
    state['exit_results'] = [{'exit_id': key, 'ok': ok, 'message': message[:250]} for key, (ok, message) in sorted(exit_results.items())]
    state['network_status'] = [{'id': n['id'], 'status': n.get('status', ''), 'ip': ', '.join(n.get('assignedAddresses', []))} for n in current]
    state['network_diagnostics'] = diagnostics
    state['active_networks'] = [n['id'] for n in working]
    state['applied_rev'] = reply['config_rev'] if not errors else 0
    paused = [detail['reason'] for detail in diagnostics.values() if detail.get('state') in ('paused', 'error')]
    partial = [detail['reason'] for detail in diagnostics.values() if detail.get('state') == 'partial']
    if partial and not paused:
        state['message'] = '正常转发 ' + str(len(working)) + ' 个网络；' + '; '.join(partial)
    elif paused:
        state['message'] = '正常转发 ' + str(len(working)) + ' 个网络，暂停 ' + str(len(paused)) + ' 个：' + '; '.join(paused)
    else:
        state['message'] = '; '.join(errors) if errors else ('已连接；请在主路由设置静态路由或调整终端网关' if cfg['mode'] == 'bypass' else '连接配置已应用')
    serving = sum(len(task['sources']) for task in exits if exit_results.get(task['exit_id'], (False,))[0])
    if any(ok for ok, _ in exit_results.values()):
        state['message'] += '；作为出口，为 ' + str(serving) + ' 台设备转发上网'
    failed = [message for ok, message in exit_results.values() if not ok]
    if failed:
        state['message'] += '；出口未生效：' + failed[0]
    if moon_error:
        state['message'] += '；' + moon_error
    if exit_text:
        state['message'] += '；' + exit_text
    if rollback_message(state):
        state['message'] += '；' + rollback_message(state)
    store(STATE, state)
    if int(reply.get('update_requested', 0)) > int(conf.get('update_ack', 0)):
        # Acknowledge first: a failed or hanging upgrade must not be retried on every heartbeat.
        conf = load(CONF)
        conf['update_ack'] = reply['update_requested']
        store(CONF, conf)
        update()
    return status()

def status():
    return read_status(home=CONF.parent, runtime=STATE.parent, version=VERSION, board=board_info())

def diagnose(request):
    """Read-only snapshot for the owner's website diagnostics button."""
    info = zt('info')
    networks = joined()
    state = load(STATE)
    selected = [nwid for nwid in state.get('config', {}).get('networks', []) if isinstance(nwid, str) and ID.fullmatch(nwid)]
    expected_moons = sorted({nwid[:10] for nwid in selected if ID.fullmatch(nwid)})
    moons = sorted(current_moon_ids())
    active = set(state.get('active_networks', []))
    live = {n.get('id'): n for n in networks if n.get('id') in selected}
    devices = sorted({n.get('portDeviceName', '') for n in networks if n.get('id') in active})
    configured = sorted(uci('-q', 'get', 'firewall.kjr_zone.device', check=False).split())
    firewall = {
        'devices_match': bool(devices) and configured == devices,
        'lan_to_zt': uci('-q', 'get', 'firewall.kjr_forward.src', check=False) == 'lan' and uci('-q', 'get', 'firewall.kjr_forward.dest', check=False) == 'kjrouter',
        'zt_to_lan': uci('-q', 'get', 'firewall.kjr_inbound.src', check=False) == 'kjrouter' and uci('-q', 'get', 'firewall.kjr_inbound.dest', check=False) == 'lan',
        'router_ping': uci('-q', 'get', 'firewall.kjr_ping.src', check=False) == 'kjrouter' and uci('-q', 'get', 'firewall.kjr_ping.target', check=False) == 'ACCEPT',
        'router_web': all(uci('-q', 'get', 'firewall.kjr_web.' + key, check=False) == value
                          for key, value in {'src': 'kjrouter', 'proto': 'tcp', 'dest_port': '80 443',
                                             'family': 'ipv4', 'target': 'ACCEPT'}.items()),
    }
    report = {'checked_at': time.strftime('%Y-%m-%d %H:%M:%S'), 'node_online': bool(info.get('online')),
              'node_id': info.get('address', ''), 'expected_moons': expected_moons, 'joined_moons': moons,
              'networks': [{'id': nwid, 'status': live.get(nwid, {}).get('status', 'NOT_JOINED'),
                            'ip': ', '.join(live.get(nwid, {}).get('assignedAddresses', [])),
                            'forwarding': state.get('network_diagnostics', {}).get(nwid, {}).get('state', 'pending')}
                           for nwid in selected], 'firewall': firewall}
    if request.get('detail') == 'exit':
        report['exit'] = exit_snapshot()
    target = request.get('target_ip', '')
    if target:
        try:
            address = ipaddress.ip_address(target)
        except ValueError:
            raise AgentError('目标 IP 格式不正确')
        private_ranges = [ipaddress.ip_network(cidr) for cidr in ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')]
        if address.version != 4 or not any(address in network for network in private_ranges):
            raise AgentError('目标 IP 仅支持私有 IPv4 地址')
        route = command(['ip', '-4', 'route', 'get', str(address)], check=False)
        try:
            probe = subprocess.run(['ping', '-c', '2', '-W', '2', str(address)], stdout=subprocess.PIPE,
                                   stderr=subprocess.PIPE, timeout=7, universal_newlines=True)
            ping_ok = probe.returncode == 0
        except (OSError, subprocess.TimeoutExpired):
            ping_ok = False
        report['target'] = {'ip': str(address), 'route': route[:300] or '无可用路由', 'ping_ok': ping_ok}
    return report

def download(url, path, limit):
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme != 'https' or parsed.hostname != DOWNLOAD_HOST or parsed.port not in (None, 443) or parsed.username or parsed.fragment or not parsed.path.startswith('/downloads/router/'):
        raise AgentError('更新下载地址不受信任')
    size = 0
    with open_url(urllib.request.Request(url), 30) as response, path.open('wb') as output:
        while True:
            block = response.read(65536)
            if not block:
                break
            size += len(block)
            if size > limit:
                raise AgentError('更新安装包超过大小限制')
            output.write(block)

def verify_package(path, manifest):
    import io
    import tarfile
    with tarfile.open(str(path), 'r:gz') as outer:
        control_member = outer.getmember('./control.tar.gz')
        if control_member.size > 65536:
            raise AgentError('安装包控制信息过大')
        control = outer.extractfile(control_member).read(65537)
    with tarfile.open(fileobj=io.BytesIO(control), mode='r:gz') as archive:
        member = archive.getmember('./control')
        if member.size > 16384:
            raise AgentError('安装包信息过大')
        fields = {}
        for line in archive.extractfile(member).read(16385).decode('utf-8').splitlines():
            if ': ' in line:
                key, value = line.split(': ', 1)
                fields[key] = value
        if fields.get('Package') != 'luci-app-kjrouter' or fields.get('Version') != manifest['version'] or fields.get('Architecture') != 'all':
            raise AgentError('安装包元数据与签名清单不一致')

UPDATE_MIN_MEMORY_KB = 49152

def file_sha256(path):
    digest = hashlib.sha256()
    with path.open('rb') as source:
        for block in iter(lambda: source.read(65536), b''):
            digest.update(block)
    return digest.hexdigest()

def opkg_install(package, env):
    """Install a verified ipk; returns '' on success or a short error.
    --force-reinstall: a rollback leaves opkg's status saying the new version is already installed.
    An empty lists dir keeps opkg from loading the whole feed index into RAM (our dependencies are installed)."""
    with tempfile.TemporaryDirectory(prefix='kjrouter-lists-') as lists:
        base = ['opkg', 'install', '--force-reinstall']
        for args in (base + ['-l', lists, str(package)], base + [str(package)]):
            result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                    timeout=180, universal_newlines=True, env=env)
            if result.returncode == 0:
                return ''
            output = (result.stderr.strip() or result.stdout.strip())
            # Only an opkg build without -l gets the plain retry; a real install error is reported as is.
            if not re.search(r'unrecognized|invalid option|Usage:', output, re.I):
                break
    lines = [line.strip() for line in output.splitlines() if line.strip()]
    return 'opkg：' + (lines[-1] if lines else '退出码 ' + str(result.returncode))

def check_update_memory():
    mem = meminfo('/proc/meminfo', 'MemAvailable')
    if mem.get('MemAvailable', 0) < UPDATE_MIN_MEMORY_KB:
        raise AgentError('路由器可用内存不足 ' + str(UPDATE_MIN_MEMORY_KB // 1024) + 'MB，已暂停升级，请稍后再试')

def relay_lock_file():
    # rpcd runs update in another process; a thread lock alone cannot pause the daemon.
    RUNTIME.mkdir(parents=True, exist_ok=True, mode=0o700)
    return (RUNTIME / 'relay.lock').open('a')

def update():
    state = load(STATE)
    state['update_state'] = '正在检查更新'
    store(STATE, state)
    paused = False
    relay_file = None
    try:
        package = api('release', token='')
        raw = base64.b64decode(package['manifest'], validate=True)
        signature = base64.b64decode(package['signature'], validate=True)
        if len(raw) > 65536 or not PUBLIC_KEY.is_file():
            raise AgentError('更新签名配置不完整')
        with tempfile.TemporaryDirectory(prefix='kjrouter-update-') as temp:
            temp = pathlib.Path(temp)
            manifest_file = temp / 'manifest.json'
            signature_file = temp / 'manifest.sig'
            manifest_file.write_bytes(raw)
            signature_file.write_bytes(signature)
            command(['openssl', 'dgst', '-sha256', '-verify', str(PUBLIC_KEY), '-signature', str(signature_file), str(manifest_file)])
            manifest = json.loads(raw)
            if manifest.get('channel') != 'stable' or manifest.get('package') != 'luci-app-kjrouter' or manifest.get('architecture') != 'all':
                raise AgentError('更新包渠道或架构不匹配')
            if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', manifest.get('version', '')) or manifest.get('package_manager') != 'opkg':
                raise AgentError('更新版本格式或包管理器不匹配')
            board = board_info()
            if board.get('architecture') not in manifest.get('targets', []) or not board.get('firmware', '').startswith('QWRT'):
                raise AgentError('当前固件不在更新兼容列表中')
            if manifest['version'] == VERSION:
                state['update_state'] = '当前已是最新正式版'
            else:
                comparison = subprocess.run(['opkg', 'compare-versions', manifest['version'], '>', VERSION], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                if comparison.returncode != 0:
                    raise AgentError('服务器版本不高于当前版本，已阻止降级')
                if not re.fullmatch(r'[a-f0-9]{64}', manifest.get('sha256', '')):
                    raise AgentError('更新校验值不正确')
                size = int(manifest.get('size', 0))
                if size <= 0 or size > 8 * 1024 * 1024 or shutil.disk_usage('/overlay').free < size * 3 + 2 * 1024 * 1024:
                    raise AgentError('安装空间不足或更新包大小不正确')
                target = temp / 'plugin.ipk'
                deadline = time.monotonic() + RELAY_WAIT_SECONDS
                RELAY_PAUSE.set()
                paused = RELAY_LOCK.acquire(timeout=RELAY_WAIT_SECONDS)
                relay_module = sys.modules.get('websocket_relay')
                if not paused or (relay_module and relay_module.CHANNELS):
                    raise AgentError('远程后台或终端正在使用，请关闭后再升级')
                relay_file = relay_lock_file()
                while True:
                    # Started from LuCI the updater runs in rpcd; wait for the daemon's poll to finish.
                    try:
                        fcntl.flock(relay_file, fcntl.LOCK_EX | fcntl.LOCK_NB)
                        break
                    except BlockingIOError:
                        if time.monotonic() >= deadline:
                            raise AgentError('远程后台或终端正在使用，请关闭后再升级')
                        time.sleep(0.5)
                check_update_memory()
                download(manifest['url'], target, size)
                if target.stat().st_size != size or file_sha256(target) != manifest['sha256']:
                    raise AgentError('更新包校验失败')
                verify_package(target, manifest)
                # Snapshot only this package's files and opkg metadata, never the whole router.
                backup = HOME / 'backup'
                if backup.exists():
                    shutil.rmtree(str(backup))
                backup.mkdir(mode=0o700)
                files = command(['opkg', 'files', 'luci-app-kjrouter']).splitlines()
                originals = []
                for item in files:
                    original = pathlib.Path(item)
                    if not item.startswith('/') or not original.is_file() or original.is_symlink():
                        continue
                    if not (item.startswith('/usr/') or item.startswith('/etc/kjrouter/') or item == '/etc/init.d/kjrouter'):
                        continue
                    if original == CONF:
                        continue  # credentials and update_ack must survive a rollback
                    originals.append(original)
                originals += list(pathlib.Path('/usr/lib/opkg/info').glob('luci-app-kjrouter.*'))
                for original in originals:
                    target_backup = backup / str(original).lstrip('/')
                    target_backup.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(str(original), str(target_backup))
                state['update_state'] = '正在安装更新，请勿断电'
                store(STATE, state)
                check_update_memory()
                guard_begin('update', originals, version=manifest['version'])
                try:
                    env = dict(os.environ, KJROUTER_UPGRADING='1')
                    installed = opkg_install(target, env)
                    if installed:
                        raise AgentError(installed)
                    command(['/usr/bin/python3', '-c', "import sys;sys.path.insert(0,'/usr/lib/kjrouter');import agent,websocket_relay;assert agent.VERSION==sys.argv[1]", manifest['version']])
                    # Verify rpcd entrypoint imports correctly before restarting.
                    json.loads(command(['/usr/libexec/rpcd/kjrouter', 'list']))
                except Exception as error:
                    detail = str(error) if isinstance(error, AgentError) else '健康检查未通过'
                    for original in originals:
                        saved = backup / str(original).lstrip('/')
                        if saved.exists():
                            original.parent.mkdir(parents=True, exist_ok=True)
                            shutil.copy2(str(saved), str(original))
                    guard_drop('update')
                    raise AgentError('安装或健康检查失败，已恢复插件文件（' + detail[:160] + '）')
                state['update_state'] = '更新已安装，等待插件重启确认版本'
                state['expected_version'] = manifest['version']
                # Fixed command, no data from the server is interpreted as shell code.
                subprocess.Popen(['/bin/sh', '-c', 'sleep 4; /etc/init.d/kjrouter restart; /etc/init.d/rpcd restart'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        store(STATE, state)
    except Exception as error:
        state['update_state'] = '升级未完成：' + (str(error) if isinstance(error, AgentError) else '下载、签名校验或安装失败')
        store(STATE, state)
        raise AgentError(state['update_state'])
    finally:
        if relay_file is not None:
            relay_file.close()
        if paused:
            RELAY_LOCK.release()
        RELAY_PAUSE.clear()
    return {'message': state['update_state']}

def relay(request):
    if request.get('kind') == 'diagnostic':
        try:
            result = diagnose(request)
            code = 200
        except AgentError as error:
            result = {'error': str(error)}
            code = 503
        return {'status': code, 'content_type': 'application/json',
                'body': base64.b64encode(json.dumps(result, ensure_ascii=False).encode()).decode()}
    terminal_prefix = '/cgi-bin/luci/__kj_ttyd/'
    if request.get('path', '').startswith(terminal_prefix):
        import websocket_relay
        terminal = dict(request, path='/' + request['path'][len(terminal_prefix):])
        try:
            if request.get('method') == 'POST' and terminal['path'] == '/bridge':
                payload = json.loads(base64.b64decode(request.get('body', ''), validate=True))
                payload.update(scope=request['scope'], expires=request['expires'], cookie=request.get('cookie', ''))
                result = websocket_relay.handle(payload, command)
                return {'status': 200, 'content_type': 'application/json', 'body': base64.b64encode(json.dumps(result).encode()).decode()}
            return websocket_relay.http(terminal, command)
        except Exception as error:
            message = str(error) if isinstance(error, ValueError) else '无法连接本机 TTYD，请检查终端服务是否启动及监听地址'
            return {'status': 502, 'content_type': 'text/plain; charset=utf-8', 'body': base64.b64encode(message.encode()).decode()}
    method = request.get('method')
    path = request.get('path', '')
    parsed = urllib.parse.urlsplit(path)
    decoded = urllib.parse.unquote(urllib.parse.unquote(parsed.path))
    if '..' in decoded or '\\' in decoded:
        raise AgentError('后台路径不受支持')
    if method not in ('GET', 'POST') or parsed.scheme or parsed.netloc or '..' in path or re.search(r'[\x00-\x20]', path) or not re.match(r'^/(cgi-bin/luci(?:/|$)|luci-static/|ubus/?(?:\?|$))', path):
        raise AgentError('远程后台请求路径不受支持')
    body = base64.b64decode(request.get('body', ''), validate=True)
    if len(body) > 1048576:
        raise AgentError('后台请求过大')
    headers = {'Host': '127.0.0.1', 'Accept-Encoding': 'identity', 'Origin': 'http://127.0.0.1', 'Referer': 'http://127.0.0.1/cgi-bin/luci/'}
    for source, target in (('content_type', 'Content-Type'), ('cookie', 'Cookie')):
        value = request.get(source, '')
        if not isinstance(value, str) or '\r' in value or '\n' in value:
            raise AgentError('后台请求头不正确')
        if value:
            headers[target] = value
    conn = http.client.HTTPConnection('127.0.0.1', 80, timeout=15)
    try:
        conn.request(method, path, body=body, headers=headers)
        result = conn.getresponse()
        data = result.read(4 * 1024 * 1024 + 1)
        if len(data) > 4 * 1024 * 1024:
            raise AgentError('后台响应过大')
        location = result.getheader('Location', '')
        if location.startswith('http://127.0.0.1/'):
            location = location[len('http://127.0.0.1'):]
        return {'status': result.status, 'body': base64.b64encode(data).decode(),
                'content_type': result.getheader('Content-Type', 'application/octet-stream'),
                'location': location, 'cookies': [v for k, v in result.getheaders() if k.lower() == 'set-cookie']}
    finally:
        conn.close()

def relay_job(job):
    try:
        response = relay(job['request'])
    except Exception:
        response = {'status': 502, 'content_type': 'text/plain; charset=utf-8', 'body': base64.b64encode('无法访问路由器本机后台，请检查 HTTP 80 端口'.encode()).decode()}
    api('relayResult', {'id': job['id'], 'response': response})

def relay_batch(jobs, executor):
    from concurrent.futures import wait as wait_futures
    # Upload each completed response from its worker; slow images don't block CSS/JS.
    futures = [executor.submit(relay_job, job) for job in jobs]
    if futures:
        wait_futures(futures)
        for future in futures:
            future.result()

def terminal_channels():
    module = sys.modules.get('websocket_relay')
    return module.CHANNELS if module else {}

def relay_worker():
    # Most routers never open the remote console: no pool or TTYD module until needed.
    pool, last_job = None, 0
    with relay_lock_file() as relay_file:
        failures = 0
        try:
            while True:
                delay = 10
                try:
                    module = sys.modules.get('websocket_relay')
                    if module:
                        module.reap()
                    conf = load(CONF)
                    if conf.get('token') and not conf.get('logout_pending') and not RELAY_PAUSE.is_set():
                        with RELAY_LOCK:
                            fcntl.flock(relay_file, fcntl.LOCK_EX)
                            try:
                                result = api('relayPoll')
                                jobs = result.get('requests', [])
                                delay = max(0.25, min(10, float(result.get('poll_after', 10))))
                                if jobs:
                                    if pool is None:
                                        from concurrent.futures import ThreadPoolExecutor
                                        pool = ThreadPoolExecutor(max_workers=4, thread_name_prefix='kj-console')
                                    relay_batch(jobs, pool)
                                    last_job = time.monotonic()
                            finally:
                                if not terminal_channels():
                                    fcntl.flock(relay_file, fcntl.LOCK_UN)
                        failures = 0
                except Exception:
                    failures += 1
                    delay = min(60, 3 * 2 ** min(failures - 1, 5))
                finally:
                    if not terminal_channels():
                        fcntl.flock(relay_file, fcntl.LOCK_UN)
                if pool is not None and time.monotonic() - last_job >= 60:
                    pool.shutdown(wait=True)
                    pool = None
                time.sleep(delay)
        finally:
            if pool is not None:
                pool.shutdown(wait=True)

def dispatch(method, data):
    if method == 'status':
        return status()
    if method == 'login':
        email, password = data.get('email', ''), data.get('password', '')
        if not isinstance(email, str) or not isinstance(password, str) or not email or not password:
            raise AgentError('请输入邮箱和密码')
        info = zt('info')
        address = info.get('address', '')
        if not re.fullmatch(r'[a-f0-9]{10}', address):
            raise AgentError('ZeroTier 尚未启动，请稍候')
        result = api('login', {'email': email, 'password': password, 'address': address, 'name': str(data.get('name', 'QWRT 路由器'))[:100]}, token='')
        store(CONF, dict(token=result['token'], router_id=result['router_id'], address=address, name=str(data.get('name', 'QWRT 路由器'))[:100]))
        return sync()
    if method == 'configure':
        config = valid_config(data)
        api('configure', config)
        return sync()
    if method == 'sync':
        return sync()
    if method == 'logout':
        conf = load(CONF)
        conf['logout_pending'] = True
        store(CONF, conf)
        disconnect()
        if conf.get('token'):
            api('logout', {})
        store(CONF, {})
        store(STATE, {})
        return {'message': '已退出并断开插件网络'}
    if method == 'update':
        return update()
    raise AgentError('不支持的操作')

def locked_dispatch(method, data):
    RUNTIME.mkdir(parents=True, exist_ok=True, mode=0o700)
    with (RUNTIME / 'agent.lock').open('w') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise AgentBusy('设备正在同步或升级，请稍后重试')
        return dispatch(method, data)

# The daemon runs for months on a small router: re-exec itself about hourly (and at once if it grows past
# MEMORY_LIMIT_KB) so nothing Python keeps around can pile up. Same PID, procd never sees an exit.
RESTART_SECONDS = 3600
MEMORY_LIMIT_KB = 65536

def meminfo(path, *keys):
    values = {}
    try:
        for line in pathlib.Path(path).read_text().splitlines():
            name, _, rest = line.partition(':')
            if name in keys:
                values[name] = int(rest.split()[0])
    except (OSError, ValueError, IndexError):
        pass
    return values

def memory_report():
    """Total and available RAM for the website's router list, in KB."""
    mem = meminfo('/proc/meminfo', 'MemTotal', 'MemAvailable')
    return {'total_kb': mem.get('MemTotal', 0), 'available_kb': mem.get('MemAvailable', 0)}

def free_page_cache(force=False):
    """Drop clean page cache only when the router is actually short of memory."""
    mem = meminfo('/proc/meminfo', 'MemTotal', 'MemAvailable')
    if force or (mem.get('MemTotal') and mem.get('MemAvailable', 0) < mem['MemTotal'] * 0.15):
        try:
            os.sync()
            pathlib.Path('/proc/sys/vm/drop_caches').write_text('1')
        except OSError:
            pass

def recycle(started):
    rss = meminfo('/proc/self/status', 'VmRSS').get('VmRSS', 0)
    age = time.monotonic() - started
    relay = sys.modules.get('websocket_relay')
    busy = bool(relay and relay.CHANNELS)
    if rss > MEMORY_LIMIT_KB or (age > RESTART_SECONDS and not busy) or age > 3 * RESTART_SECONDS:
        state = load(STATE)
        state['recycled'] = {'at': int(time.time()), 'rss_kb': rss, 'reason': 'memory' if rss > MEMORY_LIMIT_KB else 'hourly'}
        store(STATE, state)
        free_page_cache()
        try:
            os.execv(sys.executable, [sys.executable, os.path.abspath(__file__), 'daemon'])
        except OSError:
            pass

def daemon():
    started = time.monotonic()
    state = load(STATE)
    if state.get('expected_version') == VERSION:
        state['update_state'] = '升级成功：' + VERSION
        state.pop('expected_version', None)
        store(STATE, state)
    board_info()
    threading.Thread(target=relay_worker, daemon=True).start()
    while True:
        if load(CONF).get('token'):
            try:
                locked_dispatch('logout' if load(CONF).get('logout_pending') else 'sync', {})
            except AgentBusy:
                pass
            except Exception as error:
                state = load(STATE)
                state['message'] = str(error) if isinstance(error, AgentError) else '同步失败，请检查网络和依赖'
                store(STATE, state)
                if time.monotonic() - float(state.get('last_sync', 0)) > 300:
                    try:
                        disconnect()
                    except Exception:
                        pass
        recycle(started)
        time.sleep(20)

if __name__ == '__main__':
    if len(sys.argv) > 1 and sys.argv[1] == 'daemon':
        daemon()
    else:
        try:
            request = json.loads(sys.stdin.read(16385) or '{}')
            if not isinstance(request, dict):
                raise AgentError('请求格式不正确')
            result = locked_dispatch(sys.argv[1] if len(sys.argv) > 1 else 'status', request)
            print(json.dumps(dict(ok=True, data=result), ensure_ascii=False))
        except Exception as error:
            print(json.dumps(dict(ok=False, message=str(error) if isinstance(error, AgentError) else '操作失败，请检查插件依赖和运行状态'), ensure_ascii=False))
