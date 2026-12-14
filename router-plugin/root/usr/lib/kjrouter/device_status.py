"""Read the status snapshot without loading the networking or upgrade agent."""
import json
import pathlib

VERSION = '1.1.9'


def read_json(path):
    try:
        value = json.loads(path.read_text())
        return value if isinstance(value, dict) else {}
    except (OSError, ValueError):
        return {}


def read_status(home=pathlib.Path('/etc/kjrouter'), runtime=pathlib.Path('/tmp/kjrouter'), version=VERSION, board=None):
    state = read_json(runtime / 'state.json')
    conf = read_json(home / 'device.json')
    board = read_json(runtime / 'board.json') if board is None else board
    return dict(state, logged_in=bool(conf.get('token')), address=conf.get('address', ''), version=version,
                model=board.get('model', ''), device_name=conf.get('name', 'QWRT 路由器'))
