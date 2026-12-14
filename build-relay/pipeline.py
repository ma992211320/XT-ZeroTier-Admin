#!/usr/bin/env python3
"""Local-first build, idle-worker dispatch, verified return, publication and retention.
Policies are trusted operator configuration, never supplied by a web request.
"""
import argparse
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time
import urllib.request
import urllib.parse
import urllib.error
import uuid
import zipfile

ID = re.compile(r'^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$')
MAX_ARCHIVE = 2 << 30
MAX_EXPANDED = 4 << 30


def sha(path):
    h = hashlib.sha256()
    with Path(path).open('rb') as stream:
        for data in iter(lambda: stream.read(1 << 20), b''):
            h.update(data)
    return h.hexdigest()


def save(path, data):
    path = Path(path)
    temp = path.with_suffix('.tmp')
    temp.write_text(json.dumps(data, ensure_ascii=False, indent=2))
    temp.chmod(0o600)
    os.replace(temp, path)


def safe_relative(value):
    p = PurePosixPath(value)
    if not value or p.is_absolute() or '\\' in value or ':' in value or any(x in ('', '.', '..') for x in value.split('/')):
        raise ValueError('Unsafe artifact path: ' + value)
    return p


def unpack(archive, destination):
    with zipfile.ZipFile(archive) as z:
        if len(z.infolist()) > 100000:
            raise ValueError('Too many returned archive entries')
        total = 0
        seen = set()
        for entry in z.infolist():
            name = entry.filename.rstrip('/')
            safe_relative(name)
            if name.casefold() in seen or stat.S_ISLNK(entry.external_attr >> 16):
                raise ValueError('Duplicate or symbolic link in result')
            seen.add(name.casefold())
            total += entry.file_size
            if total > MAX_EXPANDED:
                raise ValueError('Result expanded size exceeds 4 GiB')
        z.extractall(destination)


def command(argv, source, output, version, log, timeout):
    replacements = {'source': str(source), 'output': str(output), 'version': version}
    args = [a.format(**replacements) for a in argv]
    with Path(log).open('ab') as stream:
        p = subprocess.Popen(args, cwd=source, stdout=stream, stderr=subprocess.STDOUT, start_new_session=True,
                             env={**os.environ, 'XT_BUILD_OUTPUT': str(output)})
        try:
            return p.wait(timeout=timeout)
        except BaseException:
            with contextlib.suppress(ProcessLookupError):
                os.killpg(p.pid, signal.SIGTERM)
            try:
                p.wait(timeout=5)
            except subprocess.TimeoutExpired:
                with contextlib.suppress(ProcessLookupError):
                    os.killpg(p.pid, signal.SIGKILL)
                p.wait()
            raise


