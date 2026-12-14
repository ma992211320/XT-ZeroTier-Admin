"""Opt-in, isolated native relay/agent/publication integration; no live credentials."""
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time
import unittest

import pipeline as p


@unittest.skipUnless(os.environ.get('XT_RELAY_TEST_BINARY'), 'set XT_RELAY_TEST_BINARY to a test build')
class RealPipelineTest(unittest.TestCase):
    def test_return_verify_publish_accept_and_cleanup_with_real_agent(self):
        with tempfile.TemporaryDirectory(prefix='xt-pipeline-integration-') as temporary:
            root = Path(temporary)
            with socket.socket() as listener:
                listener.bind(('127.0.0.1', 0))
                port = listener.getsockname()[1]
            binary = os.environ['XT_RELAY_TEST_BINARY']
            connection = dict(server=f'http://127.0.0.1:{port}', token=secrets.token_hex(24))
            worker_token = secrets.token_hex(24)
            server_config = root / 'server.json'
            p.save(server_config, dict(listen=f'127.0.0.1:{port}', data=str(root / 'data'), admin_token=connection['token'], workers=[dict(id='ephemeral-test', token=worker_token, platform='linux')]))
            work = root / 'worker'
            worker_config = root / 'worker.json'
            p.save(worker_config, dict(server=connection['server'], token=worker_token, id='ephemeral-test', work=str(work), recipes=dict(test=dict(commands=[[sys.executable, '{source}/build.py']], timeout_seconds=20))))
            relay = p.Relay(connection)
            log = (root / 'process.log').open('wb')
            server = subprocess.Popen([binary, 'server', '--config', str(server_config)], stdout=log, stderr=log)
            agent = None
            try:
                for _ in range(100):
                    try:
                        relay.json('jobs')
                        break
                    except OSError:
                        time.sleep(.05)
                agent = subprocess.Popen([binary, 'agent', '--config', str(worker_config)], stdout=log, stderr=log)
                source = root / 'source'
                source.mkdir()
                (source / 'build.py').write_text("import os\nfrom pathlib import Path\nPath(os.environ['XT_BUILD_OUTPUT'],'app.txt').write_text(Path('version.txt').read_text())\n")
                runs = root / 'runs'
                runs.mkdir()
                policy = dict(project='integration', platform='linux', arch='amd64', recipe='test', relay_binary=binary,
                              checks=[[sys.executable, '-c', "from pathlib import Path;assert Path(r'{output}/app.txt').read_text()=='{version}'"]],
                              publish=[dict(artifact='app.txt', destination=str(root / 'downloads/app-{version}.txt'))])
                jobs = []
                for version in ['1.0.0', '1.0.1']:
                    (source / 'version.txt').write_text(version)
                    run = p.execute(policy, source, version, runs, relay, wait_seconds=30)
                    state = json.loads((run / 'state.json').read_text())
                    job = relay.json('jobs/' + state['job'])
                    self.assertTrue(job.get('accepted', '').startswith('20'))
                    self.assertFalse(job.get('target'))
                    self.assertEqual((root / f'downloads/app-{version}.txt').read_text(), version)
                    jobs.append(job)
                for _ in range(100):
                    if not (work / jobs[0]['id']).exists():
                        break
                    time.sleep(.1)
                self.assertFalse((work / jobs[0]['id']).exists())
                self.assertTrue((work / jobs[1]['id']).exists())
                old = relay.json('jobs/' + jobs[0]['id'])
                self.assertTrue(old['pruned'])
                self.assertTrue(old['worker_cleaned'])
            finally:
                for process in [agent, server]:
                    if process:
                        process.terminate()
                        process.wait(timeout=10)
                log.close()


if __name__ == '__main__':
    unittest.main()
