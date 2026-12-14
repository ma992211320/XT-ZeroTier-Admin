#!/usr/bin/env python3
"""Fetch official native compiler tooling and freeze the exact bytes for Windows."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
from pathlib import Path
import re
import time
import urllib.request

HEADERS = {'User-Agent': 'XTBox-native-source-builder'}


def read(url):
    for attempt in range(3):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers=HEADERS), timeout=45) as response:
                return response.read()
        except Exception:
            if attempt == 2:
                raise
            time.sleep(1)


def descriptors():
    cmake_version = '4.3.0'
    cmake_file = f'cmake-{cmake_version}-windows-x86_64.zip'
    cmake_base = f'https://github.com/Kitware/CMake/releases/download/v{cmake_version}/'
    # Node/Git/rustup hashes were obtained from their official checksum/release
    # endpoints for this build; keep them fixed rather than moving to @latest.
    return {
        'llvm': {'version': '15.0.6', 'file': 'LLVM-15.0.6-win64.exe', 'url': 'https://github.com/llvm/llvm-project/releases/download/llvmorg-15.0.6/LLVM-15.0.6-win64.exe', 'sha256': '', 'kind': 'nsis'},
        'node': {'version': 'v22.23.4', 'file': 'node-v22.23.4-win-x64.zip', 'url': 'https://nodejs.org/dist/v22.23.4/node-v22.23.4-win-x64.zip', 'sha256': 'cbc74b5e0982c9dbb41525fd8fb5dcd32fbee237863f7829072f4639a1ce5f20', 'kind': 'zip'},
        'git': {'version': 'v2.56.0.windows.4', 'file': 'MinGit-2.56.0.4-64-bit.zip', 'url': 'https://github.com/git-for-windows/git/releases/download/v2.56.0.windows.4/MinGit-2.56.0.4-64-bit.zip', 'sha256': 'e3bf78351fe777fba47ddee5950082f8a98bb0f02604fdc7ba3ee2cb68ffa877', 'kind': 'zip'},
        'cmake': {'version': cmake_version, 'file': cmake_file, 'url': cmake_base + cmake_file, 'sha256': '', 'kind': 'zip'},
        'rustup': {'version': 'official-bootstrap', 'file': 'rustup-init.exe', 'url': 'https://static.rust-lang.org/rustup/dist/x86_64-pc-windows-msvc/rustup-init.exe', 'sha256': '38027d51d69a5d05493627a0634dbea52d6cd793c8f072d2373d3f4163eec7db', 'kind': 'exe'},
    }


def fetch(item, output):
    path = output / item['file']
    if path.exists():
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        if not item['sha256'] or digest == item['sha256']:
            item['sha256'] = digest
            print('Verified cached native tool:', path.name, flush=True)
            return
    partial = path.with_suffix(path.suffix + '.partial')
    try:
        print('Downloading official native tool:', path.name, flush=True)
        request = urllib.request.Request(item['url'], headers=HEADERS)
        with urllib.request.urlopen(request, timeout=180) as response, partial.open('wb') as stream:
            digest = hashlib.sha256()
            count = 0
            while True:
                data = response.read(1024 * 1024)
                if not data:
                    break
                count += len(data)
                if count > 512 * 1024 * 1024:
                    raise ValueError('Unexpectedly large native tool download')
                digest.update(data)
                stream.write(data)
        value = digest.hexdigest()
        if item['sha256'] and item['sha256'] != value:
            raise ValueError('Official checksum mismatch: ' + path.name)
        item['sha256'] = value
        partial.replace(path)
        print('Pinned native tool:', path.name, 'bytes:', count, flush=True)
    finally:
        partial.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    cache = args.output / 'tools.lock.json'
    if cache.exists():
        lock = json.loads(cache.read_text())
    else:
        lock = {'schema': 1, 'rust_version': '1.75.0', 'vcpkg_baseline': '9e593bb18ea69cc5095e012465dcd675a822ed0d', 'tools': descriptors()}
        cache.write_text(json.dumps(lock, indent=2))
    with ThreadPoolExecutor(max_workers=4) as pool:
        futures = [pool.submit(fetch, item, args.output) for item in lock['tools'].values()]
        try:
            for future in futures:
                future.result()
        finally:
            cache.write_text(json.dumps(lock, indent=2))
    print('Native tool lock complete:', cache, flush=True)


if __name__ == '__main__':
    main()