class Relay:
    def __init__(self, connection):
        self.connection = connection

    def request(self, path, method='GET', data=None, headers=None):
        c = self.connection
        url = urllib.parse.urlsplit(c['server'])
        if url.username or url.password or url.query or url.fragment or not url.hostname:
            raise ValueError('Invalid relay URL')
        if url.scheme != 'https' and not (url.scheme == 'http' and (url.hostname in ('localhost', '127.0.0.1', '::1') or c.get('allow_http'))):
            raise ValueError('Remote relay requires HTTPS')
        req = urllib.request.Request(c['server'].rstrip('/') + '/v1/' + path, data=data, method=method,
                                     headers={'Authorization': 'Bearer ' + c['token'], **(headers or {})})
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, req, fp, code, msg, headers, newurl):
                return None
        return urllib.request.build_opener(NoRedirect).open(req, timeout=120)

    def json(self, path, method='GET', headers=None):
        for attempt in range(4):
            try:
                with self.request(path, method, headers=headers) as response:
                    return json.load(response)
            except (urllib.error.URLError, TimeoutError, ConnectionError) as error:
                retryable = method == 'GET' or path.endswith('/accept')
                if isinstance(error, urllib.error.HTTPError) and error.code < 500:
                    retryable = False
                if not retryable or attempt == 3:
                    raise
                time.sleep(2)

    def submit(self, source, run, policy, version):
        # Same exclusion rules, size limits and archive validation as the native relay.
        binary = policy.get('relay_binary', '/opt/xt-build/xt-build')
        cfg = run / 'connection.json'
        save(cfg, self.connection)
        environment = policy.get('environment', '')
        if environment and policy.get('bootstrap_environment'):
            workers = self.json('workers')
            prepared = any(w.get('online') and w.get('platform') == policy['platform'] and w.get('arch') == policy['arch']
                           and environment in w.get('environments', []) for w in workers)
            if not prepared:
                # A self-contained recipe installs missing tools once. Subsequent
                # tasks require the persistent readiness marker reported by agents.
                environment = ''
        try:
            result = subprocess.run([binary, 'submit', '--config', str(cfg), '--source', str(source),
                                     '--platform', policy['platform'], '--arch', policy['arch'],
                                     '--recipe', policy['recipe'], '--project', policy['project'],
                                     '--version', version, '--environment', environment],
                                    check=True, text=True, capture_output=True, timeout=300)
        finally:
            cfg.unlink(missing_ok=True)
        match = re.search(r'Queued (job-[a-z0-9]+)', result.stdout)
        if not match:
            raise RuntimeError('Submission response did not identify a job; inspect relay before retrying')
        return self.json('jobs/' + match[1])

    def receive(self, job, run):
        archive = run / 'result.zip'
        if not archive.exists() or sha(archive) != job['result_sha256']:
            temp = run / 'result.part'
            with self.request('jobs/' + job['id'] + '/result') as response, temp.open('wb') as out:
                total = 0
                for block in iter(lambda: response.read(1 << 20), b''):
                    total += len(block)
                    if total > MAX_ARCHIVE:
                        raise ValueError('Returned archive exceeds 2 GiB')
                    out.write(block)
            if sha(temp) != job['result_sha256']:
                raise ValueError('Returned archive checksum mismatch')
            os.replace(temp, archive)
        destination = run / 'returned'
        if destination.exists():
            shutil.rmtree(destination)
        destination.mkdir()
        unpack(archive, destination)
        manifest = json.loads((destination / 'manifest.json').read_text(encoding='utf-8-sig'))
        for key in ('id', 'source_sha256', 'project', 'version', 'platform', 'arch'):
            if manifest['job'].get(key) != job.get(key):
                raise ValueError('Returned source/build identity mismatch: ' + key)
        for key in ('platform', 'arch'):
            if manifest[key] != job[key]:
                raise ValueError('Returned native platform mismatch')
        artifacts = destination / 'artifacts'
        names = set()
        for item in manifest['artifacts']:
            relative = safe_relative(item['file'])
            file = artifacts.joinpath(*relative.parts)
            if not file.is_file() or file.stat().st_size != item['size'] or sha(file) != item['sha256']:
                raise ValueError('Artifact checksum mismatch: ' + item['file'])
            names.add(item['file'])
        actual = {p.relative_to(artifacts).as_posix() for p in artifacts.rglob('*') if p.is_file()}
        if names != actual:
            raise ValueError('Unlisted returned artifact')
        if job['status'] != 'succeeded' or not manifest['success']:
            raise RuntimeError('Build failed; returned build.log is available')
        return artifacts


def validate(policy, artifacts, source, version, run):
    checks = policy.get('checks', [])
    receipts = policy.get('receipts', [])
    if not checks and not receipts:
        raise ValueError('Publication requires project validation checks or receipt requirements')
    for rule in receipts:
        receipt_path = artifacts / str(safe_relative(rule['file']))
        if not receipt_path.resolve().is_relative_to(artifacts.resolve()):
            raise ValueError('Receipt points outside the build output')
        receipt = json.loads(receipt_path.read_text(encoding='utf-8-sig'))
        for key, expected in rule['equals'].items():
            if isinstance(expected, str):
                expected = expected.format(version=version)
            if receipt.get(key) != expected:
                raise ValueError(f'Acceptance pending/failed: {rule["file"]}:{key}={receipt.get(key)!r}')
    for argv in checks:
        if command(argv, source, artifacts, version, run / 'validation.log', policy.get('check_timeout', 300)) != 0:
            raise RuntimeError('Project validation failed; see validation.log')
    files = []
    for spec in policy.get('publish', []):
        relative = spec['artifact'].format(version=version)
        file = artifacts / str(safe_relative(relative))
        if not file.resolve().is_relative_to(artifacts.resolve()) or not file.is_file() or file.is_symlink() or not file.stat().st_size:
            raise ValueError('Missing publication artifact: ' + relative)
        files.append((file, Path(spec['destination'].format(version=version))))
    if not files:
        raise ValueError('No explicit project publication destinations')
    return files


