#!/usr/bin/env python3
"""Authenticated outbound agent. All shell programs are fixed; user input is argv."""
import fcntl
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import urllib.request

INSTALL_URL = 'https://raw.githubusercontent.com/nelvko/clashctl/master/install.sh'
STOP = threading.Event()
BRIDGE = r'''
set -e
source "$CLASHCTL_HOME/scripts/cmd/clashctl.sh"
op=$1; shift
case "$op" in
metadata) printf '%s\0' "$BIN_YQ" "$CLASH_CONFIG_RUNTIME" "$CLASH_CONFIG_MIXIN" "$CLASH_PROFILES_META" ;;
running) service_is_active ;;
start|stop) clashctl "$op" ;;
node) clashctl node use "$1" "$2" ;;
delay) clashctl node delay -g "$1" ;;
sub-add) clashctl sub add --name "$1" "$2" ;;
sub-delete) clashctl sub del "$1" ;;
sub-use) clashctl sub use "$1" ;;
sub-update) clashctl sub update "$1" ;;
mode)
  case "$1" in rule|global|direct) ;; *) exit 2 ;; esac
  # The mixin survives profile updates; keep the original service state.
  was_running=false
  service_is_active >/dev/null 2>&1 && was_running=true
  backup=$(mktemp "${CLASH_CONFIG_MIXIN}.panel.XXXXXX")
  cp -p "$CLASH_CONFIG_MIXIN" "$backup"
  MODE="$1" "$BIN_YQ" -i '.mode = strenv(MODE)' "$CLASH_CONFIG_MIXIN"
  panel_apply_mode() { if [ "$was_running" = true ]; then _merge_config_restart; else _merge_config; fi; }
  if panel_apply_mode; then
    rm -f "$backup"
    printf '代理模式已保存：%s\n' "$1"
  else
    cp -p "$backup" "$CLASH_CONFIG_MIXIN"
    panel_apply_mode || true
    rm -f "$backup"
    echo '模式修改失败，已尝试恢复原配置' >&2
    exit 1
  fi ;;
*) exit 2 ;;
esac
'''


def run(argv, env=None, timeout=120, on_output=None):
    """Kill the whole command tree on timeout, including downloads and service helpers."""
    with tempfile.TemporaryFile() as output:
        proc = subprocess.Popen(argv, stdin=subprocess.DEVNULL, stdout=output,
                                stderr=subprocess.STDOUT, env=env, start_new_session=True)
        deadline = time.monotonic() + timeout
        previous = ''
        while proc.poll() is None:
            if time.monotonic() >= deadline:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
                return 124, '操作执行超时，请刷新确认实际状态'
            if on_output:
                # pread does not move the child's stdout offset. Never block execution on HTTP.
                text = os.pread(output.fileno(), 1048576, 0).decode('utf-8', 'replace')
                end = max(text.rfind('\n'), text.rfind('\r'))
                text = text[:end + 1] if end >= 0 else ''
                if text and text != previous:
                    on_output(text)
                    previous = text
            time.sleep(0.1)
        text = os.pread(output.fileno(), 1048576, 0).decode('utf-8', 'replace')
        if on_output and text:
            on_output(text)
        return proc.returncode, text


def find_home():
    candidates = [os.environ.get('CLASHCTL_HOME', ''), '/root/.clashctl', '/root/clashctl',
                  '/opt/clashctl', '/usr/local/share/clashctl']
    # Recognize the path registered by the official installer, including custom --home.
    for rc in ('/root/.bashrc', '/root/.zshrc'):
        try:
            candidates += re.findall(r'^export CLASHCTL_HOME=[\x27\x22]?([^\s\x27\x22]+)',
                                     Path(rc).read_text(errors='replace'), re.M)
        except OSError:
            pass
    for path in candidates:
        if path and (Path(path) / 'scripts/cmd/clashctl.sh').is_file() and (Path(path) / '.env').is_file():
            return path
    return None


