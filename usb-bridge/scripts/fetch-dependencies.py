"""Download only fixed USB/IP installers from dependencies.lock.json; never install them."""
from pathlib import Path
import hashlib, json, urllib.request

root = Path(__file__).resolve().parents[1]
for item in json.loads((root / 'dependencies.lock.json').read_text()):
    if item['algorithm'] != 'sha256':
        continue  # SDK installation is an explicit developer action, not an automatic runtime update.
    if Path(item['file']).name != item['file'] or not item['url'].startswith('https://github.com/'):
        raise RuntimeError('Unexpected dependency location')
    destination = root / 'vendor' / item['file']
    destination.parent.mkdir(exist_ok=True)
    if not destination.exists() or hashlib.sha256(destination.read_bytes()).hexdigest() != item['digest']:
        temp = destination.with_suffix(destination.suffix + '.part')
        with urllib.request.urlopen(item['url'], timeout=120) as response, temp.open('wb') as out:
            while chunk := response.read(1024 * 1024):
                out.write(chunk)
        if hashlib.sha256(temp.read_bytes()).hexdigest() != item['digest']:
            raise RuntimeError('Official SHA-256 did not match: ' + item['file'])
        temp.replace(destination)
    print('SHA-256 verified:', item['file'])