def publish(files):
    # Preflight all destinations before exposing any of the new files.
    for source, destination in files:
        if not destination.is_absolute() or destination.is_symlink():
            raise ValueError('Publication destination must be an absolute regular path')
        if destination.exists() and sha(destination) != sha(source):
            raise ValueError('A different artifact already uses this release filename')
    for source, destination in files:
        destination.parent.mkdir(parents=True, exist_ok=True)
        fd, temp = tempfile.mkstemp(prefix='.release-', dir=destination.parent)
        try:
            with os.fdopen(fd, 'wb') as output, source.open('rb') as stream:
                shutil.copyfileobj(stream, output)
                output.flush()
                os.fsync(output.fileno())
            os.chmod(temp, 0o644)
            os.replace(temp, destination)
        finally:
            if os.path.exists(temp):
                os.unlink(temp)


def retain_one(root, current):
    current_state = json.loads((current / 'state.json').read_text())
    for directory in root.iterdir():
        if directory == current or directory.is_symlink() or not directory.is_dir():
            continue
        state_file = directory / 'state.json'
        if not state_file.is_file():
            continue
        state = json.loads(state_file.read_text())
        if all(state.get(k) == current_state.get(k) for k in ('project', 'platform', 'arch')) and state.get('created', 0) < current_state['created'] and state.get('status') in ('published', 'needs_repair', 'accepted'):
            # Keep a small audit record; delete only owned build materials.
            for entry in directory.iterdir():
                if entry.name != 'state.json':
                    if entry.is_dir() and not entry.is_symlink():
                        shutil.rmtree(entry)
                    else:
                        entry.unlink()
            state['pruned'] = True
            save(state_file, state)


def guard_version(root, current):
    def version(value):
        match = re.fullmatch(r'(\d+)\.(\d+)\.(\d+)', value)
        return tuple(map(int, match.groups())) if match else None
    wanted = version(current['version'])
    for file in root.glob('*/state.json'):
        other = json.loads(file.read_text())
        previous = version(other.get('version', ''))
        if all(other.get(k) == current.get(k) for k in ('project', 'platform', 'arch')) and other.get('status') in ('accepted', 'published') and wanted and previous and wanted < previous:
            raise ValueError('A newer version is already published; refusing a stale build')


