#!/usr/bin/env python3
"""Prepare isolated Windows candidates. This entry point never publishes packages."""
import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import uuid

SITE = Path(__file__).resolve().parents[1]
ENTRIES = {
    'pinming-projects': {'publish-setup.sh', 'publish-beta.sh',
                         'publish-print.sh', 'publish-print-beta.sh',
                         'publish-print-paid.sh', 'publish-print-paid-beta.sh'},
    'pinming-remote': {'publish-stable.sh', 'publish-beta.sh', 'publish-lockhelper.sh',
                       'publish-meshhelper.sh', 'publish-xtbox.sh',
                       'publish-mesh-latency-update.sh'},
    'usb-bridge': {'scripts/build.sh', 'scripts/publish-box.sh'},
}
IGNORED = {'.git', 'node_modules', '__pycache__', 'bin', 'obj', 'publish', 'artifacts'}


def inside(path, parent):
    return path == parent or parent in path.parents


def digest(path):
    result = hashlib.sha256()
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            result.update(chunk)
    return result.hexdigest()


def ignore(directory, names):
    return [name for name in names if name in IGNORED or name.startswith('Output')
            or name.endswith('.syso')]


def source_files(root):
    for directory, dirs, files in os.walk(root, followlinks=False):
        directory = Path(directory)
        excluded = set(ignore(directory, dirs + files))
        dirs[:] = sorted(n for n in dirs if n not in excluded)
        for name in sorted(files):
            path = directory / name
            if name in excluded:
                continue
            if path.is_symlink():
                raise ValueError(f'候选源码不接受符号链接：{path.relative_to(root)}')
            yield path
        if any((directory / name).is_symlink() for name in dirs):
            raise ValueError('候选源码不接受目录符号链接')


def inventory(root):
    return {str(p.relative_to(root)): digest(p) for p in source_files(root)}


def pe_version_blob(data, pe):
    """Locate RT_VERSION through the PE resource table (installers embed other PEs)."""
    optional = pe + 24
    section_count = struct.unpack_from('<H', data, pe + 6)[0]
    optional_size = struct.unpack_from('<H', data, pe + 20)[0]
    magic = struct.unpack_from('<H', data, optional)[0]
    directory = optional + (112 if magic == 0x20b else 96)
    resource_rva = struct.unpack_from('<I', data, directory + 16)[0]

    def raw(rva):
        for index in range(section_count):
            section = optional + optional_size + index * 40
            virtual_size, address, raw_size, raw_offset = struct.unpack_from('<IIII', data, section + 8)
            if address <= rva < address + max(virtual_size, raw_size):
                return raw_offset + rva - address
        raise ValueError('PE 资源地址不在有效节内')

    base = raw(resource_rva)

    def entries(offset):
        count = sum(struct.unpack_from('<HH', data, base + offset + 12))
        return [struct.unpack_from('<II', data, base + offset + 16 + index * 8) for index in range(count)]

    versions = [target for identifier, target in entries(0) if identifier == 16]
    if not versions:
        raise ValueError('缺少 RT_VERSION 资源')
    target = versions[0]
    for _ in range(3):
        if not target & 0x80000000:
            rva, size = struct.unpack_from('<II', data, base + target)
            offset = raw(rva)
            blob = data[offset:offset + size]
            if len(blob) != size:
                raise ValueError('PE 版本资源超出文件边界')
            return blob
        children = entries(target & 0x7fffffff)
        if not children:
            break
        target = children[0][1]
    raise ValueError('PE 版本资源目录无效')


