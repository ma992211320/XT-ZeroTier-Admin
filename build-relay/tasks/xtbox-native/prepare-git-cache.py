#!/usr/bin/env python3
"""Create a Git source cache only when its tree and commit match the pinned ID."""
import argparse
import datetime
import hashlib
import json
from pathlib import Path, PurePosixPath
import subprocess
import tarfile
import zipfile
import zlib


def object_bytes(kind, data):
    return kind.encode() + b' ' + str(len(data)).encode() + b'\0' + data


def write_object(repo, kind, data):
    raw = object_bytes(kind, data)
    digest = hashlib.sha1(raw).hexdigest()
    target = repo / 'objects' / digest[:2] / digest[2:]
    target.parent.mkdir(exist_ok=True)
    target.write_bytes(zlib.compress(raw))
    return digest


def exact_commit(metadata):
    verification = metadata.get('verification', {})
    if verification.get('reason') != 'unsigned':
        payload, signature = verification.get('payload'), verification.get('signature')
        if not payload or not signature:
            raise ValueError('Missing exact signed commit data; do not strip a signature')
        header, separator, message = payload.partition('\n\n')
        if not separator:
            raise ValueError('Invalid signed commit payload')
        lines = header.split('\n')
        for value in (signature.rstrip('\n'), signature):
            field = 'gpgsig ' + value.replace('\n', '\n ')
            for position in range(len(lines) + 1):
                if position < len(lines) and lines[position].startswith(' '):
                    continue
                data = ('\n'.join(lines[:position] + [field] + lines[position:]) + '\n\n' + message).encode()
                if hashlib.sha1(object_bytes('commit', data)).hexdigest() == metadata['sha']:
                    return data
        raise ValueError('Signed commit bytes differ from the pinned ID; refusing the cache')
    headers = ['tree ' + metadata['tree']['sha']]
    headers += ['parent ' + p['sha'] for p in metadata['parents']]
    people = []
    for key in ('author', 'committer'):
        person = metadata[key]
        stamp = int(datetime.datetime.fromisoformat(person['date'].replace('Z', '+00:00')).timestamp())
        people.append(f"{key} {person['name']} <{person['email']}> {stamp} ")
    offsets = ['+0000']
    for minutes in range(-12 * 60, 14 * 60 + 1, 15):
        if minutes:
            value = abs(minutes)
            offsets.append(('-' if minutes < 0 else '+') + f'{value // 60:02}{value % 60:02}')
    for ending in ('', '\n', '\n\n'):
        for author_offset in offsets:
            for committer_offset in offsets:
                lines = headers + [people[0] + author_offset, people[1] + committer_offset]
                data = ('\n'.join(lines) + '\n\n' + metadata['message'] + ending).encode()
                if hashlib.sha1(object_bytes('commit', data)).hexdigest() == metadata['sha']:
                    return data
    raise ValueError('Could not reconstruct the exact pinned commit; refusing a substitute')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archive', type=Path, required=True)
    parser.add_argument('--commit-metadata', type=Path, required=True)
    parser.add_argument('--commit', required=True)
    parser.add_argument('--branch')
    parser.add_argument('--tree-metadata', type=Path)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    metadata = json.loads(args.commit_metadata.read_text())
    if metadata['sha'] != args.commit or args.output.exists():
        raise ValueError('Use the pinned commit and a new output directory')
    commit = exact_commit(metadata)
    args.output.mkdir(parents=True)
    repo = args.output / 'source.git'
    subprocess.run(['git', 'init', '--bare', '--quiet', str(repo)], check=True)
    root = {}
    with tarfile.open(args.archive) as archive:
        for member in archive:
            parts = PurePosixPath(member.name).parts[1:]
            if not parts or member.isdir():
                continue
            if any(p in ('.', '..', '.git') for p in parts):
                raise ValueError('Unsafe source path')
            if member.isfile():
                data = archive.extractfile(member).read()
                mode = '100755' if member.mode & 0o111 else '100644'
            elif member.issym():
                data, mode = member.linkname.encode(), '120000'
            else:
                raise ValueError('Unsupported archive member')
            node = root
            for part in parts[:-1]:
                node = node.setdefault(part, {})
            node[parts[-1]] = (mode, write_object(repo, 'blob', data))
    if args.tree_metadata:
        listing = json.loads(args.tree_metadata.read_text())
        if listing.get('sha') != metadata['tree']['sha'] or listing.get('truncated'):
            raise ValueError('Incomplete or mismatched source tree metadata')
        for entry in listing['tree']:
            if entry['mode'] == '160000':
                parts = PurePosixPath(entry['path']).parts
                if not parts or any(p in ('.', '..', '.git') for p in parts):
                    raise ValueError('Unsafe submodule path')
                node = root
                for part in parts[:-1]:
                    node = node.setdefault(part, {})
                node[parts[-1]] = ('160000', entry['sha'])

    def tree(node):
        rows = []
        for name, value in node.items():
            mode, digest = ('40000', tree(value)) if isinstance(value, dict) else value
            key = name.encode() + (b'/' if mode == '40000' else b'')
            rows.append((key, mode.encode() + b' ' + name.encode() + b'\0' + bytes.fromhex(digest)))
        return write_object(repo, 'tree', b''.join(row for _, row in sorted(rows)))

    digest = tree(root)
    if digest != metadata['tree']['sha']:
        raise ValueError('Archive tree differs from the exact commit; refusing the cache')
    if write_object(repo, 'commit', commit) != args.commit:
        raise ValueError('Commit verification failed')
    (repo / 'shallow').write_text(args.commit + '\n')
    subprocess.run(['git', '-C', str(repo), 'update-ref', 'refs/heads/source', args.commit], check=True)
    if args.branch:
        subprocess.run(['git', 'check-ref-format', '--branch', args.branch], check=True, stdout=subprocess.DEVNULL)
        subprocess.run(['git', '-C', str(repo), 'update-ref', 'refs/heads/' + args.branch, args.commit], check=True)
    (repo / 'HEAD').write_text('ref: refs/heads/source\n')
    subprocess.run(['git', '-C', str(repo), 'fsck', '--full'], check=True)
    subprocess.run(['git', '-C', str(repo), '-c', 'pack.threads=1', '-c', 'pack.windowMemory=64m', 'repack', '-ad'], check=True)
    result = args.output / 'git-source-cache.zip'
    with zipfile.ZipFile(result, 'w', compression=zipfile.ZIP_DEFLATED) as archive:
        for file in repo.rglob('*'):
            if file.is_file() and 'hooks' not in file.relative_to(repo).parts:
                archive.write(file, file.relative_to(repo).as_posix())
    print(json.dumps({'commit': args.commit, 'tree': digest, 'file': str(result),
                      'sha256': hashlib.sha256(result.read_bytes()).hexdigest(), 'bytes': result.stat().st_size}))


if __name__ == '__main__':
    main()
