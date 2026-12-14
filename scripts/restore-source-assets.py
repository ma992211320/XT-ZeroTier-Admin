#!/usr/bin/env python3
"""校验并还原仓库分片保存的大型内嵌资源。"""
from pathlib import Path
import hashlib
import json
import os
import tempfile

root = Path(__file__).resolve().parents[1]
assets = json.loads((root / 'source-assets/manifest.json').read_text())
for asset in assets:
    destination = root / asset['path']
    if destination.is_file():
        digest = hashlib.sha256(destination.read_bytes()).hexdigest()
        if digest == asset['sha256']:
            print('已校验 ' + asset['path'])
            continue
        raise SystemExit('已有文件与资源校验值不同，请先保留或移走该文件 ' + asset['path'])
    destination.parent.mkdir(parents=True, exist_ok=True)
    descriptor, temporary = tempfile.mkstemp(prefix='.还原资源-', dir=destination.parent)
    checksum = hashlib.sha256()
    size = 0
    try:
        with os.fdopen(descriptor, 'wb') as output:
            for part in asset['parts']:
                data = (root / part['file']).read_bytes()
                if hashlib.sha256(data).hexdigest() != part['sha256']:
                    raise ValueError('资源分片校验失败 ' + part['file'])
                checksum.update(data)
                size += len(data)
                output.write(data)
        if size != asset['size'] or checksum.hexdigest() != asset['sha256']:
            raise ValueError('完整资源校验失败 ' + asset['path'])
        os.chmod(temporary, 0o644)
        os.replace(temporary, destination)
        print('已还原 ' + asset['path'])
    finally:
        Path(temporary).unlink(missing_ok=True)