def verify_pe(path):
    """Check the actual PE and its version resource, rather than trusting a filename."""
    data = path.read_bytes()
    if data[:2] != b'MZ' or len(data) < 64:
        raise ValueError(f'不是 Windows 程序：{path.name}')
    offset = struct.unpack_from('<I', data, 60)[0]
    if offset + 6 > len(data) or data[offset:offset + 4] != b'PE\0\0':
        raise ValueError(f'PE 头无效：{path.name}')
    arch = struct.unpack_from('<H', data, offset + 4)[0]
    # Inno installers may be x86 even when their payload is x64.
    expected_arch = 0x14c if '-x86.exe' in path.name else 0x8664
    if '-Setup-' not in path.name and arch != expected_arch:
        raise ValueError(f'程序架构不符：{path.name}')
    match = re.search(r'-((?:CS)?\d+\.\d+\.\d+)\.exe$', path.name)
    if not match:
        return  # Win7 standalone outputs are architecture-named, checked above.
    expected = match[1].removeprefix('CS')
    try:
        blob = pe_version_blob(data, offset)
        key = 'VS_VERSION_INFO\0'.encode('utf-16le')
        if blob[6:6 + len(key)] != key:
            raise ValueError('版本资源根节点无效')
        fixed = (6 + len(key) + 3) & ~3
        if struct.unpack_from('<I', blob, fixed)[0] != 0xfeef04bd:
            raise ValueError('缺少固定版本信息')
        ms, ls = struct.unpack_from('<II', blob, fixed + 8)
        actual = '.'.join(map(str, (ms >> 16, ms & 65535, ls >> 16, ls & 65535)))
        if actual != expected + '.0':
            raise ValueError(f'文件名与程序版本不符：{path.name} / {actual}')
        key = 'FileVersion\0'.encode('utf-16le')
        start = blob.find(key)
        if start >= 6:
            length, value_length, kind = struct.unpack_from('<HHH', blob, start - 6)
            value_start = (start + len(key) + 3) & ~3
            if kind != 1 or value_start + value_length * 2 > start - 6 + length:
                raise ValueError('文件版本字符串格式错误')
            text = blob[value_start:value_start + value_length * 2].decode('utf-16le').rstrip('\0').strip().removeprefix('CS')
            if text and text not in (expected, expected + '.0'):
                raise ValueError(f'文件属性版本不符：{path.name} / {text}')
    except (struct.error, UnicodeDecodeError) as error:
        raise ValueError(f'版本资源格式错误：{path.name}') from error


def resource_check(root, command, version):
    data = json.loads((root / f'cmd/{command}/winres/winres.json').read_text())
    resource = data['RT_VERSION']['#1']['0000']
    if any(resource['fixed'][key] != version + '.0' for key in ('file_version', 'product_version')):
        raise ValueError(f'{command} 资源版本不一致')
    if any(info.get('FileVersion') != version or info.get('ProductVersion') != version
           for info in resource['info'].values()):
        raise ValueError(f'{command} 文件属性版本不一致')
    if data['RT_MANIFEST']['#1']['0409']['identity']['version'] != version + '.0':
        raise ValueError(f'{command} 应用清单版本不一致')


def version_check(root, product, entry=None):
    if product == 'pinming-remote' and entry == 'publish-xtbox.sh':
        # XTBox writes the selected channel's version into its staged PE and
        # installer. It can be built without the separate remote-assist app.
        iss = (root / 'installer/xtbox.iss').read_text(encoding='utf-8-sig')
        if 'VersionInfoVersion={#MyFileVersion}' not in iss or 'AppVersion={#MyAppVersion}' not in iss:
            raise ValueError('盒子安装器缺少构建版本绑定')
        return
    if product == 'usb-bridge':
        import xml.etree.ElementTree as ET
        version = ET.parse(root / 'src/UsbBridge.Desktop/UsbBridge.Desktop.csproj').findtext('.//Version')
        iss = (root / 'scripts/installer.iss').read_text(encoding='utf-8-sig')
        if not version or f'"CS{version}"' not in iss or f'VersionInfoVersion={version}.0' not in iss:
            raise ValueError('USB Bridge 源码与安装器版本不一致')
        for item in json.loads((root / 'dependencies.lock.json').read_text()):
            if item['algorithm'] == 'sha256':
                file = root / 'vendor' / item['file']
                if not file.is_file() or digest(file) != item['digest']:
                    raise ValueError(f'缺少或损坏的固定依赖：{item["file"]}')
        for folder in ('src', 'tests'):
            for project in (root / folder).rglob('*.csproj'):
                if not (project.parent / 'packages.lock.json').is_file():
                    raise ValueError(f'缺少待审查的 NuGet 锁文件：{project.relative_to(root)}')
        return
    pairs = [('client', 'client-setup.iss'), ('storaged', 'storage-setup.iss'),
             ('printd', 'print-setup.iss')] if product == 'pinming-projects' else [('assist', 'setup.iss')]
    for command, installer in pairs:
        version = re.search(r'AppVersion\s*=\s*"([0-9.]+)"',
                            (root / f'cmd/{command}/version.go').read_text())[1]
        iss = (root / 'installer' / installer).read_text(encoding='utf-8-sig')
        if not re.search(r'#define MyAppVersion "' + re.escape(version) + '"', iss):
            raise ValueError(f'{command} 安装器版本不一致')
        resource_check(root, command, version)
        if command == 'assist':
            resource_check(root, 'agent', version)
        if command == 'printd':
            legacy = re.search(r'AppVersion\s*=\s*"([0-9.]+)"',
                               (root / 'cmd/printd7/version.go').read_text())[1]
            if legacy != version:
                raise ValueError('打印现代版与 Win7 版版本不一致')
            resource_check(root, 'printd7', legacy)
    if product == 'pinming-remote':
        for command in ('lockhelper', 'meshhelper', 'xtbox'):
            version = (root / (command + '-version.txt')).read_text().strip()
            if not re.fullmatch(r'\d+\.\d+\.\d+', version):
                raise ValueError(f'{command} 版本号格式错误')
            resource_check(root, command, version)


