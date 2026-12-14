#!/usr/bin/env python3
"""Publish an immutable Mac package and atomically replace its signed update envelope."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
SITE = ROOT.parent.parent

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('version')
    parser.add_argument('--notes', default='加入管理页面检查更新与在线升级；保留账号和网络设置，包含后台独立签名和失败恢复。')
    args = parser.parse_args()
    if not re.fullmatch(r'(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})', args.version):
        raise SystemExit('Invalid version')
    archive = ROOT / 'mac-mesh/dist' / ('测试版-XT组网助手-Mac-CS' + args.version + '-arm64.zip')
    with zipfile.ZipFile(archive) as z:
        if z.testzip(): raise SystemExit('ZIP validation failed')
        name = next(n for n in z.namelist() if n.endswith('/Contents/Info.plist'))
        info = plistlib.loads(z.read(name))
        if info['CFBundleShortVersionString'] != args.version: raise SystemExit('Bundle version mismatch')
    key = Path(os.environ.get('XT_MESH_MAC_SIGNING_KEY','/root/.config/xtmesh-mac/release-key.pem'))
    if key.resolve().is_relative_to(SITE.resolve()):
        raise SystemExit('Signing private key must be outside the website directory')
    public = subprocess.check_output(['openssl','pkey','-in',str(key),'-pubout','-outform','DER'])[-32:]
    pinned = re.search(r'const updatePublicKey = "([^"]+)"', (ROOT/'cmd/meshhelper-mac/update.go').read_text()).group(1)
    if base64.b64encode(public).decode() != pinned: raise SystemExit('Signing key does not match pinned updater public key')
    dest = SITE/'downloads/xtmesh-mac'
    dest.mkdir(exist_ok=True)
    output = dest/('XTMeshHelper-Mac-CS'+args.version+'-arm64.zip')
    sha = hashlib.sha256(archive.read_bytes()).hexdigest()
    if output.exists() and hashlib.sha256(output.read_bytes()).hexdigest() != sha: raise SystemExit('Refusing to replace a different published release')
    manifest = {'version':args.version,'channel':'beta','platform':'darwin','arch':'arm64','url':'https://zero.kj1001.top/downloads/xtmesh-mac/'+output.name,'size':archive.stat().st_size,'sha256':sha,'notes':args.notes}
    raw = (json.dumps(manifest,ensure_ascii=False,indent=2)+'\n').encode()
    with tempfile.TemporaryDirectory(prefix='xtmesh-publish-') as tmp:
        tmp = Path(tmp)
        (tmp/'manifest').write_bytes(raw)
        subprocess.run(['openssl','pkeyutl','-sign','-rawin','-inkey',str(key),'-in',str(tmp/'manifest'),'-out',str(tmp/'signature')],check=True)
        envelope = {'payload':base64.b64encode(raw).decode(),'signature':base64.b64encode((tmp/'signature').read_bytes()).decode()}
    if not output.exists():
        partial=output.with_suffix('.zip.part');shutil.copyfile(archive,partial);partial.replace(output)
    output.with_suffix('.zip.sha256').write_text(sha+'  '+output.name+'\n')
    shutil.copyfile(ROOT/'mac-mesh/README.md',dest/'README.md')
    temp=dest/'.update.json.tmp';temp.write_text(json.dumps(envelope,indent=2)+'\n');temp.replace(dest/'update.json')
    print('Published Mac',args.version,'bytes',output.stat().st_size,'SHA256',sha)

if __name__=='__main__': main()
