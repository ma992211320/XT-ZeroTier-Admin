"""Unit tests with all router writes and website traffic mocked; no real device touched."""
import base64
import importlib.util
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import types
import unittest
from unittest.mock import patch, Mock

ROOT = pathlib.Path(__file__).resolve().parents[2]
FEED = pathlib.Path(os.environ.get('KJROUTER_TEST_FEED', str(ROOT / 'downloads/router')))
SOURCE = ROOT / 'router-plugin/root/usr/lib/kjrouter/agent.py'
sys.path.insert(0, str(SOURCE.parent))
spec = importlib.util.spec_from_file_location('kjrouter_agent', SOURCE)
a = importlib.util.module_from_spec(spec)
spec.loader.exec_module(a)

class AgentTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        root = pathlib.Path(self.temp.name)
        self.paths = patch.multiple(a, HOME=root, CONF=root/'device.json', STATE=root/'state.json', RUNTIME=root/'runtime', ZT_HOME=root/'zt', LISTS=root/'route-lists.json', PUBLIC_KEY=ROOT/'router-plugin/root/etc/kjrouter/release-public.pem')
        self.paths.start()
    def tearDown(self):
        self.paths.stop()
        self.temp.cleanup()
    def test_config_and_secret_permissions(self):
        for cfg in [{'mode': 'reboot', 'networks': []}, {'mode': 'main', 'networks': ['123;reboot']}, {'mode': 'main', 'networks': 'network'}]:
            with self.assertRaises(a.AgentError): a.valid_config(cfg)
        a.store(a.CONF, {'token': 'a'*64})
        self.assertEqual(a.CONF.stat().st_mode & 0o777, 0o600)
        self.assertEqual(a.valid_config({'mode':'bypass','networks':['1'*16,'1'*16]})['networks'],['1'*16])

    def test_status_snapshot_is_lightweight_and_never_exposes_credentials(self):
        from device_status import read_status
        root = pathlib.Path(self.temp.name)
        a.store(root / 'device.json', {'token': 'sensitive-token', 'address': 'abcdef1234', 'name': 'test router'})
        a.store(root / 'state.json', {'config': {'networks': ['1' * 16]}, 'message': 'connected'})
        a.store(root / 'board.json', {'model': 'test board'})
        status = read_status(home=root, runtime=root)
        self.assertTrue(status['logged_in'])
        self.assertEqual(status['model'], 'test board')
        self.assertEqual(status['address'], 'abcdef1234')
        self.assertEqual(status['config']['networks'], ['1' * 16])
        self.assertNotIn('sensitive-token', json.dumps(status))
        rpc = ROOT / 'router-plugin/root/usr/libexec/rpcd/kjrouter'
        child = """import sys,runpy,pathlib
sys.path.insert(0,sys.argv[1])
import device_status
read=device_status.read_status
root=pathlib.Path(sys.argv[3])
device_status.read_status=lambda:read(home=root,runtime=root)
script=sys.argv[2]
sys.argv=[script,'call','status']
runpy.run_path(script,run_name='__main__')
assert 'agent' not in sys.modules
assert 'ssl' not in sys.modules
assert 'tarfile' not in sys.modules
assert 'concurrent.futures.thread' not in sys.modules
"""
        result = subprocess.run([sys.executable, '-c', child, str(SOURCE.parent), str(rpc), str(root)], check=True, capture_output=True, text=True)
        self.assertEqual(json.loads(result.stdout)['data'], status)

    def test_board_info_is_cached_only_after_success(self):
        board = {'model': 'AX1800', 'board_name': 'jdcloud', 'release': {'target': 'ipq60xx/generic', 'description': 'QWRT R24.5.1'}}
        with patch.object(a, 'command', side_effect=[a.AgentError('not ready'), json.dumps(board)]) as command:
            self.assertEqual(a.board_info()['model'], '')
            self.assertEqual(a.board_info()['model'], 'AX1800')
            self.assertEqual(a.board_info()['architecture'], 'ipq60xx/generic')
        self.assertEqual(command.call_count, 2)

    def test_tls_trust_store_shared_by_threads_and_keeps_certificate_checks(self):
        from concurrent.futures import ThreadPoolExecutor
        original = a.ssl.create_default_context
        with patch.object(a, '_TLS_CONTEXT', None), patch.object(a.ssl, 'create_default_context', wraps=original) as create:
            with ThreadPoolExecutor(max_workers=4) as pool:
                contexts = list(pool.map(lambda _: a.tls_context(), range(16)))
            self.assertTrue(all(context is contexts[0] for context in contexts))
            self.assertTrue(contexts[0].check_hostname)
            self.assertEqual(contexts[0].verify_mode, a.ssl.CERT_REQUIRED)
            create.assert_called_once()

    def test_hash_is_streamed_instead_of_loading_whole_package(self):
        payload = b'test package' * 20000
        target = pathlib.Path(self.temp.name) / 'package'
        target.write_bytes(payload)
        with patch.object(pathlib.Path, 'read_bytes', side_effect=AssertionError('whole-file read')):
            self.assertEqual(a.file_sha256(target), a.hashlib.sha256(payload).hexdigest())

    def test_large_console_upload_streams_identical_json_with_fixed_content_length(self):
        payload = {'id': '1' * 32, 'response': {'status': 200, 'body': base64.b64encode(b'x' * 1048576).decode(),
                   'cookies': ['session=test; Path=/'], 'content_type': 'text/plain; charset=utf-8', 'location': '/含空格?quote="'}}
        data, length = a.request_body('relayResult', payload)
        self.assertFalse(isinstance(data, bytes))
        chunks = list(data)
        self.assertLessEqual(max(map(len, chunks)), 65536)
        self.assertEqual(json.loads(b''.join(chunks)), payload)
        self.assertEqual(sum(map(len, chunks)), length)
        # Exercise http.client's real iterable-body wire encoding, without any network socket.
        conn = a.http.client.HTTPConnection('127.0.0.1')
        sent = []
        conn.sock = Mock()
        conn.sock.sendall.side_effect = sent.append
        data, length = a.request_body('relayResult', payload)
        conn.request('POST', '/api/router/relayResult', body=data,
                     headers={'Content-Length': str(length), 'Content-Type': 'application/json'})
        headers, body = b''.join(sent).split(b'\r\n\r\n', 1)
        self.assertNotIn(b'Transfer-Encoding', headers)
        self.assertIn(('Content-Length: ' + str(length)).encode(), headers)
        self.assertEqual(len(body), length)
        self.assertEqual(json.loads(body), payload)
        for malformed in ('a' * 65536 + '"', '非ASCII' * 20000):
            unsafe = {'id': 'x', 'response': {'body': malformed}}
            raw, _ = a.request_body('relayResult', unsafe)
            self.assertIsInstance(raw, bytes)
            self.assertEqual(json.loads(raw), unsafe)
    def test_no_shell_or_password_arguments(self):
        with patch.object(a.subprocess, 'run') as run:
            run.return_value = subprocess.CompletedProcess([],0,'OK','')
            a.command(['uci','set','network.test.description=$(touch /tmp/nope)'])
            self.assertNotIn('shell',run.call_args.kwargs)
            self.assertEqual(run.call_args.args[0][2],'network.test.description=$(touch /tmp/nope)')
        with patch.object(a, 'zt',return_value={'address':'abcdef1234'}),patch.object(a,'api',return_value={'token':'a'*64,'router_id':1}),patch.object(a,'sync',return_value={}):
            a.dispatch('login',{'email':'test@example.test','password':'NeverStoreThis','name':'test'})
        self.assertNotIn('NeverStoreThis', a.CONF.read_text())
    def test_sync_only_selected_networks(self):
        a.store(a.CONF, {'token':'a'*64,'address':'abcdef1234'})
        calls=[]
        def zt(*args):
            calls.append(args)
            if args[0]=='info': return {'address':'abcdef1234'}
            if args[0]=='listmoons': return []
            if args[0]=='listnetworks': return [{'id':'1'*16,'status':'OK','portDeviceName':'ztabc123','assignedAddresses':['10.33.0.2/24']},{'id':'2'*16,'status':'OK','assignedAddresses':[]}]
            return ''
        def api(action,payload=None,token=None):
            if action=='heartbeat': return {'config':{'mode':'main','networks':['1'*16]},'config_rev':3,'update_requested':0,'networks':[]}
            return {}
        with patch.object(a,'zt',side_effect=zt),patch.object(a,'api',side_effect=api),patch.object(a,'board_info',return_value={}),patch.object(a,'conflict_plan',side_effect=lambda networks,preferred: (networks,{})),patch.object(a,'retire_legacy_interfaces'),patch.object(a,'kernel_ipv4'),patch.object(a,'forwarding') as forwarding:
            a.sync()
            self.assertIn(('leave','2'*16),calls)
            self.assertIn(('set','1'*16,'allowDefault=0'),calls)
            self.assertEqual(forwarding.call_args.args[0][0]['id'],'1'*16)
            self.assertEqual(a.load(a.STATE)['applied_rev'],3)
    def test_moon_orbit_deduplicates_shared_network_prefix(self):
        calls=[]
        def zt(*args):
            calls.append(args)
            return [] if args[0]=='listmoons' else ''
        networks=['111111111144e6a9','1111111111000001']
        with patch.object(a,'zt',side_effect=zt):
            a.ensure_moon_orbits(networks)
            a.ensure_moon_orbits(networks)
        self.assertEqual([call for call in calls if call[0]=='orbit'],[('orbit','1111111111','1111111111')])
        self.assertEqual(a.load(a.STATE)['moon_orbits_requested'],['1111111111'])
    def test_moon_orbit_preserves_existing_moon(self):
        calls=[]
        def zt(*args):
            calls.append(args)
            return [{'id':'0000001111111111'}] if args[0]=='listmoons' else ''
        with patch.object(a,'zt',side_effect=zt):
            a.ensure_moon_orbits(['111111111144e6a9'])
        self.assertFalse(any(call[0]=='orbit' for call in calls))
    def test_remote_diagnostic_reports_moon_firewall_and_target_route(self):
        network={'id':'111111111144e6a9','status':'OK','portDeviceName':'ztyf74j7nw','assignedAddresses':['192.168.43.13/24']}
        a.store(a.STATE,{'config':{'networks':[network['id']]},'active_networks':[network['id']],
                         'network_diagnostics':{network['id']:{'state':'active'}}})
        def zt(*args):
            if args[0]=='info':return {'online':True,'address':'aabbcc0008'}
            if args[0]=='listnetworks':return [network]
            if args[0]=='listmoons':return [{'id':'1111111111'}]
            raise AssertionError(args)
        values={'firewall.kjr_zone.device':'ztyf74j7nw','firewall.kjr_forward.src':'lan',
                'firewall.kjr_forward.dest':'kjrouter','firewall.kjr_inbound.src':'kjrouter',
                'firewall.kjr_inbound.dest':'lan','firewall.kjr_ping.src':'kjrouter',
                'firewall.kjr_ping.target':'ACCEPT',
                'firewall.kjr_web.src':'kjrouter','firewall.kjr_web.proto':'tcp',
                'firewall.kjr_web.dest_port':'80 443','firewall.kjr_web.family':'ipv4',
                'firewall.kjr_web.target':'ACCEPT'}
        def command(args,**kwargs):
            if args[:3]==['uci','-q','get']:return values.get(args[3],'')
            if args[:4]==['ip','-4','route','get']:return '192.168.44.125 via 192.168.43.128 dev ztyf74j7nw'
            raise AssertionError(args)
        with patch.object(a,'zt',side_effect=zt),patch.object(a,'command',side_effect=command),patch.object(a.subprocess,'run',return_value=subprocess.CompletedProcess([],0,'','')) as ping:
            response=a.relay({'kind':'diagnostic','target_ip':'192.168.44.125'})
            report=json.loads(base64.b64decode(response['body']))
            self.assertEqual(response['status'],200)
            self.assertEqual(report['expected_moons'],['1111111111'])
            self.assertEqual(report['joined_moons'],['1111111111'])
            self.assertTrue(all(report['firewall'].values()))
            self.assertTrue(report['target']['ping_ok'])
            self.assertIn('192.168.43.128',report['target']['route'])
            ping.assert_called_once()
            self.assertEqual(ping.call_args.args[0],['ping','-c','2','-W','2','192.168.44.125'])
            denied=a.relay({'kind':'diagnostic','target_ip':'8.8.8.8'})
            self.assertEqual(denied['status'],503)
    def test_overlap_removes_forwarding(self):
        networks=[{'id':'1'*16,'assignedAddresses':['192.168.1.2/24']}]
        with patch.object(a,'command',return_value=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.1.1','prefixlen':24}]}])):
            with self.assertRaises(a.AgentError): a.check_conflicts(networks)
        with patch.object(a,'command',return_value='[]'):
            with self.assertRaises(a.AgentError): a.check_conflicts([{'id':'1'*16,'assignedAddresses':['10.0.0.2/24']},{'id':'2'*16,'assignedAddresses':['10.0.0.3/24']}])
    def test_lan_export_route_via_self_is_not_a_conflict(self):
        local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.8.1','prefixlen':24}]}])
        networks=[{'id':'1'*16,'assignedAddresses':['192.168.43.13/24'],'routes':[{'target':'192.168.8.0/24','via':'192.168.43.13'}]},
                  {'id':'2'*16,'assignedAddresses':['192.168.42.13/24'],'routes':[]}]
        with patch.object(a,'command',return_value=local):
            allowed,blocked=a.conflict_plan(networks)
        self.assertEqual(len(allowed),2)
        self.assertFalse(blocked)
        self.assertFalse(any(str(p['net'])=='192.168.8.0/24' for p in a.managed_prefixes(networks[0])))
    def test_only_conflicting_address_network_is_paused_and_recovers(self):
        local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.8.1','prefixlen':24}]}])
        networks=[{'id':'1'*16,'assignedAddresses':['192.168.8.13/24'],'routes':[]},
                  {'id':'2'*16,'assignedAddresses':['192.168.42.13/24'],'routes':[]}]
        with patch.object(a,'command',return_value=local):
            allowed,blocked=a.conflict_plan(networks)
            self.assertEqual([n['id'] for n in allowed],['2'*16])
            self.assertEqual(blocked['1'*16]['source'],'assigned_address')
            self.assertEqual(blocked['1'*16]['local_interface'],'br-lan')
            self.assertIn('192.168.8.0/24',blocked['1'*16]['reason'])
            networks[0]['assignedAddresses']=['192.168.43.13/24']
            allowed,blocked=a.conflict_plan(networks,['2'*16])
            self.assertEqual(len(allowed),2)
            self.assertFalse(blocked)
    def test_broader_managed_route_preserves_specific_lan(self):
        local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.8.1','prefixlen':24}]}])
        with patch.object(a,'command',return_value=local):
            allowed,blocked=a.conflict_plan([{'id':'1'*16,'assignedAddresses':['10.20.0.2/24'],'routes':[{'target':'192.168.0.0/16','via':'10.20.0.1'}]}])
        self.assertEqual(len(allowed),1)
        self.assertFalse(blocked)
    def test_migration_never_reloads_all_networks(self):
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            return 'network.kjr_1111111111111111=interface' if args==['uci','show','network'] else ''
        with patch.object(a,'command',side_effect=command):a.retire_legacy_interfaces()
        self.assertIn(['ifdown','kjr_1111111111111111'],calls)
        self.assertNotIn(['/etc/init.d/network','reload'],calls)
    def test_firewall_is_plugin_scoped(self):
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            if args==['uci','show','network']: return "network.lan=interface\nnetwork.kjr_2222222222222222=interface"
            return ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4'):
            a.forwarding([{'id':'1'*16,'portDeviceName':'ztabc123'}])
        self.assertIn(['uci','set','firewall.kjr_zone.masq=1'],calls)
        self.assertIn(['uci','set','firewall.kjr_forward.src=lan'],calls)
        self.assertIn(['uci','set','firewall.kjr_forward.dest=kjrouter'],calls)
        self.assertIn(['uci','set','firewall.kjr_inbound=forwarding'],calls)
        self.assertIn(['uci','set','firewall.kjr_inbound.src=kjrouter'],calls)
        self.assertIn(['uci','set','firewall.kjr_inbound.dest=lan'],calls)
        for setting in ('src=kjrouter','proto=icmp','icmp_type=echo-request','family=ipv4','target=ACCEPT'):
            self.assertIn(['uci','set','firewall.kjr_ping.'+setting],calls)
        for setting in ('src=kjrouter','proto=tcp','dest_port=80 443','family=ipv4','target=ACCEPT'):
            self.assertIn(['uci','set','firewall.kjr_web.'+setting],calls)
        self.assertIn(['uci','set','firewall.kjr_zone.input=REJECT'],calls)
        self.assertFalse(any(args[:2]==['uci','set'] and 'kjr_ping.dest=' in args[-1] for args in calls))
        self.assertFalse(any(args[:2]==['uci','set'] and 'kjr_web.dest=' in args[-1] for args in calls))
        self.assertFalse(any(args[:2]==['uci','delete'] and 'lan' in args[-1] for args in calls))
        self.assertFalse(any('dhcp' in ' '.join(args) or 'sysupgrade' in ' '.join(args) for args in calls))
    def test_repairs_missing_kernel_address_and_route(self):
        addresses=[]
        routes=[]
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            if args[:5]==['ip','-j','-4','address','show']:
                return json.dumps([{'addr_info':list(addresses)}])
            if args[:5]==['ip','-j','-4','route','show']:
                return json.dumps(routes)
            if args[:4]==['ip','-4','address','replace']:
                ip,prefix=args[4].split('/')
                addresses.append({'local':ip,'prefixlen':int(prefix)})
            if args[:4]==['ip','-4','route','replace']:
                routes.append({'dst':args[4],'dev':args[6]})
            return ''
        network={'id':'111111111144e6a9','portDeviceName':'ztyf74j7nw','assignedAddresses':['192.168.43.13/24'],'routes':[{'target':'192.168.43.0/24','via':None}]}
        with patch.object(a,'command',side_effect=command):
            a.kernel_ipv4(network)
        self.assertIn(['ip','-4','address','replace','192.168.43.13/24','dev','ztyf74j7nw'],calls)
        self.assertIn(['ip','-4','route','replace','192.168.43.0/24','dev','ztyf74j7nw','src','192.168.43.13'],calls)
    def test_unchanged_config_still_checks_kernel(self):
        signature=json.dumps({'device_binding':4,'devices':['ztabc123']},sort_keys=True)
        a.store(a.STATE,{'forwarding_signature':signature})
        def command(args,**kwargs):
            return 'ztabc123' if args==['uci','-q','get','firewall.kjr_zone.device'] else ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4') as kernel:
            a.forwarding([{'portDeviceName':'ztabc123'}])
            kernel.assert_called_once()
    def test_existing_firewall_migrates_ping_and_disconnect_removes_it(self):
        a.store(a.STATE,{'forwarding_signature':json.dumps({'device_binding':2,'devices':['ztabc123']},sort_keys=True)})
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            return 'ztabc123' if args==['uci','-q','get','firewall.kjr_zone.device'] else ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4'):
            a.forwarding([{'portDeviceName':'ztabc123'}])
            self.assertIn(['uci','set','firewall.kjr_ping=rule'],calls)
            calls.clear()
            a.forwarding([])
        self.assertIn(['uci','-q','delete','firewall.kjr_ping'],calls)
        self.assertIn(['uci','-q','delete','firewall.kjr_web'],calls)
        self.assertNotIn(['uci','set','firewall.kjr_ping=rule'],calls)
        self.assertNotIn(['uci','set','firewall.kjr_web=rule'],calls)
        self.assertIn(['uci','-q','delete','firewall.kjr_inbound'],calls)
        self.assertNotIn(['uci','set','firewall.kjr_inbound=forwarding'],calls)
    def test_101_migration_and_deleted_inbound_forwarding_repaired(self):
        old=json.dumps({'device_binding':3,'devices':['ztabc123']},sort_keys=True)
        a.store(a.STATE,{'forwarding_signature':old})
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            return 'ztabc123' if args==['uci','-q','get','firewall.kjr_zone.device'] else ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4'):
            a.forwarding([{'portDeviceName':'ztabc123'}])
            self.assertIn(['uci','set','firewall.kjr_inbound.dest=lan'],calls)
            self.assertNotEqual(a.load(a.STATE)['forwarding_signature'],old)
            calls.clear()
            # State now matches the current version, but a missing forwarding section
            # must still trigger repair rather than the unchanged-config exit.
            a.forwarding([{'portDeviceName':'ztabc123'}])
            self.assertIn(['uci','set','firewall.kjr_inbound=forwarding'],calls)
    def test_missing_ping_rule_is_repaired_even_when_signature_matches(self):
        signature=json.dumps({'device_binding':6,'devices':['ztabc123']},sort_keys=True)
        a.store(a.STATE,{'forwarding_signature':signature})
        values={'firewall.kjr_zone.device':'ztabc123',
                'firewall.kjr_zone.input':'REJECT','firewall.kjr_zone.output':'ACCEPT',
                'firewall.kjr_zone.forward':'REJECT','firewall.kjr_zone.masq':'1',
                'firewall.kjr_zone.mtu_fix':'1','firewall.kjr_zone.family':'ipv4',
                'firewall.kjr_forward.src':'lan','firewall.kjr_forward.dest':'kjrouter',
                'firewall.kjr_inbound.src':'kjrouter','firewall.kjr_inbound.dest':'lan'}
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            return '\n'.join(k+'='+repr(v) for k,v in values.items()) if args==['uci','show','firewall'] else values.get(args[3],'') if args[:3]==['uci','-q','get'] else ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4'):
            a.forwarding([{'portDeviceName':'ztabc123'}])
            self.assertIn(['uci','set','firewall.kjr_ping=rule'],calls)
            self.assertIn(['uci','commit','firewall'],calls)
            for key,value in {'src':'kjrouter','proto':'icmp','icmp_type':'echo-request',
                              'family':'ipv4','target':'ACCEPT'}.items():
                values['firewall.kjr_ping.'+key]=value
            for key,value in {'src':'kjrouter','proto':'tcp','dest_port':'80 443',
                              'family':'ipv4','target':'ACCEPT'}.items():
                values['firewall.kjr_web.'+key]=value
            calls.clear()
            a.forwarding([{'portDeviceName':'ztabc123'}])
            self.assertNotIn(['uci','commit','firewall'],calls)
            self.assertEqual(calls.count(['uci','show','firewall']), 1)
            self.assertFalse(any(call[:3] == ['uci', '-q', 'get'] for call in calls))
        # The first call repaired the missing rule before the healthy repeat.
        self.assertEqual(a.load(a.STATE)['forwarding_signature'],signature)
    def test_missing_luci_rule_is_repaired_even_when_signature_matches(self):
        signature=json.dumps({'device_binding':6,'devices':['ztabc123']},sort_keys=True)
        a.store(a.STATE,{'forwarding_signature':signature})
        values={'firewall.kjr_zone.device':'ztabc123',
                'firewall.kjr_zone.input':'REJECT','firewall.kjr_zone.output':'ACCEPT',
                'firewall.kjr_zone.forward':'REJECT','firewall.kjr_zone.masq':'1',
                'firewall.kjr_zone.mtu_fix':'1','firewall.kjr_zone.family':'ipv4',
                'firewall.kjr_forward.src':'lan','firewall.kjr_forward.dest':'kjrouter',
                'firewall.kjr_inbound.src':'kjrouter','firewall.kjr_inbound.dest':'lan',
                'firewall.kjr_ping.src':'kjrouter','firewall.kjr_ping.proto':'icmp',
                'firewall.kjr_ping.icmp_type':'echo-request',
                'firewall.kjr_ping.family':'ipv4','firewall.kjr_ping.target':'ACCEPT'}
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            return '\n'.join(k+'='+repr(v) for k,v in values.items()) if args==['uci','show','firewall'] else values.get(args[3],'') if args[:3]==['uci','-q','get'] else ''
        with patch.object(a,'command',side_effect=command),patch.object(a,'kernel_ipv4'):
            a.forwarding([{'portDeviceName':'ztabc123'}])
        self.assertIn(['uci','set','firewall.kjr_web=rule'],calls)
        self.assertIn(['uci','set','firewall.kjr_web.dest_port=80 443'],calls)
        self.assertIn(['uci','commit','firewall'],calls)
    def test_local_console_paths_and_host_lock(self):
        invalid=['http://evil.test/cgi-bin/luci/','//evil.test/cgi-bin/luci/','/cgi-bin/luci/../../etc/passwd','/cgi-bin/luci/%252e%252e/etc/passwd','/etc/passwd']
        for path in invalid:
            with self.assertRaises(a.AgentError): a.relay({'method':'GET','path':path,'body':''})
        with patch.object(a.http.client,'HTTPConnection') as connection:
            response=connection.return_value.getresponse.return_value
            response.read.return_value=b'<html>LuCI</html>';response.status=200
            response.getheader.side_effect=lambda k,d='': 'text/html' if k=='Content-Type' else d
            response.getheaders.return_value=[]
            r=a.relay({'method':'GET','path':'/cgi-bin/luci/','body':''})
            connection.assert_called_once_with('127.0.0.1',80,timeout=15)
            self.assertEqual(base64.b64decode(r['body']),b'<html>LuCI</html>')
    def test_failed_update_is_acknowledged_and_not_retried(self):
        a.store(a.CONF, {'token': 'a'*64, 'update_ack': 3})
        calls = []
        def failing():
            calls.append(1)
            raise a.AgentError('升级未完成：x')
        reply = {'update_requested': 4}
        with patch.object(a, 'update', side_effect=failing):
            conf = a.load(a.CONF)
            for _ in range(2):
                try:
                    if int(reply.get('update_requested', 0)) > int(a.load(a.CONF).get('update_ack', 0)):
                        c = a.load(a.CONF); c['update_ack'] = reply['update_requested']; a.store(a.CONF, c); a.update()
                except a.AgentError:
                    pass
        self.assertEqual(len(calls), 1)
        self.assertEqual(a.load(a.CONF)['update_ack'], 4)
        source = SOURCE.read_text()
        self.assertLess(source.index("conf['update_ack'] = reply['update_requested']"), source.index("        update()\n    return status()"))
    def test_opkg_install_reinstalls_without_feed_lists_and_reports_errors(self):
        seen = []
        def run(args, **kw):
            seen.append(args)
            return subprocess.CompletedProcess(args, 0, '', '')
        with patch.object(a.subprocess, 'run', side_effect=run):
            self.assertEqual(a.opkg_install('/tmp/p.ipk', {}), '')
        self.assertIn('--force-reinstall', seen[0]); self.assertIn('-l', seen[0])
        seen.clear()
        def old_opkg(args, **kw):
            seen.append(args)
            if '-l' in args: return subprocess.CompletedProcess(args, 255, '', 'opkg: unrecognized option -l\nUsage: opkg')
            return subprocess.CompletedProcess(args, 0, '', '')
        with patch.object(a.subprocess, 'run', side_effect=old_opkg):
            self.assertEqual(a.opkg_install('/tmp/p.ipk', {}), '')
        self.assertEqual(len(seen), 2); self.assertNotIn('-l', seen[1])
        with patch.object(a.subprocess, 'run', return_value=subprocess.CompletedProcess([], 255, '', 'Collected errors:\n * check_data_file_clashes: x')):
            self.assertIn('check_data_file_clashes', a.opkg_install('/tmp/p.ipk', {}))
    def test_upgrade_refuses_low_or_unknown_memory_without_system_writes(self):
        for memory in ({'MemAvailable': 49151}, {}):
            with patch.object(a, 'meminfo', return_value=memory), patch.object(a.pathlib.Path, 'write_text') as write:
                with self.assertRaises(a.AgentError):
                    a.check_update_memory()
                write.assert_not_called()
        with patch.object(a, 'meminfo', return_value={'MemAvailable': 65536}):
            a.check_update_memory()
        self.assertNotIn('panic_on_oom', SOURCE.read_text())
    def test_upgrade_defers_during_relay_or_terminal_use_and_releases_lock(self):
        raw = (FEED / 'manifest.json').read_bytes()
        package = {'manifest': base64.b64encode(raw).decode(),
                   'signature': base64.b64encode((FEED / 'manifest.json.sig').read_bytes()).decode()}
        for busy in ('relay', 'terminal', 'device_process', 'memory'):
            with self.subTest(busy=busy):
                module = types.SimpleNamespace(CHANNELS={'x': object()} if busy == 'terminal' else {})
                lock = a.threading.Lock()
                if busy == 'relay': lock.acquire()
                process_lock = a.relay_lock_file()
                if busy == 'device_process': a.fcntl.flock(process_lock, a.fcntl.LOCK_EX)
                with patch.dict(a.sys.modules, {'websocket_relay': module}), patch.object(a, 'RELAY_LOCK', lock), patch.object(a, 'RELAY_WAIT_SECONDS', 0.05), patch.object(a, 'VERSION', '0.0.0'), patch.object(a, 'api', return_value=package), patch.object(a, 'board_info', return_value={'architecture': 'ipq60xx/generic', 'firmware': 'QWRT R24.5.1'}), patch.object(a, 'command', return_value=''), patch.object(a.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0)), patch.object(a.shutil, 'disk_usage', return_value=types.SimpleNamespace(free=100000000)), patch.object(a, 'meminfo', return_value={'MemAvailable': 1000}), patch.object(a, 'download') as download:
                    with self.assertRaises(a.AgentError): a.update()
                    download.assert_not_called()
                self.assertEqual(lock.locked(), busy == 'relay')
                if busy == 'device_process':
                    # A failed updater must not release the daemon's separate file description.
                    with a.relay_lock_file() as probe:
                        with self.assertRaises(BlockingIOError): a.fcntl.flock(probe, a.fcntl.LOCK_EX | a.fcntl.LOCK_NB)
                process_lock.close()
    def test_upgrade_waits_for_the_gap_between_relay_polls(self):
        raw = (FEED / 'manifest.json').read_bytes()
        package = {'manifest': base64.b64encode(raw).decode(),
                   'signature': base64.b64encode((FEED / 'manifest.json.sig').read_bytes()).decode()}
        lock = a.threading.Lock()
        lock.acquire()
        a.threading.Timer(0.2, lock.release).start()
        with patch.dict(a.sys.modules, {'websocket_relay': types.SimpleNamespace(CHANNELS={})}), patch.object(a, 'RELAY_LOCK', lock), patch.object(a, 'RELAY_WAIT_SECONDS', 5), patch.object(a, 'VERSION', '0.0.0'), patch.object(a, 'api', return_value=package), patch.object(a, 'board_info', return_value={'architecture': 'ipq60xx/generic', 'firmware': 'QWRT R24.5.1'}), patch.object(a, 'command', return_value=''), patch.object(a.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0)), patch.object(a.shutil, 'disk_usage', return_value=types.SimpleNamespace(free=100000000)), patch.object(a, 'meminfo', return_value={'MemAvailable': 1000}), patch.object(a, 'download') as download:
            # Got past the relay lock once the poll paused; stopped only by the (patched) low memory
            with self.assertRaises(a.AgentError) as raised: a.update()
            download.assert_not_called()
        self.assertIn('内存', str(raised.exception))
        self.assertFalse(lock.locked())
    def test_upgrade_pauses_the_relay_before_taking_its_lock(self):
        # On a slow network one poll holds the lock longer than any short wait and re-takes it at once,
        # so the updater must stop the relay first instead of hoping for a gap.
        raw = (FEED / 'manifest.json').read_bytes()
        package = {'manifest': base64.b64encode(raw).decode(),
                   'signature': base64.b64encode((FEED / 'manifest.json.sig').read_bytes()).decode()}
        inner, seen = a.threading.Lock(), []
        class Lock:
            def acquire(self, timeout=-1):
                seen.append(a.RELAY_PAUSE.is_set())
                return inner.acquire(timeout=timeout)
            def release(self):
                inner.release()
        with patch.dict(a.sys.modules, {'websocket_relay': types.SimpleNamespace(CHANNELS={})}), patch.object(a, 'RELAY_LOCK', Lock()), patch.object(a, 'VERSION', '0.0.0'), patch.object(a, 'api', return_value=package), patch.object(a, 'board_info', return_value={'architecture': 'ipq60xx/generic', 'firmware': 'QWRT R24.5.1'}), patch.object(a, 'command', return_value=''), patch.object(a.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0)), patch.object(a.shutil, 'disk_usage', return_value=types.SimpleNamespace(free=100000000)), patch.object(a, 'meminfo', return_value={'MemAvailable': 1000}), patch.object(a, 'download'):
            with self.assertRaises(a.AgentError) as raised: a.update()
        self.assertIn('内存', str(raised.exception))  # got the lock; stopped only by the patched low memory
        self.assertEqual(seen, [True])
        self.assertFalse(a.RELAY_PAUSE.is_set())
        self.assertFalse(inner.locked())
        self.assertGreaterEqual(a.RELAY_WAIT_SECONDS, 45)  # a 10 s long-poll plus a 25 s direct timeout
    def test_update_rollback_never_restores_credentials(self):
        self.assertIn('if original == CONF:', SOURCE.read_text())
    def test_signed_release_and_tamper_rejection(self):
        raw=(FEED/'manifest.json').read_bytes()
        sig=(FEED/'manifest.json.sig').read_bytes()
        package={'manifest':base64.b64encode(raw).decode(),'signature':base64.b64encode(sig).decode()}
        with patch.object(a,'VERSION',json.loads(raw)['version']),patch.object(a,'api',return_value=package),patch.object(a,'board_info',return_value={'architecture':'ipq60xx/generic','firmware':'QWRT R24.5.1'}):
            self.assertIn('最新正式版',a.update()['message'])
        package['manifest']=base64.b64encode(raw + b' ').decode()
        with patch.object(a,'api',return_value=package),patch.object(a,'download') as download:
            with self.assertRaises(a.AgentError): a.update()
            download.assert_not_called()
    def test_relay_requests_run_concurrently(self):
        import threading
        from concurrent.futures import ThreadPoolExecutor
        active=0
        peak=0
        barrier=threading.Barrier(4,timeout=3)
        lock=threading.Lock()
        results=[]
        def relay(request):
            nonlocal active,peak
            with lock:
                active+=1
                peak=max(peak,active)
            barrier.wait()
            with lock:
                active-=1
            return {'status':200,'body':''}
        def api(action,payload=None,token=None):
            with lock: results.append(payload['id'])
            return {}
        with patch.object(a,'relay',side_effect=relay),patch.object(a,'api',side_effect=api),ThreadPoolExecutor(max_workers=4) as executor:
            a.relay_batch([{'id':str(i),'request':{}} for i in range(4)],executor)
        self.assertEqual(peak,4)
        self.assertEqual(sorted(results),['0','1','2','3'])
    def test_suspend_only_owns_its_zerotier_device(self):
        calls=[]
        with patch.object(a,'zt') as zt,patch.object(a,'command',side_effect=lambda args,**kwargs:calls.append(args) or ''):
            a.suspend_network({'id':'1'*16,'portDeviceName':'ztabc123'})
            zt.assert_called_once_with('set','1'*16,'allowManaged=0')
        self.assertEqual(calls,[['ip','-4','route','flush','dev','ztabc123'],['ip','-4','address','flush','dev','ztabc123']])
        with self.assertRaises(a.AgentError):a.suspend_network({'id':'1'*16,'portDeviceName':'br-lan'})
    def test_sync_keeps_healthy_network_while_pausing_other(self):
        a.store(a.CONF,{'token':'a'*64,'address':'abcdef1234'})
        a.store(a.STATE,{'active_networks':['2'*16]})
        bad={'id':'1'*16,'status':'OK','portDeviceName':'ztbad123','assignedAddresses':['192.168.8.13/24'],'routes':[]}
        good={'id':'2'*16,'status':'OK','portDeviceName':'ztgood123','assignedAddresses':['192.168.42.13/24'],'routes':[]}
        def zt(*args):
            if args[0]=='info':return {'address':'abcdef1234'}
            if args[0]=='listmoons':return []
            if args[0]=='listnetworks':return [bad,good]
            return ''
        def api(action,payload=None,token=None):
            if action=='heartbeat':return {'config':{'mode':'main','networks':['1'*16,'2'*16]},'config_rev':4,'update_requested':0,'networks':[]}
            return {}
        local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.8.1','prefixlen':24}]}])
        with patch.object(a,'zt',side_effect=zt),patch.object(a,'api',side_effect=api),patch.object(a,'board_info',return_value={}),patch.object(a,'command',return_value=local),patch.object(a,'retire_legacy_interfaces'),patch.object(a,'kernel_ipv4'),patch.object(a,'suspend_network') as suspend,patch.object(a,'forwarding') as forward:
            a.sync()
            self.assertEqual([n['id'] for n in forward.call_args.args[0]],['2'*16])
            suspend.assert_called_once_with(bad)
            self.assertEqual(a.load(a.STATE)['network_diagnostics']['1'*16]['state'],'paused')
            bad['assignedAddresses']=['192.168.43.13/24']
            suspend.reset_mock()
            a.sync()
            self.assertEqual(set(n['id'] for n in forward.call_args.args[0]),{'1'*16,'2'*16})
            suspend.assert_not_called()
            self.assertEqual(a.load(a.STATE)['network_diagnostics']['1'*16]['state'],'active')
    def test_reported_team_network_only_ignores_lan_route(self):
        local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'192.168.8.1','prefixlen':24}]}])
        first={'id':'111111111144e6a9','assignedAddresses':['192.168.43.13/24'],'routes':[{'target':'192.168.43.0/24','via':None}]}
        team={'id':'1111111111000001','assignedAddresses':['192.168.42.13/24'],'routes':[{'target':'192.168.42.0/24','via':None},{'target':'192.168.44.0/24','via':'192.168.42.151'},{'target':'192.168.8.0/24','via':'192.168.42.170'},{'target':'192.168.9.0/24','via':'192.168.42.209'}]}
        with patch.object(a,'command',return_value=local):
            allowed,details=a.conflict_plan([first,team])
        self.assertEqual(len(allowed),2)
        self.assertEqual(details[team['id']]['state'],'partial')
        self.assertEqual(details[team['id']]['ignored_routes'],['192.168.8.0/24'])
        filtered=next(n for n in allowed if n['id']==team['id'])
        self.assertEqual({r['target'] for r in filtered['routes']},{'192.168.42.0/24','192.168.44.0/24','192.168.9.0/24'})
        self.assertEqual(len(team['routes']),4)
        # If the LAN changes to a disjoint range, the route is restored automatically.
        new_local=json.dumps([{'ifname':'br-lan','addr_info':[{'scope':'global','local':'10.8.0.1','prefixlen':24}]}])
        with patch.object(a,'command',return_value=new_local):
            allowed,details=a.conflict_plan([first,team])
        self.assertFalse(details)
        self.assertEqual(len(next(n for n in allowed if n['id']==team['id'])['routes']),4)
    def test_partial_imports_delete_only_conflicting_device_route(self):
        calls=[]
        network={'id':'1'*16,'portDeviceName':'ztabc123','assignedAddresses':['192.168.42.13/24'],'routes':[{'target':'192.168.42.0/24','via':None}]}
        current=[{'dst':'192.168.8.0/24','dev':'ztabc123','gateway':'192.168.42.170'},{'dst':'192.168.42.0/24','dev':'ztabc123'},{'dst':'192.168.8.0/24','dev':'br-lan'}]
        def command(args,**kwargs):
            calls.append(args)
            return json.dumps(current) if '-j' in args else ''
        with patch.object(a,'zt') as zt,patch.object(a,'command',side_effect=command):
            a.prepare_imports(network,manual=True)
            zt.assert_called_once_with('set','1'*16,'allowManaged=0')
        deleted=[args for args in calls if args[:4]==['ip','-4','route','del']]
        self.assertEqual(deleted,[['ip','-4','route','del','192.168.8.0/24','dev','ztabc123','via','192.168.42.170']])
    def test_package_metadata_validation(self):
        version=json.loads((FEED/'manifest.json').read_text())['version']
        path=FEED/('luci-app-kjrouter_'+version+'_all.ipk')
        a.verify_package(path, {'version':version})
        with self.assertRaises(a.AgentError): a.verify_package(path, {'version':'99.0.0-beta1'})
    def test_declared_configuration_files_are_packaged(self):
        import tarfile
        version=json.loads((FEED/'manifest.json').read_text())['version']
        path=FEED/('luci-app-kjrouter_'+version+'_all.ipk')
        with tarfile.open(path) as outer:
            with tarfile.open(fileobj=outer.extractfile('./data.tar.gz'),mode='r:gz') as data:
                for name in (ROOT/'router-plugin/control/conffiles').read_text().splitlines():
                    self.assertTrue(data.getmember('.'+name).isfile())
                member=data.getmember('./etc/kjrouter/device.json')
                self.assertEqual(member.mode & 0o777, 0o600)
                self.assertEqual(json.loads(data.extractfile(member).read()),{})
    def test_valid_exits_drops_bad_items(self):
        tasks=a.valid_exits([{'exit_id':3,'network_id':'1'*16,'sources':['192.168.42.9','192.168.42.9','bad']},
                             {'exit_id':4,'network_id':'1'*16,'sources':['192.168.42.10']},
                             {'exit_id':'x','network_id':'1'*16,'sources':[]},{'exit_id':5,'network_id':'zz','sources':[]},'junk'])
        self.assertEqual(tasks,[{'exit_id':4,'network_id':'1'*16,'sources':['192.168.42.10']}])
        self.assertEqual(a.valid_exits({'not':'a list'}),[])
    def exit_env(self,firewall_show='',default_dev='pppoe-wan'):
        calls=[]
        zones={'firewall.@zone[0].network':'lan','firewall.@zone[0].name':'lan','firewall.@zone[1].network':'wan wan6','firewall.@zone[1].name':'wan'}
        def command(args,check=True,timeout=30,env=None):
            calls.append(args)
            if args[:5]==['ip','-j','-4','route','show']: return json.dumps([{'dst':'default','dev':default_dev}])
            if args[:3]==['ubus','call','network.interface']: return json.dumps({'interface':[{'interface':'wan','l3_device':'pppoe-wan'},{'interface':'lan','l3_device':'br-lan'}]})
            if args==['uci','show','firewall']: return "firewall.@zone[0]=zone\nfirewall.@zone[1]=zone\n"+firewall_show
            if args[:3]==['uci','-q','get']: return zones.get(args[3],'')
            return ''
        return calls,command
    def test_exit_rules_allow_only_chosen_members_out_wan(self):
        calls,command=self.exit_env()
        guard=[]
        with patch.object(a,'command',side_effect=command),patch.object(a,'guard_begin',side_effect=lambda *x,**k: guard.append(x)):
            results=a.exit_rules([{'exit_id':7,'network_id':'1'*16,'sources':['192.168.42.9']},{'exit_id':8,'network_id':'2'*16,'sources':['10.9.0.5']}],[{'id':'1'*16}])
        self.assertEqual(results[7],(True,''))
        self.assertFalse(results[8][0])
        self.assertIn(['uci','set','firewall.kjr_exit_a0.src_ip=192.168.42.9'],calls)
        self.assertIn(['uci','set','firewall.kjr_exit_a0.dest=wan'],calls)
        self.assertIn(['uci','set','firewall.kjr_exit_n0.target=MASQUERADE'],calls)
        self.assertIn(['uci','add_list','firewall.kjr_exit_drop.dest_ip=192.168.0.0/16'],calls)
        self.assertIn(['uci','add_list','firewall.kjr_exit_drop.dest_ip=198.18.0.0/15'],calls)
        self.assertFalse(any('10.9.0.5' in ' '.join(c) for c in calls))
        self.assertIn(['/etc/init.d/firewall','reload'],calls)
        self.assertEqual(guard[0][0],'firewall')
        # Same rules already present: nothing rewritten
        calls2,command2=self.exit_env("firewall.kjr_exit_drop=rule\nfirewall.kjr_exit_a0=rule\nfirewall.kjr_exit_n0=nat\n")
        with patch.object(a,'command',side_effect=command2),patch.object(a,'guard_begin'):
            a.exit_rules([{'exit_id':7,'network_id':'1'*16,'sources':['192.168.42.9']}],[{'id':'1'*16}])
        self.assertNotIn(['/etc/init.d/firewall','reload'],calls2)
    def test_exit_rules_bypass_keeps_lan_and_blocked_set_is_not_reapplied(self):
        calls,command=self.exit_env(default_dev='br-lan')
        with patch.object(a,'command',side_effect=command),patch.object(a,'guard_begin'):
            a.exit_rules([{'exit_id':7,'network_id':'1'*16,'sources':['192.168.42.9']}],[{'id':'1'*16}])
        self.assertIn(['uci','set','firewall.kjr_exit_n0.src=lan'],calls)
        self.assertNotIn(['uci','add_list','firewall.kjr_exit_drop.dest_ip=192.168.0.0/16'],calls)
        state=a.load(a.STATE); state['exit_blocked']=state['exit_signature']; state['exit_signature']=''; a.store(a.STATE,state)
        calls,command=self.exit_env(default_dev='br-lan')
        with patch.object(a,'command',side_effect=command),patch.object(a,'guard_begin') as guard:
            results=a.exit_rules([{'exit_id':7,'network_id':'1'*16,'sources':['192.168.42.9']}],[{'id':'1'*16}])
        self.assertFalse(results[7][0])
        self.assertFalse(any(c[:2]==['uci','set'] for c in calls))
        guard.assert_not_called()
    def test_exit_rules_without_uplink_report_error(self):
        calls,command=self.exit_env(default_dev='')
        with patch.object(a,'command',side_effect=command):
            results=a.exit_rules([{'exit_id':7,'network_id':'1'*16,'sources':['192.168.42.9']}],[{'id':'1'*16}])
        self.assertFalse(results[7][0])
        self.assertIn('默认路由',results[7][1])
    def test_guard_snapshot_commit_and_rollback_note(self):
        root=pathlib.Path(self.temp.name)
        source=root/'firewall'; source.write_text('old')
        with patch.multiple(a,GUARD=root/'guard',LAST_ROLLBACK=root/'last_rollback',CRASH=root/'crash'):
            a.guard_begin('firewall',[str(source)],exit_signature='sig')
            source.write_text('new')
            a.guard_begin('firewall',[str(source)],exit_signature='sig')
            self.assertEqual((root/'guard/files'/str(source).lstrip('/')).read_text(),'old')
            self.assertTrue((root/'guard/deadline').is_file())
            a.guard_begin('update',[],version='9.9.9')
            a.guard_commit()
            self.assertTrue((root/'guard').exists(),'update guard must wait for the new version')
            (root/'guard/version').write_text(a.VERSION)
            a.guard_commit()
            self.assertFalse((root/'guard').exists())
            (root/'crash').mkdir(); (root/'crash/dmesg-ramoops-0').write_text('panic')
            (root/'last_rollback').write_text('time=2026-10-24 01:00:00\nkind=firewall\nreason=改动后 10 分钟内连不上网站\nexit_signature={"a": 1}\n')
            state={}
            a.take_rollback_note(state)
            self.assertEqual(state['exit_blocked'],'{"a": 1}')
            self.assertIn('10 分钟',a.rollback_message(state))
            self.assertIn('崩溃日志',a.rollback_message(state))
            self.assertFalse((root/'last_rollback').exists())
    def test_exit_accounting_iptables_counts_and_deltas(self):
        calls=[]
        save={'text':''}
        def command(args,check=True,timeout=30,env=None):
            calls.append(args)
            return save['text'] if args[0]=='iptables-save' else ''
        with patch.object(a,'command',side_effect=command),patch.object(a.os.path,'exists',return_value=False),patch.object(a.shutil,'which',return_value='/usr/sbin/iptables-save'):
            a.account_exits({'192.168.42.103':4},'eth3')
            self.assertIn(['iptables','-w','-A','KJR_ACCT','-s','192.168.42.103','-o','eth3'],calls)
            self.assertIn(['iptables','-w','-A','KJR_ACCT','-d','192.168.42.103','-i','eth3'],calls)
            self.assertIn(['iptables','-w','-I','FORWARD','1','-j','KJR_ACCT'],calls)
            def rows(up,down):
                return ("*filter\n:KJR_ACCT - [0:0]\n[10:500] -A FORWARD -j KJR_ACCT\n"
                        "[3:%d] -A KJR_ACCT -s 192.168.42.103/32 -o eth3\n[4:%d] -A KJR_ACCT -d 192.168.42.103/32 -i eth3\nCOMMIT\n" % (up,down))
            save['text']=rows(1000,90000); calls.clear()
            a.account_exits({'192.168.42.103':4},'eth3')
            self.assertFalse(any(c[:3]==['iptables','-w','-F'] for c in calls),'healthy chain rebuilt')
            self.assertEqual(a.load(a.STATE)['acct_pending'],{'192.168.42.103':[4,1000,90000]})
            save['text']=rows(1600,90500)
            a.account_exits({'192.168.42.103':4},'eth3')
            self.assertEqual(a.load(a.STATE)['acct_pending'],{'192.168.42.103':[4,1600,90500]})
            save['text']=rows(100,200)  # counters reset by a reload
            a.account_exits({'192.168.42.103':4},'eth3')
            self.assertEqual(a.load(a.STATE)['acct_pending'],{'192.168.42.103':[4,1700,90700]})
            calls.clear()
            a.account_exits({},'')
            self.assertIn(['iptables','-w','-D','FORWARD','-j','KJR_ACCT'],calls)
            self.assertIn(['iptables','-w','-X','KJR_ACCT'],calls)
    def test_exit_accounting_nft_reads_counters(self):
        listing={'nftables':[{'table':{'name':'kjr_acct'}},
            {'rule':{'expr':[{'match':{'left':{'payload':{'protocol':'ip','field':'saddr'}},'right':'192.168.42.103','op':'=='}},{'match':{'left':{'meta':{'key':'oifname'}},'right':'eth3'}},{'counter':{'packets':2,'bytes':700}}]}},
            {'rule':{'expr':[{'match':{'left':{'payload':{'protocol':'ip','field':'daddr'}},'right':'192.168.42.103','op':'=='}},{'counter':{'packets':5,'bytes':9000}}]}}]}
        real_exists=a.os.path.exists
        fw4=lambda path: path=='/sbin/fw4' or real_exists(path)
        runs=[]
        def run(args,**kw):
            runs.append((args,kw.get('input','')))
            return subprocess.CompletedProcess(args,0,json.dumps(listing),'')
        a.store(a.STATE,{'acct_signature':json.dumps({'acct':1,'dev':'eth3','ips':['192.168.42.103']},sort_keys=True)})
        with patch.object(a.os.path,'exists',side_effect=fw4),patch.object(a.subprocess,'run',side_effect=run):
            self.assertEqual(a.acct_rules({'192.168.42.103'},'eth3'),{'192.168.42.103':[700,9000]})
        self.assertFalse(any(args[:2]==['nft','-f'] for args,_ in runs))
        a.store(a.STATE,{})
        with patch.object(a.os.path,'exists',side_effect=fw4),patch.object(a.subprocess,'run',side_effect=run):
            a.acct_rules({'192.168.42.103'},'eth3')
        script=[inp for args,inp in runs if args[:2]==['nft','-f']][0]
        self.assertIn('ip saddr 192.168.42.103 oifname "eth3" counter',script)
        self.assertIn('policy accept',script)
    def exit_client_env(self, ping_ok=True, rules='', table=''):
        calls, batches = [], []
        root = pathlib.Path(self.temp.name)
        def command(args, check=True, timeout=30, env=None):
            calls.append(args)
            if args[:3] == ['ip', '-4', '-batch']: batches.append(pathlib.Path(args[3]).read_text())
            if args[:4] == ['ip', '-4', 'rule', 'show']: return rules
            if args[:5] == ['ip', '-4', 'route', 'show', 'table']: return table
            if args[:3] == ['ubus', 'call', 'network.interface.lan']: return json.dumps({'l3_device': 'br-lan'})
            return ''
        def run(args, **kw):
            calls.append(args)
            code = 0 if (args[0] != 'ping' or ping_ok) else 1
            if args[:4] == ['ip', '-4', 'rule', 'del']: code = 1
            return subprocess.CompletedProcess(args, code, '', '')
        a.store(a.LISTS, {'version': 'f' * 16, 'chnroute': ['1.0.1.0/24', '36.0.0.0/10'], 'domains': ['google.com', 'github.com']})
        return calls, batches, command, run, root
    def test_exit_client_smart_and_all(self):
        net = [{'id': '1' * 16, 'portDeviceName': 'ztabc123', 'assignedAddresses': ['192.168.42.13/24']}]
        route = a.valid_exit_route({'network_id': '1' * 16, 'gateway': '192.168.42.243', 'label': '首尔', 'ready': True, 'mode': 'smart'})
        self.assertIsNone(a.valid_exit_route({'network_id': 'x', 'gateway': '1.2.3.4'}))
        calls, batches, command, run, root = self.exit_client_env()
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            report, text = a.exit_client(route, net, 'f' * 16)
            self.assertTrue(report['ok'] and report['ip'] == '192.168.42.13' and '智能分流' in text)
            self.assertIn('route replace default via 192.168.42.243 dev ztabc123 table 1777', batches[0])
            self.assertIn('route replace throw 1.0.1.0/24 table 1777', batches[0])
            self.assertIn('route replace throw 192.168.0.0/16 table 1777', batches[0])
            self.assertIn(['ip', '-4', 'rule', 'add', 'iif', 'br-lan', 'lookup', '1777', 'priority', '1777'], calls)
            self.assertIn(['ip', '-4', 'rule', 'add', 'to', '8.8.8.8/32', 'lookup', '1777', 'priority', '1776'], calls)
            self.assertEqual((root / 'dnsd' / 'kjrouter-exit.conf').read_text(), 'server=/google.com/8.8.8.8\nserver=/github.com/8.8.8.8\n')
        # Same rules already live: nothing rewritten
        calls, batches, command, run, root = self.exit_client_env(rules='1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777', table='default via 192.168.42.243 dev ztabc123\n' + '\n'.join('throw ' + n for n in list(a.EXIT_LOCAL) + ['1.0.1.0/24', '36.0.0.0/10']))
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            a.exit_client(route, net, 'f' * 16)
            self.assertEqual(batches, [])
        # Only the default route vanished (ZeroTier re-added its address): put it back, no rebuild or dnsmasq restart
        calls, batches, command, run, root = self.exit_client_env(rules='1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777', table='\n'.join('throw ' + n for n in list(a.EXIT_LOCAL) + ['1.0.1.0/24', '36.0.0.0/10']))
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            report, _ = a.exit_client(route, net, 'f' * 16)
            self.assertTrue(report['ok'])
            self.assertEqual(batches, [])
            self.assertIn(['ip', '-4', 'route', 'replace', 'default', 'via', '192.168.42.243', 'dev', 'ztabc123', 'table', '1777'], calls)
            self.assertNotIn(['/etc/init.d/dnsmasq', 'restart'], calls)
            self.assertNotIn(['ip', '-4', 'route', 'flush', 'table', '1777'], calls)
        # A throw route missing as well still rebuilds everything
        calls, batches, command, run, root = self.exit_client_env(rules='1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777', table='\n'.join('throw ' + n for n in list(a.EXIT_LOCAL) + ['1.0.1.0/24']))
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            a.exit_client(route, net, 'f' * 16)
            self.assertEqual(len(batches), 1)
        # All mode: no China throws, private ranges still direct
        a.store(a.STATE, {})
        calls, batches, command, run, root = self.exit_client_env()
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            report, text = a.exit_client(dict(route, mode='all'), net, 'f' * 16)
            self.assertNotIn('1.0.1.0/24', batches[0])
            self.assertIn('throw 10.0.0.0/8', batches[0])
            self.assertIn('全部走出口', text)
    def test_exit_client_falls_back_to_direct(self):
        net = [{'id': '1' * 16, 'portDeviceName': 'ztabc123', 'assignedAddresses': ['192.168.42.13/24']}]
        route = a.valid_exit_route({'network_id': '1' * 16, 'gateway': '192.168.42.243', 'label': '首尔', 'ready': True})
        calls, batches, command, run, root = self.exit_client_env()
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            self.assertTrue(a.exit_client(route, net, 'f' * 16)[0]['ok'])
        calls, batches, command, run, root = self.exit_client_env(ping_ok=False, rules='1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777', table='default via 192.168.42.243 dev ztabc123\n' + '\n'.join('throw ' + n for n in list(a.EXIT_LOCAL) + ['1.0.1.0/24', '36.0.0.0/10']))
        with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
            for _ in range(2):
                report, _ = a.exit_client(route, net, 'f' * 16)
                self.assertNotIn(['ip', '-4', 'route', 'flush', 'table', '1777'], calls, 'short blip must keep the exit')
            report, text = a.exit_client(route, net, 'f' * 16)
            self.assertFalse(report['ok'])
            self.assertIn('恢复直连', text)
            self.assertIn(['ip', '-4', 'route', 'flush', 'table', '1777'], calls)
            self.assertNotIn('exit_client_signature', a.load(a.STATE))
            # Not ready, or router not in the network: report and stay direct
            self.assertIn('还没就绪', a.exit_client(dict(route, ready=False), net, 'f' * 16)[1])
            self.assertIn('没有正常连接', a.exit_client(route, [], 'f' * 16)[1])
            a.store(a.STATE, {'exit_client_signature': 'x'})
            calls.clear()
            self.assertEqual(a.exit_client(None, net, 'f' * 16), (None, ''))
            self.assertIn(['ip', '-4', 'route', 'flush', 'table', '1777'], calls)
        self.assertEqual(a.valid_config({'mode': 'main', 'networks': [], 'exit_mode': 'all'})['exit_mode'], 'all')

    def test_exit_client_first_setup_failure_cleans_partial_changes(self):
        network = [{'id': '1' * 16, 'portDeviceName': 'ztabc123', 'assignedAddresses': ['192.168.42.13/24']}]
        route = a.valid_exit_route({'network_id': '1' * 16, 'gateway': '192.168.42.243', 'ready': True})
        for stage in ('batch', 'dns_rule', 'dns_restart', 'lan_rule'):
            with self.subTest(stage=stage):
                a.store(a.STATE, {})
                calls, batches, command, run, root = self.exit_client_env()
                failed = []
                def injected(args, **kwargs):
                    command(args, **kwargs)
                    trigger = {'batch': args[:3] == ['ip', '-4', '-batch'],
                               'dns_rule': args[:5] == ['ip', '-4', 'rule', 'add', 'to'],
                               'dns_restart': args[:2] == ['/etc/init.d/dnsmasq', 'restart'],
                               'lan_rule': args[:5] == ['ip', '-4', 'rule', 'add', 'iif']}[stage]
                    if trigger and not failed:
                        failed.append(True)
                        raise a.AgentError('injected failure')
                    return ''
                with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=injected), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
                    report, _ = a.exit_client(route, network, 'f' * 16)
                self.assertFalse(report['ok'])
                self.assertFalse((root / 'dnsd' / a.DNS_FILE).exists())
                self.assertGreaterEqual(calls.count(['ip', '-4', 'route', 'flush', 'table', '1777']), 2)
                self.assertNotIn('exit_client_signature', a.load(a.STATE))
                self.assertNotIn('exit_client_dirty', a.load(a.STATE))

    def test_exit_cleanup_continues_after_failure_and_retries_without_signature(self):
        root = pathlib.Path(self.temp.name)
        dns = root / 'dnsd' / a.DNS_FILE
        dns.parent.mkdir(); dns.write_text('server=/example.com/8.8.8.8\n')
        a.store(a.STATE, {'exit_client_dirty': True})
        calls = []
        def command(args, **kwargs):
            calls.append(args)
            if args[:4] == ['ip', '-4', 'route', 'flush']:
                raise a.AgentError('injected flush failure')
            return ''
        def run(args, **kwargs):
            if args[:4] == ['ip', '-4', 'route', 'flush']:
                return subprocess.CompletedProcess(args, 2, '', 'injected flush failure')
            return subprocess.CompletedProcess(args, 1, '', '')
        with patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=dns.parent):
            with self.assertRaises(a.AgentError):
                a.clear_exit_client()
            self.assertFalse(dns.exists())
            self.assertIn(['/etc/init.d/dnsmasq', 'restart'], calls)
            self.assertTrue(a.load(a.STATE)['exit_client_dirty'])
            with patch.object(a, 'command', return_value=''), patch.object(a.subprocess, 'run', side_effect=lambda args, **kw: subprocess.CompletedProcess(args, 1 if args[:4] == ['ip', '-4', 'rule', 'del'] else 0, '', '')):
                self.assertEqual(a.exit_client(None, [], ''), (None, ''))
            self.assertNotIn('exit_client_dirty', a.load(a.STATE))

    def test_exit_cleanup_accepts_absent_table_and_retries_failed_dns_restart(self):
        root = pathlib.Path(self.temp.name)
        def run(args, **kwargs):
            if args[:4] == ['ip', '-4', 'route', 'flush']:
                return subprocess.CompletedProcess(args, 2, '', 'Error: ipv4: FIB table does not exist.')
            return subprocess.CompletedProcess(args, 1, '', '')
        dns = root / 'dnsd' / a.DNS_FILE
        dns.parent.mkdir()
        with patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=dns.parent), patch.object(a, 'command', return_value='') as command:
            a.clear_exit_client()
            command.assert_not_called()
            dns.write_text('server=/example.com/8.8.8.8\n')
            command.side_effect = a.AgentError('dns restart failed')
            with self.assertRaises(a.AgentError): a.clear_exit_client()
            self.assertFalse(dns.exists())
            self.assertTrue(a.load(a.STATE)['exit_client_dirty'])
            command.side_effect = None
            command.reset_mock()
            a.clear_exit_client()
            command.assert_called_once_with(['/etc/init.d/dnsmasq', 'restart'], timeout=60)
            self.assertNotIn('exit_client_dirty', a.load(a.STATE))

    def test_exit_client_repairs_missing_rules_routes_and_dns(self):
        network = [{'id': '1' * 16, 'portDeviceName': 'ztabc123', 'assignedAddresses': ['192.168.42.13/24']}]
        route = a.valid_exit_route({'network_id': '1' * 16, 'gateway': '192.168.42.243', 'ready': True})
        healthy_rules = '1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777'
        healthy_table = 'default via 192.168.42.243 dev ztabc123\n' + '\n'.join('throw ' + n for n in list(a.EXIT_LOCAL) + ['1.0.1.0/24', '36.0.0.0/10'])
        for missing in ('dns_rule', 'lan_rule', 'throw', 'device', 'dns_file', 'dns_contents'):
            with self.subTest(missing=missing):
                a.store(a.STATE, {})
                calls, batches, command, run, root = self.exit_client_env()
                with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
                    self.assertTrue(a.exit_client(route, network, 'f' * 16)[0]['ok'])
                rules = healthy_rules
                table = healthy_table
                if missing == 'dns_rule': rules = rules.split('\n')[1]
                if missing == 'lan_rule': rules = rules.split('\n')[0]
                if missing == 'throw': table = table.replace('throw 36.0.0.0/10', '')
                if missing == 'device': table = table.replace('ztabc123', 'ztwrong')
                if missing == 'dns_file': (root / 'dnsd' / a.DNS_FILE).unlink()
                if missing == 'dns_contents': (root / 'dnsd' / a.DNS_FILE).write_text('bad config')
                calls, batches, command, run, root = self.exit_client_env(rules=rules, table=table)
                with patch.object(a, 'RUNTIME', root), patch.object(a, 'command', side_effect=command), patch.object(a.subprocess, 'run', side_effect=run), patch.object(a, 'dnsmasq_dir', return_value=root / 'dnsd'):
                    self.assertTrue(a.exit_client(route, network, 'f' * 16)[0]['ok'])
                if missing == 'device':
                    # Only the default route is wrong: replaced in place, nothing else rebuilt
                    self.assertEqual(batches, [])
                    self.assertIn(['ip', '-4', 'route', 'replace', 'default', 'via', '192.168.42.243', 'dev', 'ztabc123', 'table', '1777'], calls)
                else:
                    self.assertTrue(batches, 'missing state was not repaired')
                self.assertIn('server=/google.com/8.8.8.8', (root / 'dnsd' / a.DNS_FILE).read_text())

    def test_traffic_report_retries_are_frozen_and_new_deltas_are_separate(self):
        a.store(a.STATE, {'acct_pending': {'10.0.0.2': [7, 300, 4000]}})
        report = a.traffic_report(a.load(a.STATE))
        self.assertEqual(report['sequence'], 1)
        state = a.load(a.STATE)
        state['acct_pending'] = {'10.0.0.2': [7, 50, 80]}
        a.store(a.STATE, state)
        self.assertEqual(a.traffic_report(a.load(a.STATE)), report)
        state = a.load(a.STATE)
        state.pop('traffic_report')  # exact server acknowledgement
        second = a.traffic_report(state)
        self.assertEqual(second['stream'], report['stream'])
        self.assertEqual(second['sequence'], 2)
        self.assertEqual(second['rows'], [{'exit_id': 7, 'ip': '10.0.0.2', 'up': 50, 'down': 80}])

    def test_sync_reuses_healthy_network_settings_and_periodically_authorizes(self):
        a.store(a.CONF, {'token': 'a' * 64, 'address': 'abcdef1234'})
        network = {'id': '1' * 16, 'status': 'OK', 'portDeviceName': 'ztabc123', 'assignedAddresses': ['10.33.0.2/24'],
                   'allowManaged': True, 'allowGlobal': False, 'allowDefault': False, 'allowDNS': False}
        calls, authorizations = [], []
        def zt(*args):
            calls.append(args)
            return {'address': 'abcdef1234'} if args[0] == 'info' else [network] if args[0] == 'listnetworks' else []
        def api(action, payload=None, token=None):
            if action == 'authorize': authorizations.append(payload); return {}
            return {'config': {'mode': 'main', 'networks': ['1' * 16]}, 'config_rev': 3, 'networks': []}
        with patch.object(a, 'zt', side_effect=zt), patch.object(a, 'api', side_effect=api), patch.object(a, 'board_info', return_value={}), patch.object(a, 'ensure_moon_orbits'), patch.object(a, 'conflict_plan', side_effect=lambda networks, preferred: (networks, {})), patch.object(a, 'retire_legacy_interfaces'), patch.object(a, 'kernel_ipv4'), patch.object(a, 'forwarding'), patch.object(a, 'exit_rules', return_value={}), patch.object(a, 'account_exits'), patch.object(a, 'exit_client', return_value=(None, '')):
            a.sync(); a.sync()
            self.assertEqual(len(authorizations), 1)
            self.assertFalse(any(c[0] in ('join', 'set') for c in calls))
            state = a.load(a.STATE); state['authorization_checked'] = {'1' * 16: a.time.monotonic() - 301}; a.store(a.STATE, state)
            a.sync()
            self.assertEqual(len(authorizations), 2)
            network['allowDefault'] = True
            a.sync()
            self.assertIn(('set', '1' * 16, 'allowDefault=0'), calls)

    def test_sync_keeps_unacknowledged_report_and_only_clears_exact_ack(self):
        a.store(a.CONF, {'token': 'a' * 64, 'address': 'abcdef1234'})
        a.store(a.STATE, {'acct_pending': {'10.0.0.2': [7, 300, 4000]}})
        sent = []
        def api(action, payload=None, token=None):
            self.assertEqual(action, 'heartbeat')
            report = payload['traffic_report']; sent.append(report)
            if len(sent) == 1:
                raise a.AgentError('response lost after server committed')
            ack = {'stream': report['stream'], 'sequence': report['sequence']}
            if len(sent) == 2: ack['sequence'] += 1
            return {'config': {'mode': 'main', 'networks': []}, 'config_rev': 3, 'networks': [], 'traffic_ack': ack}
        with patch.multiple(a, api=Mock(side_effect=api), zt=Mock(return_value={'address': 'abcdef1234'}), joined=Mock(return_value=[]), board_info=Mock(return_value={}), ensure_moon_orbits=Mock(), conflict_plan=Mock(return_value=([], {})), retire_legacy_interfaces=Mock(), forwarding=Mock(), exit_rules=Mock(return_value={}), account_exits=Mock(), exit_client=Mock(return_value=(None, ''))):
            with self.assertRaises(a.AgentError): a.sync()
            state = a.load(a.STATE)
            state['acct_pending'] = {'10.0.0.2': [7, 50, 80]}; a.store(a.STATE, state)
            a.sync()
            self.assertIn('traffic_report', a.load(a.STATE))
            a.sync()
            self.assertNotIn('traffic_report', a.load(a.STATE))
            self.assertEqual(a.load(a.STATE)['acct_pending']['10.0.0.2'], [7, 50, 80])
            a.sync()
        self.assertEqual(sent[0], sent[1]); self.assertEqual(sent[1], sent[2])
        self.assertEqual(sent[3]['sequence'], 2)
        self.assertEqual(sent[3]['rows'][0]['up'], 50)

    def test_relay_polling_idle_active_and_failure_backoff(self):
        a.store(a.CONF, {'token': 'a' * 64})
        class StopWorker(Exception): pass
        for replies, expected in (([{'poll_after': 10, 'requests': []}, {'poll_after': 0.25, 'requests': []}], [10, 0.25]),
                                  ([a.AgentError('offline')] * 7, [3, 6, 12, 24, 48, 60, 60])):
            sleeps = []
            def sleep(delay):
                sleeps.append(delay)
                if len(sleeps) == len(expected): raise StopWorker()
            module = types.SimpleNamespace(reap=Mock(), CHANNELS={})
            with patch.dict(a.sys.modules, {'websocket_relay': module}), patch.object(a, 'api', side_effect=replies), patch.object(a.time, 'sleep', side_effect=sleep):
                with self.assertRaises(StopWorker): a.relay_worker()
            self.assertEqual(sleeps, expected)

    def test_terminal_blocks_other_process_upgrade_until_closed_and_logged_out(self):
        a.store(a.CONF, {'token': 'a' * 64})
        class StopWorker(Exception): pass
        module = types.SimpleNamespace(reap=Mock(), CHANNELS={'terminal': object()})
        sleeps = []
        def sleep(delay):
            sleeps.append(delay)
            with a.relay_lock_file() as probe:
                if len(sleeps) == 1:
                    with self.assertRaises(BlockingIOError):
                        a.fcntl.flock(probe, a.fcntl.LOCK_EX | a.fcntl.LOCK_NB)
                    module.CHANNELS.clear()
                    a.store(a.CONF, {})
                else:
                    a.fcntl.flock(probe, a.fcntl.LOCK_EX | a.fcntl.LOCK_NB)
                    raise StopWorker()
        with patch.dict(a.sys.modules, {'websocket_relay': module}), patch.object(a, 'api', return_value={'poll_after': 0.25, 'requests': []}), patch.object(a.time, 'sleep', side_effect=sleep):
            with self.assertRaises(StopWorker): a.relay_worker()
        self.assertEqual(len(sleeps), 2)

    def test_relay_pool_is_lazy_and_released_after_idle_then_recreated(self):
        a.store(a.CONF, {'token': 'a' * 64})
        class StopWorker(Exception): pass
        pools = [Mock(), Mock()]
        replies = [{'requests': [{'id': 'first'}]}, {'requests': []}, {'requests': [{'id': 'second'}]}]
        sleeps = []
        def sleep(delay):
            sleeps.append(delay)
            if len(sleeps) == 3: raise StopWorker()
        with patch.object(a, 'api', side_effect=replies), patch.object(a, 'relay_batch') as batch, patch.object(a, 'terminal_channels', return_value={}), patch.object(a.time, 'monotonic', side_effect=[0, 0, 61, 62, 62]), patch.object(a.time, 'sleep', side_effect=sleep), patch('concurrent.futures.ThreadPoolExecutor', side_effect=pools) as create:
            with self.assertRaises(StopWorker): a.relay_worker()
        self.assertEqual(create.call_count, 2)
        self.assertEqual(batch.call_count, 2)
        for pool in pools: pool.shutdown.assert_called_once_with(wait=True)
        for call in create.call_args_list: self.assertEqual(call.kwargs['max_workers'], 4)
        with patch.object(a, 'api', return_value={'requests': []}), patch.object(a.time, 'sleep', side_effect=StopWorker()), patch('concurrent.futures.ThreadPoolExecutor') as create:
            with self.assertRaises(StopWorker): a.relay_worker()
            create.assert_not_called()
        self.assertEqual(a.valid_config({'mode': 'main', 'networks': [], 'exit_mode': 'rm -rf'})['exit_mode'], 'smart')
    def test_download_origin_restrictions(self):
        for url in ['http://zero.kj1001.top/downloads/router/a.ipk','https://evil.test/downloads/router/a.ipk','https://zero.kj1001.top:444/downloads/router/a.ipk','https://zero.kj1001.top/other/a.ipk']:
            with self.assertRaises(a.AgentError): a.download(url,pathlib.Path(self.temp.name)/'never',100)