def validate_output(output, source):
    output, source = output.resolve(), source.resolve()
    if 'downloads' in output.parts or inside(output, SITE / 'downloads') or inside(output, source) or inside(source, output):
        raise ValueError('候选目录必须独立于源码和正式 downloads')
    if output.exists():
        raise ValueError('候选目录已存在，拒绝复用或覆盖')
    return output


def expected_packages(source, product, entry, arguments):
    if product == 'pinming-remote' and entry == 'publish-xtbox.sh' and arguments:
        if arguments != ['--beta']:
            raise ValueError('盒子测试渠道使用 --beta')
        version = (source / 'xtbox-beta-version.txt').read_text().strip()
        if not re.fullmatch(r'\d+\.\d+\.\d+', version):
            raise ValueError('盒子测试版版本号无效')
        return {f'测试版-XT盒子-Setup-{version}.exe'}
    if product == 'pinming-remote' and entry == 'publish-meshhelper.sh' and arguments:
        if len(arguments) != 1 or not re.fullmatch(r'CS\d+\.\d+\.\d+', arguments[0]):
            raise ValueError('组网助手测试版须显式指定 CSx.y.z')
        return {f'测试版-XT组网助手-Setup-{arguments[0]}.exe'}
    if product == 'usb-bridge':
        import xml.etree.ElementTree as ET
        version = 'CS' + ET.parse(source / 'src/UsbBridge.Desktop/UsbBridge.Desktop.csproj').findtext('.//Version')
        return {f'测试版-UsbBridge-{role}-Setup-{version}.exe' for role in ('Host', 'Client')} | {
            f'UsbBridge-Source-{version}.zip', f'UsbBridge-{version}-使用说明.md', f'UsbBridge-{version}-测试记录.md'}
    if product == 'pinming-projects':
        if entry in {'build-print7.sh', 'build-print-paid.sh'}:
            raise ValueError('内部程序不再作为独立候选发行，请使用对应的 publish-print 安装包入口')
        if 'paid' in entry:
            version = arguments[0]
            prefix = '测试版-' if version.startswith('CS') else ''
            return {f'{prefix}XT远程打印收费版{role}-Setup-{version}.exe' for role in ('服务端', '用户端')}
        if entry.startswith('publish-print'):
            version = arguments[0] if 'beta' in entry else re.search(r'AppVersion\s*=\s*"([0-9.]+)"', (source / 'cmd/printd/version.go').read_text())[1]
            prefix = '测试版-' if 'beta' in entry else ''
            return {f'{prefix}XT远程打印-Setup-{version}.exe'}
        if entry not in {'publish-setup.sh', 'publish-beta.sh'}:
            raise ValueError('项目管理双端仅提供安装版候选，请使用 publish-setup.sh 或 publish-beta.sh')
        editions = ('Setup-',)
        versions = {command: arguments[0] if 'beta' in entry else re.search(r'AppVersion\s*=\s*"([0-9.]+)"', (source / f'cmd/{command}/version.go').read_text())[1]
                    for command in ('client', 'storaged')}
        prefix = '测试版-' if 'beta' in entry else ''
        return {f'{prefix}XT项目管理-{label}-{kind}{versions[command]}.exe'
                for command, label in [('client', '用户端'), ('storaged', '储存端')] for kind in editions}
    if entry == 'publish-stable.sh':
        version = re.search(r'AppVersion\s*=\s*"([0-9.]+)"', (source / 'cmd/assist/version.go').read_text())[1]
        return {f'XT远程修复助手-Setup-{version}.exe'}
    if entry == 'publish-beta.sh':
        version = (source / 'beta-version.txt').read_text().strip()
        return {f'测试版-XT远程修复助手-Setup-{version}.exe'}
    command = {'publish-lockhelper.sh': 'lockhelper', 'publish-meshhelper.sh': 'meshhelper',
               'publish-xtbox.sh': 'xtbox', 'publish-mesh-latency-update.sh': 'meshhelper'}[entry]
    version = (source / (command + '-version.txt')).read_text().strip()
    if entry == 'publish-mesh-latency-update.sh':
        return {f'XT组网助手-延迟更新-{version}.zip'}
    label = {'lockhelper': 'XT网络锁助手', 'meshhelper': 'XT组网助手', 'xtbox': 'XT盒子'}[command]
    return {f'{label}-Setup-{version}.exe'}


