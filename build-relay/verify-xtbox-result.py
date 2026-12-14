#!/usr/bin/env python3
"""Verify returned XTBox receipts against the exact installer and native manifest."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--artifacts', type=Path, required=True)
    parser.add_argument('--version', required=True)
    args = parser.parse_args()
    root = args.artifacts
    receipt = json.loads((root / 'candidate.json').read_text(encoding='utf-8-sig'))
    installer = root / ('XT盒子-Setup-' + args.version + '.exe')
    for name, file in [('installerSha256', installer), ('nativeManifestSha256', root / 'xt-native-manifest.json')]:
        if receipt[name].lower() != hashlib.sha256(file.read_bytes()).hexdigest():
            raise ValueError('Candidate receipt checksum mismatch: ' + name)
    path = Path(__file__).resolve().parents[1] / 'scripts/windows-candidate.py'
    spec = importlib.util.spec_from_file_location('windows_candidate', path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    module.verify_pe(installer)
    if receipt['version'] != args.version:
        raise ValueError('Candidate version mismatch')
    print('Installer PE version and candidate checksums verified')


if __name__ == '__main__':
    main()
