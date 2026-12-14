#!/usr/bin/env python3
"""Verify the published meshhelper beta through the real local HTTPS vhost."""
import argparse
import hashlib
import http.client
import json
from pathlib import Path
import re
import socket
import ssl
import urllib.parse

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--version', required=True)
parser.add_argument('--sha256', required=True)
parser.add_argument('--size', required=True, type=int)
args = parser.parse_args()
if not re.fullmatch(r'CS\d+\.\d+\.\d+', args.version) or not re.fullmatch(r'[a-f0-9]{64}', args.sha256) or args.size < 10000000:
    parser.error('expected a beta version, SHA256 and installer size')
root = Path(__file__).resolve().parent.parent
release = root / '_dev' / ('meshhelper-beta-' + args.version + '-release')
plan = json.loads((release / 'published.json').read_text())
assert plan['version'] == args.version and plan['sha256'] == args.sha256 and plan['size'] == args.size
host = 'zero.kj1001.top'

class LocalHTTPS(http.client.HTTPSConnection):
    def connect(self):
        raw = socket.create_connection(('127.0.0.1', 443), self.timeout)
        self.sock = self._context.wrap_socket(raw, server_hostname=host)

def get(path):
    client = LocalHTTPS(host, timeout=20, context=ssl.create_default_context())
    try:
        client.request('GET', path, headers={'Host': host, 'User-Agent': 'XT-MeshHelper-release-check/1.0'})
        response = client.getresponse()
        return response.status, dict(response.getheaders()), response.read()
    finally:
        client.close()

observations = {}
for channel, version in [('stable', plan['stable']), ('beta', args.version)]:
    status, _, raw = get('/api/assist/latest?app=meshhelper&auth=1&channel=' + channel)
    value = json.loads(raw)
    assert status == 200 and value['setup']['version'] == version
    if channel == 'beta':
        assert value['setup']['sha256'] == args.sha256 and value['setup']['size'] == args.size
        assert '/api/pkg/' in value['setup']['url']
    observations[channel] = {key: value['setup'][key] for key in ('version', 'sha256', 'size')}
status, _, raw = get('/api/box/catalog')
value = json.loads(raw)
payload = value.get('data', value)
entries = payload.get('apps', []) + payload.get('managed_apps', [])
entry = next(item for item in entries if item['key'] == 'meshhelper')
assert status == 200 and entry['stable']['version'] == plan['stable'] and entry['beta']['version'] == args.version
observations['box_catalog'] = {'stable': entry['stable']['version'], 'beta': entry['beta']['version'], 'blocked_without_login': entry['blocked']}
status, _, _ = get('/api/box/download?app=meshhelper&channel=beta')
assert status in (401, 403)
observations['anonymous_download_status'] = status
name = '测试版-XT组网助手-Setup-' + args.version + '.exe'
status, _, _ = get('/downloads/' + urllib.parse.quote(name))
assert status == 302
observations['direct_download_status'] = status
package = root / 'downloads' / name
assert package.stat().st_size == args.size and hashlib.sha256(package.read_bytes()).hexdigest() == args.sha256
(release / 'live-verification.json').write_text(json.dumps(observations, ensure_ascii=False, indent=2) + '\n')
print(json.dumps(observations, ensure_ascii=False, indent=2))
