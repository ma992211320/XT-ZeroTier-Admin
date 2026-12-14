#!/usr/bin/env python3
"""Build architecture-independent opkg package and RSA-signed stable manifest."""
import argparse
import base64
import hashlib
import io
import json
import os
import pathlib
import subprocess
import tarfile
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent
SITE = ROOT.parent
PHP = '/www/server/php/82/bin/php'
KEY = SITE / 'config/router-release-key.php'
DEST = SITE / 'downloads/router'
VERSION = '1.1.9'

def build(destination=None):
    destination = pathlib.Path(destination) if destination is not None else DEST
    if not KEY.exists():
        raise SystemExit('Missing config/router-release-key.php; create signing key first.')
    private = subprocess.check_output([PHP, '-n', '-r', 'echo require $argv[1];', str(KEY)])
    for name in (ROOT / 'control/conffiles').read_text().splitlines():
        if name and not (ROOT / 'root' / name.lstrip('/')).is_file():
            raise ValueError('Missing declared configuration file: ' + name)
    destination.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='kjrouter-build-') as temp:
        temp = pathlib.Path(temp)
        pem = temp / 'key.pem'
        pem.write_bytes(private)
        pem.chmod(0o600)
        public = ROOT / 'root/etc/kjrouter/release-public.pem'
        subprocess.run(['openssl', 'pkey', '-in', str(pem), '-pubout', '-out', str(public)], check=True, stdout=subprocess.DEVNULL)
        for part, source in [('control', ROOT / 'control'), ('data', ROOT / 'root')]:
            with tarfile.open(str(temp / (part + '.tar.gz')), 'w:gz', format=tarfile.GNU_FORMAT, compresslevel=9) as archive:
                for path in sorted(source.rglob('*')):
                    if '__pycache__' in path.parts or path.suffix == '.pyc':
                        continue
                    archive.add(str(path), arcname='./' + str(path.relative_to(source)), recursive=False)
        (temp / 'debian-binary').write_text('2.0\n')
        package = destination / ('luci-app-kjrouter_' + VERSION + '_all.ipk')
        # OpenWrt opkg-utils emits a tar.gz outer container, not a Debian ar archive.
        with tarfile.open(str(package), 'w:gz', format=tarfile.GNU_FORMAT, compresslevel=9) as archive:
            for name in ['debian-binary', 'control.tar.gz', 'data.tar.gz']:
                archive.add(str(temp / name), arcname='./' + name)
        manifest = {
            'package': 'luci-app-kjrouter', 'version': VERSION, 'channel': 'stable',
            'architecture': 'all', 'package_manager': 'opkg',
            'targets': ['ipq60xx/generic'],
            'target': 'QWRT R24.5.1 / JDCloud AX1800 Pro / ipq60xx/generic',
            'url': 'https://zero.kj1001.top/downloads/router/' + package.name,
            'sha256': hashlib.sha256(package.read_bytes()).hexdigest(),
            'size': package.stat().st_size,
            'notes': '正式版 1.1.9：修复网络慢或刚开过远程后台时，升级总提示“远程后台或终端正在使用”；同时包含 1.1.8 的中转重试修复。'
        }
        path = destination / 'manifest.json'
        path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + '\n')
        subprocess.run(['openssl', 'dgst', '-sha256', '-sign', str(pem), '-out', str(path) + '.sig', str(path)], check=True)
        print(package.name + ': ' + str(package.stat().st_size) + ' bytes')
        print('Signed stable manifest generated; private key not included.')
    from build_feed import build_feed
    build_feed(destination)
    for previous in destination.glob("luci-app-kjrouter_*_all.ipk"):
        if previous != package:
            previous.unlink()

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output-dir', type=pathlib.Path, help='构建到指定目录，不改变公开更新源')
    build(parser.parse_args().output_dir)
