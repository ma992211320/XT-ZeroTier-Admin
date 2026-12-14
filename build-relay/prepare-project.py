#!/usr/bin/env python3
"""Prepare only the selected project and its shared build helper, never the website."""
import argparse
import json
from pathlib import Path
import re
import shutil

HERE = Path(__file__).resolve().parent
SITE = HERE.parent
SKIP = {'.git', 'node_modules', '__pycache__', '.aws', '.ssh', '.codex', '.agents',
        'bin', 'obj', 'dist', 'publish', 'artifacts', 'logs', 'go-cache'}


def copy_tree(source, target):
    target.mkdir(parents=True)
    for item in source.iterdir():
        ignored_output = item.name in SKIP and not (item.name == 'dist' and source.name == 'frontend')
        if ignored_output or item.name.startswith('Output') or item.name == '.env' or item.name.startswith('.env.') or item.suffix == '.syso':
            continue
        if item.is_symlink():
            raise ValueError(f'Links are not accepted: {item}')
        destination = target / item.name
        if item.is_dir():
            copy_tree(item, destination)
        elif item.is_file():
            shutil.copy2(item, destination)
        else:
            raise ValueError(f'Special file is not accepted: {item}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--project', required=True, choices=['pinming-remote', 'pinming-projects', 'mesh-macos'])
    parser.add_argument('--output', required=True, type=Path, help='New directory outside the website checkout')
    parser.add_argument('--version', help='Required for mesh-macos, x.y.z')
    parser.add_argument('--environment-only', action='store_true', help='Prepare Windows tools and compile a smoke program/installer')
    parser.add_argument('--installers', type=Path, help='Optional directory with verified Go/Inno installer files')
    args = parser.parse_args()
    output = args.output.resolve()
    if output == SITE or SITE in output.parents or output in SITE.parents:
        parser.error('Choose a new staging directory outside the website checkout')
    if output.exists():
        parser.error('Output must not exist')
    if args.project == 'mesh-macos' and not re.fullmatch(r'\d+\.\d+\.\d+', args.version or ''):
        parser.error('mesh-macos requires --version x.y.z')
    if args.project == 'mesh-macos' and (args.environment_only or args.installers):
        parser.error('Windows environment options cannot be used for mesh-macos')
    project = 'pinming-remote' if args.project == 'mesh-macos' else args.project
    output.mkdir(parents=True)
    # Preserve the relative layout expected by existing build.ps1 files.
    project_source = SITE / '远程协助修复工具' / project
    project_target = output / '远程协助修复工具' / project
    if args.environment_only:
        project_target.mkdir(parents=True)
        for name in ['go.mod', 'go.sum']:
            shutil.copy2(project_source / name, project_target / name)
        (output / 'environment-only.json').write_text(json.dumps({'mode': 'prepare-and-test', 'project': project}))
    else:
        copy_tree(project_source, project_target)
    (output / 'scripts').mkdir()
    shutil.copy2(SITE / 'scripts/windows-build.ps1', output / 'scripts/windows-build.ps1')
    if args.project == 'mesh-macos':
        shutil.copy2(HERE / 'examples/relay-build-macos.sh', output / 'relay-build-macos.sh')
        (output / 'relay-version.txt').write_text(args.version + '\n')
    else:
        shutil.copy2(HERE / 'examples/relay-build.ps1', output / 'relay-build.ps1')
        shutil.copy2(HERE / 'examples/windows-environment.ps1', output / 'windows-environment.ps1')
        shutil.copy2(HERE / 'windows-tools.lock.json', output / 'windows-tools.lock.json')
        if args.installers:
            import hashlib
            lock = json.loads((HERE / 'windows-tools.lock.json').read_text())
            (output / 'downloads').mkdir()
            for item in [lock['go'], lock['inno']]:
                source = args.installers / item['file']
                if hashlib.sha256(source.read_bytes()).hexdigest() != item['sha256']:
                    raise ValueError(f'Installer checksum mismatch: {source.name}')
                shutil.copy2(source, output / 'downloads' / source.name)
    print(output)


if __name__ == '__main__':
    main()