class LatencyTests(unittest.TestCase):
    def test_ping_parse_and_targets(self):
        out = types.SimpleNamespace(stdout=b'64 bytes from 1.2.3.4: seq=0 ttl=64 time=60.4 ms\n64 bytes: seq=1 time=63.6 ms\n')
        with patch.object(a.subprocess, 'run', return_value=out):
            self.assertEqual(a.ping_ms('1.2.3.4'), 62)
        with patch.object(a.subprocess, 'run', return_value=types.SimpleNamespace(stdout=b'100% packet loss')):
            self.assertEqual(a.ping_ms('1.2.3.4'), -1)
        targets = a.valid_latency_targets([{'exit_id': 3, 'network_id': '1111111111000001', 'gateway': '192.168.42.243'},
                                               {'exit_id': 0, 'network_id': '1111111111000001', 'gateway': '1.1.1.1'},
                                               {'exit_id': 4, 'network_id': 'bad', 'gateway': '1.1.1.1'}, 'x'])
        self.assertEqual(targets, [{'exit_id': 3, 'network_id': '1111111111000001', 'gateway': '192.168.42.243'}])
        with patch.object(a, 'ping_ms', return_value=55):
            got = a.measure_latency(targets * 2)
        self.assertEqual([g['latency_ms'] for g in got], [55, 55])
        self.assertEqual(a.measure_latency([]), [])

