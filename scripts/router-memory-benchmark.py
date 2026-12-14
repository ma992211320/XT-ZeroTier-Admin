"""Synthetic local measurements; no website traffic or router network commands.
Usage: python3 scripts/router-memory-benchmark.py PATH_TO_AGENT_DIRECTORY import|status|idle|tls|dns|upload|firewall
RSS covers only the measured Python process, not ZeroTier or dependencies on disk.
"""
import sys, pathlib, importlib, json, time, resource, tempfile
if len(sys.argv)!=3 or sys.argv[2] not in ('import','status','idle','tls','dns','upload','firewall'):
    raise SystemExit(__doc__)
source=pathlib.Path(sys.argv[1]).resolve();scenario=sys.argv[2]
work={}
sys.path.insert(0,str(source));started=time.perf_counter()
if scenario=='status':
    if (source/'device_status.py').exists():
        import device_status
        with tempfile.TemporaryDirectory() as d:
            device_status.read_status(home=pathlib.Path(d),runtime=pathlib.Path(d))
    else:
        import agent
        agent.board_info=lambda: {}
        with tempfile.TemporaryDirectory() as d:
            agent.STATE=pathlib.Path(d)/'state';agent.CONF=pathlib.Path(d)/'conf';agent.status()
else:
    import agent
    if scenario=='idle':
        agent.load=lambda *args,**kw: {}
        class Stop(Exception): pass
        agent.time.sleep=lambda *args: (_ for _ in ()).throw(Stop())
        with tempfile.TemporaryDirectory() as d:
            agent.RUNTIME=pathlib.Path(d)
            try: agent.relay_worker()
            except Stop: pass
    elif scenario in ('tls','upload'):
        class Response:
            def __enter__(self): return self
            def __exit__(self,*args): pass
            def read(self,*args): return b'{"ok":true,"data":{}}'
        class Opener:
            def open(self,request,*args,**kw):
                if request.data is not None and not isinstance(request.data,bytes):
                    for chunk in request.data: pass
                return Response()
        agent.urllib.request.build_opener=lambda *args: Opener()
        if scenario=='tls':
            for _ in range(24): agent.api('heartbeat',{},token='')
        else:
            import tracemalloc
            agent.api('heartbeat',{},token='')
            payload={'id':'1'*32,'response':{'status':200,'body':'A'*(5*1024*1024),'content_type':'text/plain'}}
            tracemalloc.start();work_started=time.perf_counter()
            agent.api('relayResult',payload,token='')
            _,peak=tracemalloc.get_traced_memory();tracemalloc.stop()
            work={'work_ms':round((time.perf_counter()-work_started)*1000,2),'temporary_python_peak_bytes':peak}
    elif scenario=='dns':
        import tracemalloc
        with tempfile.TemporaryDirectory() as tmp:
            base=pathlib.Path(tmp);agent.STATE=base/'state.json'
            route={'gateway':'10.0.0.1','mode':'all'}
            lists={'version':'f'*16,'chnroute':[],'domains':['domain%d.example.com'%n for n in range(50000)]}
            signature=json.dumps({'exit_client':1,'gw':'10.0.0.1','dev':'ztabc123','mode':'all','lists':'f'*16,'lan':'br-lan'},sort_keys=True)
            agent.STATE.write_text(json.dumps({'exit_client_signature':signature}))
            with (base/agent.DNS_FILE).open('w') as out:
                out.writelines('server=/%s/8.8.8.8\n'%domain for domain in lists['domains'])
            agent.dnsmasq_dir=lambda:base
            def command(args,**kwargs):
                if args==['ip','-4','rule','show']: return '1776: from all to 8.8.8.8 lookup 1777\n1777: from all iif br-lan lookup 1777'
                if args==['ip','-4','route','show','table','1777']:
                    return 'default via 10.0.0.1 dev ztabc123\n'+'\n'.join('throw '+net for net in agent.EXIT_LOCAL)
                raise AssertionError('Unexpected router command')
            agent.command=command
            agent.subprocess.run=lambda *args,**kw:(_ for _ in ()).throw(AssertionError('Unexpected subprocess'))
            tracemalloc.start();work_started=time.perf_counter()
            agent.exit_client_rules(route,'ztabc123',lists,'br-lan')
            _,peak=tracemalloc.get_traced_memory();tracemalloc.stop()
            work={'work_ms':round((time.perf_counter()-work_started)*1000,2),'temporary_python_peak_bytes':peak}

    elif scenario=='firewall':
        import shlex
        values={'firewall.kjr_zone.device':'ztabc123','firewall.kjr_zone.input':'REJECT',
                'firewall.kjr_zone.output':'ACCEPT','firewall.kjr_zone.forward':'REJECT',
                'firewall.kjr_zone.masq':'1','firewall.kjr_zone.mtu_fix':'1','firewall.kjr_zone.family':'ipv4',
                'firewall.kjr_forward.src':'lan','firewall.kjr_forward.dest':'kjrouter',
                'firewall.kjr_inbound.src':'kjrouter','firewall.kjr_inbound.dest':'lan',
                'firewall.kjr_ping.src':'kjrouter','firewall.kjr_ping.proto':'icmp',
                'firewall.kjr_ping.icmp_type':'echo-request','firewall.kjr_ping.family':'ipv4','firewall.kjr_ping.target':'ACCEPT',
                'firewall.kjr_web.src':'kjrouter','firewall.kjr_web.proto':'tcp','firewall.kjr_web.dest_port':'80 443',
                'firewall.kjr_web.family':'ipv4','firewall.kjr_web.target':'ACCEPT'}
        calls=[]
        def command(args,**kwargs):
            calls.append(args)
            if args==['uci','show','firewall']: return '\n'.join(k+'='+shlex.quote(v) for k,v in values.items())
            if args[:3]==['uci','-q','get']: return values.get(args[3],'')
            raise AssertionError('Unexpected mutation')
        agent.command=command;agent.retire_legacy_interfaces=lambda:[]
        with tempfile.TemporaryDirectory() as tmp:
            agent.STATE=pathlib.Path(tmp)/'state.json'
            agent.STATE.write_text(json.dumps({'forwarding_signature':json.dumps({'device_binding':6,'devices':['ztabc123']},sort_keys=True)}))
            agent.forwarding([{'portDeviceName':'ztabc123'}],verify=False)
        work={'external_command_count':len(calls)}
    elif scenario!='import': raise ValueError(scenario)
mem={}
for row in pathlib.Path('/proc/self/smaps_rollup').read_text().splitlines():
    if row.split(':')[0] in ('Rss','Pss','Private_Dirty'): mem[row.split(':')[0]+'_KiB']=int(row.split()[1])
print(json.dumps(dict(scenario=scenario,elapsed_ms=round((time.perf_counter()-started)*1000,2),peak_RSS_KiB=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,**mem,**work)))
