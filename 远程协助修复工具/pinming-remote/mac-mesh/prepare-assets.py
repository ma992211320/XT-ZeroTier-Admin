#!/usr/bin/env python3
"""Pin the official Apple Silicon kernel and package already-mirrored rule data."""
import gzip
import hashlib
import json
from pathlib import Path
import shutil
import subprocess

ROOT = Path(__file__).resolve().parent.parent
SITE = ROOT.parent.parent
DEST = ROOT / 'cmd/meshhelper-mac/assets'
ARCHIVE = 'mihomo-darwin-arm64-v1.19.32.gz'
DIGEST = '3312a6780652c622890fd4357c6a853bbf865464fd047ac7b7f52dab8de18652'
URL = 'https://github.com/MetaCubeX/mihomo/releases/download/v1.19.32/' + ARCHIVE

def main():
    DEST.mkdir(parents=True, exist_ok=True)
    path = DEST / 'mihomo.gz'
    if not path.exists() or hashlib.sha256(path.read_bytes()).hexdigest() != DIGEST:
        temp = DEST / 'mihomo.gz.part'
        try:
            subprocess.run(['curl', '--noproxy', '*', '-fL', '--connect-timeout', '10', '--max-time', '120', URL, '-o', str(temp)], check=True)
            if hashlib.sha256(temp.read_bytes()).hexdigest() != DIGEST:
                raise RuntimeError('Official archive digest mismatch')
            binary = gzip.decompress(temp.read_bytes())
            if binary[:4] != b'\xcf\xfa\xed\xfe' or binary[4:8] != b'\x0c\x00\x00\x01':
                raise RuntimeError('Expected an arm64 Mach-O executable')
            temp.replace(path)
        finally:
            temp.unlink(missing_ok=True)
    source = SITE / 'downloads/mesh-rules'
    names = ['Country.mmdb', 'geosite.dat']
    for name in names:
        shutil.copyfile(source / name, DEST / name)
    (DEST / 'ruleset').mkdir(exist_ok=True)
    for name in ['applications', 'private', 'icloud', 'apple', 'google', 'proxy', 'direct', 'lancidr', 'cncidr', 'telegramcidr']:
        shutil.copyfile(source / (name + '.txt'), DEST / 'ruleset' / (name + '.yaml'))
    files = {}
    for path in sorted(DEST.rglob('*')):
        if path.is_file() and path.name not in ['manifest.json', 'README.txt']:
            files[str(path.relative_to(DEST))] = hashlib.sha256(path.read_bytes()).hexdigest()
    (DEST / 'manifest.json').write_text(json.dumps({'kernel': 'mihomo v1.19.32', 'source': URL, 'files': files}, indent=2) + '\n')
    print('Verified official mihomo arm64 archive and prepared', len(files), 'release assets')

if __name__ == '__main__':
    main()
