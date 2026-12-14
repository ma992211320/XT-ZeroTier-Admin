#!/usr/bin/env python3
import hashlib
from pathlib import Path
import stat
import sys
import zipfile
import plistlib

source, output = map(Path, sys.argv[1:3])
plistlib.loads((source / 'XT组网助手.app/Contents/Info.plist').read_bytes())
binary = (source / 'XT组网助手.app/Contents/MacOS/XTMeshHelperMac').read_bytes()
if binary[:8] != b'\xcf\xfa\xed\xfe\x0c\x00\x00\x01':
    raise SystemExit('Unexpected Mach-O architecture')
archive = output / (source.name + '-arm64.zip')
with zipfile.ZipFile(archive, 'w', compression=zipfile.ZIP_DEFLATED, compresslevel=6) as z:
    for path in sorted(source.rglob('*')):
        if path.is_file():
            info = zipfile.ZipInfo(str(path.relative_to(source.parent)))
            info.create_system = 3
            info.external_attr = (stat.S_IFREG | (0o755 if path.stat().st_mode & 0o111 else 0o644)) << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, path.read_bytes())
with zipfile.ZipFile(archive) as z:
    if z.testzip(): raise SystemExit('ZIP CRC verification failed')
digest = hashlib.sha256(archive.read_bytes()).hexdigest()
archive.with_suffix('.zip.sha256').write_text(digest + '  ' + archive.name + '\n')
print(archive.name, archive.stat().st_size, digest)
