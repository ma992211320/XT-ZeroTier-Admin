#!/usr/bin/env python3
"""Stage a signed QWRT package for an authenticated per-device rollout."""

import argparse
import hashlib
import io
import json
import pathlib
import re
import subprocess
import tarfile
import tempfile


SITE = pathlib.Path(__file__).resolve().parent.parent
STAGING = SITE.parent / '.router-device-releases' / SITE.name
PACKAGE_URL = 'https://zero.kj1001.top/api/router/deviceUpdatePackage'


def package_version(raw):
    with tarfile.open(fileobj=io.BytesIO(raw), mode='r:gz') as package:
        control = package.getmember('./control.tar.gz')
        if not control.isfile() or control.size > 65536:
            raise ValueError('安装包控制信息无效')
        with tarfile.open(fileobj=io.BytesIO(package.extractfile(control).read()), mode='r:gz') as archive:
            metadata = archive.getmember('./control')
            if not metadata.isfile() or metadata.size > 16384:
                raise ValueError('安装包元数据无效')
            fields = dict(line.split(': ', 1) for line in archive.extractfile(metadata).read().decode().splitlines() if ': ' in line)
    version = fields.get('Version', '')
    if (fields.get('Package') != 'luci-app-kjrouter' or fields.get('Architecture') != 'all'
            or len(version) > 24 or not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', version)):
        raise ValueError('安装包名称、版本或架构不匹配')
    return version


def stage(path, targets, notes):
    with path.open('rb') as source:
        raw = source.read(8 * 1024 * 1024 + 1)
    if not 0 < len(raw) <= 8 * 1024 * 1024:
        raise ValueError('安装包大小不正确')
    version = package_version(raw)
    target = STAGING / version
    if target.exists():
        raise ValueError(f'{version} 已暂存，暂存版本不可覆盖')
    manifest = dict(package='luci-app-kjrouter', version=version, channel='device', architecture='all',
                    package_manager='opkg', targets=targets, url=PACKAGE_URL, size=len(raw),
                    sha256=hashlib.sha256(raw).hexdigest(), notes=notes)
    serialized = (json.dumps(manifest, indent=2, ensure_ascii=False) + '\n').encode()
    signature = subprocess.run([
        '/www/server/php/82/bin/php', '-n', '-r',
        '$key = require $argv[1]; $manifest = stream_get_contents(STDIN); '
        'if (!openssl_sign($manifest, $signature, $key, OPENSSL_ALGO_SHA256)) { exit(1); } '
        'if (openssl_verify($manifest, $signature, file_get_contents($argv[2]), OPENSSL_ALGO_SHA256) !== 1) { exit(2); } '
        'fwrite(STDOUT, $signature);',
        str(SITE / 'config/router-release-key.php'), str(SITE / 'router-plugin/root/etc/kjrouter/release-public.pem'),
    ], input=serialized, capture_output=True, check=True).stdout
    STAGING.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='.stage-', dir=STAGING) as temporary:
        pending = pathlib.Path(temporary) / version
        pending.mkdir()
        for name, contents in [('manifest.json', serialized), ('manifest.json.sig', signature), ('package.ipk', raw)]:
            (pending / name).write_bytes(contents)
        pending.rename(target)
    print(f'{version} {manifest["sha256"]}')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('package', type=pathlib.Path)
    parser.add_argument('--target', action='append', required=True, help='QWRT architecture in the form device/target')
    parser.add_argument('--notes', default='')
    args = parser.parse_args()
    if any(not re.fullmatch(r'[A-Za-z0-9_-]+/[A-Za-z0-9_-]+', item) for item in args.target):
        parser.error('invalid QWRT target')
    stage(args.package, args.target, args.notes)
