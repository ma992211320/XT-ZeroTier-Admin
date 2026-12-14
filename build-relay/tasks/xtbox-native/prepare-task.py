#!/usr/bin/env python3
"""Create an immutable full-source XTBox native build task for the private relay."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shutil

HERE = Path(__file__).resolve().parent
RELAY = HERE.parents[1]
SITE = RELAY.parent
SOURCE = SITE / '_dev/xtbox-unified-20261105'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--tool-cache', type=Path, required=True)
    parser.add_argument('--stage', choices=['prepare', 'build'], default='prepare')
    args = parser.parse_args()
    output = args.output.resolve()
    if output.exists() or output == SITE or SITE in output.parents:
        raise ValueError('Use a new task directory outside the checkout')
    output.mkdir(parents=True)
    for source, name in [(HERE / 'common.ps1', 'common.ps1'), (HERE / 'check-libclang.py', 'check-libclang.py'),
                         (HERE / 'install-rust.ps1', 'install-rust.ps1'),
                         (HERE / 'git-fetch-shim.go', 'git-fetch-shim.go'),
                         (HERE / 'source-caches.ps1', 'source-caches.ps1'),
                         (HERE / 'progress-monitor.ps1', 'progress-monitor.ps1'),
                         (HERE / 'read-build.ps1', 'read-build.ps1'),
                         (HERE / 'vcpkg-port-objects.ps1', 'vcpkg-port-objects.ps1'),
                         (HERE / 'asset-fetch/main.go', 'asset-fetch.go'),
                         (HERE / 'asset-fetch/ranges.go', 'asset-ranges.go'),
                         (HERE / ('prepare-native.ps1' if args.stage == 'prepare' else 'build-product.ps1'), 'relay-build.ps1'),
                         (RELAY / 'examples/windows-environment.ps1', 'windows-environment.ps1'),
                         (RELAY / 'windows-tools.lock.json', 'windows-tools.lock.json')]:
        shutil.copy2(source, output / name)
    if args.stage == 'build':
        shutil.copy2(HERE / 'prepare-native.ps1', output / 'prepare-native.ps1')
    spec = importlib.util.spec_from_file_location('xt_native_verifier', SOURCE / 'box/tools/verify-xt-native.py')
    verifier = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(verifier)
    product = output / 'product'
    product.mkdir()
    origin = json.loads((SOURCE / 'source-origin.json').read_text())
    for name in ['engine', 'box']:
        files = verifier.file_tree(SOURCE / name, source=True)
        for relative, digest in files.items():
            parts = Path(relative).parts
            if any(p in {'.git', '.aws', '.ssh', '.codex', '.agents', 'node_modules', '__pycache__'} for p in parts) or Path(relative).name.startswith('.env'):
                raise ValueError('Unexpected relay-excluded source input: ' + relative)
            destination = product / name / relative
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(SOURCE / name / relative, destination)
            if verifier.sha(destination) != digest:
                raise ValueError('Source changed while preparing task: ' + relative)
        copied = verifier.file_tree(product / name, source=True)
        assert copied == files
        origin[name + '_source_sha256'] = verifier.tree_digest(copied)
        print('Source snapshot:', name, len(files), origin[name + '_source_sha256'])
    (product / 'source-origin.json').write_text(json.dumps(origin, indent=2))
    shutil.copytree(SOURCE / 'scripts', product / 'scripts', ignore=shutil.ignore_patterns('__pycache__'))
    webview = SOURCE / 'box/installer/redist/MicrosoftEdgeWebview2Setup.exe'
    target = product / 'box/installer/redist' / webview.name
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(webview, target)
    lock = json.loads((args.tool_cache / 'tools.lock.json').read_text())
    compact = {
        'llvm': {'version': '15.0.6.1', 'file': 'libclang-15.0.6.1-py2.py3-none-win_amd64.whl', 'url': 'https://files.pythonhosted.org/packages/b3/6b/a631fe18dd130da90ebe42e514d6bc462a8933ccb3dc13c89fa718b0c871/libclang-15.0.6.1-py2.py3-none-win_amd64.whl', 'sha256': '85afb47630d2070e74b886040ceea1846097ca53cc88d0f1d7751d0f49220028', 'kind': 'whl'},
        'cmake': {'version': '4.3.0', 'file': 'cmake-4.3.0-py3-none-win_amd64.whl', 'url': 'https://files.pythonhosted.org/packages/41/01/2780a5e4037eaee642f36fd9d4dac22562123f1a77c9c9a9ca3f6ec029d3/cmake-4.3.0-py3-none-win_amd64.whl', 'sha256': '92e807d39ffa54b4d8ab947a2444c42b00a3ccb3e00bd05b1ed0f728ae0c938c', 'kind': 'whl'}
    }
    lock['tools'].update(compact)
    (output / 'native-tools.lock.json').write_text(json.dumps(lock, indent=2))
    (output / 'downloads').mkdir()
    for item in lock['tools'].values():
        file = args.tool_cache / item['file']
        if file.exists() and hashlib.sha256(file.read_bytes()).hexdigest() == item['sha256']:
            shutil.copy2(file, output / 'downloads' / file.name)
    print('Private native task prepared:', output)


if __name__ == '__main__':
    main()
