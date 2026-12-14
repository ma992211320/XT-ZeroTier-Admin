#!/usr/bin/env python3
"""Generate an opkg src/gz index with usign-compatible Ed25519 signature."""
import gzip
import hashlib
import json
import pathlib
import subprocess
import tarfile

ROOT=pathlib.Path(__file__).resolve().parent
DEST=ROOT.parent/'downloads/router'
PHP='/www/server/php/82/bin/php'

def build_feed(destination=None):
    destination=pathlib.Path(destination) if destination is not None else DEST
    entries=[]
    manifest=json.loads((destination/'manifest.json').read_text())
    filename='luci-app-kjrouter_'+manifest['version']+'_all.ipk'
    if pathlib.Path(filename).name != filename:
        raise ValueError('Invalid release version')
    for package in [destination/filename]:
        with tarfile.open(package,'r:gz') as outer:
            with tarfile.open(fileobj=outer.extractfile('./control.tar.gz'),mode='r:gz') as control:
                text=control.extractfile('./control').read().decode().strip()
        # Index only expected package metadata; dependencies stay on QWRT's original feeds.
        if not text.startswith('Package: luci-app-kjrouter\n') or '\nArchitecture: all\n' not in '\n'+text+'\n':
            raise ValueError('Unexpected package metadata')
        raw=package.read_bytes()
        entries.append(text+'\nFilename: '+package.name+'\nSize: '+str(len(raw))+'\nSHA256sum: '+hashlib.sha256(raw).hexdigest()+'\n')
    if not entries:
        raise ValueError('No plugin package to index')
    index=('\n'.join(entries)+'\n').encode()
    signed=json.loads(subprocess.check_output([PHP,'-n',str(ROOT/'sign-feed.php')],input=index))
    (destination/'Packages').write_bytes(index)
    (destination/'Packages.gz').write_bytes(gzip.compress(index,mtime=0))
    (destination/'Packages.sig').write_text(signed['signature'])
    (destination/'kjrouter-feed.pub').write_text(signed['public'])
    (destination/'kjrouter-feed.conf').write_text('src/gz kjrouter_stable https://zero.kj1001.top/downloads/router\n')
    print('Feed generated: '+str(len(entries))+' package(s), key id '+signed['fingerprint'])

if __name__=='__main__':
    build_feed()
