#!/usr/bin/env python3
"""Cross-compile standalone clients and package startup scripts, without credentials."""
import hashlib
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent
TARGETS = [('linux', 'amd64'), ('windows', 'amd64'), ('windows', 'arm64'),
           ('darwin', 'arm64'), ('darwin', 'amd64')]
VERSION = '0.2.0'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--platform', choices=['all', 'windows', 'darwin', 'linux'], default='all')
    args = parser.parse_args()
    go = os.environ.get('GO_BIN', 'go')
    output = ROOT / 'release'
    output.mkdir(exist_ok=True)
    checksums = []
    for platform, arch in TARGETS:
        if args.platform != 'all' and platform != args.platform:
            continue
        name = f'xt-build-{VERSION}-{platform}-{arch}'
        with tempfile.TemporaryDirectory(prefix='xt-build-release-') as temp:
            base = Path(temp) / name
            base.mkdir()
            exe = base / ('xt-build.exe' if platform == 'windows' else 'xt-build')
            env = dict(os.environ, CGO_ENABLED='0', GOOS=platform, GOARCH=arch)
            subprocess.run([go, 'build', '-buildvcs=false', '-trimpath', '-ldflags=-s -w', '-o', str(exe), '.'], cwd=ROOT, env=env, check=True)
            exe.chmod(0o755)
            shutil.copy2(ROOT / 'README.md', base / '使用说明.md')
            if platform != 'linux':
                folder = 'windows' if platform == 'windows' else 'macos'
                for file in (ROOT / 'desktop' / folder).iterdir():
                    shutil.copy2(file, base / file.name)
                    if file.suffix == '.command':
                        (base / file.name).chmod(0o755)
                shutil.copytree(ROOT / 'examples', base / 'examples')
                if platform == 'windows':
                    shutil.copy2(ROOT / 'windows-tools.lock.json', base / 'windows-tools.lock.json')
                package = output / (name + '.zip')
                with zipfile.ZipFile(package, 'w', zipfile.ZIP_DEFLATED) as archive:
                    for file in sorted(base.rglob('*')):
                        if file.is_file():
                            if file.suffix == '.cmd':
                                data = file.read_bytes().replace(b'\r\n', b'\n').replace(b'\n', b'\r\n')
                                archive.writestr(str(file.relative_to(Path(temp))), data)
                            else:
                                archive.write(file, file.relative_to(Path(temp)))
            else:
                package = output / (name + '.tar.gz')
                with tarfile.open(package, 'w:gz') as archive:
                    archive.add(base, arcname=name)
            checksums.append(f'{hashlib.sha256(package.read_bytes()).hexdigest()}  {package.name}')
            print(package)
    (output / 'SHA256SUMS.txt').write_text('\n'.join(checksums) + '\n')


if __name__ == '__main__':
    main()