class Clashctl:
    def __init__(self, home):
        self.home = home
        self.env = dict(os.environ, CLASHCTL_HOME=home or '/root/.clashctl', TERM='dumb', NO_COLOR='1', CI='1')
        for name in ('BASH_ENV', 'ENV'):
            self.env.pop(name, None)

    def command(self, op, *args, **kwargs):
        return run(['bash', '--noprofile', '--norc', '-c', BRIDGE, 'clashctl-agent', op] + list(args),
                   env=self.env, **kwargs)

    def metadata(self):
        code, output = self.command('metadata', timeout=15)
        parts = output.rstrip('\0').split('\0')
        if code or len(parts) != 4:
            raise ValueError('clashctl 版本暂不兼容，无法读取管理配置')
        return parts

    @staticmethod
    def yaml(yq, path, expression):
        if not Path(path).is_file():
            return {}
        code, output = run([yq, '-o=json', expression, path], timeout=15)
        if code:
            raise ValueError('无法读取 clashctl 配置')
        return json.loads(output)

    def snapshot(self):
        state = {'installed': self.home is not None, 'running': False, 'groups': [], 'profiles': []}
        if not self.home:
            return state
        try:
            yq, runtime, mixin, profiles = self.metadata()
            state['running'] = self.command('running', timeout=15)[0] == 0
            meta = self.yaml(yq, profiles, '{"use": .use, "profiles": [(.profiles // [])[] | {"name": .name, "updated": .updated}]}')
            state['current'] = meta.get('use') or ''
            state['profiles'] = meta.get('profiles') or []
            conf = self.yaml(yq, runtime, '{"mode": .mode, "controller": .external-controller, "secret": .secret}')
            state['mode'] = conf.get('mode') or self.yaml(yq, mixin, '.mode') or 'rule'
            if state['running']:
                address = conf.get('controller') or '127.0.0.1:9090'
                parsed = urllib.parse.urlsplit('http://' + address)
                host = parsed.hostname
                if host in ('0.0.0.0', '::', 'localhost'):
                    host = '127.0.0.1'
                if not ipaddress.ip_address(host).is_loopback:
                    raise ValueError('控制接口需监听本机地址后才能读取线路')
                local = '[%s]' % host if ':' in host else host
                req = urllib.request.Request('http://%s:%s/proxies' % (local, parsed.port or 9090))
                if conf.get('secret'):
                    req.add_header('Authorization', 'Bearer ' + str(conf['secret']))
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=10) as response:
                    proxies = json.loads(response.read(4194304)).get('proxies', {})
                state['groups'] = [dict(name=name, type=p.get('type', ''), now=p.get('now', ''), all=p['all'])
                                   for name, p in proxies.items() if isinstance(p.get('all'), list)]
        except Exception as exc:
            state['error'] = str(exc) if isinstance(exc, ValueError) else '无法读取代理详细状态，请检查服务与配置'
        return state

    def execute(self, task, on_output=None):
        op, params = task.get('action'), task.get('params') or {}
        fields = {'refresh': [], 'start': [], 'stop': [], 'mode': ['mode'],
                  'node': ['group', 'node'], 'delay': ['group'], 'sub-add': ['name', 'url'],
                  'sub-delete': ['name'], 'sub-use': ['name'], 'sub-update': ['name'], 'install': []}
        if op not in fields:
            return False, '不支持的操作'
        args = []
        for key in fields[op]:
            value = params.get(key)
            if not isinstance(value, str) or not value or value.startswith('-') or len(value.encode()) > (4096 if key == 'url' else 512) or re.search(r'[\x00-\x1f\x7f]', value):
                return False, '操作参数无效'
            args.append(value)
        if op == 'install':
            if self.home:
                return False, '已安装 clashctl，未覆盖现有配置'
            # Never pipe an incomplete download into bash. The installer URL is fixed.
            with tempfile.TemporaryDirectory(prefix='clashctl-install-') as temp:
                script = str(Path(temp) / 'install.sh')
                if on_output:
                    on_output('正在下载官方安装脚本…\n')
                code, output = run(['curl', '-fLsS', '--proto', '=https', '--connect-timeout', '15',
                                    '--max-time', '60', '-o', script, INSTALL_URL], timeout=70,
                                   on_output=(lambda text: on_output('正在下载官方安装脚本…\n' + text)) if on_output else None)
                if code:
                    return False, '下载官方安装脚本失败，请检查 GitHub 连通性\n' + output
                if on_output:
                    on_output('下载完成，正在安装 clashctl 和 Mihomo…\n')
                code, output = run(['bash', script, '--home', '/root/.clashctl', '--kernel', 'mihomo', '--gh-proxy='],
                                   env=self.env, timeout=600,
                                   on_output=(lambda text: on_output('正在安装 clashctl 和 Mihomo…\n' + text)) if on_output else None)
            if code == 0 and find_home():
                return True, 'clashctl 安装完成，请添加并启用订阅\n' + output
            return False, '安装未完成，可检查网络后重试\n' + output
        if not self.home:
            return False, '未安装 clashctl'
        if op == 'refresh':
            return True, '代理状态已刷新'
        if op == 'mode' and params['mode'] not in ('rule', 'global', 'direct'):
            return False, '代理模式无效'
        if op == 'sub-add':
            url = urllib.parse.urlsplit(params['url'])
            if url.scheme not in ('http', 'https') or not url.hostname or url.username or url.password:
                return False, '订阅链接无效'
        code, output = self.command(op, *args, timeout=300 if op.startswith('sub-') else 90, on_output=on_output)
        return code == 0, output or ('操作完成' if code == 0 else '操作失败')


