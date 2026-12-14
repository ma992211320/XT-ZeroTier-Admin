import importlib.util
import json
import os
import sys
import time
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('agent', Path(__file__).resolve().parents[2] / 'app/modules/exit/agents/clashctl_agent.py')
agent = importlib.util.module_from_spec(spec)
spec.loader.exec_module(agent)


class AgentTest(unittest.TestCase):
    def test_output_arrives_before_exit(self):
        events = []
        start = time.monotonic()
        code, output = agent.run([sys.executable, '-u', '-c', 'import time; print("first",flush=True); time.sleep(.5); print("last",flush=True)'], on_output=lambda text: events.append((time.monotonic(), text)))
        self.assertEqual(code, 0)
        self.assertEqual(output, 'first\nlast\n')
        self.assertTrue(events)
        self.assertLess(events[0][0]-start, .45)
        self.assertNotIn('last',events[0][1])

    def test_incomplete_url_line_is_not_streamed(self):
        events=[]
        agent.run([sys.executable, '-u', '-c', 'import time; print("https://example.com/sub?token=",end="",flush=True); time.sleep(.25); print("secret",flush=True)'], on_output=lambda text: events.append(agent.redact(text)))
        self.assertTrue(events)
        self.assertFalse(any('token=' in text or 'secret' in text for text in events))

    def test_reporter_does_not_block_commands_on_network_failure(self):
        class Client:
            def sync(self, payload):
                raise OSError('offline')
            def close(self): pass
        reporter=agent.ProgressReporter(5,Client())
        reporter.start()
        reporter.update('下载 https://example.com/sub?token=secret\n')
        self.assertNotIn('secret',reporter.output)
        reporter.stop()
        self.assertFalse(reporter.thread.is_alive())

    def test_lost_claim_response_not_automatically_repeated(self):
        from unittest.mock import MagicMock
        connection=MagicMock()
        connection.getresponse.side_effect=OSError('lost response')
        client=agent.PanelClient('https://example.test',1,'key')
        with patch.object(agent.http.client,'HTTPSConnection',return_value=connection):
            with self.assertRaises(OSError): client.sync({})
        self.assertEqual(connection.request.call_count,1)
        self.assertIsNone(client.connection)

    def test_result_retried_after_restart_without_reexecuting(self):
        from unittest.mock import MagicMock
        task={'id':22,'action':'refresh','params':{}}
        client=MagicMock()
        client.sync.side_effect=[task,OSError('receipt interrupted')]
        with tempfile.TemporaryDirectory() as tmp, patch.object(agent,'PanelClient',return_value=client), patch.object(agent,'ProgressReporter'), patch.object(agent,'find_home',return_value=None), patch.object(agent.Clashctl,'execute',return_value=(True,'done')) as execute:
            with self.assertRaises(OSError): agent.main(directory=tmp)
            self.assertTrue((Path(tmp)/'clashctl-result.json').exists())
            client.sync.side_effect=None
            client.sync.return_value=None
            agent.main(directory=tmp)
            self.assertEqual(execute.call_count,1)
            self.assertFalse((Path(tmp)/'clashctl-result.json').exists())
            self.assertEqual(client.sync.call_args[0][0]['result']['id'],22)

    def test_no_install_no_side_effects(self):
        with patch.object(agent, 'run') as run:
            self.assertEqual(agent.Clashctl(None).snapshot()['installed'], False)
            self.assertFalse(agent.Clashctl(None).execute({'action': 'start'})[0])
            run.assert_not_called()

    def test_names_are_argv_never_shell(self):
        ctl = agent.Clashctl('/test')
        name = '香港 $(touch /tmp/must-not-exist) `id`'
        with patch.object(agent, 'run', return_value=(0, 'ok')) as run:
            self.assertTrue(ctl.execute({'action':'node','params':{'group':'Proxy','node':name}})[0])
            argv = run.call_args[0][0]
            self.assertEqual(argv[-2:], ['Proxy', name])
            self.assertNotIn(name, argv[4])
            for task in [{'action':'unknown'}, {'action':'node','params':{'group':'--help','node':'x'}},
                         {'action':'mode','params':{'mode':'global;id'}}, {'action':'sub-add','params':{'name':'p','url':'file:///etc/passwd'}}]:
                self.assertFalse(ctl.execute(task)[0])
            self.assertEqual(run.call_count, 1)

    def test_no_overwrite_installed(self):
        with patch.object(agent, 'run') as run:
            self.assertFalse(agent.Clashctl('/existing').execute({'action':'install'})[0])
            run.assert_not_called()

    def test_install_download_must_finish(self):
        with patch.object(agent, 'run', return_value=(1, 'network failure')) as run:
            self.assertFalse(agent.Clashctl(None).execute({'action':'install'})[0])
            self.assertEqual(run.call_count, 1)
            self.assertEqual(run.call_args[0][0][0], 'curl')

    def test_snapshot_stopped_does_not_start(self):
        ctl = agent.Clashctl('/test')
        def cmd(op, **kwargs):
            if op == 'running': return 1, ''
            self.fail('unexpected mutation: ' + op)
        with patch.object(ctl, 'metadata', return_value=['yq','runtime','mixin','profiles']), patch.object(ctl,'command',side_effect=cmd), patch.object(ctl,'yaml',side_effect=[{'use':'p','profiles':[{'name':'p'}]}, {'mode':'global'}]):
            state=ctl.snapshot()
            self.assertFalse(state['running'])
            self.assertEqual(state['mode'], 'global')

    def test_real_bridge_mode_persistence_and_rollback(self):
        # Real bash + bundled yq with isolated configs and a mocked service; no real server changes.
        yq = Path('/root/.clashctl/bin/yq')
        if not yq.exists(): self.skipTest('bundled yq unavailable')
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); (root/'scripts/cmd').mkdir(parents=True)
            (root/'mixin.yaml').write_text('mode: rule\n')
            (root/'runtime.yaml').write_text('mode: rule\n')
            (root/'scripts/cmd/clashctl.sh').write_text('''
BIN_YQ=%s
CLASH_CONFIG_MIXIN="$CLASHCTL_HOME/mixin.yaml"
service_is_active() { return 0; }
_merge_config_restart() {
  if [ "${FAIL_MODE:-}" = 1 ] && grep -q global "$CLASH_CONFIG_MIXIN"; then return 1; fi
  cp "$CLASH_CONFIG_MIXIN" "$CLASHCTL_HOME/runtime.yaml"
}
''' % str(yq))
            ctl=agent.Clashctl(tmp)
            self.assertTrue(ctl.execute({'action':'mode','params':{'mode':'direct'}})[0])
            self.assertIn('mode: direct', (root/'runtime.yaml').read_text())
            ctl.env['FAIL_MODE']='1'
            self.assertFalse(ctl.execute({'action':'mode','params':{'mode':'global'}})[0])
            self.assertIn('mode: direct', (root/'mixin.yaml').read_text())
            self.assertIn('mode: direct', (root/'runtime.yaml').read_text())

    def test_redaction(self):
        self.assertNotIn('token=secret', agent.redact('\x1b[31mhttps://example.com/s?token=secret\x1b[0m'))


if __name__ == '__main__': unittest.main()
