#!/usr/bin/env python3
"""Install this host's relay using an existing TLS vhost. Never publish credentials."""
import grp
import json
import os
from pathlib import Path
import pwd
import shutil
import subprocess
import tarfile
import tempfile
import urllib.error
import urllib.request
import time

ROOT = Path(__file__).resolve().parents[1]
NGINX = '/www/server/nginx/sbin/nginx'
SERVICE = Path('/etc/systemd/system/xt-build-relay.service')
PROXY = Path('/www/server/panel/vhost/nginx/extension/xt.example.test/xt-build-relay.conf')
PRIVATE = Path('/root/.config/xt-build')
CONFIG = Path('/etc/xt-build')
PROGRAM = Path('/opt/xt-build')
STATE = Path('/var/lib/xt-build')
SERVER_URL = 'https://zero.kj1001.top/build-relay'


def command(*args):
    subprocess.run(args, check=True)


def write_private(path, value):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, 'w') as stream:
        json.dump(value, stream, ensure_ascii=False, indent=2)


def main():
    if os.geteuid() != 0:
        raise SystemExit('Run this deployment as root')
    for path in [SERVICE, PROXY, PRIVATE, CONFIG, PROGRAM, STATE]:
        if path.exists():
            raise SystemExit(f'Refusing to replace existing deployment path: {path}')
    command(NGINX, '-t')
    with tempfile.TemporaryDirectory(prefix='xt-build-install-') as temp:
        with tarfile.open(ROOT / 'release/xt-build-0.1.0-linux-amd64.tar.gz') as archive:
            # The artifact is built locally; extract only its single regular executable.
            candidates = [m for m in archive.getmembers() if m.name.endswith('/xt-build') and m.isfile()]
            if len(candidates) != 1:
                raise RuntimeError('Release must contain exactly one relay executable')
            binary = Path(temp) / 'xt-build'
            with archive.extractfile(candidates[0]) as source, binary.open('wb') as target:
                shutil.copyfileobj(source, target)
            binary.chmod(0o755)
        command(str(binary), 'version')
        try:
            pwd.getpwnam('xtbuild')
        except KeyError:
            command('useradd', '--system', '--user-group', '--home-dir', str(STATE), '--shell', '/usr/sbin/nologin', 'xtbuild')
        else:
            raise SystemExit('Refusing to reuse an existing xtbuild account')
        identity, group = pwd.getpwnam('xtbuild'), grp.getgrnam('xtbuild')
        PROGRAM.mkdir(mode=0o755)
        shutil.copy2(binary, PROGRAM / 'xt-build')
        PRIVATE.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        command(str(PROGRAM / 'xt-build'), 'init', '--dir', str(PRIVATE), '--url', SERVER_URL)
        server = json.loads((PRIVATE / 'server.json').read_text())
        server['data'] = str(STATE)
        CONFIG.mkdir(mode=0o750)
        os.chown(CONFIG, 0, group.gr_gid)
        write_private(CONFIG / 'server.json', server)
        os.chown(CONFIG / 'server.json', 0, group.gr_gid)
        (CONFIG / 'server.json').chmod(0o640)
        STATE.mkdir(mode=0o700)
        os.chown(STATE, identity.pw_uid, group.gr_gid)
        shutil.copy2(ROOT / 'deploy/xt-build-relay.service', SERVICE)
        PROXY.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        shutil.copy2(ROOT / 'deploy/nginx-build-relay.conf', PROXY)
        try:
            command(NGINX, '-t')
        except BaseException:
            PROXY.unlink()
            raise
        command('systemctl', 'daemon-reload')
        command('systemctl', 'enable', '--now', 'xt-build-relay.service')
        for _ in range(50):
            try:
                urllib.request.urlopen('http://127.0.0.1:8787/v1/jobs', timeout=1)
            except urllib.error.HTTPError as exc:
                if exc.code == 401:
                    break
                raise
            except OSError:
                time.sleep(0.1)
            else:
                raise RuntimeError('Unauthenticated backend request unexpectedly succeeded')
        else:
            raise RuntimeError('Relay backend did not become ready')
        command(NGINX, '-s', 'reload')
        print('Relay service installed. Private client configs remain outside the web root.')


if __name__ == '__main__':
    main()