def redact(text):
    text = re.sub(r'\x1b\[[0-9;]*[A-Za-z]', '', text)
    return re.sub(r'https?://[^\s<>"\x27]+', '[链接已隐藏]', text)[-16000:]


class PanelClient:
    """Reuse HTTPS connections; no environment proxy or ZeroTier API dependency."""
    def __init__(self, base=None, server_id=None, key=None):
        self.base = urllib.parse.urlsplit(base or os.environ['PANEL_BASE'])
        if self.base.scheme not in ('http', 'https') or not self.base.hostname or self.base.username:
            raise ValueError('管理端地址无效')
        self.path = self.base.path.rstrip('/') + '/api/server-agent/clashctl?server_id=' + str(int(server_id or os.environ['SERVER_ID']))
        self.key = key or os.environ['AGENT_KEY']
        self.connection = None

    def close(self):
        if self.connection:
            self.connection.close()
            self.connection = None

    def sync(self, payload):
        if self.connection is None:
            cls = http.client.HTTPSConnection if self.base.scheme == 'https' else http.client.HTTPConnection
            self.connection = cls(self.base.hostname, self.base.port, timeout=5)
        try:
            self.connection.request('POST', self.path, json.dumps(payload, ensure_ascii=False).encode(),
                                    {'Content-Type': 'application/json', 'X-Agent-Key': self.key})
            response = self.connection.getresponse()
            raw = response.read(65537)
            if response.status != 200 or len(raw) > 65536:
                raise ValueError('代理管理同步失败')
            data = json.loads(raw)
            if not data.get('ok'):
                raise ValueError('代理管理同步失败')
            return data['data'].get('command')
        except Exception:
            # A lost claim response is never repeated within the same request.
            self.close()
            raise