def execute(policy, source, version, root, relay, resume=None, wait_seconds=14400, adopt_job=None):
    if resume:
        run = resume.resolve()
        if run.parent != root or run.is_symlink():
            raise ValueError('Resume directory is outside the managed run root')
        state = json.loads((run / 'state.json').read_text())
        if state['project'] != policy['project'] or state['version'] != version or state['source'] != str(source) or state['policy_sha256'] != sha_policy(policy):
            raise ValueError('Resume policy, version or source mismatch')
        if state['status'] == 'accepted':
            return run
    else:
        run = root / (policy['project'] + '-' + version + '-' + uuid.uuid4().hex[:10])
        run.mkdir(mode=0o700)
        state = dict(project=policy['project'], platform=policy['platform'], arch=policy['arch'], version=version, source=str(source), policy_sha256=sha_policy(policy), created=time.time(), status='preparing')
        if adopt_job:
            job = relay.json('jobs/' + adopt_job)
            if any(job.get(k) != policy.get(k) for k in ('project', 'platform', 'arch')) or job.get('version') != version:
                raise ValueError('Existing job does not match this project/version/platform')
            state['job'] = adopt_job
            state['route'] = 'remote'
        save(run / 'policy.json', policy)
        save(run / 'state.json', state)
    output = run / 'local-output'
    output.mkdir(exist_ok=True)
    try:
        if 'job' not in state and not state.get('local_complete'):
            local = policy.get('local')
            available = False
            if local:
                try:
                    available = command(local['probe'], source, output, version, run / 'local.log', 15) == 0
                except (OSError, subprocess.TimeoutExpired):
                    pass
            if available:
                state['route'] = 'local'
                save(run / 'state.json', state)
                try:
                    code = command(local['command'], source, output, version, run / 'local.log', local['fast_timeout'])
                except subprocess.TimeoutExpired:
                    code = None  # Process group has stopped before remote fallback.
                if code is not None and code != 0:
                    raise RuntimeError('Local build failed; repair before rebuilding')
                if code == 0:
                    state['local_complete'] = True
                    save(run / 'state.json', state)
            if not state.get('local_complete'):
                state['route'] = 'remote'
                if state.get('submission_uncertain'):
                    raise RuntimeError('A previous submission has no acknowledged job ID; inspect relay jobs before resubmitting')
                state['submission_uncertain'] = True
                save(run / 'state.json', state)
                # Deliberately no worker target: the first idle compatible machine claims it.
                state['job'] = relay.submit(source, run, policy, version)['id']
                state['submission_uncertain'] = False
                state['status'] = 'queued'
                save(run / 'state.json', state)
        if state.get('local_complete'):
            artifacts = output
            job = None
        else:
            deadline = time.monotonic() + wait_seconds
            failed_at = None
            previous = None
            while True:
                job = relay.json('jobs/' + state['job'])
                status = job['status']
                if status != previous:
                    print(f'{job["id"]}: {status}; worker={job.get("worker", "waiting for idle machine")}', flush=True)
                    previous = status
                    state['status'] = status
                    save(run / 'state.json', state)
                if status in ('succeeded', 'failed') and job.get('result_sha256'):
                    break
                if status == 'failed':
                    if failed_at is None:
                        failed_at = time.monotonic()
                    if time.monotonic() - failed_at > 120:
                        raise RuntimeError('Build failed before logs were delivered: ' + job.get('error', 'unknown error'))
                if time.monotonic() >= deadline:
                    state['status'] = 'waiting'
                    save(run / 'state.json', state)
                    print('Task retained. Resume with --resume ' + str(run), flush=True)
                    return run
                time.sleep(2)
            artifacts = relay.receive(job, run)
        files = validate(policy, artifacts, source, version, run)
        state['status'] = 'validated'
        state['artifacts'] = [{'file': str(p), 'sha256': sha(p)} for p, _ in files]
        save(run / 'state.json', state)
        guard_version(root, state)
        publish(files)
        state['status'] = 'published'
        save(run / 'state.json', state)
        if job:
            relay.json('jobs/' + job['id'] + '/accept', 'POST', {'X-Result-SHA256': job['result_sha256']})
        state['status'] = 'accepted'
        save(run / 'state.json', state)
        retain_one(root, run)
        print('Validated and published; previous build materials retired: ' + str(run), flush=True)
        return run
    except Exception as error:
        state['status'] = 'needs_repair'
        state['error'] = str(error)
        save(run / 'state.json', state)
        raise


def sha_policy(policy):
    return hashlib.sha256(json.dumps(policy, sort_keys=True).encode()).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--policy', type=Path, required=True)
    parser.add_argument('--source', type=Path, required=True)
    parser.add_argument('--version', required=True)
    parser.add_argument('--connection', type=Path, default=Path('/root/.config/xt-build/submit.json'))
    parser.add_argument('--relay-url', help='Override the relay URL, e.g. the site host can use its loopback listener')
    parser.add_argument('--root', type=Path, default=Path('/var/lib/xt-build-pipeline'))
    parser.add_argument('--resume', type=Path)
    parser.add_argument('--adopt-job', help='Collect an already submitted matching job, without a second submission')
    parser.add_argument('--wait-seconds', type=int, default=14400)
    args = parser.parse_args()
    policy = json.loads(args.policy.read_text())
    if not all(ID.fullmatch(v) for v in (args.version, policy['project'])):
        raise ValueError('Invalid project or version')
    root = args.root.resolve()
    root.mkdir(parents=True, mode=0o700, exist_ok=True)
    with (root / (policy['project'] + '.lock')).open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        connection = json.loads(args.connection.read_text()) if args.connection.exists() else {}
        if args.relay_url:
            connection['server'] = args.relay_url
        execute(policy, args.source.resolve(), args.version, root, Relay(connection), args.resume, args.wait_seconds, args.adopt_job)


if __name__ == '__main__':
    main()
