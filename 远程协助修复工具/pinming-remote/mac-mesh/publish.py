#!/usr/bin/env python3
"""Publish an immutable Mac package and atomically replace its signed update envelope."""
import argparse
import base64
import fcntl
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import plistlib
import re
import shutil
import stat
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
SITE = ROOT.parent.parent
BASE = 'https://zero.kj1001.top/downloads/xtmesh-mac/'
APP = 'XT组网助手.app'
ARM64 = bytes.fromhex('cffaedfe0c000001')
VERSION = re.compile(r'(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})', re.ASCII)


def validate_archive(archive, version, formal):
    if not 0 < archive.stat().st_size <= 150 << 20:
        raise SystemExit('Unexpected ZIP size')
    with zipfile.ZipFile(archive) as z:
        entries = z.infolist()
        if len(entries) > 256 or sum(entry.file_size for entry in entries) > 250 << 20:
            raise SystemExit('Unexpected expanded ZIP size')
        seen = {}
        roots = set()
        for entry in entries:
            # ditto writes UTF-8 names even when it omits the ZIP UTF-8 flag.
            filename = entry.filename if entry.flag_bits & 0x800 else entry.filename.encode('cp437').decode('utf-8')
            name = filename.rstrip('/')
            path = PurePosixPath(name)
            kind = stat.S_IFMT(entry.external_attr >> 16)
            if (not name or path.is_absolute() or '\\' in name or '..' in path.parts
                    or path.as_posix() != name or name in seen
                    or kind not in (0, stat.S_IFREG, stat.S_IFDIR)):
                raise SystemExit('Unsafe ZIP entry: ' + name)
            seen[name] = entry
            roots.add(path.parts[0])
        if len(roots) != 1 or (formal and roots != {APP}):
            raise SystemExit('Expected a ZIP with one application root')
        prefix = APP if formal else next(iter(roots)) + '/' + APP
        contents = prefix + '/Contents/'
        info = plistlib.loads(z.read(seen[contents + 'Info.plist']))
        executable = 'XTLauncher' if formal else 'XTMeshHelperMac'
        if (info.get('CFBundleShortVersionString') != version
                or info.get('CFBundleIdentifier') != 'com.xt.meshmac.ui'
                or info.get('CFBundleExecutable') != executable
                or (formal and info.get('CFBundleVersion') != version)):
            raise SystemExit('Unexpected application identity, executable or version')
        executables = ('XTLauncher', 'XTMeshHelperMac') if formal else ('XTMeshHelperMac',)
        for name in executables:
            entry = seen[contents + 'MacOS/' + name]
            with z.open(entry) as binary:
                if binary.read(len(ARM64)) != ARM64 or not (entry.external_attr >> 16) & 0o111:
                    raise SystemExit('Unexpected executable mode or architecture: ' + name)
        if formal:
            for name in ('_CodeSignature/CodeResources', 'CodeResources'):
                if not seen[contents + name].file_size:
                    raise SystemExit('Missing signing resources or stapled ticket')
        if z.testzip():
            raise SystemExit('ZIP CRC validation failed')


def atomic_write(path, write):
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix='.' + path.name + '.', delete=False) as f:
        temporary = Path(f.name)
    try:
        write(temporary)
        temporary.chmod(0o644)
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def sign_manifest(manifest, key):
    raw = (json.dumps(manifest, ensure_ascii=False, indent=2) + '\n').encode()
    with tempfile.TemporaryDirectory(prefix='xtmesh-publish-') as temp:
        payload = Path(temp) / 'manifest'
        payload.write_bytes(raw)
        signature = subprocess.check_output(
            ['openssl', 'pkeyutl', '-sign', '-rawin', '-inkey', str(key), '-in', str(payload)]
        )
    return {'payload': base64.b64encode(raw).decode(), 'signature': base64.b64encode(signature).decode()}


def publish(args, archive, formal, key, dest):
    filename = ('XTMeshHelper-Mac-' if formal else 'XTMeshHelper-Mac-CS') + args.version + '-arm64.zip'
    output = dest / filename
    pointer = dest / ('update-signed.json' if formal else 'update.json')
    with (dest / '.publish.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        if output.exists() and hashlib.sha256(output.read_bytes()).hexdigest() != digest:
            raise SystemExit('Refusing to replace a different published release')
        if pointer.exists():
            previous = json.loads(base64.b64decode(json.loads(pointer.read_text())['payload']))
            if tuple(map(int, previous['version'].split('.'))) > tuple(map(int, args.version.split('.'))):
                raise SystemExit('Refusing to downgrade the published update manifest')
        manifest = {
            'version': args.version, 'channel': 'beta', 'platform': 'darwin', 'arch': 'arm64',
            'url': (args.preview_base or BASE) + filename, 'size': archive.stat().st_size,
            'sha256': digest, 'notes': args.notes,
        }
        envelope = sign_manifest(manifest, key)
        if not output.exists():
            atomic_write(output, lambda path: shutil.copyfile(archive, path))
        atomic_write(output.with_suffix('.zip.sha256'), lambda path: path.write_text(digest + '  ' + filename + '\n'))
        atomic_write(pointer, lambda path: path.write_text(json.dumps(envelope, indent=2) + '\n'))
    print('Staged' if args.stage_dir else 'Published', args.version, 'bytes', output.stat().st_size, 'SHA256', digest)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('version')
    parser.add_argument('--archive', type=Path, help='app-only ZIP signed with Developer ID and notarized on macOS')
    parser.add_argument('--notes', default='')
    parser.add_argument('--stage-dir', type=Path, help='write candidate ZIP and manifest outside the website')
    parser.add_argument('--preview-base', help='isolated HTTPS preview directory under the Mac download path')
    args = parser.parse_args()
    if not VERSION.fullmatch(args.version):
        raise SystemExit('Invalid version')
    if args.preview_base and (
        not args.archive or not args.stage_dir or
        not re.fullmatch(re.escape(BASE) + r'preview-[0-9a-f]{32}/', args.preview_base)
    ):
        raise SystemExit('Preview URL requires a formal archive and a staging directory')
    formal = args.archive is not None
    archive = args.archive if formal else ROOT / 'mac-mesh/dist' / ('测试版-XT组网助手-Mac-CS' + args.version + '-arm64.zip')
    validate_archive(archive, args.version, formal)

    key = Path(os.environ.get('XT_MESH_MAC_SIGNING_KEY', '/root/.config/xtmesh-mac/release-key.pem'))
    if key.resolve().is_relative_to(SITE.resolve()):
        raise SystemExit('Signing private key must be outside the website directory')
    public = subprocess.check_output(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER'])[-32:]
    pinned = re.search(r'const updatePublicKey = "([^"]+)"', (ROOT / 'cmd/meshhelper-mac/update.go').read_text()).group(1)
    if base64.b64encode(public).decode() != pinned:
        raise SystemExit('Signing key does not match pinned updater public key')
    dest = args.stage_dir.resolve() if args.stage_dir else SITE / 'downloads/xtmesh-mac'
    if args.stage_dir and dest.is_relative_to(SITE.resolve()):
        raise SystemExit('Staging directory must be outside the website')
    dest.mkdir(parents=True, exist_ok=True)
    publish(args, archive, formal, key, dest)


if __name__ == '__main__':
    main()