class ProgressReporter:
    """Keep only the latest progress. Slow or failed networking never blocks the command."""
    def __init__(self, task_id, client=None):
        self.task_id = task_id
        self.client = client or PanelClient()
        self.phase, self.output, self.seq = 'received', '服务器已收到指令\n', 0
        self.lock = threading.Lock()
        self.stopped = threading.Event()
        self.thread = threading.Thread(target=self.loop, daemon=True)

    def start(self):
        self.thread.start()

    def update(self, text):
        with self.lock:
            self.phase, self.output = 'running', redact(text)

    def send(self):
        with self.lock:
            self.seq += 1
            progress = dict(id=self.task_id, phase=self.phase, output=self.output, seq=self.seq)
        try:
            self.client.sync({'progress': progress, 'heartbeat': True, 'report_only': True})
        except Exception:
            pass

    def loop(self):
        previous = None
        last = 0
        try:
            while not self.stopped.is_set():
                with self.lock:
                    current = (self.phase, self.output)
                if current != previous or time.monotonic() - last >= 5:
                    self.send()
                    previous, last = current, time.monotonic()
                self.stopped.wait(1)
        finally:
            self.client.close()

    def stop(self):
        self.stopped.set()
        self.thread.join(timeout=6)


def process_task(task, result_file, client):
    # Persist completion before uploading. A process restart retries the receipt, never the action.
    reporter = ProgressReporter(task['id'])
    reporter.start()
    try:
        reporter.update('指令已收到，正在执行…\n')
        ok, output = Clashctl(find_home()).execute(task, on_output=reporter.update)
    except Exception:
        ok, output = False, '执行失败，请检查服务器上的 clashctl 安装和配置'
    finally:
        reporter.stop()
    result = {'id': task['id'], 'ok': ok, 'output': redact(output)}
    tmp = result_file.with_suffix('.tmp')
    with os.fdopen(os.open(str(tmp), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), 'w') as stream:
        json.dump(result, stream, ensure_ascii=False)
        stream.flush()
        os.fsync(stream.fileno())
    tmp.replace(result_file)
    client.sync({'snapshot': Clashctl(find_home()).snapshot(), 'result': result, 'heartbeat': True, 'report_only': True})
    result_file.unlink()


def main(daemon=False, directory=None):
    if daemon:
        # Finish an active operation and its receipt before a service upgrade restarts us.
        signal.signal(signal.SIGTERM, lambda *_: STOP.set())
        signal.signal(signal.SIGINT, lambda *_: STOP.set())
    directory = Path(directory or '/run/zt-panel-agent')
    directory.mkdir(mode=0o700, exist_ok=True)
    # root-only result journal survives transient reporting failures. Do not repeat actions.
    result_file = directory / 'clashctl-result.json'
    with (directory / 'clashctl.lock').open('w') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return
        client = PanelClient()
        last_snapshot = last_heartbeat = 0
        retry_delay = 1
        while not STOP.is_set():
            start = time.monotonic()
            payload = {}
            if start - last_snapshot >= 30:
                payload['snapshot'] = Clashctl(find_home()).snapshot()
            if start - last_heartbeat >= 5:
                payload['heartbeat'] = True
            if result_file.exists():
                payload['result'] = json.loads(result_file.read_text())
            try:
                task = client.sync(payload)
                if 'snapshot' in payload:
                    last_snapshot = time.monotonic()
                if payload.get('heartbeat'):
                    last_heartbeat = time.monotonic()
                if result_file.exists():
                    result_file.unlink()
                if task:
                    process_task(task, result_file, client)
                    last_snapshot = time.monotonic()
                retry_delay = 1
            except Exception as exc:
                client.close()
                if not daemon:
                    raise
                print('clashctl 实时通道重连中 (' + type(exc).__name__ + ')', flush=True)
                STOP.wait(retry_delay)
                retry_delay = min(15, retry_delay * 2)
                continue
            if not daemon:
                client.close()
                return
            STOP.wait(max(0, 1 - (time.monotonic() - start)))
        client.close()


if __name__ == '__main__':
    try:
        main(daemon='--daemon' in sys.argv)
    except Exception as exc:
        # Never print request objects (agent keys), configuration secrets, or subscription URLs.
        print('clashctl 管理同步暂未完成，下次采集时重试 (' + type(exc).__name__ + ')')
