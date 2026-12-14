#!/usr/bin/env python3
"""Cache the exact official installers pinned by windows-tools.lock.json."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
from pathlib import Path
import urllib.request

ROOT = Path(__file__).resolve().parent


def fetch(package, output):
    target = output / package['file']
    if target.exists() and hashlib.sha256(target.read_bytes()).hexdigest() == package['sha256']:
        print('Verified cached installer:', target.name, flush=True)
        return
    partial = target.with_suffix(target.suffix + '.partial')
    try:
        print('Downloading official installer:', target.name, flush=True)
        request = urllib.request.Request(package['url'], headers={'User-Agent': 'XT-Build-Relay'})
        with urllib.request.urlopen(request, timeout=180) as response, partial.open('wb') as stream:
            digest = hashlib.sha256()
            size = 0
            while True:
                data = response.read(1024 * 1024)
                if not data:
                    break
                size += len(data)
                if size > 256 * 1024 * 1024:
                    raise ValueError('Installer exceeds size limit')
                digest.update(data)
                stream.write(data)
        if digest.hexdigest() != package['sha256']:
            raise ValueError('Official installer checksum mismatch: ' + target.name)
        partial.replace(target)
        print('Verified installer:', target.name, 'bytes:', size, flush=True)
    finally:
        partial.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    lock = json.loads((ROOT / 'windows-tools.lock.json').read_text())
    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = [pool.submit(fetch, lock[name], args.output) for name in ['go', 'inno']]
        for future in futures:
            future.result()


if __name__ == '__main__':
    main()