class RecycleTests(unittest.TestCase):
    def test_memory_report_for_website(self):
        with patch.object(a, 'meminfo', return_value={'MemTotal': 487000, 'MemAvailable': 61000}) as meminfo:
            self.assertEqual(a.memory_report(), {'total_kb': 487000, 'available_kb': 61000})
            meminfo.assert_called_once_with('/proc/meminfo', 'MemTotal', 'MemAvailable')
        with patch.object(a, 'meminfo', return_value={}):
            self.assertEqual(a.memory_report(), {'total_kb': 0, 'available_kb': 0})
    def test_hourly_and_memory_recycle(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(a, 'STATE', pathlib.Path(tmp) / 'state.json'), \
                patch.object(a, 'free_page_cache'), patch.object(a.os, 'execv') as execv:
            with patch.object(a, 'meminfo', return_value={'VmRSS': 30000}):
                a.recycle(a.time.monotonic() - 60)
                self.assertFalse(execv.called)
                a.recycle(a.time.monotonic() - 3700)
                self.assertTrue(execv.called)
            execv.reset_mock()
            with patch.object(a, 'meminfo', return_value={'VmRSS': 90000}):
                a.recycle(a.time.monotonic() - 60)
            self.assertTrue(execv.called)
            self.assertEqual(a.load(a.STATE)['recycled']['reason'], 'memory')
            execv.reset_mock()
            relay = types.SimpleNamespace(CHANNELS={'x': 1})
            with patch.dict(a.sys.modules, {'websocket_relay': relay}), patch.object(a, 'meminfo', return_value={'VmRSS': 30000}):
                a.recycle(a.time.monotonic() - 3700)
                self.assertFalse(execv.called)
                a.recycle(a.time.monotonic() - 11000)
                self.assertTrue(execv.called)

    def test_page_cache_only_when_short(self):
        with patch.object(a, 'meminfo', return_value={'MemTotal': 1000, 'MemAvailable': 500}), patch.object(a.os, 'sync') as sync:
            a.free_page_cache()
            self.assertFalse(sync.called)

class FallbackLineTests(unittest.TestCase):
    def test_uses_fallback_line_and_returns_to_main(self):
        nets = [{'id': '1' * 16, 'portDeviceName': 'zta', 'assignedAddresses': ['192.168.42.13/24']},
                {'id': '2' * 16, 'portDeviceName': 'ztb', 'assignedAddresses': ['192.168.43.13/24']}]
        routes = [a.valid_exit_route({'network_id': '1' * 16, 'gateway': '192.168.42.243', 'label': '首尔', 'ready': True}),
                  a.valid_exit_route({'network_id': '2' * 16, 'gateway': '192.168.43.243', 'label': '首尔', 'ready': True})]
        down, applied = set(), []
        def rules(route, dev, lists, lan):
            applied.append((route['gateway'], dev))
            st = a.load(a.STATE); st['exit_client_signature'] = route['gateway']; a.store(a.STATE, st)
        with tempfile.TemporaryDirectory() as tmp, patch.object(a, 'STATE', pathlib.Path(tmp) / 'state.json'), \
                patch.object(a, 'ping_alive', side_effect=lambda ip: ip not in down), patch.object(a, 'exit_client_rules', side_effect=rules), \
                patch.object(a, 'route_lists', return_value={'version': 'x'}), patch.object(a, 'lan_device', return_value='br-lan'), \
                patch.object(a, 'clear_exit_client'):
            report, text = a.exit_client(routes, nets, 'f' * 16)
            self.assertEqual((report['network_id'], applied[-1]), ('1' * 16, ('192.168.42.243', 'zta')))
            down.add('192.168.42.243')
            report, text = a.exit_client(routes, nets, 'f' * 16)
            self.assertTrue(report['ok'])
            self.assertEqual((report['network_id'], report['ip'], applied[-1]), ('2' * 16, '192.168.43.13', ('192.168.43.243', 'ztb')))
            self.assertIn('备用线路', text)
            down.add('192.168.43.243')
            for _ in range(2):
                report, _ = a.exit_client(routes, nets, 'f' * 16)
                self.assertEqual(applied[-1][0], '192.168.43.243', 'brief outage must keep the current line')
            report, text = a.exit_client(routes, nets, 'f' * 16)
            self.assertFalse(report['ok'])
            self.assertIn('恢复直连', text)
            down.clear()
            report, text = a.exit_client(routes, nets, 'f' * 16)
            self.assertEqual(applied[-1][0], '192.168.42.243')
            self.assertNotIn('备用线路', text)
            # Only the fallback network joined: it is used directly
            report, _ = a.exit_client(routes, nets[1:], 'f' * 16)
            self.assertEqual(report['network_id'], '2' * 16)

class MoonUpdateTests(unittest.TestCase):
    @staticmethod
    def world(timestamp, key=b'k' * 64, mid='1111111111'):
        return b'\x7f' + bytes.fromhex('000000' + mid) + timestamp.to_bytes(8, 'big') + key + b'r' * 100

    def test_replaces_only_newer_moon_signed_by_same_key(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(a, 'ZT_HOME', pathlib.Path(temp)), patch.object(a, 'restart_zerotier') as restart:
            path = pathlib.Path(temp) / 'moons.d' / '0000001111111111.moon'
            path.parent.mkdir()
            old, new = self.world(1), self.world(2)
            path.write_bytes(old)
            send = lambda data, nets=('111111111144e6a9',): a.sync_moon_files(list(nets), [{'id': '1111111111', 'world': base64.b64encode(data).decode()}])
            self.assertFalse(send(old))
            self.assertFalse(send(self.world(3, key=b'x' * 64)))
            self.assertFalse(send(new, nets=('2222222222d98eec',)))
            self.assertFalse(a.sync_moon_files(['111111111144e6a9'], [{'id': '1111111111', 'world': '!!'}, 5, None]))
            self.assertFalse(a.sync_moon_files(['111111111144e6a9'], None))
            self.assertEqual(path.read_bytes(), old)
            restart.assert_not_called()
            self.assertTrue(send(new))
            self.assertEqual(path.read_bytes(), new)
            restart.assert_called_once()
            path.unlink()
            self.assertFalse(send(self.world(4)))  # Not orbited yet: left to ensure_moon_orbits

class RelayRouteTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.paths = patch.multiple(a, API_RELAYS=pathlib.Path(self.temp.name) / 'api_relays.json')
        self.paths.start()
        a._ROUTE.update(relay=None, direct_retry_at=0.0, seen={})
    def tearDown(self):
        self.paths.stop()
        self.temp.cleanup()

    def test_relay_list_is_validated_and_kept(self):
        a.store_api_relays(['1.1.1.1:29443', '10.1.0.13:29443', '127.0.0.1:443', 'evil.com:443', '1.2.3.4:70000', 5])
        self.assertEqual(a.load(a.API_RELAYS), ['1.1.1.1:29443'])
        a.store_api_relays(None)
        self.assertEqual(a.load(a.API_RELAYS), [])

    def test_falls_back_to_relay_and_sticks_to_it(self):
        a.store_api_relays(['1.1.1.1:29443', '2.2.2.2:29443'])
        tried = []
        def opener(*handlers):
            relay = getattr(handlers[1], 'relay', None)
            def open_(req, timeout):
                tried.append(relay)
                if relay != ('2.2.2.2', 29443):
                    raise a.urllib.error.URLError('blocked')
                return 'response'
            return types.SimpleNamespace(open=open_)
        with patch.object(a.urllib.request, 'build_opener', opener):
            self.assertEqual(a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5), 'response')
            self.assertEqual(tried, [None, ('1.1.1.1', 29443), ('2.2.2.2', 29443)])
            self.assertEqual(a.route_report(), {'direct': False, '1.1.1.1:29443': False, '2.2.2.2:29443': True})
            self.assertEqual(a.route_report(), {})
            tried.clear()
            a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5)
            self.assertEqual(tried, [('2.2.2.2', 29443)])  # working relay first, direct retried only after 10 minutes
            a._ROUTE['direct_retry_at'] = 0
            tried.clear()
            a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5)
            self.assertEqual(tried[0], None)
            tried.clear()
            a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5)
            self.assertEqual(tried, [('2.2.2.2', 29443)])  # failed direct retry restarts the 10-minute window

    def test_http_error_is_an_answer_not_a_failover(self):
        a.store_api_relays(['1.1.1.1:29443'])
        calls = []
        def opener(*handlers):
            def open_(req, timeout):
                calls.append(1)
                raise a.urllib.error.HTTPError('u', 401, 'x', {}, None)
            return types.SimpleNamespace(open=open_)
        with patch.object(a.urllib.request, 'build_opener', opener):
            with self.assertRaises(a.urllib.error.HTTPError):
                a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5)
        self.assertEqual(len(calls), 1)

    def test_streamed_body_is_sent_once(self):
        a.store_api_relays(['1.1.1.1:29443'])
        calls = []
        def opener(*handlers):
            def open_(req, timeout):
                calls.append(1)
                raise a.urllib.error.URLError('blocked')
            return types.SimpleNamespace(open=open_)
        with patch.object(a.urllib.request, 'build_opener', opener):
            with self.assertRaises(a.urllib.error.URLError):
                a.open_url(a.urllib.request.Request('https://zero.kj1001.top/x'), 5, retry=False)
        self.assertEqual(len(calls), 1)

if __name__=='__main__': unittest.main()
