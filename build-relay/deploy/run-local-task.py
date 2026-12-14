#!/usr/bin/env python3
"""Submit a Windows task from the deployed host without its public TLS round trip."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source', type=Path, required=True)
    parser.add_argument('--recipe', choices=['demo', 'remote-windows', 'projects-windows'], default='remote-windows')
    parser.add_argument('--timeout', type=int, default=1200)
    parser.add_argument('--worker', default='', help='Omit to use the first idle compatible worker')
    parser.add_argument('--no-wait', action='store_true')
    args = parser.parse_args()
    private = Path('/root/.config/xt-build')
    connection = json.loads((private / 'submit.json').read_text())
    connection['server'] = 'http://127.0.0.1:8787'
    with tempfile.TemporaryDirectory(prefix='local-task-', dir=private) as directory:
        config = Path(directory) / 'submit.json'
        config.write_text(json.dumps(connection))
        config.chmod(0o600)
        command = ['/opt/xt-build/xt-build', 'submit', '--config', str(config),
                        '--source', str(args.source), '--platform', 'windows', '--arch', 'amd64',
                        '--worker', args.worker, '--recipe', args.recipe,
                        '--timeout', str(args.timeout), '--output', str(private / 'returned')]
        if not args.no_wait:
            command.append('--wait')
        subprocess.run(command, check=True, timeout=args.timeout + 60)


if __name__ == '__main__':
    main()
