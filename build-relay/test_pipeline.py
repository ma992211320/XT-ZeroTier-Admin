import copy
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
import zipfile

import pipeline as p


class NeverRemote:
    def submit(self, *args):
        raise AssertionError('A fast local build was sent remotely')


class FakeRelay(p.Relay):
    def __init__(self):
        self.calls = []
        self.job = dict(id='job-123456', project='test', version='1.0.0', platform='windows', arch='amd64', source_sha256='abc', status='succeeded', result_sha256='xyz')

    def submit(self, source, run, policy, version):
        self.calls.append('submit')
        return self.job

    def json(self, path, method='GET', headers=None):
        self.calls.append(path)
        return self.job

    def receive(self, job, run):
        out = run / 'returned' / 'artifacts'
        out.mkdir(parents=True)
        (out / 'app.txt').write_text('remote 1.0.0')
        return out


class PipelineTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)
        self.root = self.base / 'runs'
        self.root.mkdir()
        self.source = self.base / 'source'
        self.source.mkdir()
        self.destination = self.base / 'downloads' / 'app-{version}.txt'
        self.policy = dict(project='test', platform='windows', arch='amd64', recipe='demo',
                           local=dict(probe=[sys.executable, '-c', 'pass'], fast_timeout=5,
                                      command=[sys.executable, '-c', "from pathlib import Path;Path(r'{output}/app.txt').write_text('local {version}')"]),
                           checks=[[sys.executable, '-c', "from pathlib import Path;assert Path(r'{output}/app.txt').read_text().endswith('{version}')"]],
                           publish=[dict(artifact='app.txt', destination=str(self.destination))])

    def test_fast_local_never_enqueues_and_keeps_one_build(self):
        old = p.execute(self.policy, self.source, '1.0.0', self.root, NeverRemote())
        current = p.execute(self.policy, self.source, '1.0.1', self.root, NeverRemote())
        self.assertEqual((self.base / 'downloads/app-1.0.1.txt').read_text(), 'local 1.0.1')
        self.assertEqual(list(old.iterdir()), [old / 'state.json'])
        self.assertTrue((current / 'local-output/app.txt').exists())
        self.assertTrue(self.source.exists())

    def test_missing_local_environment_uses_remote_and_accepts_after_publication(self):
        self.policy['local']['probe'] = [sys.executable, '-c', 'raise SystemExit(1)']
        relay = FakeRelay()
        p.execute(self.policy, self.source, '1.0.0', self.root, relay)
        self.assertEqual(relay.calls[0], 'submit')
        self.assertEqual(relay.calls[-1], 'jobs/job-123456/accept')
        self.assertTrue((self.base / 'downloads/app-1.0.0.txt').exists())

    def test_slow_local_falls_back_but_compiler_failure_requires_repair(self):
        self.policy['local']['fast_timeout'] = .02
        self.policy['local']['command'] = [sys.executable, '-c', 'import time;time.sleep(30)']
        relay = FakeRelay()
        p.execute(self.policy, self.source, '1.0.0', self.root, relay)
        self.assertEqual(relay.calls[0], 'submit')
        self.policy['local']['command'] = [sys.executable, '-c', 'raise SystemExit(17)']
        self.policy['local']['fast_timeout'] = 5
        with self.assertRaisesRegex(RuntimeError, 'Local build failed'):
            p.execute(self.policy, self.source, '1.0.1', self.root, NeverRemote())

    def test_failed_acceptance_preserves_previous_build_and_does_not_publish(self):
        old = p.execute(self.policy, self.source, '1.0.0', self.root, NeverRemote())
        self.policy['checks'] = [[sys.executable, '-c', 'raise SystemExit(1)']]
        with self.assertRaisesRegex(RuntimeError, 'validation failed'):
            p.execute(self.policy, self.source, '1.0.1', self.root, NeverRemote())
        self.assertTrue((old / 'local-output/app.txt').exists())
        self.assertFalse((self.base / 'downloads/app-1.0.1.txt').exists())

    def test_older_build_cannot_replace_newer_release(self):
        p.execute(self.policy, self.source, '1.0.1', self.root, NeverRemote())
        with self.assertRaisesRegex(ValueError, 'newer version'):
            p.execute(self.policy, self.source, '1.0.0', self.root, NeverRemote())

    def test_pending_receipt_blocks_publication(self):
        self.policy['receipts'] = [dict(file='candidate.json', equals={'twoComputerValidation':'passed'})]
        self.policy['local']['command'] = [sys.executable, '-c', "from pathlib import Path;Path(r'{output}/app.txt').write_text('1.0.0');Path(r'{output}/candidate.json').write_text('{{\"twoComputerValidation\":\"pending\"}}')"]
        with self.assertRaisesRegex(ValueError, 'Acceptance pending'):
            p.execute(self.policy, self.source, '1.0.0', self.root, NeverRemote())
        self.assertFalse((self.base / 'downloads/app-1.0.0.txt').exists())

    def test_result_checksum_and_manifest_are_both_verified(self):
        job = FakeRelay().job.copy()
        artifacts = b'installer'
        manifest = dict(job=job, success=True, platform='windows', arch='amd64', artifacts=[dict(file='app.txt',size=len(artifacts),sha256='wrong')])
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, 'w') as archive:
            archive.writestr('manifest.json', json.dumps(manifest))
            archive.writestr('artifacts/app.txt', artifacts)
        data = buffer.getvalue()
        archive_path = self.base / 'fixture.zip'
        archive_path.write_bytes(data)
        job['result_sha256'] = p.sha(archive_path)
        relay = p.Relay({})
        relay.request = lambda *a: io.BytesIO(data)
        with self.assertRaisesRegex(ValueError, 'Artifact checksum mismatch'):
            relay.receive(job, self.root)
        job['result_sha256'] = 'wrong'
        with self.assertRaisesRegex(ValueError, 'archive checksum mismatch'):
            relay.receive(job, self.root)

    def test_zip_path_traversal_rejected(self):
        archive = self.base / 'evil.zip'
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('../outside', b'danger')
        with self.assertRaises(ValueError):
            p.unpack(archive, self.root)
        self.assertFalse((self.base / 'outside').exists())


if __name__ == '__main__':
    unittest.main()