def validate_worker(root):
    candidate = Path(os.environ['XT_CANDIDATE_ROOT']).resolve()
    root = root.resolve()
    if root != candidate / 'source' or root != Path(os.environ['XT_CANDIDATE_SOURCE']).resolve():
        raise ValueError('只能在候选源码副本中执行')
    if inside(candidate, SITE / 'downloads') or not (candidate / 'source-manifest.json').is_file():
        raise ValueError('候选目录标记缺失或指向正式下载区')
    if Path(os.environ['XT_PACKAGE_DIR']).resolve() != candidate / 'packages':
        raise ValueError('输出必须为候选目录中的 packages')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source', type=Path)
    parser.add_argument('--entry')
    parser.add_argument('--output', type=Path)
    parser.add_argument('--check', action='store_true', help='只读检查，不复制源码、不运行构建')
    parser.add_argument('--validate-worker', type=Path, help=argparse.SUPPRESS)
    parser.add_argument('arguments', nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if args.validate_worker:
        validate_worker(args.validate_worker)
        return
    if not args.source or not args.entry:
        parser.error('--source 和 --entry 必填')
    source = args.source.resolve()
    product = 'usb-bridge' if (source / 'dependencies.lock.json').is_file() else source.name
    if product == 'pinming-projects' and args.entry == 'publish-portable.sh':
        raise ValueError('项目管理双端绿色版已取消，请改用 publish-setup.sh 生成安装版候选')
    if product == 'pinming-projects' and args.entry in {'build-print7.sh', 'build-print-paid.sh'}:
        raise ValueError('内部程序不再作为独立候选发行，请使用对应的 publish-print 安装包入口')
    if args.entry not in ENTRIES.get(product, set()):
        raise ValueError('未登记的 Windows 构建入口')
    version_check(source, product, args.entry)
    original = inventory(source)
    arguments = args.arguments[1:] if args.arguments[:1] == ['--'] else args.arguments
    # Explicit versions prevent a shared counter from silently advancing another product.
    if args.entry in {'publish-beta.sh', 'publish-print-beta.sh', 'publish-print-paid-beta.sh'} and product == 'pinming-projects':
        if len(arguments) != 1 or not re.fullmatch(r'CS\d+\.\d+\.\d+', arguments[0]):
            raise ValueError('项目管理/打印测试版必须显式指定 CSx.y.z，不自动递增')
    if args.entry == 'build-print-paid.sh' and len(arguments) != 1:
        raise ValueError('收费打印候选必须只指定版本；输出由候选目录管理')
    if product == 'pinming-projects' and args.entry in {'build-print-paid.sh', 'publish-print-paid.sh'}:
        pattern = r'\d+\.\d+\.\d+' if args.entry == 'publish-print-paid.sh' else r'(?:CS)?\d+\.\d+\.\d+'
        if len(arguments) != 1 or not re.fullmatch(pattern, arguments[0]):
            raise ValueError('必须显式指定正确的收费打印版本')
    expected = expected_packages(source, product, args.entry, arguments)
    default_base = source.parent if inside(SITE, source) else SITE
    output = validate_output(args.output or default_base / '_dev/windows-candidates' /
                             (product + '-' + datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-' + uuid.uuid4().hex[:8]), source)
    if args.check:
        print('只读检查通过；未运行构建、安装或发布。')
        return
    output.mkdir(parents=True, exist_ok=False)
    work = output / 'source'
    shutil.copytree(source, work, ignore=ignore, symlinks=True)
    copied = inventory(work)
    if copied != original:
        raise ValueError('复制期间源码变化，候选构建已停止')
    (output / 'source-manifest.json').write_text(json.dumps(original, ensure_ascii=False, indent=2) + '\n')
    (output / 'packages').mkdir()
    (work / 'bin').mkdir(exist_ok=True)
    env = dict(os.environ, XT_CANDIDATE_ROOT=str(output), XT_CANDIDATE_SOURCE=str(work),
               XT_SITE_ROOT=str(SITE), XT_PACKAGE_DIR=str(output / 'packages'),
               XT_BUILD_SUPPORT=str(SITE / 'scripts/windows-build-env.sh'),
               GOPROXY='off', GOTOOLCHAIN='local', GOFLAGS='-mod=readonly -p=1 -buildvcs=false',
               GOCACHE=str(output / 'go-cache'))
    if args.entry == 'publish-meshhelper.sh':
        rules = SITE / 'downloads/mesh-rules'
        frozen = output / 'external-inputs/mesh-rules'
        frozen.mkdir(parents=True)
        names = ['Country.mmdb', 'geosite.dat'] + [name + '.txt' for name in
                 ('applications', 'private', 'icloud', 'apple', 'google', 'proxy',
                  'direct', 'lancidr', 'cncidr', 'telegramcidr')]
        hashes = {}
        for name in names:
            hashes[name] = digest(rules / name)
            shutil.copyfile(rules / name, frozen / name)
            if digest(frozen / name) != hashes[name]:
                raise ValueError('复制期间组网规则变化，候选已停止')
        (output / 'external-inputs.json').write_text(json.dumps(hashes, indent=2) + '\n')
        env['XT_RULES_DIR'] = str(frozen)
    commands = [args.entry]
    if product == 'usb-bridge':
        commands = ['scripts/build.sh', 'scripts/package-source.py',
                    'scripts/verify-release.py', 'scripts/publish-box.sh']
    for entry in commands:
        interpreter = sys.executable if entry.endswith('.py') else 'bash'
        subprocess.run([interpreter, str(work / entry), *arguments], cwd=work, env=env, check=True)
    actual = {p.name for p in (output / 'packages').iterdir() if p.is_file()}
    if actual != expected:
        raise ValueError(f'候选产物不完整或混入其他版本：缺少 {sorted(expected - actual)}；多出 {sorted(actual - expected)}')
    for package in (output / 'packages').glob('*.exe'):
        verify_pe(package)
    packages = [{'file': p.name, 'size': p.stat().st_size, 'sha256': digest(p)}
                for p in sorted((output / 'packages').iterdir()) if p.is_file()]
    if not packages:
        raise ValueError('没有生成候选包')
    if inventory(source) != original:
        raise ValueError('构建期间原始源码变化，候选不能用于发布')
    (output / 'candidate.json').write_text(json.dumps({
        'product': product, 'entry': args.entry, 'arguments': arguments,
        'source_manifest_sha256': digest(output / 'source-manifest.json'),
        'artifacts': packages, 'published': False, 'windows_validation': 'pending',
    }, ensure_ascii=False, indent=2) + '\n')
    print(f'候选包：{output / "packages"}；未发布，Windows 实机验证待完成。')



if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error))
